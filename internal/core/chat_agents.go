package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var claudeChat = &agentChatSpec{
	command: func(l launch) string {
		// Match CLI's auto mode; stdio carries the prompts Claude still asks.
		l.Prompt = ""
		return claudeCommand(l, "auto") + " --print --verbose --input-format stream-json --output-format stream-json --include-partial-messages --permission-prompt-tool stdio"
	},
	start: func(t *TerminalSession) error {
		return writeChat(t, map[string]any{"type": "control_request", "request_id": "orchestra-init", "request": map[string]any{"subtype": "initialize"}})
	},
	prompt: func(_ *TerminalSession, text string) any {
		return map[string]any{"type": "user", "session_id": "default", "parent_tool_use_id": nil, "message": map[string]any{"role": "user", "content": text}}
	},
	interrupt: func(_ *TerminalSession) any {
		return map[string]any{"type": "control_request", "request_id": uuid.NewString(), "request": map[string]any{"subtype": "interrupt"}}
	},
	handle: handleClaudeChat,
	respond: func(id string, req chatRequest, value string, allow, cancelled bool) any {
		response := map[string]any{"behavior": "deny", "message": "The user declined this action."}
		if allow && !cancelled {
			response = map[string]any{"behavior": "allow", "updatedInput": req.input}
			// Claude reads the answers to its questions beside them, keyed by question.
			if req.answers != nil {
				var input map[string]any
				if json.Unmarshal(req.input, &input) == nil && input != nil {
					input["answers"] = req.answers
					response["updatedInput"] = input
				}
			}
		}
		return map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": id, "response": response}}
	},
}
var piChat = &agentChatSpec{
	command: func(l launch) string {
		l.Prompt = ""
		return piAgent.Command(l) + " --mode rpc"
	},
	start: func(t *TerminalSession) error {
		return writeChat(t, map[string]any{"type": "get_state", "id": "orchestra-init"})
	},
	prompt: func(_ *TerminalSession, text string) any {
		return map[string]any{"type": "prompt", "message": text, "id": uuid.NewString()}
	},
	interrupt: func(_ *TerminalSession) any { return map[string]any{"type": "abort", "id": uuid.NewString()} },
	handle:    handlePiChat,
	respond: func(id string, req chatRequest, value string, allow, cancelled bool) any {
		return map[string]any{"type": "extension_ui_response", "id": id, "value": value, "confirmed": allow && !cancelled, "cancelled": cancelled}
	},
}

// jsonText preserves tool arguments as readable text, never HTML.
func jsonText(data json.RawMessage) string {
	if len(data) == 0 || string(data) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(data, &text) == nil {
		return text
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, data, "", "  ") == nil {
		return pretty.String()
	}
	return string(data)
}

type chatContent struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Text      string          `json:"text"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
}

func contentText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var blocks []chatContent
	if json.Unmarshal(raw, &blocks) != nil {
		return jsonText(raw)
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}
func chatToolResult(s *Store, sess *Session, id, text string, failed bool) {
	for _, m := range sess.ChatMessages {
		if m.ID == "tool-"+id {
			m.Status = "complete"
			if failed {
				m.Status = "error"
			}
			m.Text += "\n\n" + text
			s.chatMessageLocked(sess, m)
			return
		}
	}
	s.chatMessageLocked(sess, ChatMessage{ID: "tool-" + id, Role: "tool", Title: "Tool result", Text: text, Status: "complete"})
}

// claudeTextID finds the streamed record that a complete text block finishes. Claude Code sends
// each content block as its own assistant message, so a block's position there differs from its
// stream index whenever thinking or tool blocks come first; the oldest text still streaming for
// the same message is the one this block completes.
func claudeTextID(sess *Session, messageID string, index int) string {
	for _, m := range sess.ChatMessages {
		if m.Role == "assistant" && m.Status == "streaming" && strings.HasPrefix(m.ID, messageID+"-") {
			return m.ID
		}
	}
	return fmt.Sprintf("%s-%d", messageID, index)
}

// claudeStreamMessage is the Claude Code stream-json envelope used by Chat and Bot.
type claudeStreamMessage struct {
	Type      string   `json:"type"`
	Subtype   string   `json:"subtype"`
	SessionID string   `json:"session_id"`
	RequestID string   `json:"request_id"`
	IsError   bool     `json:"is_error"`
	Result    string   `json:"result"`
	Errors    []string `json:"errors"`
	Message   struct {
		ID      string        `json:"id"`
		Content []chatContent `json:"content"`
	} `json:"message"`
	Event struct {
		Type    string `json:"type"`
		Index   int    `json:"index"`
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
		Block chatContent `json:"content_block"`
		Delta struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			PartialJSON string `json:"partial_json"`
		} `json:"delta"`
	} `json:"event"`
	Response struct {
		Subtype   string `json:"subtype"`
		RequestID string `json:"request_id"`
		Error     string `json:"error"`
	} `json:"response"`
	Request struct {
		Subtype  string          `json:"subtype"`
		ToolName string          `json:"tool_name"`
		Input    json.RawMessage `json:"input"`
	} `json:"request"`
}

func handleClaudeChat(s *Store, sess *Session, t *TerminalSession, line []byte) {
	var e claudeStreamMessage
	if err := json.Unmarshal(line, &e); err != nil {
		protocolError(s, sess, err)
		return
	}
	c := t.chat
	if e.SessionID != "" && sess.AgentSessionID != e.SessionID {
		sess.ExitMessage = "Claude Code reported a different conversation ID. Session stopped."
		t.terminate()
		return
	}
	switch e.Type {
	case "control_response":
		if e.Response.Subtype == "error" {
			s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: e.Response.Error})
			if e.Response.RequestID == "orchestra-init" {
				t.terminate()
			}
		} else if e.Response.RequestID == "orchestra-init" {
			s.readyChatLocked(sess, t)
		}
	case "stream_event":
		switch e.Event.Type {
		case "message_start":
			c.assistantID = e.Event.Message.ID
			c.blocks = map[int]string{}
		case "content_block_start":
			b := e.Event.Block
			id := fmt.Sprintf("%s-%d", c.assistantID, e.Event.Index)
			if b.Type == "tool_use" {
				id = "tool-" + b.ID
			}
			c.blocks[e.Event.Index] = id
			if b.Type == "text" {
				s.chatMessageLocked(sess, ChatMessage{ID: id, Role: "assistant", Text: b.Text, Status: "streaming"})
			}
			if b.Type == "tool_use" {
				s.chatMessageLocked(sess, ChatMessage{ID: id, Role: "tool", Title: b.Name, Status: "running"})
			}
		case "content_block_delta":
			id := c.blocks[e.Event.Index]
			if id == "" {
				return
			}
			if e.Event.Delta.Type == "text_delta" {
				s.chatTextLocked(sess, id, e.Event.Delta.Text)
			}
			if e.Event.Delta.Type == "input_json_delta" {
				for _, m := range sess.ChatMessages {
					if m.ID == id {
						m.Text += e.Event.Delta.PartialJSON
						s.chatMessageLocked(sess, m)
						break
					}
				}
			}
		}
	case "assistant":
		for i, b := range e.Message.Content {
			if b.Type == "text" {
				s.chatMessageLocked(sess, ChatMessage{ID: claudeTextID(sess, e.Message.ID, i), Role: "assistant", Text: b.Text, Status: "complete"})
			}
			if b.Type == "tool_use" {
				s.chatMessageLocked(sess, ChatMessage{ID: "tool-" + b.ID, Role: "tool", Title: b.Name, Text: jsonText(b.Input), Status: "running"})
			}
		}
		s.saveChatLocked(sess)
	case "user":
		for _, b := range e.Message.Content {
			if b.Type == "tool_result" {
				chatToolResult(s, sess, b.ToolUseID, contentText(b.Content), b.IsError)
			}
		}
	case "result":
		if e.IsError {
			text := strings.Join(e.Errors, "\n")
			if text == "" {
				text = e.Result
			}
			if text == "" {
				text = e.Subtype
			}
			s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: text})
		}
		s.endChatTurnLocked(sess, t)
	case "control_request":
		switch {
		case e.Request.Subtype != "can_use_tool":
			_ = writeChat(t, map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": e.RequestID, "error": "Orchestra Chat does not support this interaction. Use CLI or ask in a chat message."}})
			s.chatMessageLocked(sess, ChatMessage{Role: "diagnostic", Text: "This agent interaction requires CLI."})
		case e.Request.ToolName == "AskUserQuestion":
			var input struct {
				Questions []chatQuestion `json:"questions"`
			}
			_ = json.Unmarshal(e.Request.Input, &input)
			valid := len(input.Questions) > 0
			for _, q := range input.Questions {
				valid = valid && q.Question != "" && len(q.Options) > 0
			}
			if !valid {
				s.declineChatRequestLocked(sess, t, e.RequestID)
				break
			}
			s.askChatQuestionLocked(sess, t, e.RequestID, e.Request.Input, input.Questions, map[string]string{})
		case t.chat.allowedTools[e.Request.ToolName]:
			_ = writeChat(t, agentSpecs[sess.Agent].Chat.respond(e.RequestID, chatRequest{input: e.Request.Input}, "", true, false))
		default:
			s.addChatRequestLocked(sess, t, e.RequestID, chatRequest{kind: "permission", input: e.Request.Input, tool: e.Request.ToolName},
				"Allow "+e.Request.ToolName+"?", jsonText(e.Request.Input), 0)
		}
	case "control_cancel_request":
		s.resolveChatRequestLocked(sess, t, e.RequestID, "cancelled")
	}
}
func handlePiChat(s *Store, sess *Session, t *TerminalSession, line []byte) {
	var e struct {
		Type       string          `json:"type"`
		ID         string          `json:"id"`
		Command    string          `json:"command"`
		Success    bool            `json:"success"`
		Error      string          `json:"error"`
		Method     string          `json:"method"`
		Title      string          `json:"title"`
		Message    json.RawMessage `json:"message"`
		Timeout    int64           `json:"timeout"`
		Options    []string        `json:"options"`
		Prefill    string          `json:"prefill"`
		ToolCallID string          `json:"toolCallId"`
		ToolName   string          `json:"toolName"`
		Args       json.RawMessage `json:"args"`
		Result     json.RawMessage `json:"result"`
		IsError    bool            `json:"isError"`
		Update     struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
		} `json:"assistantMessageEvent"`
		Data struct {
			SessionID   string          `json:"sessionId"`
			SessionFile string          `json:"sessionFile"`
			Disposition string          `json:"disposition"`
			Messages    json.RawMessage `json:"messages"`
		} `json:"data"`
	}
	if err := json.Unmarshal(line, &e); err != nil {
		protocolError(s, sess, err)
		return
	}
	// Pi uses "message" for both a turn message object and a dialog's string.
	var message struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		Error      string          `json:"errorMessage"`
		StopReason string          `json:"stopReason"`
	}
	var text string
	if e.Type == "extension_ui_request" {
		_ = json.Unmarshal(e.Message, &text)
	} else {
		_ = json.Unmarshal(e.Message, &message)
	}
	c := t.chat
	switch e.Type {
	case "response":
		// The history requested at startup rebuilds the records after CLI use. Without it, the
		// chat starts with the records it has.
		if e.ID == "orchestra-history" {
			if messages := piHistory(e.Data.Messages); e.Success && len(messages) > 0 {
				s.replaceChatHistoryLocked(sess, messages)
			}
			s.readyChatLocked(sess, t)
			return
		}
		if !e.Success {
			s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: e.Error})
			if e.ID == "orchestra-init" {
				t.terminate()
			} else if e.Command == "prompt" {
				s.endChatTurnLocked(sess, t)
			}
		} else if e.ID == "orchestra-init" {
			if e.Data.SessionID != sess.AgentSessionID || e.Data.SessionID == "" {
				sess.ExitMessage = "Pi could not confirm the saved conversation ID. Session stopped."
				t.terminate()
				return
			}
			if sess.ChatHistoryPending && writeChat(t, map[string]any{"type": "get_messages", "id": "orchestra-history"}) == nil {
				return
			}
			s.readyChatLocked(sess, t)
		} else if e.Command == "prompt" && e.Data.Disposition == "handled" {
			s.endChatTurnLocked(sess, t)
		}
	case "agent_start":
		c.busy = true
		sess.Activity = "working"
		s.emitChatLocked(sess, nil)
		s.changedLocked()
	case "message_start":
		if message.Role == "assistant" {
			c.assistantID = uuid.NewString()
		}
	case "message_update":
		if e.Update.Type == "text_delta" {
			if c.assistantID == "" {
				c.assistantID = uuid.NewString()
			}
			s.chatTextLocked(sess, c.assistantID, e.Update.Delta)
		}
	case "message_end":
		if message.Role == "assistant" {
			if c.assistantID == "" {
				c.assistantID = uuid.NewString()
			}
			text := contentText(message.Content)
			if text != "" {
				status := "complete"
				if message.StopReason == "aborted" || message.StopReason == "error" {
					status = "interrupted"
				}
				s.chatMessageLocked(sess, ChatMessage{ID: c.assistantID, Role: "assistant", Text: text, Status: status})
			}
			if message.Error != "" {
				s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: message.Error})
			}
			c.assistantID = ""
			s.saveChatLocked(sess)
		}
	case "tool_execution_start":
		s.chatMessageLocked(sess, ChatMessage{ID: "tool-" + e.ToolCallID, Role: "tool", Title: e.ToolName, Text: jsonText(e.Args), Status: "running"})
	case "tool_execution_end":
		var result struct {
			Content json.RawMessage `json:"content"`
		}
		_ = json.Unmarshal(e.Result, &result)
		chatToolResult(s, sess, e.ToolCallID, contentText(result.Content), e.IsError)
		s.saveChatLocked(sess)
	case "agent_settled":
		s.endChatTurnLocked(sess, t)
	case "extension_ui_request":
		switch e.Method {
		case "confirm", "select", "input", "editor":
			if e.Method == "editor" {
				text = e.Prefill
			}
			s.addChatRequestLocked(sess, t, e.ID, chatRequest{kind: e.Method, options: e.Options}, e.Title, text,
				time.Duration(max(0, min(e.Timeout, int64(time.Hour/time.Millisecond))))*time.Millisecond)
		case "notify":
			s.chatMessageLocked(sess, ChatMessage{Role: "diagnostic", Text: text})
		}
	}
}

func init() {
	claudeAgent.Chat = claudeChat
	piAgent.Chat = piChat
	codexAgent.Chat = codexChat
	antigravityAgent.Chat = antigravityChat
}
