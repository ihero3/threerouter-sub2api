-- 264_add_user_affiliates_inviter_created_index_notx.sql
--
-- 邀请风险扫描的唯一热点查询（CollectAffiliateRiskSignals）：
--   SELECT inviter_id, COUNT(*)
--   FROM user_affiliates
--   WHERE inviter_id = ANY($1) AND created_at > NOW() - INTERVAL '24 hours'
--   GROUP BY inviter_id;
--
-- 现有 idx_user_affiliates_inviter_id 只能先取出该邀请人的全部下级再回表过滤时间；
-- 复合索引把 24h 窗口的计数变成 index-only scan，邀请量大（aff_count 高）的账号
-- 收益最明显。同时覆盖「某邀请人窗口期内新增下级」的其他查询。
--
-- 幂等：IF NOT EXISTS，可重复执行；CONCURRENTLY 避免锁表，故使用 _notx 后缀。
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_user_affiliates_inviter_created
    ON user_affiliates (inviter_id, created_at);
