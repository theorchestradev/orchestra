//go:build !windows

package core

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionWorktreeReassociation(t *testing.T) {
	fakeAgent(t, "printf fixture-conversation > \"$ORCHESTRA_AGENT_ID_FILE\"\nprintf 'cwd=%s\\r\\n' \"$(pwd -P)\"\nwhile IFS= read -r line; do printf 'received: %s\\r\\n' \"$line\"; done\n")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	root := p.Repositories[0].Directory
	git := func(dir string, args ...string) string {
		return gitWorktreeFixture(t, dir, append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid"}, args...)...)
	}
	git(root, "init", "-b", "main")
	git(root, "commit", "--allow-empty", "-m", "Original")
	first, second := sessionFixture(t, s, p, "claude"), sessionFixture(t, s, p, "codex")
	if len(s.Snapshot().Workspaces[0].Sessions[0].SharedDirectory) != 1 {
		t.Fatal("creation did not detect sharing")
	}
	target := filepath.Join(t.TempDir(), "other worktree")
	git(root, "worktree", "add", "-b", "feature", target)
	alias := filepath.Join(filepath.Dir(target), "alias")
	if err := os.Symlink(target, alias); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"committed.txt", "untracked.txt"} {
		if err := os.WriteFile(filepath.Join(target, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(target, "add", "committed.txt")
	git(target, "commit", "-m", "Local work")
	foreign := t.TempDir()
	git(foreign, "init", "-b", "unrelated")
	if _, err := s.StartSession(first.ID, false, 80, 24); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return sessionState(s, first.ID).AgentSessionID == "fixture-conversation" })
	s.mu.Lock()
	terminal := s.terminals[first.ID]
	env, err := s.collaboration.environmentLocked(first.ID)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
	t.Chdir(filepath.Dir(target))
	cli := func(args ...string) (string, error) {
		if binary := os.Getenv("ORCHESTRA_TEST_CLI_BINARY"); binary != "" {
			output, err := exec.Command(binary, append([]string{"--orchestra-cli"}, args...)...).CombinedOutput()
			return strings.TrimSpace(string(output)), err
		}
		var out bytes.Buffer
		err := runCLI(args, &out)
		if err != nil {
			return err.Error(), err
		}
		return out.String(), nil
	}
	for _, path := range []string{foreign, filepath.Join(target, "missing"), filepath.Dir(target)} {
		if _, err := cli("session", "set-worktree", first.ID, "--path", path); err == nil {
			t.Fatalf("accepted invalid path %q", path)
		}
	}
	if s.Snapshot().Workspaces[0].Sessions[0].DirectoryRevision != 0 {
		t.Fatal("validation failure changed state")
	}
	// Requests race through the same authenticated broker. Exactly one claimant wins.
	type attempt struct {
		id  string
		out string
		err error
	}
	results := make(chan attempt, 2)
	for i, session := range []*Session{first, second} {
		go func(id, path string) {
			out, err := cli("session", "set-worktree", id, "--path", path)
			results <- attempt{id, out, err}
		}(session.ID, []string{filepath.Base(target), alias}[i])
	}
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	if winner.err != nil || loser.err == nil || !strings.Contains(loser.out, winner.id) {
		t.Fatalf("unexpected concurrent results: %+v / %+v", winner, loser)
	}
	path := directoryIdentity(target)
	var result map[string]any
	if err := json.Unmarshal([]byte(winner.out), &result); err != nil || result["directory"] != path {
		t.Fatalf("canonical result: %s (%v)", winner.out, err)
	}
	diff, err := s.SessionDiff(winner.id)
	if err != nil || len(diff.Files) != 2 || diff.Directory != path {
		t.Fatalf("target changes: %+v (%v)", diff, err)
	}
	files, err := s.SessionFiles(winner.id, "committed.txt")
	if err != nil || files.Content != "committed.txt" {
		t.Fatalf("target file: %+v (%v)", files, err)
	}
	if out, err := cli("session", "set-worktree", loser.id, "--path", alias, "--force"); err != nil {
		t.Fatalf("force: %s", out)
	}
	if out, err := cli("session", "set-worktree", winner.id, "--path", alias); err != nil {
		t.Fatalf("idempotent shared association: %s", out)
	}
	for _, sess := range s.Snapshot().Workspaces[0].Sessions {
		if len(sess.SharedDirectory) != 1 || sess.DirectoryRevision != 1 || sess.WorktreeDirectory != "" {
			t.Fatalf("sharing or ownership: %+v", sess)
		}
	}
	s.mu.Lock()
	sameProcess := s.terminals[first.ID] == terminal
	s.mu.Unlock()
	if !sameProcess || sessionState(s, first.ID).AgentSessionID != "fixture-conversation" ||
		!strings.Contains(terminalText(s, first.ID), "cwd="+directoryIdentity(root)) ||
		strings.Contains(terminalText(s, first.ID), "received:") {
		t.Fatal("reassociation changed the running process or conversation")
	}

	var listed []map[string]string
	out, err := cli("session", "list")
	if err != nil || json.Unmarshal([]byte(out), &listed) != nil || len(listed) != 2 ||
		listed[0]["branch"] != "feature" || listed[0]["directory"] != path {
		t.Fatalf("list: %s (%v)", out, err)
	}
	restored, err := NewStore(s.path, s.executable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer shutdownAndWait(t, restored)
	for _, sess := range restored.Snapshot().Workspaces[0].Sessions {
		if sess.AdoptedDirectory != path || len(sess.SharedDirectory) != 1 {
			t.Fatalf("lost saved association: %+v", sess)
		}
	}
	stop := func() {
		s.mu.Lock()
		process := s.terminals[first.ID]
		process.terminate()
		s.mu.Unlock()
		select {
		case <-process.done:
		case <-time.After(5 * time.Second):
			t.Fatal("fixture session did not stop")
		}
	}
	stop()
	if _, err := s.StartSession(first.ID, false, 80, 24); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return strings.Contains(terminalText(s, first.ID), "cwd="+path) })
	stop()
	moved := target + "-temporarily-moved"
	if err := os.Rename(target, moved); err != nil {
		t.Fatal(err)
	}
	_, startErr := s.StartSession(first.ID, true, 80, 24)
	if err := os.Rename(moved, target); err != nil {
		t.Fatal(err)
	}
	if startErr == nil || !strings.Contains(startErr.Error(), "worktree is no longer available") ||
		sessionState(s, first.ID).AgentSessionID != "fixture-conversation" {
		t.Fatalf("missing adopted directory should preserve the conversation and refuse startup: %v", startErr)
	}

	if out, err := cli("session", "set-worktree", loser.id, "--path", root); err != nil {
		t.Fatalf("primary worktree: %s", out)
	}
	if _, err := s.CloseSession(winner.id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "committed.txt")); err != nil {
		t.Fatalf("adopted worktree was deleted: %v", err)
	}
	if len(s.Snapshot().Workspaces[0].Sessions[0].SharedDirectory) != 0 {
		t.Fatal("badge survived the end of sharing")
	}
}

func TestCloseSessionProtectsOwnedCheckoutAdoptedByPeer(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	root := p.Repositories[0].Directory
	gitWorktreeFixture(t, root, "init", "-b", "main")
	gitWorktreeFixture(t, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "Original")
	state, err := s.CreateSession(p.ID, "", "claude", "", "", true, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	owner := state.Workspaces[0].Sessions[0]
	peer := sessionFixture(t, s, p, "codex")
	s.mu.Lock()
	_, adoptErr := s.setSessionWorktreeLocked(owner.ID, root, true)
	_, shareErr := s.setSessionWorktreeLocked(peer.ID, owner.WorktreeDirectory, false)
	s.mu.Unlock()
	if adoptErr != nil || shareErr != nil {
		t.Fatalf("reassociation: %v / %v", adoptErr, shareErr)
	}
	if !sessionState(s, owner.ID).OwnedWorktreeShared {
		t.Fatal("the owned checkout is shared even after its owner reassociates")
	}
	if _, err := s.CloseSession(owner.ID, true); err == nil {
		t.Fatal("shared owned checkout was eligible for removal")
	}
	if _, err := s.CloseSession(peer.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(owner.WorktreeDirectory); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloseSession(owner.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(owner.WorktreeDirectory); !os.IsNotExist(err) {
		t.Fatalf("owned checkout survived explicit removal: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("adopted primary checkout was removed: %v", err)
	}
}
