-- 用户使用记录成本列：记录每笔请求完成时的真实账户总余额（balance + frozen_balance）。
--
-- 背景：usage_logs 此前没有余额快照字段，用户端「余额/成本」只能用当前总余额
-- 按时间倒序逐行回推，充值、退款、手动调额、赠送抵扣、并发扣费或分页都会让
-- 历史行偏离真实余额。
--
-- 写入时机：在 usage_billing_repo.applyUsageBillingEffects 的计费事务内，
-- 所有扣费/配额结算完成后读取 users.balance + COALESCE(frozen_balance, 0)，
-- 由 applyUsageBilling 回写到即将落库的 usage_log 行。
-- 查询失败时只记日志、不中断计费，该行保持 NULL（前端显示「—」）。
--
-- NULL 语义：迁移前的历史行，以及快照读取失败/未走计费事务的异常行。
-- 本列只做展示，不参与任何计费口径，也不改变 actual_cost 含义。

ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS balance_after NUMERIC(20, 8) NULL;
