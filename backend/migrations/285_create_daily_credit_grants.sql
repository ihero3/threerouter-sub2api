-- 运营推广：用户每日手动领取的赠送金额。
--
-- 规则：
--   - 领取记录按「用户 + 运营日」唯一，重复领取不会叠加；
--   - 运营日由后台配置的时区计算（默认 America/Los_Angeles），当天未用完的
--     额度随日期切换自然作废，不结转、不补发；
--   - 赠送金额只能在网关按量计费事务里优先抵扣，不能提现、不能抵扣订阅/卡密；
--   - 金额用 NUMERIC(20,8) 与 users.balance / usage_billing 的口径保持一致。
--
-- 全部使用 IF NOT EXISTS：迁移可重放，旧二进制不认这张表也不报错。

CREATE TABLE IF NOT EXISTS user_daily_credit_grants (
  user_id      bigint        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  grant_date   date          NOT NULL,
  amount_usd   numeric(20,8) NOT NULL CHECK (amount_usd > 0),
  remaining_usd numeric(20,8) NOT NULL CHECK (remaining_usd >= 0),
  claimed_at   timestamptz   NOT NULL DEFAULT now(),
  updated_at   timestamptz   NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, grant_date)
);

-- 管理端按日统计/清理时使用；领取与扣减都走主键，不需要额外索引。
CREATE INDEX IF NOT EXISTS idx_user_daily_credit_grants_date
  ON user_daily_credit_grants (grant_date);
