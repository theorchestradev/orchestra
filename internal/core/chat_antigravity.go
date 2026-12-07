package core

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

var antigravityChat = &agentChatSpec{
	command: func(launch) string { return `agy acp --log-file "$ORCHESTRA_ANTIGRAVITY_LOG"` },
	start: func(t *TerminalSession) error {
		return writeChat(t, chatRPC(true, rpcInit, "initialize", map[string]any{
			"protocolVersion": 1, "clientInfo": rpcClientInfo(), "clientCapabilities": map[string]any{},
		}))
	},
	prompt: func(t *TerminalSession, text string) any {
		return rpcPrompt(t, true, "session/prompt", map[string]any{
			"sessionId": t.chat.rpc.sessionID, "prompt": []any{map[string]any{"type": "text", "text": text}},
		})
	},
	interrupt: func(t *TerminalSession) any {
		return chatRPC(true, nil, "session/cancel", map[string]any{"sessionId": t.chat.rpc.sessionID})
	},
	handle: handleAntigravityChat,
	respond: func(id string, req chatRequest, _ string, allow, cancelled bool) any {
		optionID := req.denyID
		if allow {
			optionID = req.allowID
		}
		outcome := map[string]string{"outcome": "cancelled"}
		if optionID != "" && !cancelled {
			outcome = map[string]string{"outcome": "selected", "optionId": optionID}
		}
		return chatRPCResult(true, id, map[string]any{"outcome": outcome})
	},
}

type acpSetting struct {
	ID, Category string
	CurrentValue string
	Options      []struct {
		Value   string
		Options []struct{ Value string }
	}
}

type acpTool struct {
	ToolCallID string          `json:"toolCallId"`
	Title      string          `json:"title"`
	Status     string          `json:"status"`
	RawInput   json.RawMessage `json:"rawInput"`
	RawOutput  json.RawMessage `json:"rawOutput"`
	Content    json.RawMessage `json:"content"`
	Locations  json.RawMessage `json:"locations"`
}

func (t acpTool) text() string {
	return strings.TrimSpace(strings.Join([]string{jsonText(t.RawInput), jsonText(t.Content), jsonText(t.RawOutput)}, "\n"))
}

func handleAntigravityChat(s *Store, sess *Session, t *TerminalSession, line []byte) {
	var frame chatRPCMessage
	if err := json.Unmarshal(line, &frame); err != nil {
		protocolError(s, sess, err)
		return
	}
	if frame.Method == "" {
		handleAntigravityResponse(s, sess, t, frame)
		return
	}
	var event struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
		ToolCall  acpTool         `json:"toolCall"`
		Options   []struct{ OptionID, Kind string }
	}
	invalid := json.Unmarshal(frame.Params, &event) != nil
	if st := &t.chat.rpc; !invalid && st.loading && frame.Method == "session/update" && event.SessionID == sess.AgentSessionID {
		st.history = acpHistory(st.history, event.Update)
		return
	}
	if invalid || event.SessionID == "" || event.SessionID != t.chat.rpc.sessionID || !t.chat.busy {
		if len(frame.ID) != 0 {
			rejectChatRPC(t, true, frame.ID)
		}
		return
	}
	switch frame.Method {
	case "session/update":
		var update struct {
			Kind    string `json:"sessionUpdate"`
			Content json.RawMessage
		}
		if json.Unmarshal(event.Update, &update) != nil {
			return
		}
		switch update.Kind {
		case "agent_message_chunk":
			var block struct{ Type, Text string }
			if json.Unmarshal(update.Content, &block) != nil || block.Type != "text" {
				return
			}
			if t.chat.assistantID == "" {
				t.chat.assistantID = "agy-" + t.chat.rpc.promptID
			}
			s.chatTextLocked(sess, t.chat.assistantID, block.Text)
		case "tool_call", "tool_call_update":
			var tool acpTool
			if json.Unmarshal(event.Update, &tool) != nil {
				return
			}
			status := ""
			if tool.Status != "" {
				status = rpcToolStatus(tool.Status)
			}
			s.rpcToolLocked(sess, tool.ToolCallID, tool.Title, status, tool.text())
		}
	case "session/request_permission":
		if len(frame.ID) == 0 {
			return
		}
		id := string(frame.ID)
		req := chatRequest{kind: "permission"}
		for _, option := range event.Options {
			switch option.Kind {
			case "allow_once":
				if req.allowID == "" {
					req.allowID = option.OptionID
				}
			case "reject_once":
				if req.denyID == "" {
					req.denyID = option.OptionID
				}
			}
		}
		if req.allowID == "" {
			s.declineChatRequestLocked(sess, t, id)
			return
		}
		tool := event.ToolCall
		index := slices.IndexFunc(sess.ChatMessages, func(m ChatMessage) bool { return m.ID == "tool-"+tool.ToolCallID })
		title := tool.Title
		text := jsonText(frame.Params)
		if index >= 0 {
			item := sess.ChatMessages[index]
			if strings.HasSuffix(item.Text, "[Display truncated]") {
				s.declineChatRequestLocked(sess, t, id)
				return
			}
			if title == "" {
				title = item.Title
			}
			text = item.Text + "\n\n" + text
		} else if tool.ToolCallID == "" || tool.text() == "" && jsonText(tool.Locations) == "" {
			s.declineChatRequestLocked(sess, t, id)
			return
		}
		if title == "" {
			title = "Antigravity tool"
		}
		s.addChatRequestLocked(sess, t, id, req, "Allow "+title+"?", text, 0)
	default:
		if len(frame.ID) != 0 {
			rejectChatRPC(t, true, frame.ID)
			s.chatMessageLocked(sess, ChatMessage{Role: "diagnostic", Text: "This Antigravity interaction requires CLI."})
		}
	}
}

func handleAntigravityResponse(s *Store, sess *Session, t *TerminalSession, frame chatRPCMessage) {
	st := &t.chat.rpc
	id := rpcResponseID(frame.ID)
	if frame.Error != nil {
		// A conversation that cannot be loaded may still resume, without its earlier records.
		if id == rpcSession && st.loading {
			st.loading, st.history = false, nil
			_ = writeChat(t, chatRPC(true, rpcSession, "session/resume", map[string]any{"cwd": st.cwd, "mcpServers": []any{}, "sessionId": sess.AgentSessionID}))
			return
		}
		switch id {
		case rpcInit, rpcSession, rpcConfig:
			message := "Antigravity Chat: " + frame.Error.Message
			if frame.Error.Code == -32000 {
				message += " Sign in using the Antigravity CLI, then try again."
			}
			s.failRPCChatStartupLocked(sess, t, message)
		case st.promptID:
			if id != "" {
				s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: frame.Error.Message})
				s.finishRPCTurnLocked(sess, t)
			}
		}
		return
	}
	switch id {
	case rpcInit:
		var result struct {
			ProtocolVersion   int
			AgentCapabilities struct{ SessionCapabilities map[string]json.RawMessage }
		}
		if json.Unmarshal(frame.Result, &result) != nil || result.ProtocolVersion != 1 {
			s.failRPCChatStartupLocked(sess, t, "Antigravity Chat requires ACP version 1. Update the CLI and try again.")
			return
		}
		method := "session/new"
		params := map[string]any{"cwd": st.cwd, "mcpServers": []any{}}
		if t.resumed {
			if result.AgentCapabilities.SessionCapabilities["resume"] == nil {
				s.failRPCChatStartupLocked(sess, t, "This Antigravity CLI cannot resume conversations over ACP. Use CLI to continue.")
				return
			}
			method = "session/resume"
			params["sessionId"] = sess.AgentSessionID
			// Loading replays the conversation, which rebuilds the records after CLI use.
			if sess.ChatHistoryPending && result.AgentCapabilities.SessionCapabilities["load"] != nil {
				method = "session/load"
				t.chat.rpc.loading = true
			}
		}
		_ = writeChat(t, chatRPC(true, rpcSession, method, params))
	case rpcSession, rpcConfig:
		var result struct {
			SessionID     string
			ConfigOptions []acpSetting
		}
		if json.Unmarshal(frame.Result, &result) != nil {
			s.failRPCChatStartupLocked(sess, t, "Antigravity Chat returned invalid session settings.")
			return
		}
		if id == rpcSession {
			// ACP permits an empty result for a successful resume.
			if t.resumed && result.SessionID == "" {
				result.SessionID = sess.AgentSessionID
			}
			if !s.rpcChatSessionLocked(sess, t, result.SessionID) {
				return
			}
			st.loading = false
			if len(st.history) > 0 {
				s.replaceChatHistoryLocked(sess, st.history)
			}
			st.history = nil
		}
		s.configureAntigravityChatLocked(sess, t, result.ConfigOptions)
	case st.promptID:
		if id == "" {
			return
		}
		var result struct{ StopReason string }
		if json.Unmarshal(frame.Result, &result) == nil && result.StopReason != "cancelled" {
			for _, m := range sess.ChatMessages {
				if m.ID == t.chat.assistantID {
					m.Status = "complete"
					s.chatMessageLocked(sess, m)
					break
				}
			}
		}
		s.finishRPCTurnLocked(sess, t)
	}
}

func (s *Store) configureAntigravityChatLocked(sess *Session, t *TerminalSession, settings []acpSetting) {
	st := &t.chat.rpc
	// The response contains all current options. Apply the model before the effort,
	// since model selection can change the effort options.
	for _, preference := range []struct{ category, value string }{{"model", sess.Model}, {"thought_level", sess.Effort}} {
		if preference.value == "" {
			continue
		}
		matched := false
		for _, setting := range settings {
			if setting.Category != preference.category && setting.ID != preference.category {
				continue
			}
			for _, option := range setting.Options {
				value := option.Value
				if value == "" {
					index := slices.IndexFunc(option.Options, func(candidate struct{ Value string }) bool {
						return strings.EqualFold(candidate.Value, preference.value)
					})
					if index >= 0 {
						value = option.Options[index].Value
					}
				}
				if !strings.EqualFold(value, preference.value) {
					continue
				}
				matched = true
				if setting.CurrentValue != value {
					if slices.Contains(st.configured, setting.ID) {
						s.failRPCChatStartupLocked(sess, t, "Antigravity did not apply the selected "+preference.category+".")
						return
					}
					st.configured = append(st.configured, setting.ID)
					_ = writeChat(t, chatRPC(true, rpcConfig, "session/set_config_option", map[string]any{
						"sessionId": st.sessionID, "configId": setting.ID, "value": value,
					}))
					return
				}
				break
			}
			if matched {
				break
			}
		}
		if !matched {
			s.failRPCChatStartupLocked(sess, t, fmt.Sprintf("Antigravity does not offer %q in Chat. Resume in CLI or start a new session with an available model or effort.", preference.value))
			return
		}
	}
	s.readyChatLocked(sess, t)
}
