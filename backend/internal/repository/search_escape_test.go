//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSearchFiltersEscapeLikeMetacharacters(t *testing.T) {
	_, args := buildAffiliateRecordWhere(service.AffiliateRecordFilter{Search: `a%b_c\`}, "ua.created_at", []string{"u.email"})
	require.Equal(t, []any{`%a\%b\_c\\%`}, args)

	where, args := buildOpsErrorLogsWhere(&service.OpsErrorLogFilter{Query: `a%b_c\`})
	require.Equal(t, []any{`%a\%b\_c\\%`}, args)
	require.Contains(t, where, `ILIKE $1 ESCAPE '\'`)
}
