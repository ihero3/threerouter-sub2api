-- 运营推广每日赠送金额：记录每笔用量中被赠送金额抵扣的部分。
--
-- 背景：usage_logs.actual_cost 是用户原应承担的按量费用，赠送金额在计费事务里
-- 先抵扣、余额只扣剩余部分。历史实现没有把这笔抵扣记进 usage_logs，
-- 用户端「余额/成本」按 actual_cost 倒推历史余额时会把赠送付的部分算成余额扣款。
--
-- 旧行按 0 处理：赠送金额功能上线前的记录没有被抵扣，天然为 0。
-- 本列只做展示/对账，不参与任何计费口径，也不改变 actual_cost 含义。

ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS daily_credit_cost NUMERIC(20, 8) NOT NULL DEFAULT 0;
