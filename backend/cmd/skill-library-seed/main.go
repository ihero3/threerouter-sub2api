package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/lib/pq"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// 云端技能库 B2 官方种子命令。
//
// 用法：
//   go run ./cmd/skill-library-seed --dsn "host=... dbname=sub2api user=..." --admin-user-id 1
//   go run ./cmd/skill-library-seed --dry-run                      # 只校验 JSON，不连库
//
// 写官方库要求 viewer.IsAdmin=true，所以 --admin-user-id 必须指向库里真实的管理员；
// 种子命令本身不查用户表（避免把"找一个管理员"的业务规则塞进离线工具），调用方负责。

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "skill-library-seed: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	seedPath := flag.String("seed", "seed.generated.json", "内置种子 JSON 路径（默认同目录的 seed.generated.json）")
	liblibPath := flag.String("liblib", "seed.liblib.json", "liblib.tv 抓取种子（不存在则跳过）")
	dsn := flag.String("dsn", "", "PostgreSQL 连接串（dry-run 时可留空）")
	adminUserID := flag.Int64("admin-user-id", 1, "官方库写入者（必须是管理员）的 user id")
	dryRun := flag.Bool("dry-run", false, "只加载并校验种子，不连库、不写入")
	flag.Parse()

	seed, err := loadSeed(*seedPath)
	if err != nil {
		return err
	}
	builtinDefinitions := len(seed.Definitions)
	liblib, err := loadSeedOptional(*liblibPath)
	if err != nil {
		return err
	}
	liblibDefinitions := 0
	if liblib != nil {
		liblibDefinitions = len(liblib.Definitions)
		seed.Definitions = append(seed.Definitions, liblib.Definitions...)
	}
	fmt.Printf("种子校验通过：definitions=%d（内置 %d / liblib.tv %d）presets=%d workflows=%d packs=%d\n",
		len(seed.Definitions), builtinDefinitions, liblibDefinitions, len(seed.Presets), len(seed.Workflows), len(seed.Packs))
	if *dryRun {
		fmt.Println("dry-run：未连接数据库，未写入任何条目")
		return nil
	}
	if *dsn == "" {
		return fmt.Errorf("--dsn 不能为空（或使用 --dry-run）")
	}

	db, err := sql.Open("postgres", *dsn)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return fmt.Errorf("连接数据库失败: %w", err)
	}
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	defer client.Close()

	// 种子只走 Save*（不需要团队角色），第二个参数传 nil。
	svc := service.NewSkillLibraryService(repository.NewSkillLibraryRepository(client), nil)
	viewer := service.SkillViewer{UserID: *adminUserID, IsAdmin: true}
	stats, err := applySeed(context.Background(), svc, viewer, seed)
	if err != nil {
		return err
	}
	encoded, _ := json.Marshal(stats)
	fmt.Printf("写入完成：%s\n", string(encoded))
	return nil
}
