package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func seedanceURLTestAccount(baseURL string) *Account {
	return &Account{ID: 70, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
		"api_key": "zerocut-secret", "base_url": baseURL,
	}}
}

// 回归：ZeroCut 的 base_url 直接填完整任务端点 /contents/generations/tasks，
// 统一媒体链路（/v1/media/generations）不能再补 /api/v3，否则创建与查询都 404。
func TestBuildSeedanceVideoURLs_TaskEndpointBaseURL(t *testing.T) {
	const base = "https://api.zerocut.cn/contents/generations/tasks"
	for _, input := range []string{base, base + "/"} {
		account := seedanceURLTestAccount(input)
		createURL, err := buildSeedanceVideoCreateURL(account)
		require.NoError(t, err)
		require.Equal(t, base, createURL, input)

		queryURL, err := buildSeedanceVideoQueryURL(account, "zerocut-api-80")
		require.NoError(t, err)
		require.Equal(t, base+"/zerocut-api-80", queryURL, input)
	}
}

func TestBuildSeedanceVideoURLs_PreservesOtherBaseURLShapes(t *testing.T) {
	const taskPath = "/contents/generations/tasks"
	for _, tc := range []struct{ in, want string }{
		{"https://api.zerocut.cn", "https://api.zerocut.cn/api/v3" + taskPath},
		{"https://api.zerocut.cn/proxy/", "https://api.zerocut.cn/proxy/api/v3" + taskPath},
		{"https://ark.cn-beijing.volces.com/api/v3", "https://ark.cn-beijing.volces.com/api/v3" + taskPath},
		{"https://example.com/v3", "https://example.com/v3" + taskPath},
	} {
		account := seedanceURLTestAccount(tc.in)
		createURL, err := buildSeedanceVideoCreateURL(account)
		require.NoError(t, err)
		require.Equal(t, tc.want, createURL, tc.in)

		queryURL, err := buildSeedanceVideoQueryURL(account, "task-1")
		require.NoError(t, err)
		require.Equal(t, tc.want+"/task-1", queryURL, tc.in)
	}

	// 账号凭证层路径覆盖优先于默认路径。
	account := seedanceURLTestAccount("https://api.zerocut.cn/contents/generations/tasks")
	account.Credentials["video_create_path"] = "/custom/create"
	account.Credentials["video_query_path"] = "/custom/query"
	createURL, err := buildSeedanceVideoCreateURL(account)
	require.NoError(t, err)
	require.Equal(t, "https://api.zerocut.cn/contents/generations/tasks/custom/create", createURL)
	queryURL, err := buildSeedanceVideoQueryURL(account, "task-1")
	require.NoError(t, err)
	require.Equal(t, "https://api.zerocut.cn/contents/generations/tasks/custom/query/task-1", queryURL)
}

func TestSeedanceVideoAdapter_TaskEndpointBaseURL(t *testing.T) {
	var createPath, queryPath, authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/contents/generations/tasks":
			createPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"id":"zerocut-api-80"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/contents/generations/tasks/zerocut-api-80":
			queryPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"id":"zerocut-api-80","status":"succeeded","content":{"video_url":"https://resource.zerocut.cn/cerevox/v.mp4"},"duration":2}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	account := seedanceURLTestAccount(srv.URL + "/contents/generations/tasks")
	adapter := NewSeedanceVideoAdapter()
	created, err := adapter.Create(context.Background(), account, VideoCreateRequest{
		UpstreamModel: "seedance-2.0",
		Prompt:        "a yellow cube",
		DurationSec:   2,
		Ratio:         "16:9",
		Resolution:    "720p",
	})
	require.NoError(t, err)
	require.Equal(t, "zerocut-api-80", created.TaskID)
	require.Equal(t, "/contents/generations/tasks", createPath)
	require.Equal(t, "Bearer zerocut-secret", authHeader)

	result, err := adapter.GetResult(context.Background(), account, "zerocut-api-80")
	require.NoError(t, err)
	require.Equal(t, "succeeded", result.Status)
	require.Equal(t, "https://resource.zerocut.cn/cerevox/v.mp4", result.VideoURL)
	require.Equal(t, "/contents/generations/tasks/zerocut-api-80", queryPath)
}

func TestNormalizeSeedanceResolution(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"720P", "720p"},
		{"720p", "720p"},
		{" 1080P ", "1080p"},
		{"480P", "480p"},
		{"4K", "4k"},
		{"768P", "768P"},
		{"", ""},
	} {
		require.Equal(t, tc.want, normalizeSeedanceResolution(tc.in), tc.in)
	}
}

// 回归：ZeroCut / 火山方舟 Seedance 只接受小写 resolution，
// 客户端传 720P 时上游报 "Invalid parameter value: resolution"（#1267）。
func TestSeedanceVideoAdapter_CreateNormalizesResolutionCase(t *testing.T) {
	var createdBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/contents/generations/tasks" {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&createdBody))
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"id":"zerocut-api-80"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	account := seedanceURLTestAccount(srv.URL + "/contents/generations/tasks")
	adapter := NewSeedanceVideoAdapter()
	created, err := adapter.Create(context.Background(), account, VideoCreateRequest{
		UpstreamModel: "seedance-2.0-mini",
		Prompt:        "a yellow cube",
		DurationSec:   3,
		Ratio:         "16:9",
		Resolution:    "720P",
		Extra:         map[string]any{"resolution": "720P"},
	})
	require.NoError(t, err)
	require.Equal(t, "zerocut-api-80", created.TaskID)
	require.Equal(t, "720p", createdBody["resolution"])
	require.Equal(t, "16:9", createdBody["ratio"])
	require.Equal(t, float64(3), createdBody["duration"])
	require.Equal(t, "seedance-2.0-mini", createdBody["model"])
}
