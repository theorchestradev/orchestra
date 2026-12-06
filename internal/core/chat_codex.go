package core

import (
	"encoding/json"
	"slices"
	"strings"
)

var codexChat = &agentChatSpec{
	command: func(l launch) string {
		command := "codex app-server --listen stdio://"
		if l.Session.Effort != "" {
			command += codexEffortFlag(l.Session.Effort)
		}
		if contract := sessionContract(l.Session); contract != "" {
			command += codexInstructions(contract)
		}
		return command
	},
	start: func(t *TerminalSession) error {
		return writeChat(t, chatRPC(false, rpcInit, "initialize", map[string]any{"clientInfo": rpcClientInfo()}))
	},
	prompt: func(t *TerminalSession, text string) any {
		return rpcPrompt(t, false, "turn/start", map[string]any{
			"threadId": t.chat.rpc.sessionID, "input": []any{map[string]any{"type": "text", "text": text}},
		})
	},
	interrupt: codexInterrupt,
	handle:    handleCodexChat,
	respond: func(id string, _ chatRequest, _ string, allow, cancelled bool) any {
		decision := "decline"
		switch {
		case cancelled:
			decision = "cancel"
		case allow:
			decision = "accept"
		}
		return chatRPCResult(false, id, map[string]string{"decision": decision})
	},
}

func handleCodexChat(s *Store, sess *Session, t *TerminalSession, line []byte) {
	var frame chatRPCMessage
	if err := json.Unmarshal(line, &frame); err != nil {
		protocolError(s, sess, err)
		return
	}
	st := &t.chat.rpc
	if frame.Method == "" {
		handleCodexResponse(s, sess, t, frame)
		return
	}
	var event struct {
		ThreadID  string                   `json:"threadId"`
		TurnID    string                   `json:"turnId"`
		ItemID    string                   `json:"itemId"`
		Delta     string                   `json:"delta"`
		Command   string                   `json:"command"`
		Network   json.RawMessage          `json:"networkApprovalContext"`
		Decisions []json.RawMessage        `json:"availableDecisions"`
		RequestID json.RawMessage          `json:"requestId"`
		Error     struct{ Message string } `json:"error"`
		Turn      struct {
			ID    string
			Error *struct{ Message string }
		} `json:"turn"`
		Item struct {
			ID, Type, Text, Command, Cwd, Status, AggregatedOutput, Name, Server, Tool, Query string
			Changes, Arguments, Result                                                        json.RawMessage
		} `json:"item"`
	}
	if err := json.Unmarshal(frame.Params, &event); err != nil {
		if len(frame.ID) != 0 {
			rejectChatRPC(t, false, frame.ID)
		}
		return
	}

	if event.ThreadID != st.sessionID || st.sessionID == "" || !t.chat.busy || event.TurnID != "" && st.turnID != "" && event.TurnID != st.turnID {
		if len(frame.ID) != 0 {
			rejectChatRPC(t, false, frame.ID)
		}
		return
	}
	switch frame.Method {
	case "turn/started":
		codexTurnID(t, event.Turn.ID)
	case "turn/completed":
		if st.turnID != "" && event.Turn.ID != st.turnID {
			return
		}
		if event.Turn.Error != nil {
			s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: event.Turn.Error.Message})
		}
		s.finishRPCTurnLocked(sess, t)
	case "item/agentMessage/delta":
		s.chatTextLocked(sess, event.ItemID, event.Delta)
	case "item/commandExecution/outputDelta":
		s.rpcToolLocked(sess, event.ItemID, "", "running", event.Delta)
	case "item/started", "item/completed":
		item := event.Item
		switch item.Type {
		case "agentMessage":
			if frame.Method == "item/completed" && item.Text != "" {
				s.chatMessageLocked(sess, ChatMessage{ID: item.ID, Role: "assistant", Text: item.Text, Status: "complete"})
			}
		case "commandExecution":
			text := item.Command
			if item.Cwd != "" {
				text += "\nWorking directory: " + item.Cwd
			}
			if item.AggregatedOutput != "" {
				text += "\n\n" + item.AggregatedOutput
			}
			s.chatMessageLocked(sess, ChatMessage{ID: "tool-" + item.ID, Role: "tool", Title: "Command", Text: text, Status: rpcToolStatus(item.Status)})
		case "fileChange":
			s.rpcToolLocked(sess, item.ID, "File changes", rpcToolStatus(item.Status), jsonText(item.Changes))
		case "mcpToolCall", "dynamicToolCall":
			s.rpcToolLocked(sess, item.ID, strings.TrimSpace(item.Server+" "+item.Tool), rpcToolStatus(item.Status),
				strings.TrimSpace(jsonText(item.Arguments)+"\n\n"+jsonText(item.Result)))
		case "webSearch":
			s.rpcToolLocked(sess, item.ID, "Web search", rpcToolStatus(item.Status), item.Query)
		}
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		if len(frame.ID) == 0 {
			return
		}
		id := string(frame.ID)
		var allowed bool
		for _, decision := range event.Decisions {
			allowed = allowed || string(decision) == `"accept"`
		}
		if len(event.Decisions) > 0 && !allowed {
			s.declineChatRequestLocked(sess, t, id)
			return
		}
		text := jsonText(frame.Params)
		title := "Allow file changes?"
		if frame.Method == "item/commandExecution/requestApproval" {
			title = "Allow command?"
			if len(event.Network) > 0 && string(event.Network) != "null" {
				title = "Allow network access?"
			}
		}
		itemIndex := slices.IndexFunc(sess.ChatMessages, func(m ChatMessage) bool { return m.ID == "tool-"+event.ItemID })
		if itemIndex >= 0 {
			itemText := sess.ChatMessages[itemIndex].Text
			if strings.HasSuffix(itemText, "[Display truncated]") {
				s.declineChatRequestLocked(sess, t, id)
				return
			}
			text = itemText + "\n\n" + text
		} else if title != "Allow network access?" && event.Command == "" {
			s.declineChatRequestLocked(sess, t, id)
			return
		}
		s.addChatRequestLocked(sess, t, id, chatRequest{kind: "permission"}, title, text, 0)
	case "serverRequest/resolved":
		s.resolveChatRequestLocked(sess, t, string(event.RequestID), "cancelled")
	case "error":
		s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: event.Error.Message})
	default:
		if len(frame.ID) != 0 {
			rejectChatRPC(t, false, frame.ID)
			s.chatMessageLocked(sess, ChatMessage{Role: "diagnostic", Text: "This Codex interaction requires CLI."})
		}
	}
}

func codexTurnID(t *TerminalSession, id string) {
	st := &t.chat.rpc
	if id != "" && st.turnID == "" {
		st.turnID = id
		if st.cancelRequested {
			_ = writeChat(t, codexInterruptFrame(st))
		}
	}
}

func handleCodexResponse(s *Store, sess *Session, t *TerminalSession, frame chatRPCMessage) {
	st := &t.chat.rpc
	id := rpcResponseID(frame.ID)
	if frame.Error != nil {
		switch id {
		case rpcInit, rpcSession:
			s.failRPCChatStartupLocked(sess, t, "Codex Chat: "+frame.Error.Message)
		case st.promptID, rpcInterrupt:
			s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: frame.Error.Message})
			if id == st.promptID {
				s.finishRPCTurnLocked(sess, t)
			} else {
				st.cancelRequested = false
			}
		}
		return
	}
	switch id {
	case rpcInit:
		if err := writeChat(t, chatRPC(false, nil, "initialized", nil)); err != nil {
			return
		}
		method := "thread/start"
		if sess.CodexChatUnmaterialized {
			t.resumed = false
		}
		params := map[string]any{"cwd": st.cwd}
		if sess.Model != "" {
			params["model"] = sess.Model
		}
		if t.resumed {
			method = "thread/resume"
			params["threadId"] = sess.AgentSessionID
			params["excludeTurns"] = true
		}
		_ = writeChat(t, chatRPC(false, rpcSession, method, params))
	case rpcSession:
		var result struct{ Thread struct{ ID string } }
		if json.Unmarshal(frame.Result, &result) != nil {
			s.failRPCChatStartupLocked(sess, t, "Codex Chat returned an invalid thread.")
			return
		}
		if s.rpcChatSessionLocked(sess, t, result.Thread.ID) {
			s.readyChatLocked(sess, t)
		}
	case st.promptID:
		var result struct{ Turn struct{ ID string } }
		if id != "" && json.Unmarshal(frame.Result, &result) == nil {
			codexTurnID(t, result.Turn.ID)
		}
	}
}

func codexInterrupt(t *TerminalSession) any {
	st := &t.chat.rpc
	// An interruption can arrive before the server assigns the turn's ID.
	if st.cancelRequested {
		return nil
	}
	st.cancelRequested = true
	if st.turnID == "" {
		return nil
	}
	return codexInterruptFrame(st)
}

func codexInterruptFrame(st *rpcChatState) any {
	return chatRPC(false, rpcInterrupt, "turn/interrupt", map[string]any{"threadId": st.sessionID, "turnId": st.turnID})
}
