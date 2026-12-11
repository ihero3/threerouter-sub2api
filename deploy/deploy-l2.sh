#!/bin/bash
# L2 云端同步上线切换脚本（在 123 生产机上以 root 执行）。
#
# 用法：
#   bash deploy-l2.sh /opt/sub2api/sub2api.l2-YYYYMMDD
#
# 前置条件（本脚本不替代）：
#   1. 已用 pg_dump -Fc 打一份上线前即时备份（每日 03:30 的 dump 可能已过时）；
#   2. 新二进制已上传到机器上，且 sha256 与本地一致；
#   3. 迁移文件必须是 LF（CRLF 会让启动时 checksum 校验失败，进程起不来）。
#
# 迁移由进程启动时自动执行（applyMigrationsFS），所以这里只需换二进制 + 重启。
# 回滚：cp -a /opt/sub2api/sub2api.old-pre-l2 /opt/sub2api/sub2api && systemctl restart sub2api
# 迁移 283 只建新表（全部 IF NOT EXISTS），旧二进制不认这些表也能正常跑，回滚无副作用。
set -u

NEW_BIN="${1:-}"
cd /opt/sub2api || exit 1

if [ -z "$NEW_BIN" ] || [ ! -f "$NEW_BIN" ]; then
  echo "用法: bash deploy-l2.sh /opt/sub2api/sub2api.l2-YYYYMMDD"
  exit 1
fi

STAMP=$(date +%Y%m%d-%H%M%S)

echo "=== 1. 保留旧二进制"
if [ ! -f sub2api.old-pre-l2 ]; then
  cp -a sub2api sub2api.old-pre-l2 || { echo "备份旧二进制失败"; exit 1; }
fi
ls -lh sub2api sub2api.old-pre-l2 | awk '{print $5, $9}'

echo "=== 2. 原子替换（临时文件 + rename，不留半截文件）"
cp -a "$NEW_BIN" sub2api.new || { echo "复制新二进制失败"; exit 1; }
chmod 755 sub2api.new
mv -f sub2api.new sub2api || { echo "替换失败"; exit 1; }
sha256sum sub2api | tee "/opt/sub2api/deployed-$STAMP.sha256"

echo "=== 3. 重启"
systemctl restart sub2api
sleep 10
echo -n "service: "; systemctl is-active sub2api

echo "=== 4. 启动日志（迁移 / 错误 / panic）"
journalctl -u sub2api --since "-3min" --no-pager 2>/dev/null \
  | grep -iE "migrat|error|fail|panic" | tail -20

echo "=== 5. 迁移结果"
su - postgres -c "psql -d sub2api -tAc \"SELECT count(*), max(filename) FROM schema_migrations;\"" 2>/dev/null
su - postgres -c "psql -d sub2api -tAc \"SELECT coalesce(to_regclass('public.projects')::text,'MISSING');\"" 2>/dev/null

echo "=== 6. 冒烟（匿名应 401，首页应 200）"
for u in "GET /v1/projects" "POST /v1/projects" "POST /v1/reviews"; do
  m=${u%% *}; p=${u#* }
  printf '%-6s %-22s -> ' "$m" "$p"
  curl -s -o /dev/null -w '%{http_code}\n' -m 8 -X "$m" -H 'content-type: application/json' -d '{}' "http://127.0.0.1:8080$p"
done
printf 'GET    /                       -> '
curl -s -o /dev/null -w '%{http_code}\n' -m 8 http://127.0.0.1:8080/
