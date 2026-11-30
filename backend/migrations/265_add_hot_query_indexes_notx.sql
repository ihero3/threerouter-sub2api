-- 265_add_hot_query_indexes_notx.sql
--
-- 补齐热点查询缺失的索引。此前 256 迁移删除了 usage_logs 的 group_id / model
-- 单列索引，理由是「被新复合索引覆盖」，但新增的三个复合索引以 user_id /
-- api_key_id / account_id 前导，并未覆盖 group_id 与 model 过滤，导致这些查询
-- 退化为顺序扫描。这里按实际查询的 WHERE + ORDER BY 形态补回复合索引。
--
-- 全部使用 CONCURRENTLY 避免锁表，故使用 _notx 后缀。

-- 分组用量汇总与管理端按 group_id 筛选：
--   WHERE group_id IS NOT NULL AND created_at >= $1 AND created_at < $2 GROUP BY group_id
--   WHERE group_id = $N ... ORDER BY created_at DESC, id DESC
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_group_created_id
    ON usage_logs (group_id, created_at, id);

-- 按模型查询（ListByModelAndTimeRange / 模型统计）：
--   WHERE model = $1 AND created_at >= $2 AND created_at < $3 ORDER BY created_at DESC, id DESC
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_model_created_id
    ON usage_logs (model, created_at, id);

-- 充值判定（风控全量扫描 / 豁免判断，逐用户探测）：
--   WHERE user_id = $1 AND paid_at IS NOT NULL
--     AND status IN ('PAID','RECHARGING','COMPLETED') AND order_type IN ('balance','subscription')
-- 单列 user_id 索引需回表逐行过滤 paid_at/status/order_type，复合索引显著减少回表。
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_payment_orders_recharge_check
    ON payment_orders (user_id, paid_at, status, order_type);

-- 审计日志模糊搜索（actor_email / action / path 的前导 % ILIKE）。
-- pg_trgm 扩展由迁移 065 创建（CREATE EXTENSION IF NOT EXISTS，幂等）。
-- 注意：CREATE INDEX CONCURRENTLY 不能在 DO $$ 事务块内执行，故这里用裸语句。
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_audit_logs_actor_email_trgm
    ON audit_logs USING gin (actor_email gin_trgm_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_audit_logs_action_trgm
    ON audit_logs USING gin (action gin_trgm_ops);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_audit_logs_path_trgm
    ON audit_logs USING gin (path gin_trgm_ops);
