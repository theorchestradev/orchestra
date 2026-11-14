package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateDoc(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	directory := p.Repositories[0].Directory
	writeFixture(t, filepath.Join(directory, "docs", "editor-rfc.md"), "existing\n")
	state, err := s.CreateDoc(p.ID, "", "claude", "Editor RFC", "A tiny text editor", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	if sess.Doc != "docs/editor-rfc-2.md" || sess.WorktreeDirectory != "" {
		t.Fatalf("doc %q in worktree %q", sess.Doc, sess.WorktreeDirectory)
	}
	if !strings.Contains(sess.InitialPrompt, "docs/editor-rfc-2.md") || !strings.HasSuffix(sess.InitialPrompt, "A tiny text editor") {
		t.Fatalf("prompt %q", sess.InitialPrompt)
	}
	if content, err := os.ReadFile(filepath.Join(directory, sess.Doc)); err != nil || string(content) != "# Editor RFC\n" {
		t.Fatalf("doc %q: %v", content, err)
	}
	if content, _ := os.ReadFile(filepath.Join(directory, "docs", "editor-rfc.md")); string(content) != "existing\n" {
		t.Fatalf("replaced an existing file: %q", content)
	}
	if _, err := s.CreateDoc(p.ID, "", "claude", "  ", "", ""); err == nil {
		t.Fatal("a document without a name was created")
	}
	if _, err := s.CreateDoc(p.ID, "", terminalAgent, "Shell", "", ""); err == nil {
		t.Fatal("a terminal document was created")
	}
}

func TestWriteDoc(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	state, err := s.CreateDoc(p.ID, "", "claude", "Notes", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	path := filepath.Join(p.Repositories[0].Directory, sess.Doc)
	if err = s.WriteDoc(sess.ID, "# Notes\n\nHello\n", "# Notes\n"); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(path); string(content) != "# Notes\n\nHello\n" {
		t.Fatalf("saved %q", content)
	}
	// The agent wrote meanwhile: the stale edit is refused and the agent's text stays.
	writeFixture(t, path, "# Notes\n\nFrom the agent\n")
	if err = s.WriteDoc(sess.ID, "# Notes\n\nMine\n", "# Notes\n\nHello\n"); err == nil {
		t.Fatal("overwrote a document that changed")
	}
	if content, _ := os.ReadFile(path); string(content) != "# Notes\n\nFrom the agent\n" {
		t.Fatalf("lost the agent's change: %q", content)
	}
	if err = s.WriteDoc(sess.ID, strings.Repeat("a", maxDocSize+1), "# Notes\n\nFrom the agent\n"); err == nil {
		t.Fatal("saved a document over the size limit")
	}
	other := sessionFixture(t, s, p, "terminal")
	if err = s.WriteDoc(other.ID, "x", ""); err == nil {
		t.Fatal("wrote through a session without a document")
	}
}

func TestDocSplitStaysInRange(t *testing.T) {
	if p := normalizeGeneralPreferences(Preferences{}); p.DocSplit != defaultDocSplit {
		t.Fatalf("default %v", p.DocSplit)
	}
	if p := normalizeGeneralPreferences(Preferences{DocSplit: 0.95}); p.DocSplit != maxDocSplit {
		t.Fatalf("clamped %v", p.DocSplit)
	}
}
