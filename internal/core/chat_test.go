package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
