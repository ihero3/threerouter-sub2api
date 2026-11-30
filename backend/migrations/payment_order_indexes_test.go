package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPaymentOrderIndexesMigration(t *testing.T) {
	content, err := FS.ReadFile("261_optimize_payment_order_indexes_notx.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(string(content)), " ")
	for _, index := range []string{
		"idx_payment_orders_created_id",
		"idx_payment_orders_user_created_id",
		"idx_payment_orders_status_expires_id",
	} {
		require.Contains(t, sql, "CREATE INDEX CONCURRENTLY IF NOT EXISTS "+index)
	}
}
