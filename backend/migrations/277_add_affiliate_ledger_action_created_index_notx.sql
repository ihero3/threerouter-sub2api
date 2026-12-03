-- Affiliate admin lists filter user_affiliate_ledger by action set
-- ('accrue'|'register_reward'|'transfer'|'withdraw') then order by created_at DESC, id DESC.
-- The existing (action) and (user_id, ...) indexes cannot serve both filter and order,
-- so these lists downgrade to heap fetch + sort. A composite (action, created_at, id)
-- index serves the filter and the ordered pagination in one pass.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_user_affiliate_ledger_action_created_id
    ON user_affiliate_ledger (action, created_at DESC, id DESC);
