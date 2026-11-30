//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestUsageLogOrderByKeepsDefaultStableAndExplicitIDContract(t *testing.T) {
	require.Equal(t, "created_at DESC, id DESC", usageLogOrderBy(pagination.PaginationParams{}))
	require.Equal(t, "id ASC", usageLogOrderBy(pagination.PaginationParams{SortBy: "id", SortOrder: "asc"}))
	require.Equal(t, "created_at DESC, id DESC", usageLogOrderBy(pagination.PaginationParams{SortBy: "created_at"}))
	require.Equal(
		t,
		"COALESCE(NULLIF(TRIM(requested_model), ''), model) ASC, id ASC",
		usageLogOrderBy(pagination.PaginationParams{SortBy: "model", SortOrder: "asc"}),
	)
}
