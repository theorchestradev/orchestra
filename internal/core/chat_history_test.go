package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const historyFixtureID = "4f1c2b7e-1a2b-4c3d-8e9f-0a1b2c3d4e5f"

func writeClaudeTranscript(t *testing.T, configDir string, lines ...string) {
	t.Helper()
	dir := filepath.Join(configDir, "projects", "-tmp-project")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := ""
	for _, line := range lines {
		data += line + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, historyFixtureID+".jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeTranscriptMessages(t *testing.T) {
	config := t.TempDir()
	writeClaudeTranscript(t, config,
		`{"type":"permission-mode","permissionMode":"auto"}`,
		`{"type":"user","uuid":"u1","message":{"role":"user","content":"Read the README"}}`,
		`{"type":"user","uuid":"meta","isMeta":true,"message":{"role":"user","content":"Caveat"}}`,
		`{"type":"user","uuid":"cmd","message":{"role":"user","content":"<command-name>/model</command-name>"}}`,
		`{"type":"assistant","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"thinking","thinking":"hmm"}]}}`,
		`{"type":"assistant","uuid":"a2","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"tool1","name":"Read","input":{"file_path":"README.md"}}]}}`,
		`{"type":"user","uuid":"r1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool1","content":"file content"}]}}`,
		`{"type":"assistant","uuid":"side","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"subagent"}]}}`,
		`{"type":"assistant","uuid":"a3","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"It says hello."}]}}`,
		`not json`,
	)
	messages, err := claudeTranscriptMessages(config, historyFixtureID)
	if err != nil {
		t.Fatal(err)
	}
	want := []ChatMessage{
		{ID: "u1", Role: "user", Text: "Read the README", Status: "submitted"},
		{ID: "tool-tool1", Role: "tool", Title: "Read", Text: "{\n  \"file_path\": \"README.md\"\n}\n\nfile content", Status: "complete"},
		{ID: "a3-0", Role: "assistant", Text: "It says hello.", Status: "complete"},
	}
	got, _ := json.Marshal(messages)
	expected, _ := json.Marshal(want)
	if string(got) != string(expected) {
		t.Fatalf("messages:\n%s\nwant:\n%s", got, expected)
	}
	if _, err := claudeTranscriptMessages(config, "../escape"); err == nil {
		t.Fatal("accepted a conversation ID that is not a UUID")
	}
}

func TestCodexTurnMessages(t *testing.T) {
	var result struct {
		Thread struct {
			Turns []struct{ Items []codexItem }
		}
	}
	raw := `{"thread":{"id":"thread","turns":[{"id":"turn1","items":[
		{"type":"userMessage","id":"i1","content":[{"type":"text","text":"List files"},{"type":"image","url":"x"}]},
		{"type":"reasoning","id":"i2","summary":[]},
		{"type":"commandExecution","id":"i3","command":"ls","cwd":"/tmp","status":"completed","aggregatedOutput":"a.txt"},
		{"type":"agentMessage","id":"i4","text":"One file."}]}]}}`
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(codexTurnMessages(result.Thread.Turns))
	expected, _ := json.Marshal([]ChatMessage{
		{ID: "i1", Role: "user", Text: "List files", Status: "submitted"},
		{ID: "tool-i3", Role: "tool", Title: "Command", Text: "ls\nWorking directory: /tmp\n\na.txt", Status: "complete"},
		{ID: "i4", Role: "assistant", Text: "One file.", Status: "complete"},
	})
	if string(got) != string(expected) {
		t.Fatalf("messages:\n%s\nwant:\n%s", got, expected)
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
	stored.ChatMessages = []ChatMessage{{ID: "old", Role: "user", Text: "Earlier chat", Status: "submitted"}}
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
	if _, err := s.SetSessionMode(sess.ID, "cli"); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if stored.ChatHistoryPending {
		t.Fatal("CLI kept the pending history")
	}
}

func TestPiHistory(t *testing.T) {
	raw := json.RawMessage(`[
		{"role":"system","content":"You are Pi"},
		{"role":"user","content":"Read it","timestamp":1},
		{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"},{"type":"toolCall","id":"c1","name":"read","arguments":{"path":"a"}}]},
		{"role":"toolResult","toolCallId":"c1","toolName":"read","content":[{"type":"text","text":"body"}],"isError":true},
		{"role":"assistant","content":[{"type":"text","text":"Done."}]}]`)
	messages := piHistory(raw)
	if len(messages) != 3 || messages[0].Text != "Read it" || messages[1].ID != "tool-c1" ||
		messages[1].Status != "error" || messages[1].Text != "{\n  \"path\": \"a\"\n}\n\nbody" || messages[2].Text != "Done." {
		t.Fatalf("messages: %+v", messages)
	}
}

func TestACPHistoryJoinsChunksAndTools(t *testing.T) {
	var messages []ChatMessage
	for _, update := range []string{
		`{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"Hi"}}`,
		`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hmm"}}`,
		`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hel"}}`,
		`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"lo"}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"t1","title":"Read","status":"pending","rawInput":{"path":"a"}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"t1","status":"completed"}`,
		`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Bye"}}`,
	} {
		messages = acpHistory(messages, json.RawMessage(update))
	}
	if len(messages) != 4 || messages[0].Text != "Hi" || messages[1].Text != "Hello" ||
		messages[2].ID != "tool-t1" || messages[2].Status != "complete" || messages[3].Text != "Bye" {
		t.Fatalf("messages: %+v", messages)
	}
}
