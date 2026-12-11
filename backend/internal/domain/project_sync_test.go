package domain

import (
	"strings"
	"testing"
)

// 这些常量必须与本地插件 dsh-image-video/src/workbench/records.ts 的
// MAX_PROJECT_NAME_LENGTH = 60 对齐；任何一端改了都要同步另一端，
// 否则会出现"本地能建、云端拒收"或反过来。
func TestProjectSyncConstantsMatchLocalPlugin(t *testing.T) {
	t.Parallel()

	if MaxProjectNameLength != 60 {
		t.Fatalf("MaxProjectNameLength: got %d, want 60", MaxProjectNameLength)
	}
	if MaxProjectClientKeyLength < 64 {
		t.Fatalf("MaxProjectClientKeyLength: got %d, want >=64", MaxProjectClientKeyLength)
	}
	if MaxProjectSyncBytes != 2*1024*1024 {
		t.Fatalf("MaxProjectSyncBytes: got %d, want %d", MaxProjectSyncBytes, 2*1024*1024)
	}
	if ProjectRevisionKeep != 10 {
		t.Fatalf("ProjectRevisionKeep: got %d, want 10", ProjectRevisionKeep)
	}
}

func TestProjectRoles(t *testing.T) {
	t.Parallel()

	valid := []string{ProjectRoleOwner, ProjectRoleEditor, ProjectRoleViewer}
	for _, role := range valid {
		if !ValidProjectRole(role) {
			t.Errorf("ValidProjectRole(%q) = false, want true", role)
		}
	}
	for _, role := range []string{"", "admin", "OWNER", "member", "guest"} {
		if ValidProjectRole(role) {
			t.Errorf("ValidProjectRole(%q) = true, want false", role)
		}
	}

	// viewer 只读不能提交；owner/editor 可以。
	if ProjectRoleCanSubmit(ProjectRoleViewer) {
		t.Error("viewer must not be able to submit")
	}
	if !ProjectRoleCanSubmit(ProjectRoleOwner) || !ProjectRoleCanSubmit(ProjectRoleEditor) {
		t.Error("owner/editor must be able to submit")
	}
}

func TestNewProjectIDs(t *testing.T) {
	t.Parallel()

	proj := NewProjectID()
	rev := NewProjectRevisionID()
	if !strings.HasPrefix(proj, "pj_") {
		t.Errorf("project id %q has no pj_ prefix", proj)
	}
	if !strings.HasPrefix(rev, "pr_") {
		t.Errorf("revision id %q has no pr_ prefix", rev)
	}
	if proj == NewProjectID() {
		t.Error("project id generator returned the same id twice")
	}
}
