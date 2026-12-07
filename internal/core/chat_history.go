package core

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// A conversation continued in CLI is missing from the chat's display records. Switching
// back to Chat marks the session, and the chat start then rebuilds the records from the
// agent's own conversation history, so the chat shows what the CLI showed.

// replaceChatHistory swaps the display records for ones rebuilt from the agent's history.
// The event carries the whole list, so an open view replaces what it showed instead of
// only dropping the old records, which may share IDs with the rebuilt ones.
func (s *Store) replaceChatHistoryLocked(sess *Session, messages []ChatMessage) {
	sess.ChatMessages = []ChatMessage{}
	for _, m := range messages {
		sess.ChatMessages = append(sess.ChatMessages, limitChatMessage(m))
	}
	trimChatHistory(sess, "")
	sess.ChatHistoryPending = false
	sess.chatRevision++
	out := s.chatSnapshotLocked(sess)
	out.Messages = slices.Clone(sess.ChatMessages)
	s.emit("chat", out)
	s.saveChatLocked(sess)
}

// loadClaudeChatHistoryLocked rebuilds a Claude conversation from its transcript. A missing
// or unreadable transcript keeps the existing records.
func (s *Store) loadClaudeChatHistoryLocked(sess *Session) {
	if !sess.ChatHistoryPending || sess.Host != "" {
		return
	}
	profile, _ := s.profileLocked(sess.ProfileID)
	dir := profileFolders(profile)["CLAUDE_CONFIG_DIR"]
	if dir == "" {
		dir = os.Getenv("CLAUDE_CONFIG_DIR")
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		dir = filepath.Join(home, ".claude")
	}
	messages, err := claudeTranscriptMessages(dir, sess.AgentSessionID)
	if err != nil {
		s.log.Warn("chat history unavailable", "session", sess.ID, "error", err)
		return
	}
	s.replaceChatHistoryLocked(sess, messages)
}

// claudeTranscriptMessages reads projects/*/<id>.jsonl in a Claude config folder.
func claudeTranscriptMessages(configDir, conversationID string) ([]ChatMessage, error) {
	if _, err := uuid.Parse(conversationID); err != nil {
		return nil, errors.New("invalid conversation ID")
	}
	paths, _ := filepath.Glob(filepath.Join(configDir, "projects", "*", conversationID+".jsonl"))
	if len(paths) == 0 {
		return nil, errors.New("transcript not found")
	}
	f, err := os.Open(paths[0])
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var messages []ChatMessage
	tools := map[string]int{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1024*1024), 64*1024*1024)
	for scanner.Scan() {
		var line struct {
			Type        string `json:"type"`
			UUID        string `json:"uuid"`
			IsMeta      bool   `json:"isMeta"`
			IsSidechain bool   `json:"isSidechain"`
			Message     struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(scanner.Bytes(), &line) != nil || line.IsMeta || line.IsSidechain {
			continue
		}
		if line.Type != "user" && line.Type != "assistant" {
			continue
		}
		var blocks []chatContent
		var text string
		if json.Unmarshal(line.Message.Content, &text) == nil {
			blocks = []chatContent{{Type: "text", Text: text}}
		} else if json.Unmarshal(line.Message.Content, &blocks) != nil {
			continue
		}
		var userText []string
		for i, b := range blocks {
			switch {
			case b.Type == "text" && line.Type == "user":
				// Slash commands, their output and reminders are stored as tagged text.
				if t := strings.TrimSpace(b.Text); t != "" && !strings.HasPrefix(t, "<") {
					userText = append(userText, b.Text)
				}
			case b.Type == "text" && strings.TrimSpace(b.Text) != "":
				messages = append(messages, ChatMessage{ID: fmt.Sprintf("%s-%d", line.UUID, i), Role: "assistant", Text: b.Text, Status: "complete"})
			case b.Type == "tool_use":
				tools[b.ID] = len(messages)
				messages = append(messages, ChatMessage{ID: "tool-" + b.ID, Role: "tool", Title: b.Name, Text: jsonText(b.Input), Status: "complete"})
			case b.Type == "tool_result":
				if index, ok := tools[b.ToolUseID]; ok {
					m := &messages[index]
					m.Text += "\n\n" + contentText(b.Content)
					if b.IsError {
						m.Status = "error"
					}
				}
			}
		}
		if len(userText) > 0 {
			messages = append(messages, ChatMessage{ID: line.UUID, Role: "user", Text: strings.Join(userText, "\n\n"), Status: "submitted"})
		}
	}
	return messages, scanner.Err()
}

// codexItem is a Codex thread item, both live and in a resumed thread's turns.
type codexItem struct {
	ID, Type, Text, Command, Cwd, Status, AggregatedOutput, Name, Server, Tool, Query string
	Changes, Arguments, Result                                                        json.RawMessage
	Content                                                                           []struct{ Type, Text string }
}

// codexItemMessage is the display record of a finished Codex item, if it has one.
func codexItemMessage(item codexItem) (ChatMessage, bool) {
	tool := func(title, text string) (ChatMessage, bool) {
		return ChatMessage{ID: "tool-" + item.ID, Role: "tool", Title: title, Text: text, Status: rpcToolStatus(item.Status)}, true
	}
	switch item.Type {
	case "userMessage":
		var parts []string
		for _, c := range item.Content {
			if c.Type == "text" && c.Text != "" {
				parts = append(parts, c.Text)
			}
		}
		if len(parts) == 0 {
			return ChatMessage{}, false
		}
		return ChatMessage{ID: item.ID, Role: "user", Text: strings.Join(parts, "\n\n"), Status: "submitted"}, true
	case "agentMessage":
		if item.Text == "" {
			return ChatMessage{}, false
		}
		return ChatMessage{ID: item.ID, Role: "assistant", Text: item.Text, Status: "complete"}, true
	case "commandExecution":
		text := item.Command
		if item.Cwd != "" {
			text += "\nWorking directory: " + item.Cwd
		}
		if item.AggregatedOutput != "" {
			text += "\n\n" + item.AggregatedOutput
		}
		return tool("Command", text)
	case "fileChange":
		return tool("File changes", jsonText(item.Changes))
	case "mcpToolCall", "dynamicToolCall":
		return tool(strings.TrimSpace(item.Server+" "+item.Tool), strings.TrimSpace(jsonText(item.Arguments)+"\n\n"+jsonText(item.Result)))
	case "webSearch":
		return tool("Web search", item.Query)
	}
	return ChatMessage{}, false
}

// codexTurnMessages rebuilds the display records of a resumed Codex thread.
func codexTurnMessages(turns []struct{ Items []codexItem }) []ChatMessage {
	var messages []ChatMessage
	for _, turn := range turns {
		for _, item := range turn.Items {
			if m, ok := codexItemMessage(item); ok {
				messages = append(messages, m)
			}
		}
	}
	return messages
}

// acpHistory adds one replayed ACP session update to the rebuilt records. Message chunks
// join the record before them when it has the same role; thoughts are not shown.
func acpHistory(messages []ChatMessage, raw json.RawMessage) []ChatMessage {
	var update struct {
		Kind    string `json:"sessionUpdate"`
		Content json.RawMessage
	}
	if json.Unmarshal(raw, &update) != nil {
		return messages
	}
	switch update.Kind {
	case "user_message_chunk", "agent_message_chunk":
		var block struct{ Type, Text string }
		if json.Unmarshal(update.Content, &block) != nil || block.Type != "text" || block.Text == "" {
			return messages
		}
		role, status := "assistant", "complete"
		if update.Kind == "user_message_chunk" {
			role, status = "user", "submitted"
		}
		if n := len(messages); n > 0 && messages[n-1].Role == role {
			messages[n-1].Text += block.Text
			return messages
		}
		return append(messages, ChatMessage{ID: uuid.NewString(), Role: role, Text: block.Text, Status: status})
	case "tool_call", "tool_call_update":
		var tool acpTool
		if json.Unmarshal(raw, &tool) != nil || tool.ToolCallID == "" {
			return messages
		}
		status := "complete"
		if tool.Status != "" {
			status = rpcToolStatus(tool.Status)
		}
		for i := range messages {
			if messages[i].ID == "tool-"+tool.ToolCallID {
				if tool.Title != "" {
					messages[i].Title = tool.Title
				}
				messages[i].Status = status
				if text := tool.text(); text != "" && text != messages[i].Text {
					messages[i].Text += "\n\n" + text
				}
				return messages
			}
		}
		return append(messages, ChatMessage{ID: "tool-" + tool.ToolCallID, Role: "tool", Title: tool.Title, Text: tool.text(), Status: status})
	}
	return messages
}

// piHistory rebuilds the records from the messages Pi's get_messages command returns.
func piHistory(raw json.RawMessage) []ChatMessage {
	var list []struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCallID string          `json:"toolCallId"`
		IsError    bool            `json:"isError"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var messages []ChatMessage
	tools := map[string]int{}
	for _, m := range list {
		switch m.Role {
		case "user":
			if text := contentText(m.Content); strings.TrimSpace(text) != "" {
				messages = append(messages, ChatMessage{ID: uuid.NewString(), Role: "user", Text: text, Status: "submitted"})
			}
		case "assistant":
			var blocks []struct {
				Type, Text, ID, Name string
				Arguments            json.RawMessage
			}
			if json.Unmarshal(m.Content, &blocks) != nil {
				continue
			}
			for _, b := range blocks {
				switch {
				case b.Type == "text" && strings.TrimSpace(b.Text) != "":
					messages = append(messages, ChatMessage{ID: uuid.NewString(), Role: "assistant", Text: b.Text, Status: "complete"})
				case b.Type == "toolCall" && b.ID != "":
					tools[b.ID] = len(messages)
					messages = append(messages, ChatMessage{ID: "tool-" + b.ID, Role: "tool", Title: b.Name, Text: jsonText(b.Arguments), Status: "complete"})
				}
			}
		case "toolResult":
			if index, ok := tools[m.ToolCallID]; ok {
				messages[index].Text += "\n\n" + contentText(m.Content)
				if m.IsError {
					messages[index].Status = "error"
				}
			}
		}
	}
	return messages
}
