//go:build !windows

package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatDiagnosticStripsTerminalFormatting(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "codex")
	terminal := &TerminalSession{chat: &chatRuntime{}}
	s.terminals[sess.ID] = terminal
	t.Cleanup(func() { delete(s.terminals, sess.ID) })
	s.chatDiagnostic(sess.ID, terminal, []byte("\x1b[31mDeprecated configuration\x1b[0m\n"))
	snapshot, err := s.ChatSnapshot(sess.ID)
	if err != nil || len(snapshot.Messages) != 1 || snapshot.Messages[0].Text != "Deprecated configuration\n" {
		t.Fatalf("unexpected diagnostic: %+v, %v", snapshot, err)
	}
	if terminal.chat.startupError != "Deprecated configuration\n" {
		t.Fatalf("startup error contains terminal formatting: %q", terminal.chat.startupError)
	}
}

// Fake CLIs speak both protocols and never contact an agent service or read credentials.
func TestChatStructuredSessions(t *testing.T) {
	for _, agent := range []string{"claude", "pi"} {
		t.Run(agent, func(t *testing.T) {
			s := fixtureStore(t)
			p := workspaceFixture(t, s)
			sess := sessionFixture(t, s, p, agent)
			dir := t.TempDir()
			shell := filepath.Join(dir, "shell")
			script := `#!/bin/sh
while [ "$#" -gt 0 ]; do
 if [ "$1" = "-c" ]; then shift; exec /bin/sh -c "$1"; fi
 shift
done
`
			if err := os.WriteFile(shell, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SHELL", shell)
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			executable := filepath.Join(dir, agent)
			script = `#!/bin/sh
session_id="$2"
printf '%s\n' '{"type":"agent_start"}' >&2
while IFS= read -r line; do
case "$line" in
*orchestra-init*)
 if [ "$ORCHESTRA_AGENT_KIND" = pi ]; then
 printf '{"type":"response","id":"orchestra-init","command":"get_state","success":true,"data":{"sessionId":"%s"}}\n' "$session_id"
 else
 printf '%s\n' '{"type":"control_response","response":{"subtype":"success","request_id":"orchestra-init","response":{}}}'
 fi
 ;;
*interrupt*|*abort*)
 if [ "$ORCHESTRA_AGENT_KIND" = pi ]; then printf '%s\n' '{"type":"agent_settled","aborted":true}'; else printf '%s\n' '{"type":"result","subtype":"success","is_error":false}'; fi
 ;;
*control_response*|*extension_ui_response*)
 if [ "$ORCHESTRA_AGENT_KIND" = pi ]; then printf '%s\n' '{"type":"agent_settled"}'; else printf '%s\n' '{"type":"result","subtype":"success","is_error":false}'; fi
 ;;
*Fail*)
 if [ "$ORCHESTRA_AGENT_KIND" = pi ]; then
 printf '%s\n' '{"type":"response","command":"prompt","success":false,"error":"Fixture error"}'
 else
 printf '%s\n' '{"type":"result","is_error":true,"errors":["Fixture error"]}'
 fi
 ;;
*Hello*)
 if [ "$ORCHESTRA_AGENT_KIND" = pi ]; then
 printf '%s\n' '{"type":"agent_start"}' '{"type":"message_start","message":{"role":"assistant","content":[]}}'
 printf '%s' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"Hi '
 printf '%s\n' 'there"}}' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"Hi there"}]}}'
 printf '%s\n' '{"type":"tool_execution_start","toolCallId":"tool1","toolName":"read","args":{"path":"README.md"}}' '{"type":"tool_execution_end","toolCallId":"tool1","result":{"content":[{"type":"text","text":"file content"}]},"isError":false}'
 printf '%s\n' '{"type":"extension_ui_request","id":"permission1","method":"confirm","title":"Continue?","message":"Read another file?"}'
 else
 printf '%s\n' '{"type":"stream_event","event":{"type":"message_start","message":{"id":"message1"}}}' '{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}}' '{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}' '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hi "}}}' '{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"there"}}}' '{"type":"assistant","message":{"id":"message1","content":[{"type":"text","text":"Hi there"}]}}' '{"type":"assistant","message":{"id":"message1","content":[{"type":"tool_use","id":"tool1","name":"Read","input":{"file_path":"README.md"}}]}}'
 printf '%s\n' '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tool1","content":"file content"}]}}' '{"type":"control_request","request_id":"permission1","request":{"subtype":"can_use_tool","tool_name":"Read","input":{"file_path":"README.md"}}}'
 fi
 ;;
esac
done
`
			if err := os.WriteFile(executable, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SetSessionMode(sess.ID, "chat"); err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			s.state.Preferences.KeepSessionsRunning = true
			s.mu.Unlock()
			if _, err := s.StartSession(sess.ID, false, 100, 32); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool { snap, _ := s.ChatSnapshot(sess.ID); return snap.Ready })
			if err := s.WriteTerminal(sess.ID, "unframed input"); err == nil {
				t.Fatal("chat accepted raw terminal input")
			}
			if _, err := s.SetSessionMode(sess.ID, "cli"); err == nil {
				t.Fatal("changed running transport")
			}
			if err := s.SendChat(sess.ID, "Hello\nworld"); err != nil {
				t.Fatal(err)
			}
			pendingID := func() string {
				snap, _ := s.ChatSnapshot(sess.ID)
				for _, m := range snap.Messages {
					if m.Status == "pending" {
						return m.ID
					}
				}
				return ""
			}
			waitUntil(t, func() bool { return pendingID() != "" })
			snap, _ := s.ChatSnapshot(sess.ID)
			assistants := 0
			for _, m := range snap.Messages {
				if m.Role == "assistant" {
					assistants++
					if m.Text != "Hi there" {
						t.Fatalf("bad stream: %#v", m)
					}
				}
				if m.Role == "tool" && (!strings.Contains(m.Text, "file content") || m.Status != "complete") {
					t.Fatalf("bad tool: %#v", m)
				}
			}
			if assistants != 1 || !snap.Busy {
				t.Fatalf("bad chat: %#v", snap)
			}
			if err := s.RespondChat(sess.ID, "missing", "", true, false); err == nil {
				t.Fatal("accepted invented request")
			}
			firstRequest := pendingID()
			if err := s.RespondChat(sess.ID, firstRequest, "", false, false); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool { snap, _ := s.ChatSnapshot(sess.ID); return !snap.Busy })
			if err := s.RespondChat(sess.ID, firstRequest, "", true, false); err == nil {
				t.Fatal("accepted repeated permission")
			}
			// A prompt with no fake response stays active until explicitly interrupted.
			if err := s.SendChat(sess.ID, "Keep working"); err != nil {
				t.Fatal(err)
			}
			if err := s.InterruptChat(sess.ID); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool { snap, _ := s.ChatSnapshot(sess.ID); return !snap.Busy })
			if err := s.SendChat(sess.ID, "Fail"); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool {
				snap, _ := s.ChatSnapshot(sess.ID)
				return !snap.Busy && snap.Messages[len(snap.Messages)-1].Text == "Fixture error"
			})
			// Termination and reload preserve the display, but never re-issue permission controls.
			if err := s.SendChat(sess.ID, "Hello again"); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool {
				snap, _ := s.ChatSnapshot(sess.ID)
				return snap.Messages[len(snap.Messages)-1].Status == "pending"
			})
			if err := s.RespondChat(sess.ID, firstRequest, "", true, false); err == nil {
				t.Fatal("stale approval accepted for another request with the same provider ID")
			}
			if err := s.RespondChat(sess.ID, pendingID(), "", true, false); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool { snap, _ := s.ChatSnapshot(sess.ID); return !snap.Busy })
			peer := sessionFixture(t, s, p, "codex")
			request, err := s.SendRequest(peer.ID, sess.ID, "Fail via Inbox")
			if err != nil || request.Runs[0].Status != "queued" {
				t.Fatalf("Inbox delivered without permission: %+v %v", request.Runs, err)
			}
			if _, err := s.ExecuteRequest(request.Runs[0].ID); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool { snap, _ := s.ChatSnapshot(sess.ID); return !snap.Busy })
			s.mu.Lock()
			_, err = s.collaboration.replyLocked(request.Runs[0].ID, sess.ID, "Fixture reply")
			s.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			s.SetChatDraft(sess.ID, true)
			prefs := s.Snapshot().Preferences
			prefs.DeliverRequests = true
			if _, err := s.SetPreferences(prefs); err != nil {
				t.Fatal(err)
			}
			request, err = s.SendRequest(peer.ID, sess.ID, "Fail after draft")
			if err != nil || request.Runs[1].Status != "queued" {
				t.Fatalf("Inbox delivered over a draft: %+v %v", request.Runs, err)
			}
			s.SetChatDraft(sess.ID, false)
			waitUntil(t, func() bool { return s.Snapshot().Runs[1].Status == "running" })
			waitUntil(t, func() bool { snap, _ := s.ChatSnapshot(sess.ID); return !snap.Busy })
			if err := s.SendChat(sess.ID, "Hello before quit"); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool {
				snap, _ := s.ChatSnapshot(sess.ID)
				return snap.Messages[len(snap.Messages)-1].Status == "pending"
			})
			shutdownAndWait(t, s)
			state := s.Snapshot()
			if state.Workspaces[0].Sessions[0].Running {
				t.Fatal("chat should stop on quit")
			}
			exe, _ := os.Executable()
			reopened, err := NewStore(s.path, exe, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { shutdownAndWait(t, reopened) })
			recovered, err := reopened.ChatSnapshot(sess.ID)
			if err != nil || recovered.Messages[len(recovered.Messages)-1].Status != "interrupted" {
				t.Fatalf("display recovery failed: %#v %v", recovered, err)
			}
			if recovered.Ready || recovered.Busy {
				t.Fatal("a reopened chat should not be running")
			}
			if _, err := reopened.StartSession(sess.ID, false, 100, 32); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool { snap, _ := reopened.ChatSnapshot(sess.ID); return snap.Ready })
			state, err = reopened.StopSession(sess.ID)
			if err != nil {
				t.Fatal(err)
			}
			if state.Workspaces[0].Sessions[0].Background {
				t.Fatal("experimental pipe session ran in background")
			}
			data, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			var saved State
			if err = json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), "Hi there") {
				t.Fatal("chat was not persisted")
			}
			state, err = reopened.SetSessionMode(sess.ID, "cli")
			if err != nil {
				t.Fatal(err)
			}
			switched := state.Workspaces[0].Sessions[0]
			command, err := launchCommand(switched, reopened.runtimeDir)
			resumeFlag := " --resume "
			if agent == "pi" {
				resumeFlag = " --session "
			}
			if err != nil || !strings.Contains(command, resumeFlag+shellQuote(sess.AgentSessionID)) {
				t.Fatalf("CLI switch lost conversation identity: %s (%v)", command, err)
			}
			if out, err := reopened.TerminalSnapshot(sess.ID); err != nil || out.Data != "" {
				t.Fatal("Chat protocol leaked to the CLI snapshot", err)
			}
		})
	}
}
func TestChatDefaultsAndUnsupportedAgent(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	legacy := sessionFixture(t, s, p, "pi")
	s.mu.Lock()
	s.state.Preferences.ChatAgents = []string{"claude", "aider"}
	s.mu.Unlock()
	claude := sessionFixture(t, s, p, "claude")
	aider := sessionFixture(t, s, p, "aider")
	override, err := s.CreateSession(p.ID, "", "claude", "", "", false, nil, "", "", "", "", "", "cli")
	if err != nil || override.Workspaces[0].Sessions[3].InterfaceMode != "cli" {
		t.Fatalf("new-session override did not take precedence: %v", err)
	}
	if legacy.InterfaceMode != "" || claude.InterfaceMode != "chat" || aider.InterfaceMode != "" {
		t.Fatal("chat defaults ignored capabilities")
	}
	if _, err := s.SetSessionMode(aider.ID, "chat"); err == nil {
		t.Fatal("unsupported adapter accepted")
	}
	if _, err := s.SetSessionMode(claude.ID, "unknown"); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

// chatWrites records what Orchestra sends to a chat agent.
type chatWrites struct{ frames []map[string]any }

func (w *chatWrites) Read([]byte) (int, error) { select {} }
func (w *chatWrites) Write(data []byte) error {
	var frame map[string]any
	if err := json.Unmarshal(data, &frame); err != nil {
		return err
	}
	w.frames = append(w.frames, frame)
	return nil
}
func (w *chatWrites) Resize(int, int) error { return nil }
func (w *chatWrites) Terminate()            {}
func (w *chatWrites) Wait() processExit     { return processExit{} }
func (w *chatWrites) Close()                {}

func claudeChatFixture(t *testing.T) (*Store, *Session, *chatWrites) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "claude")
	writes := &chatWrites{}
	s.mu.Lock()
	s.terminals[sess.ID] = &TerminalSession{proc: writes, chat: &chatRuntime{requests: map[string]chatRequest{}, blocks: map[int]string{}}}
	s.mu.Unlock()
	// The fake process never exits, so shutdown must not wait for it.
	t.Cleanup(func() { s.mu.Lock(); delete(s.terminals, sess.ID); s.mu.Unlock() })
	return s, sess, writes
}

func claudeControl(s *Store, sess *Session, request string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, stored, _ := s.sessionLocked(sess.ID)
	handleClaudeChat(s, stored, s.terminals[sess.ID], []byte(request))
}

func pendingChat(t *testing.T, s *Store, id string) ChatMessage {
	t.Helper()
	snap, _ := s.ChatSnapshot(id)
	for _, m := range snap.Messages {
		if m.Status == "pending" {
			return m
		}
	}
	t.Fatalf("no pending request: %+v", snap.Messages)
	return ChatMessage{}
}

func TestClaudeChatAsksQuestionsInTurn(t *testing.T) {
	s, sess, writes := claudeChatFixture(t)
	claudeControl(s, sess, `{"type":"control_request","request_id":"q1","request":{"subtype":"can_use_tool","tool_name":"AskUserQuestion","input":{"questions":[`+
		`{"question":"Who reads it?","options":[{"label":"Engineers","description":"Technical"},{"label":"Managers"}]},`+
		`{"question":"How long?","options":[{"label":"Short"},{"label":"Long"}]}]}}}`)
	first := pendingChat(t, s, sess.ID)
	if first.Kind != "select" || first.Title != "Who reads it?" || strings.Join(first.Options, ",") != "Engineers,Managers" || first.Text != "Engineers: Technical" {
		t.Fatalf("first question %+v", first)
	}
	if err := s.RespondChat(sess.ID, first.ID, "Nobody", true, false); err == nil {
		t.Fatal("accepted an answer that is not an option")
	}
	if err := s.RespondChat(sess.ID, first.ID, "Engineers", true, false); err != nil {
		t.Fatal(err)
	}
	if len(writes.frames) != 0 {
		t.Fatalf("answered before the last question: %+v", writes.frames)
	}
	second := pendingChat(t, s, sess.ID)
	if second.Title != "How long?" {
		t.Fatalf("second question %+v", second)
	}
	if err := s.RespondChat(sess.ID, second.ID, "Short", true, false); err != nil {
		t.Fatal(err)
	}
	if len(writes.frames) != 1 {
		t.Fatalf("frames %+v", writes.frames)
	}
	response := writes.frames[0]["response"].(map[string]any)["response"].(map[string]any)
	answers, _ := response["updatedInput"].(map[string]any)["answers"].(map[string]any)
	if response["behavior"] != "allow" || answers["Who reads it?"] != "Engineers" || answers["How long?"] != "Short" {
		t.Fatalf("response %+v", response)
	}
}

func TestClaudeChatAllowsToolForSession(t *testing.T) {
	s, sess, writes := claudeChatFixture(t)
	request := func(id, tool string) {
		claudeControl(s, sess, `{"type":"control_request","request_id":"`+id+`","request":{"subtype":"can_use_tool","tool_name":"`+tool+`","input":{"file_path":"a.md"}}}`)
	}
	request("w1", "Write")
	first := pendingChat(t, s, sess.ID)
	if first.Tool != "Write" {
		t.Fatalf("request %+v", first)
	}
	if err := s.AllowChatForSession(sess.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	request("w2", "Write")
	request("b1", "Bash")
	if len(writes.frames) != 2 || writes.frames[1]["response"].(map[string]any)["request_id"] != "w2" {
		t.Fatalf("frames %+v", writes.frames)
	}
	if pendingChat(t, s, sess.ID).Tool != "Bash" {
		t.Fatal("allowing Write allowed another tool")
	}
}

func TestClaudeDeckModelChangeBeforeAndAfterFirstTurn(t *testing.T) {
	s := fixtureStore(t)
	workspace := workspaceFixture(t, s)
	state, err := s.CreateDeck(workspace.ID, "", "claude", "Model switch", "")
	if err != nil {
		t.Fatal(err)
	}
	deck := state.Workspaces[0].Sessions[0]
	dir := t.TempDir()
	shell := filepath.Join(dir, "shell")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\nexec /bin/sh -c \"$4\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("ORCHESTRA_TEST_CLAUDE_TRANSCRIPT", filepath.Join(dir, "transcript"))
	t.Setenv("ORCHESTRA_TEST_CLAUDE_LAUNCHES", filepath.Join(dir, "launches"))
	cli := `#!/bin/sh
mode="$1"
id="$2"
if [ "$mode" = --resume ] && [ ! -f "$ORCHESTRA_TEST_CLAUDE_TRANSCRIPT" ]; then
 printf 'No conversation found with session ID: %s\n' "$id" >&2
 exit 1
fi
while [ "$#" -gt 1 ] && [ "$1" != --model ]; do shift; done
printf '%s %s %s\n' "$mode" "$id" "$2" >> "$ORCHESTRA_TEST_CLAUDE_LAUNCHES"
while IFS= read -r line; do
 case "$line" in
 *orchestra-init*) printf '%s\n' '{"type":"control_response","response":{"subtype":"success","request_id":"orchestra-init"}}' ;;
 *Fixture*) touch "$ORCHESTRA_TEST_CLAUDE_TRANSCRIPT"
   printf '%s\n' '{"type":"result","subtype":"success"}' ;;
 esac
done
`
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	start := func() {
		t.Helper()
		if _, err := s.StartSession(deck.ID, false, 100, 32); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool {
			chat, _ := s.ChatSnapshot(deck.ID)
			return chat.Ready
		})
	}
	change := func(model string) {
		t.Helper()
		if _, err := s.StopSession(deck.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SetSessionModel(deck.ID, model, ""); err != nil {
			t.Fatal(err)
		}
		start()
	}
	start()
	change("opus")
	if err := s.SendChat(deck.ID, "Fixture"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		chat, _ := s.ChatSnapshot(deck.ID)
		return chat.Ready && !chat.Busy
	})
	change("sonnet")
	launches, err := os.ReadFile(filepath.Join(dir, "launches"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(launches)), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "--session-id "+deck.ID) ||
		lines[1] != "--session-id "+deck.ID+" opus" || lines[2] != "--resume "+deck.ID+" sonnet" {
		t.Fatalf("unexpected Claude launches:\n%s", launches)
	}
	chat, err := s.ChatSnapshot(deck.ID)
	if err != nil || len(chat.Messages) != 1 || chat.Messages[0].Text != "Fixture" {
		t.Fatalf("chat history changed across model switches: %+v, %v", chat, err)
	}
}
