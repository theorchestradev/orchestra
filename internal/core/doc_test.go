//go:build !windows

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
	writeFixture(t, filepath.Join(directory, "orchestra-outputs", "docs", "editor-rfc.md"), "existing\n")
	state, err := s.CreateDoc(p.ID, "", "claude", "Editor RFC", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	if sess.InterfaceMode != "chat" {
		t.Fatalf("interface mode %q", sess.InterfaceMode)
	}
	if sess.Doc != "orchestra-outputs/docs/editor-rfc-2.md" || sess.WorktreeDirectory != "" {
		t.Fatalf("doc %q in worktree %q", sess.Doc, sess.WorktreeDirectory)
	}
	if sess.InitialPrompt != "" {
		t.Fatalf("prompt %q", sess.InitialPrompt)
	}
	if content, err := os.ReadFile(filepath.Join(directory, sess.Doc)); err != nil || string(content) != "# Editor RFC\n" {
		t.Fatalf("doc %q: %v", content, err)
	}
	if content, _ := os.ReadFile(filepath.Join(directory, "orchestra-outputs", "docs", "editor-rfc.md")); string(content) != "existing\n" {
		t.Fatalf("replaced an existing file: %q", content)
	}
	if _, err := s.CreateDoc(p.ID, "", "claude", "  ", ""); err == nil {
		t.Fatal("a document without a name was created")
	}
	if _, err := s.CreateDoc(p.ID, "", terminalAgent, "Shell", ""); err == nil {
		t.Fatal("a terminal document was created")
	}
}

func TestWriteDoc(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	state, err := s.CreateDoc(p.ID, "", "claude", "Notes", "")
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

func TestDocContent(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	state, err := s.CreateDoc(p.ID, "", "claude", "Editor RFC", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	if file, content, err := s.DocContent(sess.ID); err != nil || file != "editor-rfc.md" || content != "# Editor RFC\n" {
		t.Fatalf("file %q content %q: %v", file, content, err)
	}
	state, err = s.CreateSession(p.ID, "", "claude", "Plain", "", false, nil, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions = state.Workspaces[len(state.Workspaces)-1].Sessions
	if _, _, err := s.DocContent(sessions[len(sessions)-1].ID); err == nil {
		t.Fatal("a session that is not a document was downloaded")
	}
}

// The contract reaches every agent: as system instructions where the CLI takes them, as the first
// message otherwise, and agents with neither cannot write decks or documents.
func TestOutputContract(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	created := func(state State) *Session {
		sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
		return sessions[len(sessions)-1]
	}
	for agent, flag := range map[string]string{
		"claude": " --append-system-prompt ", "pi": " --append-system-prompt ", "droid": " --append-system-prompt ",
		"omp": " --append-system-prompt ", "grok": " --rules ", "codex": " -c 'developer_instructions=",
	} {
		state, err := s.CreateDoc(p.ID, "", agent, "Notes "+agent, "")
		if err != nil {
			t.Fatal(agent, err)
		}
		sess := created(state)
		if sess.InitialPrompt != "" {
			t.Fatalf("%s got the contract as a message", agent)
		}
		for _, resumed := range []bool{false, true} {
			sess.HasLaunched, sess.AgentSessionID = resumed, "resume-id"
			command, err := launchCommand(sess, "/tmp/extensions")
			if err != nil || !strings.Contains(command, flag) || !strings.Contains(command, sess.Doc) {
				t.Fatalf("%s (resumed %v): %s %v", agent, resumed, command, err)
			}
		}
	}
	state, err := s.CreateDeck(p.ID, "", "codex", "Codex Talk", "")
	if err != nil {
		t.Fatal(err)
	}
	sess := created(state)
	sess.InterfaceMode = "chat"
	if command, err := launchCommand(sess, "/tmp/extensions"); err != nil || !strings.Contains(command, "app-server") || !strings.Contains(command, "developer_instructions=") {
		t.Fatalf("codex chat: %s %v", command, err)
	}
	state, err = s.CreateDeck(p.ID, "", "vibe", "Vibe Talk", "")
	if err != nil {
		t.Fatal(err)
	}
	if sess := created(state); sess.InitialPrompt != deckContract(sess.Deck) {
		t.Fatalf("vibe prompt %q", sess.InitialPrompt)
	}
	for _, agent := range []string{"amp", "aider", "kimi"} {
		if _, err := s.CreateDoc(p.ID, "", agent, "Notes", ""); err == nil {
			t.Fatalf("%s cannot receive the contract but wrote a document", agent)
		}
	}
}

func TestCodexInstructionsStayOneTOMLString(t *testing.T) {
	flag := codexInstructions("Line \"one\"\nback\\slash\ttab")
	want := " -c " + shellQuote(`developer_instructions="Line \"one\"\nback\\slash\ttab"`)
	if flag != want {
		t.Fatalf("got %s want %s", flag, want)
	}
}
