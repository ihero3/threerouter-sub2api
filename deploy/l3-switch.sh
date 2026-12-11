#!/bin/bash
# 通用二进制切换（在 123 生产机上以 root 执行）。
#
# 用法：
#   bash l3-switch.sh /opt/sub2api/sub2api.<tag> <期望的 sha256>
#
# 与 deploy-l2.sh 的区别：回滚点按 tag 单独留，不覆盖上一次的 .old-pre-*，
# 这样连着发几版还能往回退两跳。迁移由进程启动时自动跑，本脚本只管换 + 重启 + 冒烟。
set -u

NEW_BIN="${1:-}"
WANT_SHA="${2:-}"
cd /opt/sub2api || exit 1

if [ -z "$NEW_BIN" ] || [ ! -f "$NEW_BIN" ] || [ -z "$WANT_SHA" ]; then
  echo "用法: bash l3-switch.sh /opt/sub2api/sub2api.<tag> <sha256>"
  exit 1
fi

TAG=$(basename "$NEW_BIN" | sed 's/^sub2api\.//')

echo "=== 0. 校验上传件"
GOT=$(sha256sum "$NEW_BIN" | awk '{print $1}')
echo "  got=$GOT"
echo "  want=$WANT_SHA"
[ "$GOT" = "$WANT_SHA" ] || { echo "sha256 不一致，中止"; exit 1; }

echo "=== 1. 保留当前二进制（回滚点 sub2api.old-pre-$TAG）"
cp -a sub2api "sub2api.old-pre-$TAG" || exit 1
ls -lh sub2api "sub2api.old-pre-$TAG" | awk '{print "  "$5, $9}'

echo "=== 2. 原子替换"
cp -a "$NEW_BIN" sub2api.new && chmod 755 sub2api.new && mv -f sub2api.new sub2api || exit 1

echo "=== 3. 重启"
systemctl restart sub2api
sleep 8
echo -n "  service: "; systemctl is-active sub2api

echo "=== 4. 启动日志异常"
journalctl -u sub2api --since "-3min" --no-pager 2>/dev/null | grep -iE "migrat|error|fail|panic" | tail -8

echo "=== 5. 冒烟"
for u in "GET /v1/projects" "POST /v1/projects" "POST /v1/reviews"; do
  m=${u%% *}; p=${u#* }
  printf '  %-6s %-20s -> ' "$m" "$p"
  curl -s -o /dev/null -w '%{http_code}\n' -m 8 -X "$m" -H 'content-type: application/json' -d '{}' "http://127.0.0.1:8080$p"
done
printf '  %-6s %-20s -> ' "GET" "/"
curl -s -o /dev/null -w '%{http_code}\n' -m 8 http://127.0.0.1:8080/

echo "=== 6. CSP 关键指令"
curl -s -D - -o /dev/null -m 8 http://127.0.0.1:8080/login | grep -io "media-src[^;]*" | head -2

echo "=== 回滚: cp -a /opt/sub2api/sub2api.old-pre-$TAG /opt/sub2api/sub2api && systemctl restart sub2api"
