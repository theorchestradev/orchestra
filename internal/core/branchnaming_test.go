//go:build !windows

package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBranchNamingTemplates(t *testing.T) {
	for _, tc := range []struct {
		naming BranchNaming
		error  string
	}{
		{BranchNaming{}, ""},
		{BranchNaming{Format: "identifier-title"}, ""},
		{BranchNaming{Format: "username", Username: "Leo"}, ""},
		{BranchNaming{Format: "custom", Template: "{username}/{identifier}-{title}"}, ""},
		{BranchNaming{Format: "custom", Template: "team.web/{type}_{title}"}, ""},
		{BranchNaming{Format: "unknown"}, "Unknown branch naming format"},
		{BranchNaming{Format: "custom"}, "Enter a custom format"},
		{BranchNaming{Format: "custom", Template: "{user}/{title}"}, "{user} is not a variable"},
		{BranchNaming{Format: "custom", Template: "{title"}, "Write each variable in braces"},
		{BranchNaming{Format: "custom", Template: "title}"}, "Write each variable in braces"},
		{BranchNaming{Format: "custom", Template: "{username}/{type}"}, "Include {identifier} or {title}"},
		{BranchNaming{Format: "custom", Template: "my branch/{title}"}, `" " can't be in a branch format`},
		{BranchNaming{Format: "custom", Template: "a~{title}"}, `"~" can't be in a branch format`},
		{BranchNaming{Format: "custom", Template: "{type}//{title}"}, "is not a valid branch name"},
		{BranchNaming{Format: "custom", Template: "/{title}"}, "is not a valid branch name"},
		{BranchNaming{Format: "custom", Template: "{title}.lock"}, "is not a valid branch name"},
		{BranchNaming{Format: "custom", Template: ".{title}"}, "is not a valid branch name"},
		{BranchNaming{Format: "custom", Template: "{title}/" + strings.Repeat("x", 100)}, "under 100 characters"},
		{BranchNaming{Format: "type", Type: "fix\n"}, "Invalid branch naming value"},
	} {
		err := tc.naming.validate()
		if tc.error == "" && err != nil || tc.error != "" && (err == nil || !strings.Contains(err.Error(), tc.error)) {
			t.Errorf("%+v: %v, want %q", tc.naming, err, tc.error)
		}
	}
}

func TestValidBranchName(t *testing.T) {
	for _, name := range []string{"main", "feat/login-page", "leo/eng-123-fix", "a.b", "ação"} {
		if err := validBranchName(name); err != nil {
			t.Errorf("%q rejected: %v", name, err)
		}
	}
	for _, name := range []string{"", "HEAD", "@", "-f", "/a", "a/", "a//b", "a..b", "a@{1}", "a b", "a~1", "a^", "a:b", "a?", "a*", "a[b", `a\b`, "a.", "a/.b", "a.lock", "a/b.lock/c", "a\x7f"} {
		if validBranchName(name) == nil {
			t.Errorf("%q accepted", name)
		}
	}
}

// Each format names Linear and GitHub items after their provider's identifier, and falls back
// to orchestra/<session name> when a variable has no value.
func TestGeneratedBranch(t *testing.T) {
	linear := &WorkItemReference{Provider: "linear", Identifier: "ENG-123", Title: "Fix login error"}
	github := &WorkItemReference{Provider: "github", Identifier: "#42", Number: 42, Title: "Corrigir validação: do login!"}
	long := &WorkItemReference{Provider: "linear", Identifier: "ENG-1", Title: strings.Repeat("very long title ", 20)}
	for _, tc := range []struct {
		naming           BranchNaming
		name             string
		item             *WorkItemReference
		branch, fallback string
	}{
		{BranchNaming{}, "ENG-123 Fix login error", linear, "orchestra/eng-123-fix-login-error", ""},
		{BranchNaming{}, "", nil, "orchestra/claude", ""},
		{BranchNaming{Format: "identifier-title"}, "ENG-123 Fix login error", linear, "eng-123-fix-login-error", ""},
		{BranchNaming{Format: "identifier-title"}, "#42 x", github, "42-corrigir-validacao-do-login", ""},
		{BranchNaming{Format: "identifier-title"}, "Claude Code 1", nil, "orchestra/claude-code-1", "no {identifier}"},
		{BranchNaming{Format: "username", Username: "Léo B."}, "x", linear, "leo-b/eng-123-fix-login-error", ""},
		{BranchNaming{Format: "username"}, "Claude Code 1", linear, "orchestra/claude-code-1", "Enter a username"},
		{BranchNaming{Format: "type", Type: "fix"}, "x", github, "fix/42-corrigir-validacao-do-login", ""},
		{BranchNaming{Format: "type"}, "x", github, "orchestra/x", "Enter a type"},
		{BranchNaming{Format: "custom", Template: "{username}/{title}", Username: "leo"}, "Claude Code 1", nil, "leo/claude-code-1", ""},
		{BranchNaming{Format: "custom", Template: "{identifier}-{title}"}, "#42", &WorkItemReference{Provider: "github", Number: 42}, "orchestra/42", "no {title}"},
		{BranchNaming{Format: "custom", Template: "{title}"}, "日本語", nil, "orchestra/claude", "no {title}"},
		{BranchNaming{Format: "identifier-title"}, "x", long, "eng-1-" + branchSlug(long.Title), ""},
	} {
		branch, fallback := generatedBranch(tc.naming, tc.name, "claude", tc.item)
		if branch != tc.branch || (tc.fallback == "") != (fallback == "") || !strings.Contains(fallback, tc.fallback) {
			t.Errorf("%+v %q: %q (%q), want %q (%q)", tc.naming, tc.name, branch, fallback, tc.branch, tc.fallback)
		}
		if validBranchName(branch) != nil || len(branch) > 120 {
			t.Errorf("invalid or long branch %q", branch)
		}
	}
}

func TestWorktreeFolderName(t *testing.T) {
	for branch, want := range map[string]string{
		"orchestra/claude-code-1":     "claude-code-1",
		"leo/eng-123-fix-login-error": "leo-eng-123-fix-login-error",
		"feat/ação ok":                "feat-acao-ok",
		".hidden/../x":                "hidden-..-x",
		"orchestra/":                  "session",
		strings.Repeat("a", 150):      strings.Repeat("a", maxWorktreeFolder),
	} {
		if got := worktreeFolderName(branch); got != want {
			t.Errorf("worktreeFolderName(%q) = %q, want %q", branch, got, want)
		}
	}
}

func TestPreviewBranchNaming(t *testing.T) {
	preview := PreviewBranchNaming(BranchNaming{Format: "username", Username: "leo"})
	got := []string{}
	for _, e := range preview.Examples {
		got = append(got, e.Branch+" "+e.Folder)
	}
	want := "leo/eng-123-fix-login-error leo-eng-123-fix-login-error,leo/42-fix-login-error leo-42-fix-login-error,orchestra/claude-code-1 claude-code-1"
	if preview.Error != "" || strings.Join(got, ",") != want || preview.Examples[2].Fallback == "" {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if preview = PreviewBranchNaming(BranchNaming{Format: "custom", Template: "{nope}"}); preview.Error == "" || len(preview.Examples) != 0 {
		t.Fatalf("invalid format previewed: %+v", preview)
	}
}

// The global setting and a workspace override persist, the override can return to inheritance,
// and new worktrees use the effective format without touching existing branches or folders.
func TestBranchNamingCreatesSessions(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	root := p.Repositories[0].Directory
	gitWorktreeFixture(t, root, "init", "-b", "main")
	gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "First")
	gitWorktreeFixture(t, root, "branch", "leo/42-fix-login")
	folders := filepath.Join(filepath.Dir(s.path), "Worktrees", filepath.Base(root))
	// A folder from a different branch that normalizes to the same name is never reused.
	if err := os.MkdirAll(filepath.Join(folders, "leo-42-fix-login-2"), 0700); err != nil {
		t.Fatal(err)
	}

	prefs := s.Snapshot().Preferences
	prefs.BranchNaming = BranchNaming{Format: "custom", Template: "{bad}"}
	if _, err := s.SetPreferences(prefs); err == nil {
		t.Fatal("invalid format saved")
	}
	prefs.BranchNaming = BranchNaming{Format: "username", Username: "leo"}
	if _, err := s.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	ref := gitHubRef(42, false)
	ref.Title = "Fix login"
	preview, err := s.NewSessionBranch(p.ID, "", "claude", "#42 Fix login", ref, "")
	if err != nil || preview.Branch != "leo/42-fix-login-2" || preview.Folder != "leo-42-fix-login-2-2" || preview.Directory != filepath.Join(folders, "leo-42-fix-login-2-2") {
		t.Fatalf("unexpected preview: %+v %v", preview, err)
	}
	if _, err = s.CreateSession(p.ID, "", "claude", "#42 Fix login", "", true, ref, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	sess := s.Snapshot().Workspaces[0].Sessions[0]
	if sess.WorktreeBranch != preview.Branch || sess.WorktreeDirectory != preview.Directory || sess.Name != "#42 Fix login" || sess.WorkItem.Title != "" {
		t.Fatalf("unexpected session: %+v %+v", sess, sess.WorkItem)
	}
	// A typed branch is checked as typed.
	if preview, _ = s.NewSessionBranch(p.ID, "", "claude", "", nil, "leo/42-fix-login"); !strings.Contains(preview.Error, "already exists") {
		t.Fatalf("existing branch not reported: %+v", preview)
	}
	if preview, _ = s.NewSessionBranch(p.ID, "", "claude", "", nil, "bad..name"); !strings.Contains(preview.Error, "not a valid branch name") {
		t.Fatalf("invalid branch not reported: %+v", preview)
	}

	// The workspace override wins, and nil returns to the global setting.
	if _, err = s.SetWorkspaceBranchNaming(p.ID, &BranchNaming{Format: "type"}); err != nil {
		t.Fatal(err)
	}
	if preview, _ = s.NewSessionBranch(p.ID, "", "claude", "#42 Fix login", ref, ""); preview.Branch != "orchestra/42-fix-login" || preview.Fallback == "" {
		t.Fatalf("override ignored: %+v", preview)
	}
	if _, err = s.SetWorkspaceBranchNaming(p.ID, &BranchNaming{Format: "type", Type: "fix"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Workspaces[0].Sessions[1]; got.WorktreeBranch != "orchestra/claude-code-2" || got.Name != "Claude Code 2" {
		t.Fatalf("session without a work item did not fall back: %+v", got)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	var saved State
	if err = json.Unmarshal(data, &saved); err != nil || saved.Preferences.BranchNaming.Username != "leo" || saved.Workspaces[0].BranchNaming == nil || saved.Workspaces[0].BranchNaming.Type != "fix" || strings.Contains(string(data), `"title"`) {
		t.Fatalf("branch naming not persisted: %v", err)
	}
	if _, err = s.SetWorkspaceBranchNaming(p.ID, nil); err != nil || s.Snapshot().Workspaces[0].BranchNaming != nil {
		t.Fatalf("override not cleared: %v", err)
	}
	// Existing sessions keep their branches and folders.
	if got := s.Snapshot().Workspaces[0].Sessions[0]; got.WorktreeBranch != "leo/42-fix-login-2" || got.WorktreeDirectory != filepath.Join(folders, "leo-42-fix-login-2-2") {
		t.Fatalf("existing session changed: %+v", got)
	}
}
