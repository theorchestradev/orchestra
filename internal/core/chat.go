package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ChatMessage is the shared presentation model. Provider protocol records stay in Go.
type ChatMessage struct {
	ID      string   `json:"id"`
	Role    string   `json:"role"`
	Text    string   `json:"text"`
	Title   string   `json:"title,omitempty"`
	Status  string   `json:"status,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Options []string `json:"options,omitempty"`
	// Tool names the tool a permission request is for, when it can be allowed for the session.
	Tool string `json:"tool,omitempty"`
}

const (
	chatRecordLimit    = 128 * 1024
	chatHistoryBytes   = 4 * 1024 * 1024
	chatHistoryRecords = 512
)

type ChatSnapshot struct {
	ID       string        `json:"id"`
	Revision int64         `json:"revision"`
	Messages []ChatMessage `json:"messages"`
	Dropped  []string      `json:"dropped,omitempty"`
	Message  *ChatMessage  `json:"message,omitempty"`
	Busy     bool          `json:"busy"`
	Ready    bool          `json:"ready"`
}
type chatRequest struct {
	messageID, kind string
	input           json.RawMessage
	options         []string
	allowID, denyID string
	// tool is the Claude tool a permission request is for.
	tool string
	// An agent's questions are shown one at a time: question is the one on screen, questions
	// follow it and answers collects the replies, keyed by question.
	question  string
	questions []chatQuestion
	answers   map[string]string
}

// chatQuestion is one of the questions Claude asks with its AskUserQuestion tool.
type chatQuestion struct {
	Question string `json:"question"`
	Options  []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
	} `json:"options"`
}
type chatRuntime struct {
	pending     []byte
	assistantID string
	blocks      map[int]string
	requests    map[string]chatRequest
	// allowedTools holds the tools the user allowed for as long as this chat runs.
	allowedTools map[string]bool
	busy, ready  bool
	startupError string
	rpc          rpcChatState
}

// Every adapter describes transport and normalization; the view never checks agent IDs.
type agentChatSpec struct {
	command   func(launch) string
	start     func(*TerminalSession) error
	prompt    func(*TerminalSession, string) any
	interrupt func(*TerminalSession) any
	handle    func(*Store, *Session, *TerminalSession, []byte)
	respond   func(string, chatRequest, string, bool, bool) any
}

func supportsChat(agent string) bool {
	spec := agentSpecs[agent]
	return spec != nil && spec.Chat != nil
}

// chatOrCLI opens sessions that work beside a view, like decks and documents, in chat
// whenever the agent supports it.
func chatOrCLI(agent string) string {
	if supportsChat(agent) {
		return "chat"
	}
	return "cli"
}

func validateSessionMode(agent, mode string) error {
	switch mode {
	case "", "cli":
		return nil
	case "chat":
		if supportsChat(agent) {
			return nil
		}
		return errors.New("Chat is unavailable for this agent. Use CLI.")
	default:
		return errors.New("Unknown interface mode.")
	}
}

func writeChat(t *TerminalSession, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := t.proc.Write(append(data, '\n')); err != nil {
		// A failed write may have left the provider with a partial JSON frame.
		t.terminate()
		return fmt.Errorf("Could not send data to the agent: %w", err)
	}
	return nil
}
func (s *Store) ChatSnapshot(id string) (ChatSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return ChatSnapshot{}, err
	}
	out := s.chatSnapshotLocked(sess)
	out.Messages = slices.Clone(sess.ChatMessages)
	return out, nil
}
func (s *Store) chatSnapshotLocked(sess *Session) ChatSnapshot {
	out := ChatSnapshot{ID: sess.ID, Revision: sess.chatRevision}
	if t := s.terminals[sess.ID]; t != nil && t.chat != nil && !t.stopped {
		out.Busy, out.Ready = t.chat.busy, t.chat.ready
	}
	return out
}
func (s *Store) emitChatLocked(sess *Session, message *ChatMessage, dropped ...string) {
	sess.chatRevision++
	out := s.chatSnapshotLocked(sess)
	out.Dropped = dropped
	if message != nil {
		copy := *message
		out.Message = &copy
	}
	s.emit("chat", out)
}
func limitChatMessage(message ChatMessage) ChatMessage {
	if message.ID == "" {
		message.ID = uuid.NewString()
	}
	if message.Role != "user" && len(message.Text) > chatRecordLimit {
		message.Text = strings.ToValidUTF8(message.Text[:chatRecordLimit], "") + "\n[Display truncated]"
	}
	if len(message.Title) > 2048 {
		message.Title = strings.ToValidUTF8(message.Title[:2048], "") + "…"
	}
	return message
}
func (s *Store) chatMessageLocked(sess *Session, message ChatMessage) {
	message = limitChatMessage(message)
	index := slices.IndexFunc(sess.ChatMessages, func(old ChatMessage) bool { return old.ID == message.ID })
	if index < 0 {
		sess.ChatMessages = append(sess.ChatMessages, message)
	} else {
		sess.ChatMessages[index] = message
	}
	dropped := trimChatHistory(sess, message.ID)
	s.emitChatLocked(sess, &message, dropped...)
}

// Keep the newest display records, with pending user decisions pinned until they resolve.
// Pending requests are independently bounded by the adapter input limit.
func trimChatHistory(sess *Session, newest string) []string {
	size := func(m ChatMessage) int {
		total := len(m.Text) + len(m.Title) + len(m.ID)
		for _, option := range m.Options {
			total += len(option)
		}
		return total
	}
	total := 0
	for _, message := range sess.ChatMessages {
		total += size(message)
	}
	var dropped []string
	for i := 0; i < len(sess.ChatMessages) && (total > chatHistoryBytes || len(sess.ChatMessages) > chatHistoryRecords); {
		message := sess.ChatMessages[i]
		if message.ID == newest || message.Status == "pending" {
			i++
			continue
		}
		total -= size(message)
		dropped = append(dropped, message.ID)
		sess.ChatMessages = slices.Delete(sess.ChatMessages, i, i+1)
	}
	return dropped
}
func chatIncomplete(status string) bool {
	return status == "streaming" || status == "running" || status == "pending"
}
func (s *Store) chatTextLocked(sess *Session, id, delta string) {
	for _, message := range sess.ChatMessages {
		if message.ID == id {
			message.Text += delta
			s.chatMessageLocked(sess, message)
			return
		}
	}
	s.chatMessageLocked(sess, ChatMessage{ID: id, Role: "assistant", Text: delta, Status: "streaming"})
}
func (s *Store) finishChatMessagesLocked(sess *Session) {
	for i := range sess.ChatMessages {
		m := &sess.ChatMessages[i]
		if chatIncomplete(m.Status) {
			m.Status = "interrupted"
			s.emitChatLocked(sess, m)
		}
	}
}
func (s *Store) saveChatLocked(sess *Session) {
	if err := s.saveLocked(); err != nil {
		s.state.Error = err.Error()
		s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: "Could not save chat history: " + err.Error()})
	}
}
func (s *Store) readyChatLocked(sess *Session, t *TerminalSession) {
	if t.chat.ready || t.stopped {
		return
	}
	t.chat.ready = true
	sess.Activity = "waiting"
	if sess.Agent == "claude" {
		s.loadClaudeChatHistoryLocked(sess)
	}
	if !t.resumed && sess.InitialPrompt != "" {
		if err := s.sendChatLocked(sess, t, sess.InitialPrompt); err != nil {
			s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: err.Error()})
		}
	}
	s.emitChatLocked(sess, nil)
	s.changedLocked()
	s.deliverLocked(sess.ID)
}
func (s *Store) endChatTurnLocked(sess *Session, t *TerminalSession) {
	clear(t.chat.requests)
	t.chat.busy = false
	t.chat.assistantID = ""
	s.finishChatMessagesLocked(sess)
	sess.Activity = "waiting"
	s.emitChatLocked(sess, nil)
	s.saveChatLocked(sess)
	s.changedLocked()
	s.deliverLocked(sess.ID)
}
func (s *Store) readChatLocked(id string, t *TerminalSession, data []byte) {
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return
	}
	c := t.chat
	c.pending = append(c.pending, data...)
	for {
		i := bytes.IndexByte(c.pending, '\n')
		if i < 0 {
			break
		}
		line := bytes.TrimSpace(c.pending[:i])
		if len(line) > 8*1024*1024 {
			sess.ExitMessage = "The agent sent an oversized protocol record."
			t.terminate()
			break
		}
		if len(line) > 0 {
			agentSpecs[sess.Agent].Chat.handle(s, sess, t, line)
		}
		c.pending = c.pending[i+1:]
		if t.stopped {
			break
		}
	}
	if len(c.pending) == 0 {
		c.pending = nil
	}
	if len(c.pending) > 8*1024*1024 || t.stopped {
		if !t.stopped {
			sess.ExitMessage = "The agent sent an oversized protocol record."
		}
		t.terminate()
		c.pending = nil
	}
}
func (s *Store) chatDiagnostic(id string, t *TerminalSession, data []byte) {
	data = ansiPattern.ReplaceAll(data, nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.terminals[id] != t || t.stopped {
		return
	}
	_, sess, err := s.sessionLocked(id)
	if err == nil && len(bytes.TrimSpace(data)) > 0 {
		// Diagnostics are text only, never executable protocol records.
		if !t.chat.ready && len(t.chat.startupError) < 4096 {
			t.chat.startupError += string(data[:min(len(data), 4096)])
		}
		s.chatMessageLocked(sess, ChatMessage{Role: "diagnostic", Text: string(data)})
	}
}
func (s *Store) SendChat(id, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return err
	}
	return s.sendChatLocked(sess, s.terminals[id], text)
}
func chatAvailable(sess *Session, t *TerminalSession) error {
	if t == nil || t.chat == nil || t.stopped || !sess.Running {
		return errors.New("Chat session is not running.")
	}
	if !t.chat.ready {
		return errors.New("The agent is still connecting.")
	}
	if t.chat.busy || len(t.chat.requests) > 0 {
		return errors.New("Wait for the current turn or interrupt it first.")
	}
	return nil
}
func (s *Store) sendChatLocked(sess *Session, t *TerminalSession, text string) error {
	if err := chatAvailable(sess, t); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" || len(text) > 1024*1024 {
		return errors.New("Enter a message of at most 1 MiB.")
	}
	// Persist the accepted input before sending it. A crash never replays it.
	previous := sess.ChatMessages
	previousCodex, previousClaude := sess.CodexChatUnmaterialized, sess.ClaudeChatUnmaterialized
	sess.CodexChatUnmaterialized, sess.ClaudeChatUnmaterialized = false, false
	message := ChatMessage{ID: uuid.NewString(), Role: "user", Text: text, Status: "submitted"}
	sess.ChatMessages = append(slices.Clone(previous), message)
	dropped := trimChatHistory(sess, message.ID)
	if err := s.saveLocked(); err != nil {
		sess.ChatMessages = previous
		sess.CodexChatUnmaterialized, sess.ClaudeChatUnmaterialized = previousCodex, previousClaude
		return err
	}
	if err := writeChat(t, agentSpecs[sess.Agent].Chat.prompt(t, text)); err != nil {
		sess.ChatMessages = previous
		sess.CodexChatUnmaterialized, sess.ClaudeChatUnmaterialized = previousCodex, previousClaude
		s.saveChatLocked(sess)
		return err
	}
	t.chat.busy = true
	sess.Activity = "working"
	s.emitChatLocked(sess, &message, dropped...)
	s.changedLocked()
	return nil
}

// SetChatDraft tracks composer occupancy only, so auto-delivery waits for a draft to clear.
func (s *Store) SetChatDraft(id string, hasDraft bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.terminals[id]; t != nil && t.chat != nil && !t.stopped {
		t.draft = 0
		if hasDraft {
			t.draft = 1
		} else {
			s.deliverLocked(id)
		}
	}
}

func (s *Store) InterruptChat(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return err
	}
	t := s.terminals[id]
	if t == nil || t.chat == nil || t.stopped || !t.chat.busy && len(t.chat.requests) == 0 {
		return errors.New("There is no active turn to interrupt.")
	}
	adapter := agentSpecs[sess.Agent].Chat
	if message := adapter.interrupt(t); message != nil {
		if err := writeChat(t, message); err != nil {
			return err
		}
	}
	// Extension dialogs may outlive the model run they were opened for.
	for id, req := range t.chat.requests {
		if err := writeChat(t, adapter.respond(id, req, "", false, true)); err != nil {
			return err
		}
		s.resolveChatRequestLocked(sess, t, id, "cancelled")
	}
	return nil
}
func (s *Store) declineChatRequestLocked(sess *Session, t *TerminalSession, id string) {
	_ = writeChat(t, agentSpecs[sess.Agent].Chat.respond(id, chatRequest{}, "", false, true))
	s.chatMessageLocked(sess, ChatMessage{Role: "diagnostic", Text: "An agent request could not be displayed and was declined. Resume in CLI to use this interaction."})
}
func (s *Store) addChatRequestLocked(sess *Session, t *TerminalSession, id string, req chatRequest, title, text string, timeout time.Duration) {
	size := len(text)
	for _, option := range req.options {
		size += len(option)
	}
	if _, exists := t.chat.requests[id]; exists {
		return
	}
	if id == "" || len(id) > 256 || len(title) > 2048 || size > chatRecordLimit || len(req.options) > 200 || len(t.chat.requests) >= 16 {
		s.declineChatRequestLocked(sess, t, id)
		return
	}
	req.messageID = uuid.NewString()
	t.chat.requests[id] = req
	s.chatMessageLocked(sess, ChatMessage{ID: req.messageID, Role: "permission", Title: title,
		Text: text, Kind: req.kind, Options: req.options, Tool: req.tool, Status: "pending"})
	if timeout > 0 {
		time.AfterFunc(timeout, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.terminals[sess.ID] == t && !t.stopped && t.chat.requests[id].messageID == req.messageID {
				s.resolveChatRequestLocked(sess, t, id, "expired")
			}
		})
	}
}
func (s *Store) resolveChatRequestLocked(sess *Session, t *TerminalSession, id, status string) {
	req, ok := t.chat.requests[id]
	if !ok {
		return
	}
	delete(t.chat.requests, id)
	for _, m := range sess.ChatMessages {
		if m.ID == req.messageID {
			m.Status = status
			s.chatMessageLocked(sess, m)
			break
		}
	}
}
func (s *Store) RespondChat(id, messageID, value string, allow, cancelled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return err
	}
	t := s.terminals[id]
	if t == nil || t.chat == nil || t.stopped {
		return errors.New("Chat session is not running.")
	}
	var requestID string
	var req chatRequest
	for id, pending := range t.chat.requests {
		if pending.messageID == messageID {
			requestID, req = id, pending
			break
		}
	}
	if requestID == "" {
		return errors.New("This request is no longer pending.")
	}
	if len(value) > 1024*1024 {
		return errors.New("Response is too large.")
	}
	if req.kind == "select" && !cancelled && !slices.Contains(req.options, value) {
		return errors.New("Choose an offered option.")
	}
	if req.question != "" && !cancelled {
		req.answers[req.question] = value
		if len(req.questions) > 0 {
			s.resolveChatRequestLocked(sess, t, requestID, "answered")
			s.askChatQuestionLocked(sess, t, requestID, req.input, req.questions, req.answers)
			s.saveChatLocked(sess)
			return nil
		}
	}
	if err = writeChat(t, agentSpecs[sess.Agent].Chat.respond(requestID, req, value, allow, cancelled)); err != nil {
		return err
	}
	status := "answered"
	switch {
	case cancelled:
		status = "cancelled"
	case req.kind == "permission" || req.kind == "confirm":
		status = "denied"
		if allow {
			status = "allowed"
		}
	}
	s.resolveChatRequestLocked(sess, t, requestID, status)
	s.saveChatLocked(sess)
	return nil
}

// AllowChatForSession allows a permission request and lets its tool run without asking again
// until the chat stops.
func (s *Store) AllowChatForSession(id, messageID string) error {
	s.mu.Lock()
	t := s.terminals[id]
	if t != nil && t.chat != nil {
		for _, req := range t.chat.requests {
			if req.messageID == messageID && req.kind == "permission" && req.tool != "" {
				if t.chat.allowedTools == nil {
					t.chat.allowedTools = map[string]bool{}
				}
				t.chat.allowedTools[req.tool] = true
			}
		}
	}
	s.mu.Unlock()
	return s.RespondChat(id, messageID, "", true, false)
}

// askChatQuestionLocked shows the first of an agent's questions as a choice of its options.
func (s *Store) askChatQuestionLocked(sess *Session, t *TerminalSession, id string, input json.RawMessage, questions []chatQuestion, answers map[string]string) {
	q := questions[0]
	var labels, descriptions []string
	for _, option := range q.Options {
		labels = append(labels, option.Label)
		if option.Description != "" {
			descriptions = append(descriptions, option.Label+": "+option.Description)
		}
	}
	s.addChatRequestLocked(sess, t, id, chatRequest{kind: "select", input: input, options: labels,
		question: q.Question, questions: questions[1:], answers: answers}, q.Question, strings.Join(descriptions, "\n"), 0)
}

// StopSession waits outside Store's lock so the reader can reap and save the process.
func (s *Store) StopSession(id string) (State, error) {
	s.mu.Lock()
	_, _, err := s.sessionLocked(id)
	t := s.terminals[id]
	if err != nil {
		s.mu.Unlock()
		return State{}, err
	}
	if t == nil {
		out := s.snapshotLocked()
		s.mu.Unlock()
		return out, nil
	}
	t.terminate()
	s.mu.Unlock()
	select {
	case <-t.done:
	case <-time.After(5 * time.Second):
		return State{}, errors.New("The session is still stopping.")
	}
	return s.Snapshot(), nil
}
func (s *Store) SetSessionMode(id, mode string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return State{}, err
	}
	if mode == "" {
		return State{}, errors.New("Unknown interface mode.")
	}
	if sess.Running {
		return State{}, errors.New("Stop the session before changing its interface.")
	}
	if err := validateSessionMode(sess.Agent, mode); err != nil {
		return State{}, err
	}
	if sess.HasLaunched && sess.AgentSessionID == "" {
		return State{}, errors.New("The conversation ID is unavailable. Start a new session to choose another interface.")
	}
	if mode == "chat" {
		if err := s.checkChatHostLocked(sess); err != nil {
			return State{}, err
		}
	}
	previous, previousPending := sess.InterfaceMode, sess.ChatHistoryPending
	sess.InterfaceMode = mode
	// The CLI may have continued the conversation, so Chat rebuilds its records on start.
	sess.ChatHistoryPending = mode == "chat" && (previous != "chat" || previousPending) && sess.HasLaunched && !sess.ClaudeChatUnmaterialized &&
		slices.Contains([]string{"claude", "codex", "pi", "antigravity"}, sess.Agent)
	if err = s.saveLocked(); err != nil {
		sess.InterfaceMode, sess.ChatHistoryPending = previous, previousPending
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

// SetSessionModel changes the model and effort the session's next launch passes to the agent.
// Chat stops a running session first and resumes the same conversation after the change.
func (s *Store) SetSessionModel(id, model, effort string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return State{}, err
	}
	if sess.Running {
		return State{}, errors.New("Stop the session before changing its model.")
	}
	if err := validateLaunch(sess.Agent, model, effort); err != nil {
		return State{}, err
	}
	if err := validateModelEffort(sess.Agent, model, effort); err != nil {
		return State{}, err
	}
	previousModel, previousEffort := sess.Model, sess.Effort
	sess.Model, sess.Effort = model, effort
	if err = s.saveLocked(); err != nil {
		sess.Model, sess.Effort = previousModel, previousEffort
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}
func protocolError(s *Store, sess *Session, err error) {
	s.chatMessageLocked(sess, ChatMessage{Role: "error", Text: fmt.Sprintf("Could not read an agent event: %v", err)})
}
