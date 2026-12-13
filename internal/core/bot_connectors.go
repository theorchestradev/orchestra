package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The bot can use the user's claude.ai connectors, such as Gmail or Google Calendar, once
// the user turns them on in Settings. Claude Code loads the connectors itself; every call to
// one goes through botApproveTool. Tools that read run right away; one that changes
// something waits until the user allows that call in the bot's reply, and a scheduled task,
// which nobody is watching, cannot use one.

const (
	botApproveTool = "approve_tool"
	// botApprovalTimeout is how long a call that changes something waits for the user.
	botApprovalTimeout = 10 * time.Minute
	botApprovalInput   = 4 << 10
)

// BotConnector is an MCP server offered by the selected agent.
type BotConnector struct {
	Name   string `json:"name"`
	Label  string `json:"label,omitempty"`
	Status string `json:"status"` // "connected", "needs-auth" or "failed".
}

var botConnectorLine = regexp.MustCompile(`^(claude\.ai [^:]+): .* - (.+)$`)

// parseConnectors reads the claude.ai connectors from `claude mcp list`.
func parseConnectors(output string) []BotConnector {
	connectors := []BotConnector{}
	for _, line := range strings.Split(output, "\n") {
		match := botConnectorLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		status := "failed"
		switch {
		case strings.Contains(match[2], "Connected"):
			status = "connected"
		case strings.Contains(match[2], "authentication"):
			status = "needs-auth"
		}
		connectors = append(connectors, BotConnector{Name: match[1], Status: status})
	}
	return connectors
}

var mcpNameUnsafe = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// connectorToolPrefix is how Claude Code prefixes a server's tool names.
func connectorToolPrefix(name string) string {
	return "mcp__" + mcpNameUnsafe.ReplaceAllString(name, "_") + "__"
}

// Tools whose names start with these verbs only read. Anything else, such as sending,
// creating, labeling or deleting, asks the user first.
var botReadVerbs = []string{"get", "list", "search", "read", "query", "fetch", "find", "download"}

// connectorTool returns the enabled connector a tool belongs to and whether it only reads.
// Tools that do not read need the user's approval for each call.
func connectorTool(enabled []string, tool string) (string, bool) {
	for _, name := range enabled {
		prefix := connectorToolPrefix(name)
		if action, ok := strings.CutPrefix(tool, prefix); ok {
			verb, _, _ := strings.Cut(action, "_")
			return name, slices.Contains(botReadVerbs, strings.ToLower(verb))
		}
	}
	return "", false
}

// ListConnectors lists the MCP servers available for the selected agent.
func (b *Bot) ListConnectors(ctx context.Context) ([]BotConnector, error) {
	b.mu.Lock()
	agent := b.data.Agent
	b.mu.Unlock()
	switch agent {
	case codexAgent.ID:
		return b.listCodexConnectors(ctx)
	case antigravityAgent.ID:
		// The Antigravity engine has only the computer's tools for now.
		return []BotConnector{}, nil
	}
	env := environmentMap()
	executable := agentExecutable(env, "claude")
	if executable == "" {
		return nil, errors.New("Install Claude Code and sign in to use connectors.")
	}
	delete(env, "CLAUDECODE")
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "mcp", "list")
	cmd.Dir, cmd.Env = b.dir, environmentList(env)
	output, err := cmd.Output()
	if err != nil && len(output) == 0 {
		return nil, errors.New("Claude Code could not list your connectors.")
	}
	connectors := parseConnectors(string(output))
	b.mu.Lock()
	defer b.mu.Unlock()
	known := make([]string, 0, len(connectors))
	for _, c := range connectors {
		known = append(known, c.Name)
	}
	if !slices.Equal(known, b.data.KnownConnectors) {
		b.data.KnownConnectors = known
		_, _ = b.changedLocked()
	}
	return connectors, nil
}

// SetConnectors chooses the connectors the bot may read.
func (b *Bot) SetConnectors(names []string) (BotState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.data.Agent == antigravityAgent.ID {
		return BotState{}, errors.New("The Antigravity CLI bot cannot use connectors yet.")
	}
	codex := b.data.Agent == codexAgent.ID
	enabled := []string{}
	for _, name := range names {
		if name != "" && (codex || strings.HasPrefix(name, "claude.ai ")) && !slices.Contains(enabled, name) {
			enabled = append(enabled, name)
		}
	}
	slices.Sort(enabled)
	if codex {
		b.data.CodexConnectors = enabled
	} else {
		b.data.Connectors = enabled
	}
	return b.changedLocked()
}

// approve answers Claude Code's permission check for a tool outside the computer's own.
func (b *Bot) approve(ctx context.Context, raw json.RawMessage) map[string]any {
	var input struct {
		ToolName string          `json:"tool_name"`
		Input    json.RawMessage `json:"input"`
	}
	_ = json.Unmarshal(raw, &input)
	b.mu.Lock()
	enabled := slices.Clone(b.data.Connectors)
	routine := false
	if m := b.messageLocked(b.replying); m != nil {
		routine = m.Routine != ""
	}
	b.mu.Unlock()
	connector, reads := connectorTool(enabled, input.ToolName)
	label := strings.TrimPrefix(connector, "claude.ai ") + ": " + strings.TrimPrefix(input.ToolName, connectorToolPrefix(connector))
	allow := map[string]any{"behavior": "allow", "updatedInput": input.Input}
	deny := func(message string) map[string]any { return map[string]any{"behavior": "deny", "message": message} }
	var decision map[string]any
	switch {
	case connector == "":
		decision = b.deniedStep(input.ToolName, "Not allowed.", deny("This tool is not available to you."))
	case !reads && routine:
		decision = b.deniedStep(label, "Not allowed in a scheduled task.", deny("A scheduled task can only read from the user's connectors. Tell the user what to do instead."))
	case !reads:
		switch b.ask(ctx, label, input.Input) {
		case approvalAllowed:
			decision = allow
		case approvalDenied:
			decision = deny("The user denied this. Do not try it again unless they ask.")
		case approvalUnanswered:
			decision = deny("The user did not answer in time. Tell them what you wanted to do.")
		default:
			decision = deny("The bot is not replying.")
		}
	default:
		// Steps show the user what the bot read; only a reply in progress may use a connector.
		decision = allow
		if b.step(label, func(*BotStep) map[string]any { return nil }) != nil {
			decision = deny("The bot is not replying.")
		}
	}
	text, _ := json.Marshal(decision)
	return toolText(string(text), false)
}

// deniedStep records a refused connector call on the reply in progress.
func (b *Bot) deniedStep(label, reason string, decision map[string]any) map[string]any {
	b.step(label, func(s *BotStep) map[string]any {
		s.Error = reason
		return nil
	})
	return decision
}

type approval int

const (
	approvalNotReplying approval = iota
	approvalAllowed
	approvalDenied
	approvalUnanswered
)

// ask shows a connector call that changes something in the reply in progress and waits for
// the user to allow or deny it. Stopping the reply, closing the bot or a long wait denies it.
func (b *Bot) ask(ctx context.Context, label string, input json.RawMessage) approval {
	id := uuid.NewString()
	answer := make(chan bool, 1)
	b.mu.Lock()
	reply := b.replying
	m := b.messageLocked(reply)
	if m == nil {
		b.mu.Unlock()
		return approvalNotReplying
	}
	m.Steps = append(m.Steps, BotStep{Command: label, Running: true, Approval: id, Input: approvalText(input)})
	index := len(m.Steps) - 1
	if b.approvals == nil {
		b.approvals = map[string]chan bool{}
	}
	b.approvals[id] = answer
	// The request is news until the user sees it, like a finished reply.
	b.data.Unread = true
	_, _ = b.changedLocked()
	b.mu.Unlock()

	result := approvalUnanswered
	timer := time.NewTimer(botApprovalTimeout)
	defer timer.Stop()
	select {
	case allowed := <-answer:
		result = approvalDenied
		if allowed {
			result = approvalAllowed
		}
	case <-ctx.Done():
	case <-b.ctx.Done():
	case <-timer.C:
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.approvals, id)
	if m := b.messageLocked(reply); m != nil && index < len(m.Steps) && m.Steps[index].Approval == id {
		s := &m.Steps[index]
		s.Running, s.Approval = false, ""
		switch result {
		case approvalAllowed:
			s.Output = "Allowed by you."
		case approvalDenied:
			s.Error = "Denied by you."
		default:
			s.Error = "Not answered."
		}
		b.emitLocked()
	}
	return result
}

// AnswerApproval allows or denies a connector call waiting in the reply in progress.
func (b *Bot) AnswerApproval(id string, allow bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	answer, ok := b.approvals[id]
	if !ok {
		return errors.New("This request is no longer waiting for an answer.")
	}
	delete(b.approvals, id)
	answer <- allow
	return nil
}

// approvalText is a call's arguments as indented JSON, trimmed for the user to read.
func approvalText(input json.RawMessage) string {
	var out bytes.Buffer
	if json.Indent(&out, input, "", "  ") != nil {
		out.Reset()
		out.Write(input)
	}
	text := out.String()
	if len(text) > botApprovalInput {
		cut := botApprovalInput
		for cut > 0 && !utf8RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut] + "\n…"
	}
	if text == "null" {
		return ""
	}
	return text
}
