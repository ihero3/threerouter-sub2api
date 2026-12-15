//go:build unit

package service

import (
	"context"
	"strings"
	"testing"
)

// TestFilterModelsByDefaultGroupAllowlist 锁定公开模型列表（/models）的展示口径：
// 跟随 default 分组的模型白名单，未开启/不存在时维持全量展示。
func TestFilterModelsByDefaultGroupAllowlist(t *testing.T) {
	source := []string{"deepseek-v4-pro", "glm-5.3", "gpt-5.5"}

	tests := []struct {
		name   string
		groups []Group
		want   []string
	}{
		{
			name: "default allowlist enabled filters every model",
			groups: []Group{
				{ID: 10, Name: "default", ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"deepseek-*"}}},
			},
			want: []string{"deepseek-v4-pro"},
		},
		{
			name: "default allowlist disabled keeps all models",
			groups: []Group{
				{ID: 10, Name: "default", ModelAllowlist: GroupModelAllowlist{Enabled: false, Models: []string{"glm-5.3"}}},
			},
			want: source,
		},
		{
			name:   "missing default group keeps all models",
			groups: []Group{{ID: 10, Name: "vip"}},
			want:   source,
		},
		{
			name: "group name matches case-insensitively",
			groups: []Group{
				{ID: 10, Name: " DEFAULT ", ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"GLM-5.3"}}},
			},
			want: []string{"glm-5.3"},
		},
		{
			name: "enabled empty allowlist hides every model",
			groups: []Group{
				{ID: 10, Name: "default", ModelAllowlist: GroupModelAllowlist{Enabled: true}},
			},
			want: []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &GatewayService{groupRepo: &stubGroupRepoForAvailable{activeGroups: tc.groups}}
			got := svc.FilterModelsByDefaultGroupAllowlist(context.Background(), source)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("got %#v want %#v", got, tc.want)
			}
		})
	}
}
