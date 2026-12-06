//go:build !windows

package core

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Saved sessions must keep their original launch and resume location.
func TestExistingWorktreeSessionRestoreLaunchAndPreserve(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	ordinary := sessionFixture(t, s, p, "claude")
	worktree := sessionFixture(t, s, p, "claude")
	directory := t.TempDir()
	file := filepath.Join(directory, "keep.txt")
	if err := os.WriteFile(file, []byte("existing session work"), 0600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	_, saved, err := s.sessionLocked(worktree.ID)
	if err == nil {
		saved.WorktreeDirectory = directory
		saved.WorktreeBranch = "codex/orchestra-claude-existing"
		err = s.saveLocked()
	}
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(s.path, s.executable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer shutdownAndWait(t, reopened)
	state := reopened.Snapshot()
	restored := state.Workspaces[0].Sessions[1]
	if state.Error != "" || !restored.Restored || restored.Running || restored.WorktreeDirectory != directory || restored.WorktreeBranch != "codex/orchestra-claude-existing" {
		t.Fatalf("existing worktree session was not restored: %+v", state)
	}
	if state.Workspaces[0].Sessions[0].WorktreeDirectory != "" {
		t.Fatal("ordinary session acquired a worktree")
	}
	fixture := t.TempDir()
	if err = os.WriteFile(filepath.Join(fixture, "shell"), []byte("#!/bin/sh\nexec /bin/sh -c \"$4\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(fixture, "claude"), []byte("#!/bin/sh\nprintf 'cwd=%s\\r\\n' \"$(pwd -P)\"\nwhile IFS= read -r line; do :; done\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", filepath.Join(fixture, "shell"))
	t.Setenv("PATH", fixture+":"+os.Getenv("PATH"))
	for _, tc := range []struct{ id, directory string }{{ordinary.ID, p.Repositories[0].Directory}, {restored.ID, directory}} {
		if _, err = reopened.StartSession(tc.id, false, 80, 24); err != nil {
			t.Fatal(err)
		}
		resolved, err := filepath.EvalSymlinks(tc.directory)
		if err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool {
			output, _ := reopened.TerminalSnapshot(tc.id)
			data, _ := base64.StdEncoding.DecodeString(output.Data)
			return strings.Contains(string(data), "cwd="+resolved)
		})
	}
	if _, err = reopened.CloseSession(restored.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.RemoveWorkspace(p.ID); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "existing session work" {
		t.Fatal("session close/workspace removal discarded worktree files")
	}
	// Missing saved folders must never launch a process in the original checkout instead.
	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(directory); err != nil {
		t.Fatal(err)
	}
	if _, err = s.StartSession(worktree.ID, false, 80, 24); err == nil || !strings.Contains(err.Error(), "worktree is no longer available") {
		t.Fatalf("missing worktree did not produce an explicit error: %v", err)
	}
	for _, invalid := range []Session{{WorktreeDirectory: "relative", WorktreeBranch: "branch"}, {WorktreeDirectory: "/tmp/path"}, {WorktreeBranch: "branch"}} {
		state.Workspaces[0].Sessions[1].WorktreeDirectory = invalid.WorktreeDirectory
		state.Workspaces[0].Sessions[1].WorktreeBranch = invalid.WorktreeBranch
		if validateState(state) == nil {
			t.Fatal("invalid imported worktree metadata accepted")
		}
	}
}

func gitWorktreeFixture(t *testing.T, directory string, args ...string) string {
	t.Helper()
	output, err := runCommand(directory, "git", args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(output))
}

func TestCreateSessionWorktreesAndRollback(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	root := p.Repositories[0].Directory
	gitWorktreeFixture(t, root, "init", "-b", "main")
	gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Fixture")
	if err := os.Mkdir(filepath.Join(root, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(root, "nested", "tracked.txt")
	if err := os.WriteFile(original, []byte("committed"), 0600); err != nil {
		t.Fatal(err)
	}
	gitWorktreeFixture(t, root, "add", ".")
	gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "Subfolder")
	if err := os.WriteFile(original, []byte("dirty original"), 0600); err != nil {
		t.Fatal(err)
	}
	p.Repositories[0].Directory = filepath.Join(root, "nested")
	s.state.Workspaces[0].Repositories[0].Directory = p.Repositories[0].Directory
	before := gitWorktreeFixture(t, root, "status", "--porcelain")
	state, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	first := state.Workspaces[0].Sessions[0]
	expected := filepath.Join(filepath.Dir(s.path), "Worktrees", filepath.Base(root), "claude-code-1", "nested")
	if first.WorktreeDirectory != expected || !strings.HasPrefix(first.WorktreeBranch, "orchestra/claude-") {
		t.Fatalf("unexpected worktree metadata: %+v", first)
	}
	data, err := os.ReadFile(filepath.Join(first.WorktreeDirectory, "tracked.txt"))
	if err != nil || string(data) != "committed" || gitWorktreeFixture(t, first.WorktreeDirectory, "branch", "--show-current") != first.WorktreeBranch {
		t.Fatalf("worktree did not start from the commit on its own branch: %s %v", data, err)
	}
	if gitWorktreeFixture(t, root, "branch", "--show-current") != "main" || gitWorktreeFixture(t, root, "status", "--porcelain") != before {
		t.Fatal("worktree creation changed the original checkout")
	}
	state, err = s.CreateSession(p.ID, "", "pi", "", "", true, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	second := state.Workspaces[0].Sessions[1]
	if first.WorktreeDirectory == second.WorktreeDirectory || first.WorktreeBranch == second.WorktreeBranch {
		t.Fatal("sessions share the same checkout or branch")
	}
	// A failed atomic state rename must restore metadata and remove only the new worktree.
	beforeTrees := gitWorktreeFixture(t, root, "worktree", "list", "--porcelain")
	beforeBranches := gitWorktreeFixture(t, root, "branch", "--list")
	if err = os.Remove(s.path); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(s.path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err == nil {
		t.Fatal("expected failed save")
	}
	after := s.Snapshot().Workspaces[0]
	if len(after.Sessions) != 2 || after.SelectedSessionID != second.ID || gitWorktreeFixture(t, root, "worktree", "list", "--porcelain") != beforeTrees || gitWorktreeFixture(t, root, "branch", "--list") != beforeBranches {
		t.Fatal("failed creation left metadata, branch or worktree changes behind")
	}
	// Refuse to touch a pre-existing branch or folder when preparing a checkout.
	destination := filepath.Join(t.TempDir(), "checkout")
	if _, _, err = createSessionWorktree(root, destination, first.WorktreeBranch, ""); err == nil {
		t.Fatal("existing branch accepted")
	}
	if err = os.Mkdir(destination, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err = createSessionWorktree(root, destination, "orchestra/unused-fixture", ""); err == nil {
		t.Fatal("existing folder accepted")
	}
	gitWorktreeFixture(t, root, "show-ref", "--verify", "refs/heads/"+first.WorktreeBranch)
}

func TestBranchSlug(t *testing.T) {
	for name, want := range map[string]string{
		"Claude Code 2": "claude-code-2",
		"#32 Meaningful branch names for worktree sessions": "32-meaningful-branch-names-for-worktree-sessions",
		"Corrigir validação do Pull Request…":               "corrigir-validacao-do-pull-request",
		"  --feat/x..lock~^:?*[\\  ":                        "feat-x-lock",
		"日本語":                                               "",
		"A very long session name that keeps going well past what a branch should hold": "a-very-long-session-name-that-keeps-going-well",
	} {
		if got := branchSlug(name); got != want || len(got) > maxBranchSlug {
			t.Errorf("branchSlug(%q) = %q, want %q", name, got, want)
		}
	}
}

// Branch names come from the session name, never reuse a branch, and can be chosen with a base.
func TestCreateSessionWorktreeBranchNames(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	root := p.Repositories[0].Directory
	gitWorktreeFixture(t, root, "init", "-b", "main")
	commit := func(message string) string {
		gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", message)
		return gitWorktreeFixture(t, root, "rev-parse", "HEAD")
	}
	first := commit("First")
	gitWorktreeFixture(t, root, "branch", "release")
	gitWorktreeFixture(t, root, "branch", "orchestra/32-fix-login")
	head := commit("Second")

	branches, err := s.WorktreeBranches(p.ID, "")
	if err != nil || branches.Current != "main" || strings.Join(branches.Branches, ",") != "orchestra/32-fix-login,release" {
		t.Fatalf("unexpected branches: %+v %v", branches, err)
	}
	sessions := func() []*Session { return s.Snapshot().Workspaces[0].Sessions }
	if _, err = s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := sessions()[0]; got.WorktreeBranch != "orchestra/claude-code-1" || got.WorktreeBase != head {
		t.Fatalf("unexpected default branch: %+v", got)
	}
	// An existing branch keeps its commits; the new session gets the next free name.
	if _, err = s.CreateSession(p.ID, "", "claude", "#32 Fix login", "", true, gitHubRef(32, false), "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := sessions()[1].WorktreeBranch; got != "orchestra/32-fix-login-2" || gitWorktreeFixture(t, root, "rev-parse", "orchestra/32-fix-login") != first {
		t.Fatalf("existing branch reused or moved: %s", got)
	}
	// The checkout folder follows the branch and never reuses an existing folder.
	folders := filepath.Join(filepath.Dir(s.path), "Worktrees", filepath.Base(root))
	if err = os.MkdirAll(filepath.Join(folders, "feat-login-page"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateSession(p.ID, "", "pi", "", "", true, nil, "", "", "", " feat/login-page ", "release"); err != nil {
		t.Fatal(err)
	}
	if got := sessions()[1].WorktreeDirectory; got != filepath.Join(folders, "32-fix-login-2") {
		t.Fatalf("unexpected folder: %s", got)
	}
	if got := sessions()[2]; got.WorktreeBranch != "feat/login-page" || got.WorktreeDirectory != filepath.Join(folders, "feat-login-page-2") || got.WorktreeBase != first || gitWorktreeFixture(t, got.WorktreeDirectory, "rev-parse", "HEAD") != first {
		t.Fatalf("chosen branch or base ignored: %+v", got)
	}
	for _, tc := range []struct{ branch, base, message string }{
		{"release", "", "The branch release already exists"},
		{"bad..name", "", "is not a valid branch name"},
		{"-f", "", "is not a valid branch name"},
		{"HEAD", "", "is not a valid branch name"},
		{"feat/other", "missing", "The base branch missing does not exist"},
		{"feat/other", "--all", "The base branch --all does not exist"},
	} {
		if _, err = s.CreateSession(p.ID, "", "pi", "", "", true, nil, "", "", "", tc.branch, tc.base); err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%q from %q: %v", tc.branch, tc.base, err)
		}
	}
	if len(sessions()) != 3 || gitWorktreeFixture(t, root, "rev-parse", "release") != first || gitWorktreeFixture(t, root, "branch", "--list", "feat/other") != "" {
		t.Fatal("a rejected branch created a session or changed a branch")
	}
}

func TestCreateSessionWorktreeRequiresCommittedWorkspace(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, kind := range []string{"not-git", "no-commit", "uncommitted-subfolder"} {
		t.Run(kind, func(t *testing.T) {
			s := fixtureStore(t)
			p := workspaceFixture(t, s)
			root := p.Repositories[0].Directory
			if kind != "not-git" {
				gitWorktreeFixture(t, root, "init", "-b", "main")
			}
			if kind == "uncommitted-subfolder" {
				gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Fixture")
				p.Repositories[0].Directory = filepath.Join(root, "uncommitted")
				if err := os.Mkdir(p.Repositories[0].Directory, 0700); err != nil {
					t.Fatal(err)
				}
				s.state.Workspaces[0].Repositories[0].Directory = p.Repositories[0].Directory
			}
			if _, err := s.CreateSession(p.ID, "", "pi", "", "", true, nil, "", "", "", "", ""); err == nil || len(s.Snapshot().Workspaces[0].Sessions) != 0 {
				t.Fatal("invalid worktree creation was accepted or left a session behind")
			}
			if kind == "uncommitted-subfolder" && (strings.Count(gitWorktreeFixture(t, root, "worktree", "list", "--porcelain"), "worktree ") != 1 || gitWorktreeFixture(t, root, "branch", "--list", "orchestra/*") != "") {
				t.Fatal("failed checkout left a worktree or branch behind")
			}
		})
	}
}

// Removing a worktree on close must never discard uncommitted files or unmerged commits.
func TestCloseSessionRemovesWorktree(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	gitWorktreeFixture(t, p.Repositories[0].Directory, "init", "-b", "main")
	gitWorktreeFixture(t, p.Repositories[0].Directory, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Fixture")
	if _, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	state, err := s.CreateSession(p.ID, "", "pi", "", "", true, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	merged, unmerged := state.Workspaces[0].Sessions[0], state.Workspaces[0].Sessions[1]
	untracked := filepath.Join(merged.WorktreeDirectory, "draft.txt")
	if err = os.WriteFile(untracked, []byte("draft"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CloseSession(merged.ID, true); err == nil || len(s.Snapshot().Workspaces[0].Sessions) != 2 {
		t.Fatal("dirty worktree was removed or its session closed")
	}
	if _, err = os.Stat(untracked); err != nil {
		t.Fatal("dirty worktree lost files")
	}
	if err = os.Remove(untracked); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CloseSession(merged.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(merged.WorktreeDirectory); !os.IsNotExist(err) || gitWorktreeFixture(t, p.Repositories[0].Directory, "branch", "--list", merged.WorktreeBranch) != "" {
		t.Fatal("clean worktree or merged branch was kept")
	}
	gitWorktreeFixture(t, unmerged.WorktreeDirectory, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Session work")
	if _, err = s.CloseSession(unmerged.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(unmerged.WorktreeDirectory); !os.IsNotExist(err) || len(s.Snapshot().Workspaces[0].Sessions) != 0 {
		t.Fatal("worktree session was not closed")
	}
	gitWorktreeFixture(t, p.Repositories[0].Directory, "show-ref", "--verify", "refs/heads/"+unmerged.WorktreeBranch)
}

// A worktree folder deleted outside Orchestra must not block closing its session.
func TestCloseSessionWithMissingWorktree(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	root := p.Repositories[0].Directory
	gitWorktreeFixture(t, root, "init", "-b", "main")
	gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Fixture")
	if _, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	state, err := s.CreateSession(p.ID, "", "pi", "", "", true, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	merged, unmerged := state.Workspaces[0].Sessions[0], state.Workspaces[0].Sessions[1]
	gitWorktreeFixture(t, unmerged.WorktreeDirectory, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Session work")
	for _, sess := range []*Session{merged, unmerged} {
		if err = os.RemoveAll(sess.WorktreeDirectory); err != nil {
			t.Fatal(err)
		}
		if _, err = s.CloseSession(sess.ID, true); err != nil {
			t.Fatalf("closing a session with a missing worktree failed: %v", err)
		}
	}
	if len(s.Snapshot().Workspaces[0].Sessions) != 0 {
		t.Fatal("sessions with missing worktrees were kept")
	}
	if strings.Count(gitWorktreeFixture(t, root, "worktree", "list", "--porcelain"), "worktree ") != 1 {
		t.Fatal("stale worktree metadata was kept")
	}
	if gitWorktreeFixture(t, root, "branch", "--list", merged.WorktreeBranch) != "" {
		t.Fatal("merged branch of a missing worktree was kept")
	}
	gitWorktreeFixture(t, root, "show-ref", "--verify", "refs/heads/"+unmerged.WorktreeBranch)
}

// A missing workspace subfolder must not skip the uncommitted-changes check of its checkout.
func TestCloseSessionKeepsCheckoutWhenSubfolderIsMissing(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	root := p.Repositories[0].Directory
	gitWorktreeFixture(t, root, "init", "-b", "main")
	gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Fixture")
	state, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sess := state.Workspaces[0].Sessions[0]
	dirty := filepath.Join(sess.WorktreeDirectory, "dirty.txt")
	if err = os.WriteFile(dirty, []byte("unsaved"), 0600); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.state.Workspaces[0].Sessions[0].WorktreeDirectory = filepath.Join(sess.WorktreeDirectory, "gone")
	s.mu.Unlock()
	if _, err = s.CloseSession(sess.ID, true); err == nil {
		t.Fatal("closing a checkout with uncommitted changes succeeded")
	}
	if _, statErr := os.Stat(dirty); statErr != nil {
		t.Fatalf("uncommitted file was removed: %v", statErr)
	}
}

// Removing a worktree runs without the Store lock, so the stopped agent is reaped and other
// sessions keep working while Git removes it.
func TestCloseSessionReleasesLockDuringWorktreeRemoval(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	fakeAgents(t)
	slow := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1 $2\" = \"worktree remove\" ]; then sleep 2; fi\nexec " + shellQuote(git) + " \"$@\"\n"
	if err = os.WriteFile(filepath.Join(slow, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", slow+":"+os.Getenv("PATH"))
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	gitWorktreeFixture(t, p.Repositories[0].Directory, "init", "-b", "main")
	gitWorktreeFixture(t, p.Repositories[0].Directory, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "Fixture")
	state, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sess := state.Workspaces[0].Sessions[0]
	if _, err = s.StartSession(sess.ID, false, 80, 24); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(terminalText(s, sess.ID), "claude args="); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("fake agent did not start")
		}
	}
	s.mu.Lock()
	terminal := s.terminals[sess.ID]
	s.mu.Unlock()
	closed := make(chan error, 1)
	go func() {
		_, err := s.CloseSession(sess.ID, true)
		closed <- err
	}()
	select {
	case <-terminal.done:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("stopped agent was not reaped while the worktree was removed")
	}
	if _, err = s.StartSession(sess.ID, false, 80, 24); !errors.Is(err, errSessionClosing) {
		t.Fatalf("closing session start error = %v", err)
	}
	if err = <-closed; err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(sess.WorktreeDirectory); !os.IsNotExist(err) || len(s.Snapshot().Workspaces[0].Sessions) != 0 {
		t.Fatal("worktree session was not closed")
	}
}

// Initializing Git from New Session must keep files, never commit, and never reinitialize a repository.
func TestInitializeGitRepository(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("LANG", "pt_BR.UTF-8")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	file := filepath.Join(p.Repositories[0].Directory, "keep.txt")
	if err := os.WriteFile(file, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err == nil || !strings.HasPrefix(err.Error(), "A worktree requires a Git repository") {
		t.Fatalf("non-repository error was not recognized: %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.Repositories[0].Directory, ".git")); !os.IsNotExist(err) {
		t.Fatal("Git was initialized before it was requested")
	}
	if _, err := s.InitializeGitRepository(p.ID, ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "existing" {
		t.Fatal("initialization changed existing files")
	}
	if _, err := runCommand(p.Repositories[0].Directory, "git", "rev-parse", "--verify", "HEAD"); err == nil {
		t.Fatal("initialization created a commit")
	}
	if _, err := s.InitializeGitRepository(p.ID, ""); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("existing repository was reinitialized: %v", err)
	}
	if _, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err == nil || !strings.HasPrefix(err.Error(), "Commit the repository") {
		t.Fatalf("missing initial commit was not explained: %v", err)
	}
	gitWorktreeFixture(t, p.Repositories[0].Directory, "add", "keep.txt")
	gitWorktreeFixture(t, p.Repositories[0].Directory, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "Fixture")
	if _, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}

	// A repository folder inside a parent repository is left alone.
	sub := filepath.Join(p.Repositories[0].Directory, "nested")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	state, err := s.CreateWorkspace("Nested", sub, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.InitializeGitRepository(state.SelectedWorkspaceID, ""); err == nil {
		t.Fatal("folder inside a repository was reinitialized")
	}
	if _, err = os.Stat(filepath.Join(sub, ".git")); !os.IsNotExist(err) {
		t.Fatal("nested repository was created")
	}

	// Other Git failures do not offer initialization.
	other := workspaceFixture(t, s)
	fixture := t.TempDir()
	if err = os.WriteFile(filepath.Join(fixture, "git"), []byte("#!/bin/sh\necho \"fatal: cannot change to '$PWD': Permission denied\" >&2\nexit 128\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fixture+":"+os.Getenv("PATH"))
	if _, err = s.CreateSession(other.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err == nil || strings.HasPrefix(err.Error(), "A worktree requires a Git repository") {
		t.Fatalf("unrelated Git failure offered initialization: %v", err)
	}
	if _, err = s.InitializeGitRepository(other.ID, ""); err == nil || !strings.HasPrefix(err.Error(), "Could not check") {
		t.Fatalf("unrelated Git failure allowed initialization: %v", err)
	}
}

// A folder that only holds cloned repositories is not a Git work tree, but a subfolder of one is.
func TestCanCreateWorktree(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	parent := workspaceFixture(t, s)
	clone := filepath.Join(parent.Repositories[0].Directory, "api")
	writeFixture(t, filepath.Join(clone, "keep.txt"), "kept\n")
	gitWorktreeFixture(t, clone, "init", "-b", "main")
	if ok, err := s.CanCreateWorktree(parent.ID, ""); err != nil || ok {
		t.Fatalf("folder of repositories offered worktrees: %v %v", ok, err)
	}
	repository := repositoryFixture(t, s)
	subfolder := filepath.Join(repository.Repositories[0].Directory, "nested")
	writeFixture(t, filepath.Join(subfolder, "keep.txt"), "kept\n")
	state, err := s.CreateWorkspace("Nested", subfolder, "")
	if err != nil {
		t.Fatal(err)
	}
	nested := state.Workspaces[len(state.Workspaces)-1]
	for _, p := range []*Workspace{repository, nested} {
		if ok, err := s.CanCreateWorktree(p.ID, ""); err != nil || !ok {
			t.Fatalf("repository folder %s did not offer worktrees: %v %v", p.Repositories[0].Directory, ok, err)
		}
	}
	if _, err := s.CanCreateWorktree("missing", ""); err == nil {
		t.Fatal("missing workspace did not fail")
	}
}

// localMainFixture clones a fresh origin into the workspace, then adds a commit to origin that
// the workspace's local main does not have yet.
func localMainFixture(t *testing.T, s *Store) (*Workspace, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	commit := []string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m"}
	origin, upstream := filepath.Join(t.TempDir(), "origin.git"), filepath.Join(t.TempDir(), "upstream")
	gitWorktreeFixture(t, t.TempDir(), "init", "--bare", "-b", "main", origin)
	gitWorktreeFixture(t, t.TempDir(), "clone", "--quiet", origin, upstream)
	gitWorktreeFixture(t, upstream, append(commit, "First")...)
	gitWorktreeFixture(t, upstream, "push", "--quiet", "origin", "main")
	p := workspaceFixture(t, s)
	if err := os.Remove(p.Repositories[0].Directory); err != nil {
		t.Fatal(err)
	}
	gitWorktreeFixture(t, t.TempDir(), "clone", "--quiet", origin, p.Repositories[0].Directory)
	gitWorktreeFixture(t, upstream, append(commit, "Second")...)
	gitWorktreeFixture(t, upstream, "push", "--quiet", "origin", "main")
	return p, gitWorktreeFixture(t, upstream, "rev-parse", "HEAD")
}

// Keep Local Main Up to Date fast-forwards only when nothing local would be lost.
func TestUpdateLocalMain(t *testing.T) {
	commit := []string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m"}
	for _, kind := range []string{"checked-out", "not-checked-out", "local-commits", "uncommitted", "no-remote"} {
		t.Run(kind, func(t *testing.T) {
			p, latest := localMainFixture(t, fixtureStore(t))
			before := gitWorktreeFixture(t, p.Repositories[0].Directory, "rev-parse", "main")
			switch kind {
			case "not-checked-out":
				gitWorktreeFixture(t, p.Repositories[0].Directory, "switch", "--quiet", "-c", "feature")
			case "local-commits":
				gitWorktreeFixture(t, p.Repositories[0].Directory, append(commit, "Local")...)
				before = gitWorktreeFixture(t, p.Repositories[0].Directory, "rev-parse", "main")
			case "uncommitted":
				if err := os.WriteFile(filepath.Join(p.Repositories[0].Directory, "tracked.txt"), []byte("committed"), 0600); err != nil {
					t.Fatal(err)
				}
				gitWorktreeFixture(t, p.Repositories[0].Directory, "add", ".")
			case "no-remote":
				gitWorktreeFixture(t, p.Repositories[0].Directory, "remote", "remove", "origin")
			}
			_, err := updateLocalMain(p.Repositories[0].Directory)
			after := gitWorktreeFixture(t, p.Repositories[0].Directory, "rev-parse", "main")
			if kind == "checked-out" || kind == "not-checked-out" {
				if err != nil || after != latest {
					t.Fatalf("local main was not fast-forwarded: %v", err)
				}
				return
			}
			if err == nil || after != before {
				t.Fatalf("unsafe update was not skipped: %v", err)
			}
		})
	}
}

// Creating a worktree session tells the user when local main is behind, unless they dismissed
// the notice or keep local main up to date.
func TestCreateSessionLocalMainBehind(t *testing.T) {
	s := fixtureStore(t)
	var notices []LocalMainBehind
	s.emit = func(name string, value any) {
		if name == "local-main-behind" {
			notices = append(notices, value.(LocalMainBehind))
		}
	}
	p, latest := localMainFixture(t, s)
	gitWorktreeFixture(t, p.Repositories[0].Directory, "fetch", "--quiet", "origin")
	if _, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if len(notices) != 1 || notices[0] != (LocalMainBehind{p.ID, p.Repositories[0].ID, "main", 1}) {
		t.Fatalf("unexpected notices: %+v", notices)
	}
	if _, err := s.DismissLocalMainNotice(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil || len(notices) != 1 {
		t.Fatalf("dismissed notice shown again: %v %+v", err, notices)
	}
	state, err := s.KeepLocalMainUpToDate(p.ID, "")
	if err != nil || !state.Preferences.KeepLocalMainUpdated || gitWorktreeFixture(t, p.Repositories[0].Directory, "rev-parse", "main") != latest {
		t.Fatalf("Keep Up to Date did not turn the preference on and update main: %v", err)
	}
	// A failed fetch never blocks creating the session.
	gitWorktreeFixture(t, p.Repositories[0].Directory, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	if _, err = s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", ""); err != nil || len(notices) != 1 {
		t.Fatalf("session creation failed with an unreachable origin: %v %+v", err, notices)
	}
}
