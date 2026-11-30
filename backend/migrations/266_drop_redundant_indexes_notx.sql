-- 266_drop_redundant_indexes_notx.sql
--
-- 删除已被复合索引最左前缀完全覆盖的冗余单列索引，减少写入放大。
-- PostgreSQL 的 B-tree 复合索引 (a, b, ...) 可服务所有仅按 a 等值/范围过滤的查询，
-- 因此下列单列索引不提供任何额外查询能力，只在每次 INSERT/UPDATE 时增加维护成本。
-- 全部使用 CONCURRENTLY，故使用 _notx 后缀。

-- (user_id, created_at, id) [迁移 261] 覆盖 user_id 等值查询。
DROP INDEX CONCURRENTLY IF EXISTS idx_payment_orders_user_id;

-- (subscription_id, created_at) [迁移 003] 覆盖 subscription_id 等值查询。
DROP INDEX CONCURRENTLY IF EXISTS idx_usage_logs_subscription_id;

-- (order_id, action) UNIQUE [迁移 131] 覆盖 order_id 等值查询。
DROP INDEX CONCURRENTLY IF EXISTS idx_payment_audit_logs_order_id;

-- 注意：idx_user_affiliates_inviter_id 由迁移 264 新增的
-- idx_user_affiliates_inviter_created (inviter_id, created_at) 覆盖，本可删除，
-- 但 264 尚未随本批提交，删除会引入「依赖未提交迁移」的脆弱耦合。
-- 待 264 稳定后由独立迁移清理，此处刻意保留。
