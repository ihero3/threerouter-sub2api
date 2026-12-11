#!/bin/bash
# L2-7 恢复演练：把生产备份还原到临时库，验数据完整性后删除。
#
# 安全边界：
#   - 临时库名固定 sub2api_restore_probe，脚本开头和结尾都会 DROP IF EXISTS；
#   - 绝不 DROP/改生产库 sub2api，所有比对都是只读 SELECT；
#   - pg_restore 用 -j 1（单线程），避免 1.6G 内存的机器被索引重建压垮。
set -u

DUMP="${1:-}"
PROD=sub2api
PROBE=sub2api_restore_probe

if [ -z "$DUMP" ] || [ ! -f "$DUMP" ]; then
  echo "用法: bash restore-drill.sh /opt/backups/xxx.dump"
  exit 1
fi

echo "=== 0. 演练对象"
ls -lh "$DUMP" | awk '{print $5, $9}'
echo -n "dump 内表数: "; pg_restore -l "$DUMP" 2>/dev/null | grep -c "TABLE DATA"

echo "=== 1. 重建干净临时库"
su - postgres -c "psql -tAc \"DROP DATABASE IF EXISTS $PROBE;\"" 2>/dev/null
su - postgres -c "psql -tAc \"CREATE DATABASE $PROBE;\"" 2>/dev/null || { echo "建库失败"; exit 1; }

echo "=== 2. 还原（计时）"
START=$(date +%s)
# 走 unix socket（postgres 用户 peer 认证），TCP 会要密码；
# --no-owner/--no-privileges：临时库不需要 role 与授权，少两类报错
su - postgres -c "pg_restore -d $PROBE -j 1 --no-owner --no-privileges '$DUMP'" 2>/tmp/restore-err.log
RC=$?
END=$(date +%s)
echo "pg_restore 退出码=$RC 耗时=$((END-START))s"
echo "错误行数=$(wc -l < /tmp/restore-err.log)（非 0 不一定是失败，见下方摘要）"
grep -iE "^(pg_restore: )?error" /tmp/restore-err.log 2>/dev/null | head -8

echo "=== 3. 关键表行数比对（生产 vs 还原）"
for t in users reviews review_targets review_notes skill_definitions skill_packs projects project_revisions schema_migrations; do
  p=$(su - postgres -c "psql -d $PROD -tAc \"SELECT count(*) FROM $t;\"" 2>/dev/null | tr -d ' ')
  r=$(su - postgres -c "psql -d $PROBE -tAc \"SELECT count(*) FROM $t;\"" 2>/dev/null | tr -d ' ')
  if [ "$p" = "$r" ]; then flag="OK"; else flag="差异!"; fi
  printf '  %-22s 生产=%-8s 还原=%-8s %s\n' "$t" "${p:-ERR}" "${r:-ERR}" "$flag"
done

echo "=== 4. 还原库结构校验（283 三表 + 索引）"
su - postgres -c "psql -d $PROBE -tAc \"SELECT tablename FROM pg_tables WHERE tablename LIKE 'project%' ORDER BY 1;\"" 2>/dev/null
echo -n "索引数: "
su - postgres -c "psql -d $PROBE -tAc \"SELECT count(*) FROM pg_indexes WHERE tablename LIKE 'project%';\"" 2>/dev/null
echo -n "283 迁移记录: "
su - postgres -c "psql -d $PROBE -tAc \"SELECT count(*) FROM schema_migrations WHERE filename='283_create_project_sync.sql';\"" 2>/dev/null

echo "=== 5. 恢复后补迁移（模拟进程启动时 applyMigrationsFS）"
# 备份打于迁移 283 之前，还原后 schema_migrations 停在 282 —— 这是正确状态，
# 因为「恢复」的语义就是回到备份时刻。进程起来会用 embed 的 SQL 自动补齐。
MIG_DIR=/opt/sub2api-migrations
if [ -f "$MIG_DIR/283_create_project_sync.sql" ]; then
  su - postgres -c "psql -d $PROBE -v ON_ERROR_STOP=1 -f $MIG_DIR/283_create_project_sync.sql" 2>&1 | tail -4
  echo -n "补迁移后 projects 表: "
  su - postgres -c "psql -d $PROBE -tAc \"SELECT coalesce(to_regclass('public.projects')::text,'MISSING');\"" 2>/dev/null
  echo -n "补迁移后索引数: "
  su - postgres -c "psql -d $PROBE -tAc \"SELECT count(*) FROM pg_indexes WHERE tablename LIKE 'project%';\"" 2>/dev/null
else
  echo "跳过：$MIG_DIR 无 283 SQL（演练不完整，需先放迁移文件）"
fi

echo "=== 6. 还原库可写性 + 乐观锁自检（在临时库上真跑，不碰生产）"
su - postgres -c "psql -d $PROBE -v ON_ERROR_STOP=1" <<'SQL' 2>&1 | tail -12
INSERT INTO projects (id, owner_user_id, client_key, name) VALUES ('drill-probe', 999999, 'drill', '演练');
UPDATE projects SET revision = revision + 1 WHERE id = 'drill-probe' AND revision = 0;
INSERT INTO project_revisions (id, project_id, revision, content_hash, summary_json, sync_json)
  VALUES ('drill-rev-1', 'drill-probe', 1, 'h', '{}', '{"ok":true}');
SELECT p.revision AS 提交后revision, r.revision AS 快照revision,
       (r.sync_json::json->>'ok') AS sync_json可读
  FROM projects p JOIN project_revisions r ON r.project_id = p.id WHERE p.id = 'drill-probe';
DELETE FROM projects WHERE id = 'drill-probe';
SQL

echo "=== 7. 清理临时库"
su - postgres -c "psql -tAc \"DROP DATABASE IF EXISTS $PROBE;\"" 2>/dev/null
echo -n "残留检查: "
su - postgres -c "psql -tAc \"SELECT count(*) FROM pg_database WHERE datname='$PROBE';\"" 2>/dev/null
echo "=== 8. 生产库仍健康"
echo -n "生产行数(users)= "; su - postgres -c "psql -d $PROD -tAc \"SELECT count(*) FROM users;\"" 2>/dev/null
echo -n "生产迁移数= "; su - postgres -c "psql -d $PROD -tAc \"SELECT count(*) FROM schema_migrations;\"" 2>/dev/null
echo -n "service= "; systemctl is-active sub2api
rm -f /tmp/restore-err.log
