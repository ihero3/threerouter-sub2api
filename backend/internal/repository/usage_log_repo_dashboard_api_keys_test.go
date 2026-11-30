//go:build unit

package repository

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUserDashboardAPIKeyCountsUseOneConditionalAggregate(t *testing.T) {
	query := strings.ToLower(userDashboardAPIKeyCountsQuery)

	require.Contains(t, query, "count(*) as total_api_keys")
	require.Contains(t, query, "count(*) filter (where status = $2) as active_api_keys")
	require.Contains(t, query, "where user_id = $1")
	require.Contains(t, query, "deleted_at is null")
	require.Equal(t, 1, strings.Count(query, "from api_keys"))
}
