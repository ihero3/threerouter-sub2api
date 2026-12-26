-- 媒体生成（图片 / 视频 / 音频）仅限真实充值额度的累计消费账本。
--
-- 背景：users.balance 是混合池（真实支付 + 充值赠送 bonus_amount + 兑换码 +
-- 管理员调账 + 邀请返利），无法从中区分「哪些钱是真实充值」。运营规则要求：
--   1. 媒体生成模型仅对真实支付用户开放（payment_orders 中 paid_at 非空的成功订单）；
--   2. 媒体生成的累计消费不得超过累计真实支付金额（pay_amount，不含 bonus_amount）；
--   3. 每日赠送 / 活动赠送额度只能用于文本模型。
--
-- 因此不拆分 users.balance（避免改动支付/退款/调账/兑换码/返利等所有入账路径），
-- 而是按用户累计记录媒体消费 spent_usd，在计费事务内原子校验并累加：
--   spent_usd + 本次媒体费用 <= SUM(payment_orders.pay_amount)
-- 数学上等价于「赠送额度不会被媒体模型消耗」：用户充 $10 送 $2 时，媒体最多花 $10，
-- 赠送的 $2 只能由文本模型消化；文本仍可花全部 $12。
--
-- 幂等：与 usage_billing_dedup.claim 在同一事务内更新，同一 request_id 重放不会重复累加。
-- 批量图片预扣/结算的 hold/capture 也复用同一账本（预扣时不累加，capture 时累加）。

CREATE TABLE IF NOT EXISTS user_media_paid_usage (
  user_id    bigint        PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  spent_usd  numeric(20,8) NOT NULL DEFAULT 0 CHECK (spent_usd >= 0),
  created_at timestamptz   NOT NULL DEFAULT now(),
  updated_at timestamptz   NOT NULL DEFAULT now()
);

COMMENT ON TABLE user_media_paid_usage IS '用户媒体生成累计消费（USD），上限为累计真实支付金额';
COMMENT ON COLUMN user_media_paid_usage.spent_usd IS '累计用于图片/视频/音频生成的费用（USD，含余额与订阅档位扣费）';
