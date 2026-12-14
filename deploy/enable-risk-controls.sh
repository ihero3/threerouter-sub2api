#!/usr/bin/env bash
# 上线配套：打开注册风控开关 + 播种一次性邮箱域名黑名单。
#
# 背景（2026-12-14 生产日志结论）：
#   risk_control_enabled                    = false
#   ip_consistency_settings.enabled         = false
#   registration_ip_quota_enabled           = false
#   registration_email_domain_quota_enabled = false
#   registration_email_suffix_blacklist     = []
# 也就是上一批写好的风控代码在生产一个都没生效，历史垃圾注册（37.187.29.146 一天
# 注册 10 个 maxxspace.com 账号、abuse.pp.ua 3 个）全部还是 active 状态。
#
# 用法：
#   ./deploy/enable-risk-controls.sh              # 只打印将要执行的 SQL（默认 dry-run）
#   ./deploy/enable-risk-controls.sh --apply      # 真正执行
#
# 连接参数沿用 psql 环境变量，例如：
#   PGHOST=127.0.0.1 PGUSER=sub2api PGDATABASE=sub2api PGPASSWORD=xxx ./deploy/enable-risk-controls.sh --apply
#
# 幂等：可重复执行；每次执行前会把当前 settings 备份到 settings_backup_risk_controls。

set -euo pipefail

APPLY=0
if [[ "${1:-}" == "--apply" ]]; then
  APPLY=1
fi

command -v psql >/dev/null 2>&1 || {
  echo "psql not found; run this on the database host or install postgresql-client" >&2
  exit 1
}

# check_smtp_egress 探测 SMTP 出站连通性。
#
# 2026-12-14 线上故障的第二层原因：配置本身是对的，但阿里云 ECS 到
# smtp.gmail.com:587 的出站被拦（TCP 连接超时），而 465 是通的。
# 只看配置不看连通性，会误以为邮箱配好了其实一封都发不出去。
check_smtp_egress() {
  local host port
  host=$(psql -At -c "SELECT value FROM settings WHERE key = 'smtp_host';" 2>/dev/null || true)
  port=$(psql -At -c "SELECT value FROM settings WHERE key = 'smtp_port';" 2>/dev/null || true)
  if [[ -z "${host}" || -z "${port}" ]]; then
    echo "SMTP 出站连通性：未配置 smtp_host/smtp_port，跳过" >&2
    return 0
  fi
  if timeout 12 bash -c "cat < /dev/null > /dev/tcp/${host}/${port}" 2>/dev/null; then
    echo "SMTP 出站连通性：${host}:${port} OK" >&2
  else
    echo "警告：${host}:${port} 出站不通。若是 587，请改成 465 并勾选 Use TLS" >&2
    echo "      （阿里云 ECS 到 Gmail 的 587 常被拦，465 隐式 TLS 正常）" >&2
  fi
}

read -r -d '' SQL <<'EOSQL' || true
BEGIN;

-- 备份当前值，便于回滚（重复执行只保留最后一次快照）。
CREATE TABLE IF NOT EXISTS settings_backup_risk_controls (
    key        VARCHAR(255) PRIMARY KEY,
    value      TEXT NOT NULL,
    backed_up  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO settings_backup_risk_controls (key, value, backed_up)
SELECT key, value, NOW() FROM settings
WHERE key IN (
    'risk_control_enabled',
    'ip_consistency_settings',
    'registration_ip_quota_enabled',
    'registration_email_domain_quota_enabled',
    'registration_email_suffix_blacklist',
    'registration_ip_blacklist_enabled',
    'registration_ip_blacklist_min_disabled_users',
    'smtp_single_in_rotation'
)
ON CONFLICT (key) DO UPDATE
SET value = EXCLUDED.value, backed_up = EXCLUDED.backed_up;

-- 1) 内容审核风控总开关
INSERT INTO settings (key, value, updated_at) VALUES ('risk_control_enabled', 'true', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

-- 2) IP 一致性风控：窗口 1 小时、阈值 3 个不同 IP，处置为 suspect 标记 + 余额降级 + 邮件。
--    这一项误伤成本最高（真实用户换网络就会被扣到只剩 $0.03），
--    如果上线后出现误伤，把 enabled 改回 false 即可立即止损。
INSERT INTO settings (key, value, updated_at) VALUES (
    'ip_consistency_settings',
    '{"enabled":true,"window_seconds":3600,"whitelist_user_ids":[],"whitelist_ips":[],"schema_version":2,"balance_penalty_enabled":true,"balance_penalty_floor":0.03,"penalty_notify_email":true}',
    NOW()
)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

-- 3) 同一 IP 注册配额：6 小时 3 个、3 天 6 个
INSERT INTO settings (key, value, updated_at) VALUES ('registration_ip_quota_enabled', 'true', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();
INSERT INTO settings (key, value, updated_at) VALUES ('registration_ip_quota_limit', '3', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();
INSERT INTO settings (key, value, updated_at) VALUES ('registration_ip_quota_monthly_limit', '6', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

-- 4) 邮箱域名配额（按域名总量限制，主域名各 1 个）
INSERT INTO settings (key, value, updated_at) VALUES ('registration_email_domain_quota_enabled', 'true', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

-- 5) 一次性/垃圾邮箱域名黑名单：只放已经出现在注册记录里的实锤域名。
--    maxxspace.com 与 abuse.pp.ua 在 2026-10 被同一批脚本注册了 13 个账号。
INSERT INTO settings (key, value, updated_at) VALUES (
    'registration_email_suffix_blacklist',
    '["maxxspace.com","abuse.pp.ua","mailitm.com"]',
    NOW()
)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

-- 6) 垃圾 IP 库：默认开启，1 个禁用用户用过的 IP 即拦截
INSERT INTO settings (key, value, updated_at) VALUES ('registration_ip_blacklist_enabled', 'true', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();
INSERT INTO settings (key, value, updated_at) VALUES ('registration_ip_blacklist_min_disabled_users', '1', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

-- 7) 单账号参与发信轮换：2026-12-01 那次批量设置保存把它写成了 false，
--    配合 smtp_accounts=[] 直接导致全站发信判定为「邮件未配置」。
--    代码已改成「轮换池为空时始终回落单账号」，这里再把开关恢复成 true，
--    让上方单账号也能和多账号一起参与轮换（与后台文案一致）。
INSERT INTO settings (key, value, updated_at) VALUES ('smtp_single_in_rotation', 'true', NOW())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW();

COMMIT;
EOSQL

if [[ "${APPLY}" -eq 0 ]]; then
  echo "=== DRY RUN：以下 SQL 不会被执行，加 --apply 才会真正写入 ===" >&2
  echo "${SQL}"
  echo "=== 当前 SMTP 配置状态（空值表示发码接口会直接返回 503） ===" >&2
  psql -At -c "SELECT COALESCE(NULLIF(value,''), '(未配置)') FROM settings WHERE key = 'smtp_host';" || true
  check_smtp_egress
  exit 0
fi

echo "=== 执行中 ===" >&2
psql -v ON_ERROR_STOP=1 <<< "${SQL}"

echo "=== 执行完成，当前风控开关 ===" >&2
psql -A -F'|' -c "
SELECT key, left(value, 120) FROM settings
WHERE key IN (
    'risk_control_enabled','ip_consistency_settings',
    'registration_ip_quota_enabled','registration_ip_quota_limit',
    'registration_email_domain_quota_enabled','registration_email_suffix_blacklist',
    'registration_ip_blacklist_enabled','registration_ip_blacklist_min_disabled_users',
    'smtp_host','smtp_accounts','smtp_single_in_rotation'
) ORDER BY key;"

echo "" >&2
echo "提示：settings 有进程内缓存（最长 60s），改动最多 1 分钟内全量生效。" >&2
check_smtp_egress
echo "提示：smtp_host 为空时注册发码会返回 503 EMAIL_NOT_CONFIGURED，请先在后台配置 SMTP。" >&2
