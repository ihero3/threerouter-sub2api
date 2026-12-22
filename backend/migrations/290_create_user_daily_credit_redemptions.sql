-- 运营推广每日赠送金额：逐请求的抵扣流水。
--
-- 背景：user_daily_credit_grants 只保留「用户 + 运营日」一条汇总行（amount_usd /
-- remaining_usd），能算出当天一共抵扣了多少，但看不出是哪几条请求抵扣的。
-- 用量页「每日赠送」tab 要像 Usage 一样列出「哪些请求没扣钱、由当天领取的赠送金额
-- 抵扣」，因此在计费事务里 deductDailyCreditGrant 成功后同步写一行流水。
--
-- 写入时机与幂等：与 usage_billing_dedup 的 claim 在同一条事务里；同一 request_id 的
-- 重放会在 claim 阶段提前返回（Applied=false），不会重复插行，所以 (user_id,
-- request_id) 天然唯一。
-- covered_amount 已由 deductDailyCreditGrant 的 RETURNING 用 NUMERIC(20,8) 量化，
-- 这里原样落库，不再二次舍入。
-- usage_log_id 在计费事务里还拿不到（usage_log 是异步批量插入，事务提交后才落库），
-- 查询时用 user_id + request_id 关联 usage_logs，不为它单独加列。

CREATE TABLE IF NOT EXISTS user_daily_credit_redemptions (
  id             bigserial     PRIMARY KEY,
  user_id        bigint        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  grant_date     date          NOT NULL,
  request_id     varchar(255)  NOT NULL,
  covered_amount numeric(20,8) NOT NULL CHECK (covered_amount > 0),
  created_at     timestamptz   NOT NULL DEFAULT now()
);

-- 用量页按「用户 + 当天」查流水，覆盖 (user_id, grant_date) 的查询直接走这条索引。
CREATE INDEX IF NOT EXISTS idx_user_daily_credit_redemptions_user_date
  ON user_daily_credit_redemptions (user_id, grant_date);

-- 注：不给 (user_id, request_id) 再建索引。同一 request_id 的重复计费已被
-- usage_billing_dedup 挡住，单用户单运营日的流水量很小；查询时把当天流水取出来
-- 再按 request_id 批量回查 usage_logs（走 usage_logs 的既有请求维度索引），
-- 不在流水表上再维护一条只为 join 用的索引。
