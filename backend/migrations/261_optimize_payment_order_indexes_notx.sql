-- User/admin order lists use newest-first pagination; expiry jobs also filter
-- pending orders by expiry. Keep the time columns first for range scans.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_payment_orders_created_id
    ON payment_orders (created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_payment_orders_user_created_id
    ON payment_orders (user_id, created_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_payment_orders_status_expires_id
    ON payment_orders (status, expires_at, id);

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_payment_orders_type_paid_id
    ON payment_orders (payment_type, paid_at, id);

-- The status index is a prefix of (status, expires_at, id). The expires_at
-- index remains useful for the ID-cursor expiry worker.
DROP INDEX CONCURRENTLY IF EXISTS idx_payment_orders_status;
DROP INDEX CONCURRENTLY IF EXISTS idx_payment_orders_created_at;
DROP INDEX CONCURRENTLY IF EXISTS idx_payment_orders_type_paid;
