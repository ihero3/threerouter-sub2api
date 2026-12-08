package domain

import (
	"strings"
	"testing"
	"time"
)

func TestSRTToVTT(t *testing.T) {
	t.Parallel()

	input := "\uFEFF1\r\n00:00:01,500 --> 00:00:03,200\r\n你好\r\n\r\n\r\n2\n00:00:04,000 --> 00:00:05,000\nWorld\n"
	want := "WEBVTT\n\n1\n00:00:01.500 --> 00:00:03.200\n你好\n\n2\n00:00:04.000 --> 00:00:05.000\nWorld\n"
	if got := SRTToVTT(input); got != want {
		t.Fatalf("SRTToVTT:\n got %q\nwant %q", got, want)
	}
}

func TestReviewManageToken(t *testing.T) {
	t.Parallel()

	token := NewReviewManageToken()
	if !strings.HasPrefix(token, ReviewManageTokenPrefix) || len(token) != len(ReviewManageTokenPrefix)+43 {
		t.Fatalf("NewReviewManageToken() = %q, want mt_ + 43 base64url chars", token)
	}
	if token == NewReviewManageToken() {
		t.Fatal("NewReviewManageToken returned the same token twice")
	}
	hash := HashReviewManageToken(token)
	if len(hash) != 64 {
		t.Fatalf("HashReviewManageToken length = %d, want 64", len(hash))
	}
	if !ReviewManageTokenMatches(token, hash) {
		t.Fatal("ReviewManageTokenMatches rejected a valid token")
	}
	for _, bad := range []string{"", token + "x", "mt_wrong", "not-a-token"} {
		if ReviewManageTokenMatches(bad, hash) {
			t.Fatalf("ReviewManageTokenMatches accepted %q", bad)
		}
	}
	if ReviewManageTokenMatches(token, "not-hex") {
		t.Fatal("ReviewManageTokenMatches accepted a malformed hash")
	}
}

func TestValidateReviewNotes(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	known := map[string]struct{}{"shot:s1": {}, "clip:c1": {}}
	atMs := int64(500)
	badAtMs := int64(999999)

	inputs := []ReviewNoteInput{
		{Body: "   ", TargetKind: ReviewTargetKindShot, TargetID: "s1"},
		{Body: strings.Repeat("长", MaxReviewBody+1), TargetKind: ReviewTargetKindShot, TargetID: "s1"},
		{Body: "ok", TargetKind: "unknown", TargetID: "s1"},
		{Body: "ok", TargetKind: ReviewTargetKindShot, TargetID: "not-there"},
		{Body: "ok", TargetKind: ReviewTargetKindShot, TargetID: "s1", AtMs: &badAtMs},
		{Body: " 一条评论 ", TargetKind: ReviewTargetKindShot, TargetID: "s1", AtMs: &atMs, Resolved: true},
		{Body: "整段", TargetKind: ReviewTargetKindTimeline, Author: "张三"},
	}
	accepted, skipped := ValidateReviewNotes(inputs, known, 10000, 0, ReviewNoteSourceImported, true, now)
	if len(accepted) != 2 {
		t.Fatalf("accepted %d notes, want 2", len(accepted))
	}
	if len(skipped) != 5 {
		t.Fatalf("skipped %d notes, want 5", len(skipped))
	}
	wantReasons := []string{"empty-body", "body-too-long", "unknown-target-kind", "unknown-target", "out-of-range"}
	for i, want := range wantReasons {
		if skipped[i].Reason != want {
			t.Fatalf("skipped[%d].Reason = %q, want %q", i, skipped[i].Reason, want)
		}
	}
	if accepted[0].Body != "一条评论" || accepted[0].AtMs == nil || *accepted[0].AtMs != 500 || !accepted[0].Resolved {
		t.Fatalf("unexpected first accepted note: %+v", accepted[0])
	}
	if accepted[1].TargetID != "" || accepted[1].Author != "张三" || accepted[1].Source != ReviewNoteSourceImported {
		t.Fatalf("unexpected timeline note: %+v", accepted[1])
	}

	// 网页留言不允许带 resolved，且默认匿名。
	web, webSkipped := ValidateReviewNotes(
		[]ReviewNoteInput{{Body: "网页", TargetKind: ReviewTargetKindTimeline, Resolved: true}},
		known, 10000, 0, ReviewNoteSourceWeb, false, now,
	)
	if len(webSkipped) != 0 || len(web) != 1 {
		t.Fatalf("web note: accepted=%d skipped=%d", len(web), len(webSkipped))
	}
	if web[0].Resolved || web[0].Author != "匿名" || web[0].Source != ReviewNoteSourceWeb {
		t.Fatalf("web note must not carry resolved: %+v", web[0])
	}

	// 容量上限：已有 500 条时全部拒收。
	_, full := ValidateReviewNotes(inputs, known, 10000, MaxReviewNotes, ReviewNoteSourceImported, true, now)
	if len(full) != len(inputs) {
		t.Fatalf("full review skipped %d of %d", len(full), len(inputs))
	}
	for _, entry := range full {
		if entry.Reason != "too-many" {
			t.Fatalf("full review reason = %q, want too-many", entry.Reason)
		}
	}
}
