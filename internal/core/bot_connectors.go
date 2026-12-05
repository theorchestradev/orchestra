package core

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The bot can read the user's claude.ai connectors, such as Gmail or Google Calendar, once
// the user turns them on in Settings. Claude Code loads the connectors itself; every call to
// one goes through botApproveTool, which allows only tools that read.

const botApproveTool = "approve_tool"

// BotConnector is a claude.ai connector the signed-in Claude Code can use.
type BotConnector struct {
	Name   string `json:"name"`   // As Claude Code names it, such as "claude.ai Gmail".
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
// creating, labeling or deleting, is refused.
var botReadVerbs = []string{"get", "list", "search", "read", "query", "fetch", "find", "download"}

// connectorTool returns the enabled connector a tool belongs to and whether it only reads.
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

// ListConnectors asks Claude Code for the user's claude.ai connectors.
func (b *Bot) ListConnectors(ctx context.Context) ([]BotConnector, error) {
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
	enabled := []string{}
	for _, name := range names {
		if strings.HasPrefix(name, "claude.ai ") && !slices.Contains(enabled, name) {
			enabled = append(enabled, name)
		}
	}
	slices.Sort(enabled)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data.Connectors = enabled
	return b.changedLocked()
}

// approve answers Claude Code's permission check for a tool outside the computer's own.
func (b *Bot) approve(raw json.RawMessage) map[string]any {
	var input struct {
		ToolName string          `json:"tool_name"`
		Input    json.RawMessage `json:"input"`
	}
	_ = json.Unmarshal(raw, &input)
	b.mu.Lock()
	enabled := slices.Clone(b.data.Connectors)
	b.mu.Unlock()
	connector, reads := connectorTool(enabled, input.ToolName)
	label := strings.TrimPrefix(connector, "claude.ai ") + ": " + strings.TrimPrefix(input.ToolName, connectorToolPrefix(connector))
	decision := map[string]any{"behavior": "allow", "updatedInput": input.Input}
	switch {
	case connector == "":
		label = input.ToolName
		decision = map[string]any{"behavior": "deny", "message": "This tool is not available to you."}
	case !reads:
		decision = map[string]any{"behavior": "deny", "message": "You may only read from the user's connectors. Tell the user what to do instead."}
	}
	// Steps show the user what the bot read; only a reply in progress may use a connector.
	if b.step(label, func(s *BotStep) map[string]any {
		if decision["behavior"] == "deny" {
			s.Error = "Not allowed: the bot can only read."
		}
		return nil
	}) != nil {
		decision = map[string]any{"behavior": "deny", "message": "The bot is not replying."}
	}
	text, _ := json.Marshal(decision)
	return toolText(string(text), false)
}
