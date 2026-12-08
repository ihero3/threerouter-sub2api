package domain

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// 这些期望值是本地插件 dsh-image-video/src/workbench/review-package.ts
// 与独立审片服务 deploy/p2-3-server/server.mjs 的字面量。任何一端改动都必须
// 同步另一端；这里失败就是"本地能进、云端拒"的早期信号。
func TestReviewRules_MatchLocalPluginLiterals(t *testing.T) {
	t.Parallel()

	if MaxReviewBody != 2000 {
		t.Fatalf("MaxReviewBody: got %d, want 2000", MaxReviewBody)
	}
	if MaxReviewAuthor != 60 {
		t.Fatalf("MaxReviewAuthor: got %d, want 60", MaxReviewAuthor)
	}
	if MaxReviewNotes != 500 {
		t.Fatalf("MaxReviewNotes: got %d, want 500", MaxReviewNotes)
	}
	if ReviewProxyBitrateKbps != 800 {
		t.Fatalf("ReviewProxyBitrateKbps: got %d, want 800", ReviewProxyBitrateKbps)
	}
	if ReviewProxyMaxSide != 640 {
		t.Fatalf("ReviewProxyMaxSide: got %d, want 640", ReviewProxyMaxSide)
	}
	if MaxReviewProxyBytes != 300*1024*1024 {
		t.Fatalf("MaxReviewProxyBytes: got %d, want %d", MaxReviewProxyBytes, 300*1024*1024)
	}
	if MaxReviewSubtitleBytes != 2*1024*1024 {
		t.Fatalf("MaxReviewSubtitleBytes: got %d, want %d", MaxReviewSubtitleBytes, 2*1024*1024)
	}
	if ReviewTTLDays != 90 || ReviewTTL != 90*24*time.Hour {
		t.Fatalf("review TTL: got %d days / %s, want 90 days", ReviewTTLDays, ReviewTTL)
	}

	wantReasons := []string{
		"empty-body", "body-too-long", "unknown-target-kind",
		"unknown-target", "out-of-range", "too-many",
	}
	if len(ReviewNoteReasons) != len(wantReasons) {
		t.Fatalf("ReviewNoteReasons length: got %d, want %d", len(ReviewNoteReasons), len(wantReasons))
	}
	for i, want := range wantReasons {
		if ReviewNoteReasons[i] != want {
			t.Fatalf("ReviewNoteReasons[%d]: got %q, want %q", i, ReviewNoteReasons[i], want)
		}
	}

	for _, reason := range wantReasons {
		if !IsValidReviewNoteReason(reason) {
			t.Fatalf("IsValidReviewNoteReason(%q) = false", reason)
		}
	}
	if IsValidReviewNoteReason("unknown-reason") {
		t.Fatal("IsValidReviewNoteReason accepted an unknown reason")
	}
}

func TestReviewRules_Enums(t *testing.T) {
	t.Parallel()

	if ReviewStatusPending != "pending" || ReviewStatusReady != "ready" {
		t.Fatalf("unexpected review statuses: %q / %q", ReviewStatusPending, ReviewStatusReady)
	}
	if ReviewTargetKindShot != "shot" || ReviewTargetKindClip != "clip" || ReviewTargetKindTimeline != "timeline" {
		t.Fatal("unexpected review target kinds")
	}
	if ReviewNoteSourceImported != "imported" || ReviewNoteSourceWeb != "web" {
		t.Fatal("unexpected review note sources")
	}

	for _, kind := range []string{ReviewTargetKindShot, ReviewTargetKindClip, ReviewTargetKindTimeline} {
		if !IsValidReviewTargetKind(kind) {
			t.Fatalf("IsValidReviewTargetKind(%q) = false", kind)
		}
	}
	if !IsValidReviewTargetKindForTarget("shot") || !IsValidReviewTargetKindForTarget("clip") {
		t.Fatal("IsValidReviewTargetKindForTarget rejected shot/clip")
	}
	if IsValidReviewTargetKindForTarget(ReviewTargetKindTimeline) {
		t.Fatal("IsValidReviewTargetKindForTarget accepted timeline")
	}
	for _, source := range []string{ReviewNoteSourceImported, ReviewNoteSourceWeb} {
		if !IsValidReviewNoteSource(source) {
			t.Fatalf("IsValidReviewNoteSource(%q) = false", source)
		}
	}
	if IsValidReviewNoteSource("other") {
		t.Fatal("IsValidReviewNoteSource accepted an unknown source")
	}
}

func TestReviewRules_IDs(t *testing.T) {
	t.Parallel()

	reviewIDPattern := regexp.MustCompile(`^rv_[a-z2-7]{26}$`)
	noteIDPattern := regexp.MustCompile(`^nt_[0-9a-f-]{36}$`)

	for i := 0; i < 32; i++ {
		id := NewReviewID()
		if !reviewIDPattern.MatchString(id) {
			t.Fatalf("NewReviewID() = %q, want rv_ + 26 lowercase base32 chars", id)
		}
		if strings.ContainsAny(id, "0189") {
			t.Fatalf("NewReviewID() = %q contains a character outside the base32 alphabet", id)
		}
	}
	if NewReviewID() == NewReviewID() {
		t.Fatal("NewReviewID returned the same id twice")
	}

	noteID := NewReviewNoteID()
	if !noteIDPattern.MatchString(noteID) {
		t.Fatalf("NewReviewNoteID() = %q, want nt_ + uuid", noteID)
	}

	first := NewReviewTargetID("rv_abc", ReviewTargetKindShot, "shot-1")
	if first != NewReviewTargetID("rv_abc", ReviewTargetKindShot, "shot-1") {
		t.Fatal("NewReviewTargetID is not deterministic")
	}
	if first == NewReviewTargetID("rv_abc", ReviewTargetKindClip, "shot-1") {
		t.Fatal("NewReviewTargetID collided across target kinds")
	}
	// targetId 自带分隔符时不能撞键（hex 编码的意义）。
	if NewReviewTargetID("rv_abc|", ReviewTargetKindShot, "x") == NewReviewTargetID("rv_abc", ReviewTargetKindShot, "|x") {
		t.Fatal("NewReviewTargetID collided across delimiter-containing inputs")
	}
}

func TestReviewRules_ObjectKeys(t *testing.T) {
	t.Parallel()

	id := NewReviewID()
	if !IsValidReviewID(id) {
		t.Fatalf("IsValidReviewID(%q) = false for a freshly generated id", id)
	}

	want := map[string]string{
		"prefix":   "reviews/" + id + "/",
		"proxy":    "reviews/" + id + "/proxy.mp4",
		"subtitle": "reviews/" + id + "/subtitle.srt",
		"vtt":      "reviews/" + id + "/subtitle.vtt",
	}
	got := map[string]string{
		"prefix":   ReviewObjectPrefix(id),
		"proxy":    ReviewProxyObjectKey(id),
		"subtitle": ReviewSubtitleObjectKey(id),
		"vtt":      ReviewSubtitleVTTObjectKey(id),
	}
	for name, expected := range want {
		if got[name] != expected {
			t.Fatalf("%s key: got %q, want %q", name, got[name], expected)
		}
	}

	// 外部输入必须挡住：路径穿越、大小写、长度不对、非 base32 字符。
	for _, bad := range []string{
		"", "rv_", "rv_abc", "rv_" + strings.Repeat("a", 25),
		"rv_" + strings.Repeat("a", 27),
		"rv_" + strings.Repeat("a", 25) + "8",
		"rv_" + strings.Repeat("A", 26),
		"rv_" + strings.Repeat("a", 24) + "../x",
		"../../" + id, "abc_" + strings.Repeat("a", 26),
	} {
		if IsValidReviewID(bad) {
			t.Fatalf("IsValidReviewID accepted %q", bad)
		}
		if ReviewObjectPrefix(bad) != "" || ReviewProxyObjectKey(bad) != "" ||
			ReviewSubtitleObjectKey(bad) != "" || ReviewSubtitleVTTObjectKey(bad) != "" {
			t.Fatalf("an invalid id %q produced a non-empty object key", bad)
		}
	}
}
