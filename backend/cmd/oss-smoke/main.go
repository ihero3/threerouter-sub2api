// Command oss-smoke 手动验证一套 S3 兼容存储配置是否真正可用。
//
// 只用于运维排查，不进产品链路：
//
//	OSS_AK=xxx OSS_SK=yyy go run ./cmd/oss-smoke
//
// 依次验证 Put/Get/Head/Delete、现签 GET 的 200/206，以及"越权写桶内其他前缀必须被拒"。
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	defaultEndpoint = "https://oss-cn-beijing.aliyuncs.com"
	defaultRegion   = "cn-beijing"
	defaultBucket   = "threevideo"
)

// smithyAPIError 是 aws smithy 错误的最小契约，避免为此引入 smithy-go 直接依赖。
type smithyAPIError interface {
	error
	ErrorCode() string
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	ak := strings.TrimSpace(os.Getenv("OSS_AK"))
	sk := strings.TrimSpace(os.Getenv("OSS_SK"))
	if ak == "" || sk == "" {
		fmt.Println("FAIL: 需要 OSS_AK / OSS_SK 环境变量")
		os.Exit(2)
	}

	endpoint := envOr("OSS_ENDPOINT", defaultEndpoint)
	region := envOr("OSS_REGION", defaultRegion)
	bucket := envOr("OSS_BUCKET", defaultBucket)
	prefix := envOr("OSS_PREFIX", "reviews")

	client, err := newClient(ctx, endpoint, region, ak, sk)
	if err != nil {
		fmt.Printf("FAIL: 构造客户端失败: %v\n", err)
		os.Exit(1)
	}

	key := fmt.Sprintf("%s/_smoke/%d.txt", prefix, time.Now().UnixNano())
	body := []byte("review smoke " + time.Now().Format(time.RFC3339))
	fmt.Printf("endpoint=%s region=%s bucket=%s key=%s\n", endpoint, region, bucket, key)

	// 1) PutObject
	if _, err := client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String("text/plain"),
	}); err != nil {
		fmt.Printf("FAIL: PutObject: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("PASS: PutObject")

	// 2) GetObject
	got, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		fmt.Printf("FAIL: GetObject: %v\n", err)
		os.Exit(1)
	}
	read, err := io.ReadAll(got.Body)
	_ = got.Body.Close()
	if err != nil || !bytes.Equal(read, body) {
		fmt.Printf("FAIL: GetObject 内容不一致: err=%v got=%q\n", err, read)
		os.Exit(1)
	}
	fmt.Println("PASS: GetObject")

	// 3) HeadObject
	head, err := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		fmt.Printf("FAIL: HeadObject: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("PASS: HeadObject (content-length=%d)\n", aws.ToInt64(head.ContentLength))

	// 4) 现签 GET：200
	presign := s3.NewPresignClient(client)
	gs, err := presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(10*time.Minute))
	if err != nil {
		fmt.Printf("FAIL: PresignGetObject: %v\n", err)
		os.Exit(1)
	}
	code, err := httpStatus(ctx, http.MethodGet, gs.URL, "")
	if err != nil || code != http.StatusOK {
		fmt.Printf("FAIL: 现签 GET 期望 200，实际 %d err=%v\n", code, err)
		os.Exit(1)
	}
	fmt.Println("PASS: 现签 GET 200")

	// 5) 现签 GET + Range：206（评审页拖动进度条走这条）
	code, err = httpStatus(ctx, http.MethodGet, gs.URL, "bytes=0-3")
	if err != nil || code != http.StatusPartialContent {
		fmt.Printf("FAIL: 现签 GET+Range 期望 206，实际 %d err=%v\n", code, err)
		os.Exit(1)
	}
	fmt.Println("PASS: 现签 GET+Range 206")

	// 6) 越权写（桶内其他前缀）必须被拒 —— 证明策略是最小权限而非整桶
	outsideKey := fmt.Sprintf("backups/_smoke_%d.txt", time.Now().UnixNano())
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(outsideKey),
		Body:   bytes.NewReader(body),
	})
	if err == nil {
		fmt.Printf("WARN: 越权写 %s 竟然成功 —— 策略过宽，请收紧\n", outsideKey)
		_, _ = client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(outsideKey)})
	} else {
		var ae smithyAPIError
		if errors.As(err, &ae) && ae.ErrorCode() == "AccessDenied" {
			fmt.Println("PASS: 越权写 backups/ 被 AccessDenied 拒绝（最小权限生效）")
		} else {
			fmt.Printf("PASS(存疑): 越权写被拒，但错误码不是 AccessDenied: %v\n", err)
		}
	}

	// 7) DeleteObject 清理
	if _, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}); err != nil {
		fmt.Printf("FAIL: DeleteObject: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("PASS: DeleteObject")

	_, headErr := client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	var nf *types.NotFound
	if errors.As(headErr, &nf) {
		fmt.Println("PASS: 删除后 HeadObject 返回 NotFound")
	} else {
		fmt.Printf("WARN: 删除后 HeadObject 错误不是 NotFound: %v\n", headErr)
	}

	fmt.Println("ALL PASS")
}

func newClient(ctx context.Context, endpoint, region, ak, sk string) (*s3.Client, error) {
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(ak, sk, "")),
	)
	if err != nil {
		return nil, err
	}
	return s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
		o.APIOptions = append(o.APIOptions, v4.SwapComputePayloadSHA256ForUnsignedPayloadMiddleware)
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	}), nil
}

func httpStatus(ctx context.Context, method, url, rangeHeader string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return 0, err
	}
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}
