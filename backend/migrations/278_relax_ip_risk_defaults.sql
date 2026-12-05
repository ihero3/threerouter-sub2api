-- 放宽两项 IP 风控默认值（2026-12-04）：
-- 1) 同一 IP 每小时注册上限：2 → 3
-- 2) 同一邀请人在同一注册 IP 下允许绑定的账号数：1 → 2（第 3 个起触发）
--
-- 仅在现值仍是旧默认值时更新，避免覆盖管理员自定义配置。
UPDATE settings
SET value = '3', updated_at = NOW()
WHERE key = 'registration_ip_hourly_limit'
  AND TRIM(value) = '2';

UPDATE settings
SET value = '2', updated_at = NOW()
WHERE key = 'affiliate_ip_guard_max_accounts'
  AND TRIM(value) = '1';
