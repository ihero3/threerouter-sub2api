package migrations_test

import (
	"regexp"
	"strings"
	"testing"

	"entgo.io/ent/dialect/sql/schema"
	"github.com/Wei-Shaw/sub2api/ent/migrate"
	"github.com/Wei-Shaw/sub2api/migrations"
)

// 门禁：ent schema 与 SQL 迁移必须逐列一致。本项目用 SQL 迁移建表、ent 只做
// 代码生成，两者漂移时 Go 代码会去读写不存在的列，编译期发现不了。
func TestReviewsMigrationMatchesEntSchema(t *testing.T) {
	t.Parallel()

	const fileName = "279_create_reviews.sql"
	data, err := migrations.FS.ReadFile(fileName)
	if err != nil {
		t.Fatalf("read %s: %v", fileName, err)
	}
	sqlText := string(data)

	tables := []*schema.Table{
		migrate.ReviewsTable,
		migrate.ReviewTargetsTable,
		migrate.ReviewNotesTable,
	}
	for _, table := range tables {
		if !strings.Contains(sqlText, "CREATE TABLE IF NOT EXISTS "+table.Name) {
			t.Fatalf("%s: migration does not create table %q", fileName, table.Name)
		}
		for _, column := range table.Columns {
			pattern := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(column.Name) + `\s`)
			if !pattern.MatchString(sqlText) {
				t.Fatalf("%s.%s: column missing from migration", table.Name, column.Name)
			}
		}
	}

	// 复合主键被替换成稳定 id 后，三列唯一约束是必须保留的双保险。
	if !strings.Contains(sqlText, "UNIQUE (review_id, target_kind, target_id)") {
		t.Fatal("review_targets unique constraint on (review_id, target_kind, target_id) is missing")
	}
	// 级联删除与原 SQLite 行为一致：删审片时锚点与评论一起删。
	if strings.Count(sqlText, "REFERENCES reviews (id) ON DELETE CASCADE") != 2 {
		t.Fatal("expected cascade delete on both review_targets and review_notes")
	}
}
