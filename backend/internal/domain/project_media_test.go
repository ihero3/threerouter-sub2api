package domain

import (
	"strings"
	"testing"
)

// P2-4 L3-A：成片对象 key 与文件名清洗是安全边界，必须挡住路径逃逸。
func TestProjectMediaObjectKey(t *testing.T) {
	projectID := "pj_11111111-2222-3333-4444-555555555555"
	mediaID := "pm_aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	got := ProjectMediaObjectKey(projectID, mediaID, ".MP4")
	want := "projects/" + projectID + "/media/" + mediaID + ".mp4"
	if got != want {
		t.Fatalf("key: got %q, want %q", got, want)
	}

	// 逃逸与非法字符一律产不出 key，而不是"过滤后照用"。
	bad := []struct {
		project string
		media   string
		ext     string
	}{
		{"../../etc", mediaID, "mp4"},
		{projectID, "../x", "mp4"},
		{projectID, mediaID, "exe"},
		{projectID, mediaID, ""},
		{"", mediaID, "mp4"},
		{projectID, strings.Repeat("a", 41), "mp4"},
	}
	for _, c := range bad {
		if key := ProjectMediaObjectKey(c.project, c.media, c.ext); key != "" {
			t.Fatalf("非法输入 %v 产出了 key %q", c, key)
		}
	}
}

func TestProjectMediaExtFor(t *testing.T) {
	cases := []struct {
		kind string
		name string
		want string
	}{
		{ProjectMediaKindVideo, "第01集 成片.MP4", "mp4"},
		{ProjectMediaKindVideo, "无扩展名", "mp4"},
		{ProjectMediaKindCover, "cover.webp", "webp"},
		{ProjectMediaKindCover, "cover", "png"},
		{ProjectMediaKindSubtitle, "a.srt", "srt"},
		{ProjectMediaKindSubtitle, "a.txt", "srt"},
		{ProjectMediaKindVideo, "evil.exe", "mp4"},
	}
	for _, c := range cases {
		if got := ProjectMediaExtFor(c.kind, c.name); got != c.want {
			t.Fatalf("%s %q: got %q, want %q", c.kind, c.name, got, c.want)
		}
	}
}

func TestSanitizeProjectMediaFileName(t *testing.T) {
	if got := SanitizeProjectMediaFileName(`C:\out\ep01\成片.mp4`); got != "成片.mp4" {
		t.Fatalf("Windows 路径没压平: %q", got)
	}
	if got := SanitizeProjectMediaFileName("/tmp/a/b.mp4"); got != "b.mp4" {
		t.Fatalf("POSIX 路径没压平: %q", got)
	}
	if got := SanitizeProjectMediaFileName("   "); got != "media" {
		t.Fatalf("空名兜底: %q", got)
	}
	long := strings.Repeat("字", 200) + ".mp4"
	if got := SanitizeProjectMediaFileName(long); len([]rune(got)) > 120 {
		t.Fatalf("超长没截断: %d", len([]rune(got)))
	}
}

func TestValidProjectMediaKind(t *testing.T) {
	for _, kind := range []string{ProjectMediaKindVideo, ProjectMediaKindCover, ProjectMediaKindSubtitle} {
		if !ValidProjectMediaKind(kind) {
			t.Fatalf("%q 应该是合法 kind", kind)
		}
	}
	for _, kind := range []string{"", "audio", "VIDEO"} {
		if ValidProjectMediaKind(kind) {
			t.Fatalf("%q 不该是合法 kind", kind)
		}
	}
}
