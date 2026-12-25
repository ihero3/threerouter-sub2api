package service

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// 本文件锁死视频「输入图片张数」从预扣到结算的整条传参链。
// 拆分列（迁移 292）启用后，输入价按张收费：任何一处漏传都会让预扣与结算金额不一致。

type staticAPIKeyRepo struct {
	APIKeyRepository
	key *APIKey
}

func (r *staticAPIKeyRepo) GetByID(_ context.Context, _ int64) (*APIKey, error) {
	return r.key, nil
}

func TestMediaTaskCalculateMediaCostVideoPassesInputImageCount(t *testing.T) {
	t.Parallel()
	gid := int64(11)
	inputPrice := 0.01
	outputPrice := 0.30
	apiKey := &APIKey{
		ID:      42,
		GroupID: &gid,
		Group: &Group{
			ID:             gid,
			RateMultiplier: 1.0,
			ModelPricing: []ChannelModelPricing{{
				Models:                []string{"seedance-2.5"},
				BillingMode:           BillingModeVideo,
				PerRequestInputPrice:  &inputPrice,
				PerRequestOutputPrice: &outputPrice,
			}},
		},
	}
	svc := &MediaTaskService{
		billingService:       &BillingService{},
		apiKeyService:        &APIKeyService{apiKeyRepo: &staticAPIKeyRepo{key: apiKey}},
		openAIGatewayService: &OpenAIGatewayService{resolver: NewModelPricingResolver(nil, &BillingService{})},
	}

	// 5 秒 × 0.30/秒 + 2 张输入图 × 0.01/张 = 1.52
	got, err := svc.calculateMediaCost(context.Background(), MediaKindVideo, 42, "seedance-2.5", "720p", 5, 5, 0, 0, 2)
	require.NoError(t, err)
	require.InDelta(t, 1.52, got, 1e-9)

	// 不传输入图张数时只算输出价，证明上面的差额确实来自可选变参透传。
	gotWithout, err := svc.calculateMediaCost(context.Background(), MediaKindVideo, 42, "seedance-2.5", "720p", 5, 5, 0, 0)
	require.NoError(t, err)
	require.InDelta(t, 1.50, gotWithout, 1e-9)
}

// exprText 把 ast.Expr 还原成可比对的源码文本（忽略空白）。
func exprText(src []byte, expr ast.Expr) string {
	start, end := expr.Pos(), expr.End()
	if int(start) < 1 || int(end) > len(src) {
		return ""
	}
	return string(src[start-1 : end-1])
}

func compositeFieldNames(src []byte, lit *ast.CompositeLit) map[string]string {
	fields := make(map[string]string)
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		fields[key.Name] = exprText(src, kv.Value)
	}
	return fields
}

func TestVideoInputImageCountWiringAcrossBothTaskServices(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		file                    string
		requireCountInputCalls  int
		requireBillingWithInput int
	}{
		{file: "media_task_service.go", requireCountInputCalls: 3, requireBillingWithInput: 2},
		{file: "video_task_service.go", requireCountInputCalls: 2, requireBillingWithInput: 1},
	} {
		t.Run(tc.file, func(t *testing.T) {
			path := filepath.Join(".", tc.file)
			src, err := os.ReadFile(path)
			require.NoError(t, err)
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, src, 0)
			require.NoError(t, err)

			countInputCalls := 0
			failureLiteralPos := make(map[token.Pos]bool)
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fnName := ""
				switch fn := call.Fun.(type) {
				case *ast.Ident:
					fnName = fn.Name
				case *ast.SelectorExpr:
					fnName = fn.Sel.Name
				}
				switch fnName {
				case "estimateVideoTaskCost":
					require.Len(t, call.Args, 8, "%s: estimateVideoTaskCost 必须显式传输入图张数", tc.file)
					last := exprText(src, call.Args[len(call.Args)-1])
					// 不允许再出现 len(req.ImageRefURLs) 或漏传。
					require.True(t,
						last == "req.InputImageCount" || strings.Contains(last, "CountInputImagesFromMap("),
						"%s: estimateVideoTaskCost 最后一个参数不是输入图张数: %s", tc.file, last,
					)
					countInputCalls++
				case "calculateMediaCost":
					// 第 10 个参数是可变输入图张数（图片/音频分支不带）。
					if len(call.Args) > 9 {
						last := exprText(src, call.Args[len(call.Args)-1])
						require.Contains(t, last, "CountInputImagesFromMap(", "%s: calculateMediaCost 漏传输入图张数", tc.file)
						countInputCalls++
					}
				case "settleVideoTaskFailure":
					for _, arg := range call.Args {
						expr := arg
						if unary, ok := expr.(*ast.UnaryExpr); ok {
							expr = unary.X
						}
						if lit, ok := expr.(*ast.CompositeLit); ok {
							failureLiteralPos[lit.Pos()] = true
						}
					}
				}
				return true
			})
			require.Equal(t, tc.requireCountInputCalls, countInputCalls, "%s: 视频算价调用数量变化，需复核传参", tc.file)

			billingWithInput := 0
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok || failureLiteralPos[lit.Pos()] {
					return true
				}
				typ, ok := lit.Type.(*ast.Ident)
				if !ok || typ.Name != "videoTaskBillingInput" {
					return true
				}
				fields := compositeFieldNames(src, lit)
				if _, hasReserved := fields["ReservedCost"]; !hasReserved {
					return true
				}
				// 成功终态结算（含先赋给 videoInput 的情形）必须传输入图张数。
				require.Contains(t, fields, "InputImageCount", "%s: 成功结算漏传 InputImageCount", tc.file)
				require.Contains(t, fields["InputImageCount"], "CountInputImagesFromMap")
				billingWithInput++
				return true
			})
			require.Equal(t, tc.requireBillingWithInput, billingWithInput, "%s: 成功结算点数量变化，需复核传参", tc.file)
		})
	}
}
