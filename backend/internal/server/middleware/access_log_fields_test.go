package middleware

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// countTopLevelJSONKeys 按 token 顺序读顶层 key，返回「每个 key 的最后值」与重复出现的 key 列表。
// 普通 map 反序列化会把重复 key 静默覆盖，测不出问题，所以这里直接走 token 流。
func countTopLevelJSONKeys(t *testing.T, line string) (map[string]any, []string) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(line))
	tok, err := dec.Token()
	require.NoError(t, err)
	require.Equal(t, json.Delim('{'), tok)

	values := make(map[string]any)
	seen := make(map[string]bool)
	var dups []string
	for dec.More() {
		keyTok, err := dec.Token()
		require.NoError(t, err)
		key, ok := keyTok.(string)
		require.True(t, ok, "top-level key must be a string")

		var raw json.RawMessage
		require.NoError(t, dec.Decode(&raw))

		if seen[key] {
			dups = append(dups, key)
		}
		seen[key] = true
		var value any
		_ = json.Unmarshal(raw, &value)
		values[key] = value
	}
	return values, dups
}

// TestAccessLogHasNoDuplicateFields 锁死 access 日志不出现同名 JSON key。
//
// 线上曾出现 component / path / method / client_request_id 各打两遍：RequestLogger
// 在 ctx logger 上绑了一遍，ClientRequestID 又叠一次 client_request_id，Logger 再
// 往同一个 logger 上 With component=http.access / path / method。zap 不会去重，
// 同一行 JSON 里就是两个同名 key。这里直接从真实 stdout 抓原始行来验证。
func TestAccessLogHasNoDuplicateFields(t *testing.T) {
	gin.SetMode(gin.TestMode)

	readEnd, writeEnd, err := os.Pipe()
	require.NoError(t, err)
	oldStdout := os.Stdout
	// logger.Init 会把当前的 os.Stdout 锁进 core，所以必须先替换再 Init。
	os.Stdout = writeEnd
	t.Cleanup(func() {
		os.Stdout = oldStdout
		_ = writeEnd.Close()
		_ = readEnd.Close()
	})

	require.NoError(t, logger.Init(logger.InitOptions{
		Level:       "info",
		Format:      "json",
		ServiceName: "sub2api",
		Environment: "test",
		Output: logger.OutputOptions{
			ToStdout: true,
			ToFile:   false,
		},
	}))
	logger.SetSink(nil)

	router := gin.New()
	// 故意把 ClientRequestID 挂两次：线上它既挂在路由组、又挂在单条路由上，
	// 字段也只能出现一次。
	router.Use(RequestLogger(), ClientRequestID(), ClientRequestID(), Logger())
	router.GET("/v1/messages", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/messages", nil)
	router.ServeHTTP(httptest.NewRecorder(), req)

	require.NoError(t, writeEnd.Close())
	out, err := io.ReadAll(readEnd)
	require.NoError(t, err)

	var line string
	for _, candidate := range strings.Split(string(out), "\n") {
		if strings.Contains(candidate, `"http request completed"`) {
			line = candidate
			break
		}
	}
	require.NotEmpty(t, line, "access log line not found in output: %s", string(out))

	fields, dups := countTopLevelJSONKeys(t, line)
	require.Empty(t, dups, "access log has duplicate JSON keys %v: %s", dups, line)
	require.Equal(t, "http.access", fields["component"])
	require.Equal(t, "GET", fields["method"])
	require.Equal(t, "/v1/messages", fields["path"])
	require.NotEmpty(t, fields["client_request_id"], "client_request_id 必须只出现一次且有值")
	require.NotEmpty(t, fields["request_id"])
}
