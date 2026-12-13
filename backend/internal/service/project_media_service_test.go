package service

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

// P2-4 L3-A：成片库编排层的三条硬约束。
//
// 1. 非成员一律 404（不泄露存在性），viewer 只读、不能上传/删除；
// 2. 签了直传地址不等于传完了——确认必须 HEAD 到对象，否则 409；
// 3. 每项目只留最近 N 个成片，超出的行与对象一起删。

type fakeMediaRepo struct {
	rows   map[string]*ProjectMedia
	pruned [][]string
	// swept 记录每次清理的截止时间与被清掉的 key，供「真的清了 / 真的没清」断言。
	swept    []time.Time
	sweptErr error
	// 账号级配额：按 owner 累计的已用字节（服务层只关心这条汇总值，明细在仓储层验）。
	ownerBytes map[int64]int64
	ownerErr   error
}

func newFakeMediaRepo() *fakeMediaRepo {
	return &fakeMediaRepo{rows: map[string]*ProjectMedia{}, ownerBytes: map[int64]int64{}}
}

func (f *fakeMediaRepo) Create(_ context.Context, media *ProjectMedia) error {
	f.rows[media.ProjectID+"/"+media.ID] = media
	return nil
}

func (f *fakeMediaRepo) Get(_ context.Context, projectID, mediaID string) (*ProjectMedia, error) {
	return f.rows[projectID+"/"+mediaID], nil
}

func (f *fakeMediaRepo) ListByProject(_ context.Context, projectID string) ([]*ProjectMedia, error) {
	out := make([]*ProjectMedia, 0)
	for _, row := range f.rows {
		if row.ProjectID == projectID {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (f *fakeMediaRepo) SetUploaded(_ context.Context, projectID, mediaID string, bytes int64, accountName string) error {
	row := f.rows[projectID+"/"+mediaID]
	if row == nil {
		return errors.New("missing row")
	}
	row.Bytes = bytes
	row.AccountName = accountName
	return nil
}

func (f *fakeMediaRepo) Delete(_ context.Context, projectID, mediaID string) error {
	delete(f.rows, projectID+"/"+mediaID)
	return nil
}

func (f *fakeMediaRepo) PruneVideos(_ context.Context, projectID string, keep int) ([]string, error) {
	videos := make([]*ProjectMedia, 0)
	for _, row := range f.rows {
		if row.ProjectID == projectID && row.Kind == domain.ProjectMediaKindVideo {
			videos = append(videos, row)
		}
	}
	sort.Slice(videos, func(i, j int) bool {
		if !videos[i].CreatedAt.Equal(videos[j].CreatedAt) {
			return videos[i].CreatedAt.After(videos[j].CreatedAt)
		}
		return videos[i].ID > videos[j].ID
	})
	if len(videos) <= keep {
		return nil, nil
	}
	keys := make([]string, 0)
	for _, row := range videos[keep:] {
		keys = append(keys, row.ObjectKey)
		delete(f.rows, projectID+"/"+row.ID)
	}
	f.pruned = append(f.pruned, keys)
	return keys, nil
}

// DeleteStalePending 复刻仓储语义：bytes=0 且 created_at 早于 cutoff 的行删掉并回 key。
func (f *fakeMediaRepo) DeleteStalePending(_ context.Context, projectID string, before time.Time) ([]string, error) {
	f.swept = append(f.swept, before)
	if f.sweptErr != nil {
		return nil, f.sweptErr
	}
	keys := make([]string, 0)
	for _, row := range f.rows {
		if row.ProjectID != projectID || row.Bytes > 0 || !row.CreatedAt.Before(before) {
			continue
		}
		keys = append(keys, row.ObjectKey)
		delete(f.rows, projectID+"/"+row.ID)
	}
	return keys, nil
}

// SumBytesByOwner 直接回预置的账号用量（明细求和由仓储层用例验）。
func (f *fakeMediaRepo) SumBytesByOwner(_ context.Context, ownerUserID int64) (int64, error) {
	if f.ownerErr != nil {
		return 0, f.ownerErr
	}
	return f.ownerBytes[ownerUserID], nil
}

// fakeRoles 只实现 GetRole / GetProject（成片库只用这两条：成员判定 + 取 owner）。
type fakeRoles struct {
	ProjectSyncRepository
	roles map[string]string
	owner int64
}

func (f *fakeRoles) GetRole(_ context.Context, projectID string, _ int64) (string, error) {
	return f.roles[projectID], nil
}

// GetProject 只给 owner：配额按 owner 记账，服务层要靠它换算额度归属。
// 非成员返回 (nil, nil)，与仓储层"不泄露存在性"的口径一致。
func (f *fakeRoles) GetProject(_ context.Context, projectID string, _ int64) (*ProjectWithRole, error) {
	role := f.roles[projectID]
	if role == "" {
		return nil, nil
	}
	return &ProjectWithRole{
		Project: &Project{ID: projectID, OwnerUserID: f.owner},
		Role:    role,
	}, nil
}

type fakeMediaBlob struct {
	objects map[string][]byte
	deleted []string
}

func newFakeMediaBlob() *fakeMediaBlob { return &fakeMediaBlob{objects: map[string][]byte{}} }

func (f *fakeMediaBlob) PresignProxyUpload(_ context.Context, key string, _ time.Duration) (string, error) {
	return "put://" + key, nil
}
func (f *fakeMediaBlob) PresignProxyDownload(_ context.Context, key string, _ time.Duration) (string, error) {
	return "get://" + key, nil
}
func (f *fakeMediaBlob) PutSubtitle(context.Context, string, []byte) error { return nil }
func (f *fakeMediaBlob) GetSubtitle(context.Context, string) ([]byte, error) {
	return nil, ErrReviewObjectNotFound
}
func (f *fakeMediaBlob) Delete(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	delete(f.objects, key)
	return nil
}
func (f *fakeMediaBlob) StatObject(_ context.Context, key string) (int64, error) {
	data, ok := f.objects[key]
	if !ok {
		return 0, ErrReviewObjectNotFound
	}
	return int64(len(data)), nil
}
func (f *fakeMediaBlob) HealthCheck(context.Context) error { return nil }

const testProject = "pj_11111111-2222-3333-4444-555555555555"

func newMediaService(t *testing.T, roles map[string]string) (*ProjectMediaService, *fakeMediaRepo, *fakeMediaBlob) {
	t.Helper()
	repo := newFakeMediaRepo()
	blob := newFakeMediaBlob()
	svc := NewProjectMediaService(repo, &fakeRoles{roles: roles, owner: 7}, nil, blob, time.Hour, time.Hour, domain.MaxProjectMediaBytes, 3, "")
	return svc, repo, blob
}

func uploadAndConfirm(t *testing.T, svc *ProjectMediaService, blob *fakeMediaBlob, userID int64, in *ProjectMediaUploadInput) *ProjectMediaView {
	t.Helper()
	created, err := svc.CreateUpload(context.Background(), userID, testProject, in)
	if err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	// 模拟客户端 PUT 完成：对象按服务端给的大小落到假桶里。
	key := domain.ProjectMediaObjectKey(testProject, created.MediaID, domain.ProjectMediaExtFor(in.Kind, in.FileName))
	blob.objects[key] = make([]byte, in.Bytes)
	view, err := svc.Confirm(context.Background(), userID, testProject, created.MediaID)
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	return view
}

func TestProjectMediaRequiresMembership(t *testing.T) {
	svc, _, _ := newMediaService(t, map[string]string{}) // 空 roles = 非成员
	_, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "a.mp4", Bytes: 1024,
	})
	var syncErr *ProjectSyncError
	if !errors.As(err, &syncErr) || syncErr.Status != http.StatusNotFound {
		t.Fatalf("非成员必须 404，实际 %v", err)
	}
}

func TestProjectMediaViewerIsReadOnly(t *testing.T) {
	svc, _, _ := newMediaService(t, map[string]string{testProject: domain.ProjectRoleViewer})
	_, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "a.mp4", Bytes: 1024,
	})
	var syncErr *ProjectSyncError
	if !errors.As(err, &syncErr) || syncErr.Status != http.StatusForbidden {
		t.Fatalf("viewer 上传必须 403，实际 %v", err)
	}
	if _, listErr := svc.List(context.Background(), 7, testProject); listErr != nil {
		t.Fatalf("viewer 应该能读: %v", listErr)
	}
}

func TestProjectMediaRejectsOversize(t *testing.T) {
	svc, _, _ := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	_, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "a.mp4", Bytes: domain.MaxProjectMediaBytes + 1,
	})
	var syncErr *ProjectSyncError
	if !errors.As(err, &syncErr) || syncErr.Code != "MEDIA_TOO_LARGE" {
		t.Fatalf("超限必须 MEDIA_TOO_LARGE，实际 %v", err)
	}
}

// 签了地址没传完就确认 → 409，且不能把 bytes 回填成 0 假装成功。
func TestProjectMediaConfirmWithoutUploadIsConflict(t *testing.T) {
	svc, _, _ := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	created, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "a.mp4", Bytes: 2048,
	})
	if err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	_, err = svc.Confirm(context.Background(), 7, testProject, created.MediaID)
	var syncErr *ProjectSyncError
	if !errors.As(err, &syncErr) || syncErr.Code != "MEDIA_NOT_UPLOADED" {
		t.Fatalf("未传完必须 MEDIA_NOT_UPLOADED，实际 %v", err)
	}
}

func TestProjectMediaUploadConfirmListDelete(t *testing.T) {
	svc, repo, blob := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	view := uploadAndConfirm(t, svc, blob, 7, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: `C:\out\第01集.mp4`, Bytes: 4096,
		DurationMs: 30_000, Width: 1920, Height: 1080, Revision: 5,
	})
	if view.Bytes != 4096 || view.DurationMs != 30_000 || view.FileName != "第01集.mp4" {
		t.Fatalf("确认回包不对: %+v", view)
	}
	if view.URL == "" {
		t.Fatal("确认后必须带现签下载地址")
	}

	list, err := svc.List(context.Background(), 7, testProject)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != view.ID {
		t.Fatalf("列表应只含刚上传的一条: %+v", list)
	}

	if err := svc.Delete(context.Background(), 7, testProject, view.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(repo.rows) != 0 {
		t.Fatalf("删除后不应残留行: %d", len(repo.rows))
	}
	if len(blob.deleted) == 0 {
		t.Fatal("删除必须连对象一起删")
	}
}

// 保留策略：第 N+1 个视频进来，最老的那条行和对象都要消失。
func TestProjectMediaPrunesOldestVideo(t *testing.T) {
	svc, repo, blob := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	first := uploadAndConfirm(t, svc, blob, 7, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "第1集.mp4", Bytes: 100,
	})
	// keep=3：再补三个，第一集应被裁掉。
	for i := 2; i <= 4; i++ {
		uploadAndConfirm(t, svc, blob, 7, &ProjectMediaUploadInput{
			Kind: domain.ProjectMediaKindVideo, FileName: "第" + string(rune('0'+i)) + "集.mp4", Bytes: 100,
		})
	}
	if _, ok := repo.rows[testProject+"/"+first.ID]; ok {
		t.Fatal("最老的成片行应被裁掉")
	}
	if len(repo.pruned) == 0 || len(repo.pruned[len(repo.pruned)-1]) != 1 {
		t.Fatalf("应返回 1 个待清理 key: %+v", repo.pruned)
	}
	if len(blob.deleted) == 0 {
		t.Fatal("裁剪必须删对象，不能只删行")
	}
	// 封面不参与裁剪：单独传一张，前面裁完它还得在。
	uploadAndConfirm(t, svc, blob, 7, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindCover, FileName: "cover.png", Bytes: 10,
	})
	countCover := 0
	for _, row := range repo.rows {
		if row.Kind == domain.ProjectMediaKindCover {
			countCover++
		}
	}
	if countCover != 1 {
		t.Fatalf("封面不该被成片裁剪带走: %d", countCover)
	}
}

// bytes=0 的待确认残留在 List 里不可见（否则列表会出现 0 字节幽灵条目）。
func TestProjectMediaListHidesPendingRows(t *testing.T) {
	svc, _, _ := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	if _, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "pending.mp4", Bytes: 999,
	}); err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	list, err := svc.List(context.Background(), 7, testProject)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("未确认的行不该出现在列表: %+v", list)
	}
}

// 超期未确认的行必须被真的清掉（行 + 可能的孤儿对象），而不是只"看不见"。
//
// 设计 §8 风险表原本写的是"读取时顺带清理"，实现前只有 List 跳过、没人删：
// 用户永远看不到这些行，也就永远删不掉，表会一直长。
func TestProjectMediaSweepsStalePendingRows(t *testing.T) {
	svc, repo, blob := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	// 模拟"PUT 已完成、确认没调"：行还是 bytes=0，但对象已经在桶里。
	staleKey := domain.ProjectMediaObjectKey(testProject, "pm_stale", "mp4")
	blob.objects[staleKey] = make([]byte, 4096)
	repo.rows[testProject+"/pm_stale"] = &ProjectMedia{
		ID: "pm_stale", ProjectID: testProject, Kind: domain.ProjectMediaKindVideo,
		ObjectKey: staleKey, FileName: "stale.mp4", Bytes: 0,
		CreatedAt: time.Now().Add(-domain.ProjectMediaPendingTTL - time.Hour),
	}
	// 刚签完地址的正常行（1 小时前）不能被误伤。
	freshKey := domain.ProjectMediaObjectKey(testProject, "pm_fresh", "mp4")
	repo.rows[testProject+"/pm_fresh"] = &ProjectMedia{
		ID: "pm_fresh", ProjectID: testProject, Kind: domain.ProjectMediaKindVideo,
		ObjectKey: freshKey, FileName: "fresh.mp4", Bytes: 0,
		CreatedAt: time.Now().Add(-time.Hour),
	}

	if _, err := svc.List(context.Background(), 7, testProject); err != nil {
		t.Fatalf("List: %v", err)
	}
	if _, ok := repo.rows[testProject+"/pm_stale"]; ok {
		t.Fatal("超期未确认的行该被删掉")
	}
	if _, ok := repo.rows[testProject+"/pm_fresh"]; !ok {
		t.Fatal("未超期的待确认行不能被误删（用户可能正在传）")
	}
	if len(blob.deleted) != 1 || blob.deleted[0] != staleKey {
		t.Fatalf("孤儿对象要跟着行一起删: %v", blob.deleted)
	}
	if len(repo.swept) != 1 {
		t.Fatalf("每次 List 应清理一次，实际 %d", len(repo.swept))
	}
}

// 已确认的老成片不受清理影响（只看 bytes=0，不看年龄）。
func TestProjectMediaSweepKeepsConfirmedRows(t *testing.T) {
	svc, repo, blob := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	view := uploadAndConfirm(t, svc, blob, 7, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "old.mp4", Bytes: 2048,
	})
	row := repo.rows[testProject+"/"+view.ID]
	row.CreatedAt = time.Now().Add(-30 * 24 * time.Hour) // 一个月前的成片

	list, err := svc.List(context.Background(), 7, testProject)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != view.ID {
		t.Fatalf("老成片不能被当成待确认残留清掉: %+v", list)
	}
}

// 清理失败绝不能把列表 / 上传变成错误：它是卫生，不是正确性前提。
func TestProjectMediaSweepFailureDoesNotBreakList(t *testing.T) {
	svc, repo, blob := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	view := uploadAndConfirm(t, svc, blob, 7, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "a.mp4", Bytes: 1024,
	})
	repo.sweptErr = errors.New("db down")

	list, err := svc.List(context.Background(), 7, testProject)
	if err != nil {
		t.Fatalf("清理失败不该让 List 报错: %v", err)
	}
	if len(list) != 1 || list[0].ID != view.ID {
		t.Fatalf("清理失败时列表照常返回: %+v", list)
	}
	if _, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindCover, FileName: "c.png", Bytes: 64,
	}); err != nil {
		t.Fatalf("清理失败不该让上传报错: %v", err)
	}
}

// 非成员连清理都不该触发（否则等于给了个"删别人项目残留"的入口）。
func TestProjectMediaSweepNeedsMembership(t *testing.T) {
	svc, repo, _ := newMediaService(t, map[string]string{})
	if _, err := svc.List(context.Background(), 999, testProject); err == nil {
		t.Fatal("非成员该 404")
	}
	if len(repo.swept) != 0 {
		t.Fatalf("非成员请求不该触发清理: %v", repo.swept)
	}
}

// 账号级配额：申请时按客户端自报字节预检，超了就 413，且**一行都不该落**
// （落了行就得靠 24h 清理兜，等于把一次明确的拒绝变成一条垃圾）。
func TestProjectMediaAccountQuotaRejectsUpload(t *testing.T) {
	svc, repo, _ := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	svc.accountBytes = 1000
	repo.ownerBytes[7] = 900

	_, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "big.mp4", Bytes: 200,
	})
	var failure *ProjectSyncError
	if !errors.As(err, &failure) {
		t.Fatalf("该被配额拒: %v", err)
	}
	if failure.Status != http.StatusRequestEntityTooLarge || failure.Code != "MEDIA_QUOTA_EXCEEDED" {
		t.Fatalf("错误码该是 413 MEDIA_QUOTA_EXCEEDED: %+v", failure)
	}
	if !strings.Contains(failure.Message, "上限") || !strings.Contains(failure.Message, "已用") {
		t.Fatalf("报错要说清已用量与上限: %s", failure.Message)
	}
	if len(repo.rows) != 0 {
		t.Fatalf("被配额拒绝时不该落待确认行: %+v", repo.rows)
	}
}

// 刚好卡线要放行（900 + 100 = 1000 不超过上限）。
func TestProjectMediaAccountQuotaAllowsExactFit(t *testing.T) {
	svc, _, blob := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	svc.accountBytes = 1000
	svc.repo.(*fakeMediaRepo).ownerBytes[7] = 900
	view := uploadAndConfirm(t, svc, blob, 7, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "fit.mp4", Bytes: 100,
	})
	if view.Bytes != 100 {
		t.Fatalf("卡线该放行: %+v", view)
	}
}

// 申请时少报、传完再确认：Confirm 按对象实际大小再判一次，超了就删对象删行。
func TestProjectMediaAccountQuotaRechecksOnConfirm(t *testing.T) {
	svc, repo, blob := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	svc.accountBytes = 1000
	repo.ownerBytes[7] = 900
	// 先按 10 字节申请（预检通过）。
	created, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "lie.mp4", Bytes: 10,
	})
	if err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	// 实际传了 500 字节：900 + 500 > 1000。
	key := domain.ProjectMediaObjectKey(testProject, created.MediaID, "mp4")
	blob.objects[key] = make([]byte, 500)
	_, err = svc.Confirm(context.Background(), 7, testProject, created.MediaID)
	var failure *ProjectSyncError
	if !errors.As(err, &failure) || failure.Code != "MEDIA_QUOTA_EXCEEDED" {
		t.Fatalf("实际大小超额该被拒: %v", err)
	}
	if _, ok := repo.rows[testProject+"/"+created.MediaID]; ok {
		t.Fatal("超额的对象与行都该删掉，不能留一条已确认的超额成片")
	}
	if _, ok := blob.objects[key]; ok {
		t.Fatal("对象该被删")
	}
}

// 配额按项目 owner 记账：同 owner 的两个项目共用额度，任一项目都会被拒。
func TestProjectMediaAccountQuotaIsPerOwner(t *testing.T) {
	const second = "pj_99999999-8888-7777-6666-555555555555"
	svc, repo, _ := newMediaService(t, map[string]string{
		testProject: domain.ProjectRoleOwner,
		second:      domain.ProjectRoleEditor,
	})
	svc.accountBytes = 1000
	repo.ownerBytes[7] = 950 // 两个项目加起来已经用了 950
	for _, projectID := range []string{testProject, second} {
		_, err := svc.CreateUpload(context.Background(), 7, projectID, &ProjectMediaUploadInput{
			Kind: domain.ProjectMediaKindCover, FileName: "c.png", Bytes: 100,
		})
		var failure *ProjectSyncError
		if !errors.As(err, &failure) || failure.Code != "MEDIA_QUOTA_EXCEEDED" {
			t.Fatalf("%s 该被同一个 owner 的额度挡住: %v", projectID, err)
		}
	}
}

// 用量汇总失败按内部错误处理（宁可这次拒，也不要"算不出来就放行"）。
func TestProjectMediaAccountQuotaFailsClosed(t *testing.T) {
	svc, repo, _ := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	svc.accountBytes = 1000
	repo.ownerErr = errors.New("db down")
	_, err := svc.CreateUpload(context.Background(), 7, testProject, &ProjectMediaUploadInput{
		Kind: domain.ProjectMediaKindVideo, FileName: "a.mp4", Bytes: 10,
	})
	var failure *ProjectSyncError
	if !errors.As(err, &failure) || failure.Status != http.StatusInternalServerError {
		t.Fatalf("汇总失败该 500: %v", err)
	}
}

// 网页额度条读的就是这条：已用与上限原样给前端，百分比由前端算（阈值改动不用发版）。
func TestProjectMediaUsage(t *testing.T) {
	svc, repo, _ := newMediaService(t, map[string]string{testProject: domain.ProjectRoleOwner})
	svc.accountBytes = 1000
	repo.ownerBytes[7] = 375

	usage, err := svc.Usage(context.Background(), 7)
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if usage.UsedBytes != 375 || usage.LimitBytes != 1000 {
		t.Fatalf("用量要原样返回: %+v", usage)
	}
}

// 汇总失败按内部错误返回；网页侧据此隐藏额度条，不能拿 0 冒充"没用过"。
func TestProjectMediaUsageFailsClosed(t *testing.T) {
	svc, repo, _ := newMediaService(t, map[string]string{})
	repo.ownerErr = errors.New("db down")
	if _, err := svc.Usage(context.Background(), 7); err == nil {
		t.Fatal("汇总失败该报错，不能返回 0 让网页显示成没用过")
	}
}
