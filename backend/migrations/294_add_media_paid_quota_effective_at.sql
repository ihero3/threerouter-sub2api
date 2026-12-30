-- 「仅实付可用媒体」支持倍数系数与「新充值新规则」生效时间点。
--
-- 背景：293 建账本时按「累计全部实付」封顶、扣 spent_usd。运营新规则要求：
--   1. 媒体可用额度 = (生效时间点之后的累计实付 pay_amount × 倍数系数) − 生效后媒体消费；
--   2. 生效时间点之前的充值不计入媒体可用额度（新充值新规则）；
--   3. 不清零旧账本：spent_usd 保留供审计/回滚，新增 spent_since_effective_at 只累计生效后消费。
--
-- 当 media_paid_only_effective_at 为空时，不使用新列（spent_since_effective_at 保持 0），
-- 沿用 293 的全量历史口径，仅叠加倍数系数（默认 1，即零行为变化）。
-- 幂等：与 usage_billing_dedup.claim 在同一事务内原子更新，同一 request_id 重放不会重复累加。

ALTER TABLE user_media_paid_usage
  ADD COLUMN IF NOT EXISTS spent_since_effective_at numeric(20,8) NOT NULL DEFAULT 0
    CHECK (spent_since_effective_at >= 0);

COMMENT ON COLUMN user_media_paid_usage.spent_since_effective_at IS '规则生效时间点之后的媒体生成累计消费（USD）；生效时间未配置时恒为 0';
