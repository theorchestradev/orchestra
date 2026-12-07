//go:build !windows

package core

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rpcFixtureID = "c3333f39-9f55-4eb9-b4f0-e3dabb572545"

func TestCodexEmptyThreadRestartsBeforeFirstTurn(t *testing.T) {
	for _, empty := range []bool{true, false} {
		s, sess, writes := claudeChatFixture(t)
		sess.Agent = "codex"
		sess.InterfaceMode = "chat"
		sess.Running = true
		sess.AgentSessionID = rpcFixtureID
		sess.CodexChatUnmaterialized = empty
		terminal := s.terminals[sess.ID]
		terminal.resumed = true
		handleCodexResponse(s, sess, terminal, chatRPCMessage{ID: json.RawMessage(`"initialize"`)})
		want := "thread/resume"
		if empty {
			want = "thread/start"
		}
		if got := writes.frames[len(writes.frames)-1]["method"]; got != want {
			t.Fatalf("empty=%v: got %v, want %s", empty, got, want)
		}
		if !s.rpcChatSessionLocked(sess, terminal, rpcFixtureID) || sess.CodexChatUnmaterialized != empty {
			t.Fatal("thread persistence state lost")
		}
		terminal.chat.ready = true
		if err := s.sendChatLocked(sess, terminal, "First message"); err != nil {
			t.Fatal(err)
		}
		if sess.CodexChatUnmaterialized {
			t.Fatal("accepted turn must preserve the thread on restart")
		}
	}
}

func TestChatRPCAdapters(t *testing.T) {
	for _, agent := range []string{"codex", "antigravity"} {
		t.Run(agent, func(t *testing.T) {
			s := fixtureStore(t)
			p := workspaceFixture(t, s)
			state, err := s.CreateSession(p.ID, "", agent, "", "", false, nil, "fixture-model", "", "", "", "", "chat")
			if err != nil {
				t.Fatal(err)
			}
			sess := state.Workspaces[0].Sessions[0]
			dir := t.TempDir()
			shell := filepath.Join(dir, "fixture-shell")
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				shell: "#!/bin/sh\nwhile [ \"$#\" -gt 0 ]; do\n if [ \"$1\" = \"-c\" ]; then shift; exec /bin/sh -c \"$1\"; fi\n shift\ndone\n",
				filepath.Join(dir, agentSpecs[agent].Executable): "#!/bin/sh\nexec " + shellQuote(exe) + " -test.run '^TestChatRPCFixtureProcess$'\n",
			}
			for name, data := range files {
				if err := os.WriteFile(name, []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("SHELL", shell)
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			t.Setenv("ORCHESTRA_TEST_CHAT_RPC", "1")
			start := func() {
				t.Helper()
				if _, err := s.StartSession(sess.ID, false, 100, 32); err != nil {
					t.Fatal(err)
				}
				waitUntil(t, func() bool {
					out, _ := s.ChatSnapshot(sess.ID)
					return out.Ready
				})
			}
			start()
			if got := s.Snapshot().Workspaces[0].Sessions[0].AgentSessionID; got != rpcFixtureID {
				t.Fatalf("saved ID = %q", got)
			}
			for _, allow := range []bool{false, true} {
				if err := s.SendChat(sess.ID, "Permission"); err != nil {
					t.Fatal(err)
				}
				var pending string
				waitUntil(t, func() bool {
					out, _ := s.ChatSnapshot(sess.ID)
					for _, m := range out.Messages {
						if m.Status == "pending" {
							pending = m.ID
							return true
						}
					}
					return false
				})
				if err := s.RespondChat(sess.ID, pending, "", allow, false); err != nil {
					t.Fatal(err)
				}
				want := "denied by fixture"
				if allow {
					want = "allowed by fixture"
				}
				waitUntil(t, func() bool {
					out, _ := s.ChatSnapshot(sess.ID)
					for _, m := range out.Messages {
						if !out.Busy && m.Role == "assistant" && m.Text == want {
							return true
						}
					}
					return false
				})
			}
			// Interrupt immediately, before Codex necessarily reports the turn ID.
			if err := s.SendChat(sess.ID, "Block"); err != nil {
				t.Fatal(err)
			}
			if err := s.InterruptChat(sess.ID); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool { out, _ := s.ChatSnapshot(sess.ID); return !out.Busy })
			if err := s.SendChat(sess.ID, "Provider error"); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool {
				out, _ := s.ChatSnapshot(sess.ID)
				return !out.Busy && out.Messages[len(out.Messages)-1].Text == "fixture RPC error"
			})
			if err := s.SendChat(sess.ID, "Follow-up"); err != nil {
				t.Fatal(err)
			}
			waitUntil(t, func() bool {
				out, _ := s.ChatSnapshot(sess.ID)
				return !out.Busy && out.Messages[len(out.Messages)-1].Text == "follow-up worked"
			})
			if _, err := s.StopSession(sess.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := s.SetSessionMode(sess.ID, "cli"); err != nil {
				t.Fatal(err)
			}
			cli := s.Snapshot().Workspaces[0].Sessions[0]
			command, err := launchCommand(cli, s.runtimeDir)
			resume := "resume "
			if agent == "antigravity" {
				resume = "--conversation "
			}
			if err != nil || !strings.Contains(command, resume+shellQuote(rpcFixtureID)) {
				t.Fatalf("CLI resume: %s (%v)", command, err)
			}
			if _, err := s.SetSessionMode(sess.ID, "chat"); err != nil {
				t.Fatal(err)
			}
			start()
			out, _ := s.ChatSnapshot(sess.ID)
			if len(out.Messages) != 2 || out.Messages[0].Text != "From the CLI" || out.Messages[1].Text != "CLI reply" {
				t.Fatalf("history after CLI: %+v", out.Messages)
			}
			if _, err := s.StopSession(sess.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestChatRPCFixtureProcess is run by the adapter as its CLI and only exchanges
// local protocol frames. Exit directly to avoid writing Go test output to stdout.
func TestChatRPCFixtureProcess(t *testing.T) {
	if os.Getenv("ORCHESTRA_TEST_CHAT_RPC") != "1" {
		return
	}
	acp := os.Getenv("ORCHESTRA_AGENT_KIND") == "antigravity"
	encoder := json.NewEncoder(os.Stdout)
	emit := func(value any) {
		if encoder.Encode(value) != nil {
			os.Exit(2)
		}
	}
	reply := func(id json.RawMessage, result any) { emit(chatRPCResult(acp, string(id), result)) }
	var promptID json.RawMessage
	turn := 0
	turnID := ""
	params := func(extra map[string]any) map[string]any {
		if acp {
			extra["sessionId"] = rpcFixtureID
		} else {
			extra["threadId"] = rpcFixtureID
			extra["turnId"] = turnID
		}
		return extra
	}
	finish := func(text string) {
		if acp {
			if text != "" {
				emit(chatRPC(true, nil, "session/update", params(map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}})))
			}
			reason := "end_turn"
			if text == "" {
				reason = "cancelled"
			}
			reply(promptID, map[string]string{"stopReason": reason})
		} else {
			if text != "" {
				id := "message-" + turnID
				emit(chatRPC(false, nil, "item/agentMessage/delta", params(map[string]any{"itemId": id, "delta": text})))
				emit(chatRPC(false, nil, "item/completed", params(map[string]any{"item": map[string]string{"type": "agentMessage", "id": id, "text": text}})))
			}
			emit(chatRPC(false, nil, "turn/completed", params(map[string]any{"turn": map[string]string{"id": turnID}})))
		}
	}
	acpConfig := func(model string) []map[string]any {
		return []map[string]any{{
			"id": "selected_model", "category": "model", "currentValue": model,
			"options": []map[string]string{{"value": "default-model"}, {"value": "fixture-model"}},
		}}
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var frame chatRPCMessage
		if json.Unmarshal(scanner.Bytes(), &frame) != nil {
			os.Exit(3)
		}
		switch frame.Method {
		case "initialize":
			reply(frame.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"sessionCapabilities": map[string]any{"resume": map[string]any{}, "load": map[string]any{}}}})
		case "thread/start", "thread/resume":
			if !strings.Contains(string(frame.Params), `"model":"fixture-model"`) ||
				frame.Method == "thread/resume" && !strings.Contains(string(frame.Params), rpcFixtureID) {
				os.Exit(4)
			}
			thread := map[string]any{"id": rpcFixtureID}
			// The conversation continued in CLI comes back as turns when Chat asks for them.
			if strings.Contains(string(frame.Params), `"excludeTurns":false`) {
				thread["turns"] = []any{map[string]any{"id": "cli", "items": []any{
					map[string]any{"type": "userMessage", "id": "cli-user", "content": []any{map[string]string{"type": "text", "text": "From the CLI"}}},
					map[string]any{"type": "agentMessage", "id": "cli-reply", "text": "CLI reply"},
				}}}
			}
			reply(frame.ID, map[string]any{"thread": thread})
		case "session/new":
			reply(frame.ID, map[string]any{"sessionId": rpcFixtureID, "configOptions": acpConfig("default-model")})
		case "session/load":
			if !strings.Contains(string(frame.Params), rpcFixtureID) {
				os.Exit(4)
			}
			update := func(kind, text string) {
				emit(chatRPC(true, nil, "session/update", map[string]any{"sessionId": rpcFixtureID, "update": map[string]any{
					"sessionUpdate": kind, "content": map[string]string{"type": "text", "text": text},
				}}))
			}
			update("user_message_chunk", "From the CLI")
			update("agent_thought_chunk", "Thinking")
			update("agent_message_chunk", "CLI ")
			update("agent_message_chunk", "reply")
			reply(frame.ID, map[string]any{"configOptions": acpConfig("fixture-model")})
		case "session/resume":
			if !strings.Contains(string(frame.Params), rpcFixtureID) {
				os.Exit(4)
			}
			reply(frame.ID, map[string]any{"configOptions": acpConfig("fixture-model")})
		case "session/set_config_option":
			if !strings.Contains(string(frame.Params), `"configId":"selected_model"`) ||
				!strings.Contains(string(frame.Params), `"value":"fixture-model"`) {
				os.Exit(7)
			}
			reply(frame.ID, map[string]any{"configOptions": acpConfig("fixture-model")})
		case "turn/start", "session/prompt":
			promptID = frame.ID
			turn++
			turnID = fmt.Sprint(turn)
			if strings.Contains(string(frame.Params), "Provider error") {
				response := chatRPCResult(acp, string(promptID), nil)
				delete(response, "result")
				response["error"] = map[string]any{"code": -32000, "message": "fixture RPC error"}
				emit(response)
				continue
			}
			if !acp {
				reply(promptID, map[string]any{"turn": map[string]string{"id": turnID}})
			}
			switch {
			case strings.Contains(string(frame.Params), "Permission"):
				if acp {
					options := []map[string]string{{"optionId": "once-7", "kind": "allow_once"}, {"optionId": "reject-7", "kind": "reject_once"}, {"optionId": "permanent-7", "kind": "allow_always"}}
					emit(chatRPC(true, 7, "session/request_permission", params(map[string]any{
						"options": options, "toolCall": map[string]any{"toolCallId": "read-" + turnID, "title": "Read file", "rawInput": map[string]string{"path": "README.md"}},
					})))
				} else {
					emit(chatRPC(false, 7, "item/commandExecution/requestApproval", params(map[string]any{"command": "cat README.md"})))
				}
			case strings.Contains(string(frame.Params), "Follow-up"):
				finish("follow-up worked")
			}
		case "session/cancel", "turn/interrupt":
			if !acp {
				if !strings.Contains(string(frame.Params), `"turnId":"`+turnID+`"`) {
					os.Exit(5)
				}
				reply(frame.ID, map[string]string{})
			}
			finish("")
		case "":
			if string(frame.ID) != "7" {
				continue
			}
			switch result := string(frame.Result); {
			case strings.Contains(result, `"accept"`) || strings.Contains(result, `"once-7"`):
				finish("allowed by fixture")
			case strings.Contains(result, `"decline"`) || strings.Contains(result, `"reject-7"`):
				finish("denied by fixture")
			default:
				os.Exit(6)
			}
		}
	}
	os.Exit(0)
}
