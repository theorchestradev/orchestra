//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"testing"
)

// A fake Pi answers get_state and get_messages, and never contacts an agent service.
func TestPiChatLoadsHistoryAfterCLI(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "pi")
	dir := t.TempDir()
	files := map[string]string{
		"shell": "#!/bin/sh\nwhile [ \"$#\" -gt 0 ]; do\n if [ \"$1\" = \"-c\" ]; then shift; exec /bin/sh -c \"$1\"; fi\n shift\ndone\n",
		"pi": `#!/bin/sh
session_id="$2"
while IFS= read -r line; do
case "$line" in
*orchestra-init*) printf '{"type":"response","id":"orchestra-init","command":"get_state","success":true,"data":{"sessionId":"%s"}}\n' "$session_id" ;;
*orchestra-history*) printf '%s\n' '{"type":"response","id":"orchestra-history","command":"get_messages","success":true,"data":{"messages":[{"role":"user","content":"From the CLI"},{"role":"assistant","content":[{"type":"text","text":"CLI reply"}]}]}}' ;;
esac
done
`,
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SHELL", filepath.Join(dir, "shell"))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	s.mu.Lock()
	_, stored, _ := s.sessionLocked(sess.ID)
	stored.HasLaunched = true
	stored.AgentSessionID = sess.ID
	s.mu.Unlock()
	if _, err := s.SetSessionMode(sess.ID, "chat"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartSession(sess.ID, false, 100, 32); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { out, _ := s.ChatSnapshot(sess.ID); return out.Ready })
	out, _ := s.ChatSnapshot(sess.ID)
	if len(out.Messages) != 2 || out.Messages[0].Text != "From the CLI" || out.Messages[1].Text != "CLI reply" {
		t.Fatalf("history after CLI: %+v", out.Messages)
	}
	if _, err := s.StopSession(sess.ID); err != nil {
		t.Fatal(err)
	}
}

// Switching a launched conversation from CLI to Chat rebuilds the chat from the transcript.
func TestSwitchToChatLoadsClaudeHistory(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	writeClaudeTranscript(t, config, `{"type":"user","uuid":"u1","message":{"role":"user","content":"From the CLI"}}`)
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "claude")
	s.mu.Lock()
	_, stored, _ := s.sessionLocked(sess.ID)
	stored.HasLaunched = true
	stored.AgentSessionID = historyFixtureID
	// An earlier Chat run rebuilt the same transcript record, so the IDs match.
	stored.ChatMessages = []ChatMessage{{ID: "u1", Role: "user", Text: "From the CLI", Status: "submitted"}}
	var events []ChatSnapshot
	s.emit = func(name string, value any) {
		if name == "chat" {
			events = append(events, value.(ChatSnapshot))
		}
	}
	s.mu.Unlock()
	if _, err := s.SetSessionMode(sess.ID, "chat"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	if !stored.ChatHistoryPending {
		s.mu.Unlock()
		t.Fatal("switching to Chat did not ask for the history")
	}
	s.loadClaudeChatHistoryLocked(stored)
	pending := stored.ChatHistoryPending
	s.mu.Unlock()
	snapshot, _ := s.ChatSnapshot(sess.ID)
	if pending || len(snapshot.Messages) != 1 || snapshot.Messages[0].Text != "From the CLI" {
		t.Fatalf("history not loaded: pending %v, %+v", pending, snapshot.Messages)
	}
	// An open view applies the event, so it must carry the rebuilt records, not only drop
	// the ones it showed.
	if len(events) != 1 || len(events[0].Dropped) != 0 || len(events[0].Messages) != 1 || events[0].Messages[0].Text != "From the CLI" {
		t.Fatalf("history event: %+v", events)
	}
	if _, err := s.SetSessionMode(sess.ID, "cli"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if stored.ChatHistoryPending {
		t.Fatal("CLI kept the pending history")
	}
}
