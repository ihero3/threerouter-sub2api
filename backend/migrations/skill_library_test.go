package migrations_test

import (
	"regexp"
	"strings"
	"testing"

	"entgo.io/ent/dialect/sql/schema"
	"github.com/Wei-Shaw/sub2api/ent/migrate"
	"github.com/Wei-Shaw/sub2api/migrations"
)

// 门禁：云端技能库的 SQL 迁移与 ent schema 必须逐列一致。
//
// 本项目用 SQL 建表、ent 只做代码生成，两边漂移时 Go 代码会去读写不存在的列，
// 编译期发现不了——只有跑到那一行才报错。280（B1）落地时漏了这个门禁，
// 加 281（B4 订阅表）时一并补上。
func TestSkillLibraryMigrationsMatchEntSchema(t *testing.T) {
	t.Parallel()

	cases := []struct {
		fileName string
		tables   []*schema.Table
	}{
		{
			fileName: "280_create_skill_library.sql",
			tables: []*schema.Table{
				migrate.SkillDefinitionsTable,
				migrate.SkillPresetsTable,
				migrate.SkillWorkflowsTable,
				migrate.SkillPacksTable,
				migrate.SkillPackItemsTable,
			},
		},
		{
			fileName: "281_create_skill_subscriptions.sql",
			tables: []*schema.Table{
				migrate.SkillSubscriptionsTable,
			},
		},
	}

	for _, testCase := range cases {
		data, err := migrations.FS.ReadFile(testCase.fileName)
		if err != nil {
			t.Fatalf("read %s: %v", testCase.fileName, err)
		}
		sqlText := string(data)
		for _, table := range testCase.tables {
			if !strings.Contains(sqlText, "CREATE TABLE IF NOT EXISTS "+table.Name) {
				t.Fatalf("%s: migration does not create table %q", testCase.fileName, table.Name)
			}
			for _, column := range table.Columns {
				pattern := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(column.Name) + `\s`)
				if !pattern.MatchString(sqlText) {
					t.Fatalf("%s.%s: column missing from migration", table.Name, column.Name)
				}
			}
		}
	}

	// 订阅表的核心约束：同一用户对同一个包只能有一行（重复订阅幂等靠它兜底）。
	subscriptions, err := migrations.FS.ReadFile("281_create_skill_subscriptions.sql")
	if err != nil {
		t.Fatalf("read 281_create_skill_subscriptions.sql: %v", err)
	}
	if !strings.Contains(string(subscriptions), "ON skill_subscriptions (user_id, pack_slug)") {
		t.Fatal("skill_subscriptions unique index on (user_id, pack_slug) is missing")
	}

	// 迁移文件必须是 LF：CRLF 会让启动时的 checksum 校验失败（发版硬坑）。
	for _, name := range []string{"280_create_skill_library.sql", "281_create_skill_subscriptions.sql"} {
		data, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(data), "\r\n") {
			t.Fatalf("%s contains CRLF; migrations must use LF", name)
		}
	}
}
