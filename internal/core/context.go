package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// SessionContext is the latest reading of how much of the model's context window the
// session's conversation occupies. It is transient: never saved or sent to analytics.
type SessionContext struct {
	// Tokens is the agent's estimate, or nil when the agent reports it as unknown.
	Tokens *int64 `json:"tokens"`
	// Window is the model's context window in tokens, or 0 when unknown.
	Window     int64  `json:"window,omitempty"`
	Model      string `json:"model,omitempty"`
	ObservedAt int64  `json:"observedAt"` // Unix milliseconds
}

// contextObservation is version 1 of the file an agent extension writes.
type contextObservation struct {
	Version        int    `json:"version"`
	ConversationID string `json:"conversationID"`
	Model          string `json:"model"`
	Tokens         *int64 `json:"tokens"`
	ContextWindow  *int64 `json:"contextWindow"`
	ObservedAt     int64  `json:"observedAt"`
}

func sessionContextFile(runtimeDir, id string) string {
	return filepath.Join(runtimeDir, id+".context")
}

// errContextMismatch is expected briefly after a conversation change, before the new reading.
var errContextMismatch = errors.New("conversation mismatch")

// parseContextObservation accepts only a complete reading for the given conversation.
func parseContextObservation(data []byte, conversationID string) (*SessionContext, error) {
	var o contextObservation
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&o); err != nil {
		return nil, err
	}
	switch {
	case o.Version != 1:
		return nil, errors.New("unsupported version")
	case conversationID == "" || o.ConversationID != conversationID:
		return nil, errContextMismatch
	case o.ObservedAt <= 0:
		return nil, errors.New("missing observation time")
	case o.ContextWindow != nil && *o.ContextWindow <= 0:
		return nil, errors.New("invalid context window")
	case o.Tokens != nil && (*o.Tokens < 0 || o.ContextWindow == nil):
		return nil, errors.New("invalid token count")
	case len(o.Model) > 256:
		return nil, errors.New("invalid model")
	}
	c := &SessionContext{Tokens: o.Tokens, Model: o.Model, ObservedAt: o.ObservedAt}
	if o.ContextWindow != nil {
		c.Window = *o.ContextWindow
	}
	return c, nil
}

// readContextLocked updates the session's context reading when its file changed.
func (s *Store) readContextLocked(sess *Session, t *TerminalSession) bool {
	if spec := agentSpecs[sess.Agent]; spec == nil || !spec.ReportsContext || t.contextFile == "" {
		return false
	}
	data, err := os.ReadFile(t.contextFile)
	if err != nil {
		data = nil
	}
	// The reading also depends on the conversation, which changes with /new or /resume.
	if t.contextRead && bytes.Equal(data, t.contextData) && t.contextConversation == sess.AgentSessionID {
		return false
	}
	t.contextRead, t.contextData, t.contextConversation = true, data, sess.AgentSessionID
	var reading *SessionContext
	if data != nil {
		if reading, err = parseContextObservation(data, sess.AgentSessionID); err != nil && err != errContextMismatch {
			t.log.Warn("context reading rejected", "agent", sess.Agent, "error", err)
			reading = nil
		}
	}
	if sameContext(sess.Context, reading) {
		return false
	}
	sess.Context = reading
	return true
}

func sameContext(a, b *SessionContext) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Window == b.Window && a.Model == b.Model && a.ObservedAt == b.ObservedAt &&
		(a.Tokens == nil) == (b.Tokens == nil) && (a.Tokens == nil || *a.Tokens == *b.Tokens)
}

// clearContext forgets the session's reading and the file of its previous launch.
func clearContext(sess *Session, t *TerminalSession) {
	sess.Context = nil
	if t.contextFile != "" {
		_ = os.Remove(t.contextFile)
	}
}
