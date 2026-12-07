package core

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

const (
	rpcInit      = "initialize"
	rpcSession   = "session"
	rpcConfig    = "configuration"
	rpcInterrupt = "interrupt"
)

type rpcChatState struct {
	cwd, sessionID, turnID, promptID string
	cancelRequested                  bool
	configured                       []string
	// history collects the conversation an agent replays while it loads a session.
	history []ChatMessage
	loading bool
}

type chatRPCMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Codex uses the JSON-RPC envelope without the jsonrpc field. ACP requires it.
func chatRPC(acp bool, id any, method string, params any) map[string]any {
	frame := map[string]any{"method": method}
	if acp {
		frame["jsonrpc"] = "2.0"
	}
	if id != nil {
		frame["id"] = id
	}
	if params != nil {
		frame["params"] = params
	}
	return frame
}

func chatRPCResult(acp bool, id string, result any) map[string]any {
	frame := map[string]any{"id": json.RawMessage(id), "result": result}
	if acp {
		frame["jsonrpc"] = "2.0"
	}
	return frame
}

func rejectChatRPC(t *TerminalSession, acp bool, id json.RawMessage) {
	frame := chatRPCResult(acp, string(id), nil)
	delete(frame, "result")
	frame["error"] = map[string]any{"code": -32601, "message": "This interaction requires the agent's CLI."}
	_ = writeChat(t, frame)
}

func rpcResponseID(raw json.RawMessage) string {
	var id string
	_ = json.Unmarshal(raw, &id)
	return id
}

func rpcClientInfo() map[string]string {
	return map[string]string{"name": "orchestra", "title": "Orchestra", "version": "1.0.0"}
}

func rpcPrompt(t *TerminalSession, acp bool, method string, params map[string]any) any {
	st := &t.chat.rpc
	st.promptID = uuid.NewString()
	st.turnID = ""
	st.cancelRequested = false
	t.chat.assistantID = ""
	return chatRPC(acp, st.promptID, method, params)
}

// Record a newly issued ID before sending any initial prompt. A resume must
// confirm the identity or explicitly acknowledge the requested ID.
func (s *Store) rpcChatSessionLocked(sess *Session, t *TerminalSession, id string) bool {
	if strings.TrimSpace(id) == "" || len(id) > 256 || t.resumed && id != sess.AgentSessionID {
		s.failRPCChatStartupLocked(sess, t, "The agent could not confirm the conversation ID. Resume in CLI to investigate.")
		return false
	}
	previous := sess.AgentSessionID
	previousUnmaterialized := sess.CodexChatUnmaterialized
	sess.AgentSessionID = id
	if sess.Agent == "codex" && !t.resumed {
		sess.CodexChatUnmaterialized = true
	}
	if err := s.saveLocked(); err != nil {
		sess.AgentSessionID = previous
		sess.CodexChatUnmaterialized = previousUnmaterialized
		s.failRPCChatStartupLocked(sess, t, "Could not save the agent's conversation ID: "+err.Error())
		return false
	}
	t.chat.rpc.sessionID = id
	return true
}

func (s *Store) failRPCChatStartupLocked(sess *Session, t *TerminalSession, message string) {
	sess.ExitMessage = message
	// No prompt could have been sent if this new session never acquired an ID.
	if !t.resumed && sess.AgentSessionID == "" {
		sess.HasLaunched = false
	}
	t.terminate()
}

func (s *Store) finishRPCTurnLocked(sess *Session, t *TerminalSession) {
	t.chat.rpc.promptID = ""
	t.chat.rpc.turnID = ""
	t.chat.rpc.cancelRequested = false
	s.endChatTurnLocked(sess, t)
}

func (s *Store) rpcToolLocked(sess *Session, id, title, status, text string) {
	if id == "" {
		return
	}
	for _, m := range sess.ChatMessages {
		if m.ID == "tool-"+id {
			if title != "" {
				m.Title = title
			}
			if status != "" {
				m.Status = status
			}
			if text != "" && text != m.Text {
				m.Text += "\n\n" + text
			}
			s.chatMessageLocked(sess, m)
			return
		}
	}
	s.chatMessageLocked(sess, ChatMessage{ID: "tool-" + id, Role: "tool", Title: title, Status: status, Text: text})
}

func rpcToolStatus(status string) string {
	switch status {
	case "completed":
		return "complete"
	case "failed":
		return "error"
	case "declined", "cancelled":
		return status
	default:
		return "running"
	}
}
