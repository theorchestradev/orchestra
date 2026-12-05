package core

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestParseConnectors(t *testing.T) {
	output := `Checking MCP server health…

claude.ai Gmail: https://gmailmcp.googleapis.com/mcp/v1 - ✔ Connected
claude.ai Slack: https://mcp.slack.com/mcp - ! Needs authentication
claude.ai Broken: https://example.com/mcp - ✘ Failed to connect
plugin:pdf-viewer:pdf: npx -y @modelcontextprotocol/server-pdf --stdio - ✔ Connected
`
	got := parseConnectors(output)
	want := []BotConnector{{"claude.ai Gmail", "connected"}, {"claude.ai Slack", "needs-auth"}, {"claude.ai Broken", "failed"}}
	if !slices.Equal(got, want) {
		t.Fatalf("connectors = %+v", got)
	}
}

func TestConnectorToolAllowsOnlyReads(t *testing.T) {
	enabled := []string{"claude.ai Gmail", "claude.ai Google Calendar"}
	for tool, want := range map[string]bool{
		"mcp__claude_ai_Gmail__search_threads":           true,
		"mcp__claude_ai_Gmail__get_message":              true,
		"mcp__claude_ai_Google_Calendar__list_events":    true,
		"mcp__claude_ai_Gmail__send_message":             false,
		"mcp__claude_ai_Gmail__trash_thread":             false,
		"mcp__claude_ai_Google_Calendar__create_event":   false,
		"mcp__claude_ai_Google_Drive__read_file_content": false, // Not enabled.
	} {
		connector, reads := connectorTool(enabled, tool)
		if (connector != "" && reads) != want {
			t.Errorf("%s: connector %q reads %v", tool, connector, reads)
		}
	}
}

func TestBotTurnLoadsOnlyEnabledConnectors(t *testing.T) {
	plain := botTurn{tools: "{}"}.args()
	if !slices.Contains(plain, "--strict-mcp-config") || slices.Contains(plain, "--permission-prompt-tool") {
		t.Fatalf("plain args = %q", plain)
	}
	args := botTurn{tools: "{}", connectors: []string{"claude.ai Gmail"}, known: []string{"claude.ai Gmail", "claude.ai Slack"}}.args()
	joined := strings.Join(args, " ")
	if slices.Contains(args, "--strict-mcp-config") ||
		!strings.Contains(joined, "--permission-prompt-tool mcp__computer__approve_tool") ||
		!strings.Contains(joined, "--disallowedTools mcp__claude_ai_Slack") ||
		strings.Contains(joined, "--disallowedTools mcp__claude_ai_Gmail") {
		t.Fatalf("args = %q", args)
	}
}

func TestBotApprovesOnlyReadsWhileReplying(t *testing.T) {
	type decision struct {
		Behavior     string          `json:"behavior"`
		UpdatedInput json.RawMessage `json:"updatedInput"`
	}
	ask := func(b *Bot, tool string) decision {
		raw, _ := json.Marshal(map[string]any{"name": botApproveTool, "arguments": map[string]any{"tool_name": tool, "input": map[string]string{"query": "is:unread"}}})
		result := b.callTool(context.Background(), raw)
		var d decision
		_ = json.Unmarshal([]byte(result["content"].([]any)[0].(map[string]string)["text"]), &d)
		return d
	}
	var answers []decision
	b, _ := testBot(t, nil)
	b.engine = claudeEngine{run: func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		answers = append(answers, ask(b, "mcp__claude_ai_Gmail__search_threads"), ask(b, "mcp__claude_ai_Gmail__send_message"), ask(b, "mcp__claude_ai_Slack__slack_read_channel"))
		io.WriteString(out, streamDelta("Done"))
		return nil
	}}
	if _, err := b.SetConnectors([]string{"claude.ai Gmail", "plugin:other"}); err != nil {
		t.Fatal(err)
	}
	if b.Snapshot().Connectors[0] != "claude.ai Gmail" || len(b.Snapshot().Connectors) != 1 {
		t.Fatalf("connectors = %q", b.Snapshot().Connectors)
	}
	if !strings.Contains(b.systemPromptLocked(), "read the user's Gmail") {
		t.Fatal("the system prompt must name the connectors")
	}
	if ask(b, "mcp__claude_ai_Gmail__search_threads").Behavior != "deny" {
		t.Fatal("a connector must not be used outside a reply")
	}
	if _, err := b.Send("Any new mail?"); err != nil {
		t.Fatal(err)
	}
	state := waitReply(t, b)
	if len(answers) != 3 || answers[0].Behavior != "allow" || string(answers[0].UpdatedInput) != `{"query":"is:unread"}` || answers[1].Behavior != "deny" || answers[2].Behavior != "deny" {
		t.Fatalf("answers = %+v", answers)
	}
	steps := state.Messages[1].Steps
	if len(steps) != 3 || steps[0].Command != "Gmail: search_threads" || steps[0].Error != "" || steps[1].Error == "" {
		t.Fatalf("steps = %+v", steps)
	}
}
