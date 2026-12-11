package core

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseConnectors(t *testing.T) {
	output := `Checking MCP server health…

claude.ai Gmail: https://gmailmcp.googleapis.com/mcp/v1 - ✔ Connected
claude.ai Slack: https://mcp.slack.com/mcp - ! Needs authentication
claude.ai Broken: https://example.com/mcp - ✘ Failed to connect
plugin:pdf-viewer:pdf: npx -y @modelcontextprotocol/server-pdf --stdio - ✔ Connected
`
	got := parseConnectors(output)
	want := []BotConnector{{Name: "claude.ai Gmail", Status: "connected"}, {Name: "claude.ai Slack", Status: "needs-auth"}, {Name: "claude.ai Broken", Status: "failed"}}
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

type botDecision struct {
	Behavior     string          `json:"behavior"`
	UpdatedInput json.RawMessage `json:"updatedInput"`
	Message      string          `json:"message"`
}

func askBot(b *Bot, tool string) botDecision {
	raw, _ := json.Marshal(map[string]any{"name": botApproveTool, "arguments": map[string]any{"tool_name": tool, "input": map[string]string{"query": "is:unread"}}})
	result := b.callTool(context.Background(), raw)
	var d botDecision
	_ = json.Unmarshal([]byte(result["content"].([]any)[0].(map[string]string)["text"]), &d)
	return d
}

// answerApprovals answers each connector call that waits for the user, in order.
func answerApprovals(t *testing.T, b *Bot, answers ...bool) {
	go func() {
		for _, allow := range answers {
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
				id := ""
				b.mu.Lock()
				for pending := range b.approvals {
					id = pending
				}
				b.mu.Unlock()
				if id != "" && b.AnswerApproval(id, allow) == nil {
					break
				}
			}
		}
	}()
}

func TestBotApprovesReadsAndAsksBeforeChanges(t *testing.T) {
	var answers []botDecision
	var pending BotStep
	b, events := testBot(t, nil)
	b.engine = claudeEngine{run: func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		answers = append(answers, askBot(b, "mcp__claude_ai_Gmail__search_threads"), askBot(b, "mcp__claude_ai_Gmail__create_draft"), askBot(b, "mcp__claude_ai_Gmail__send_message"), askBot(b, "mcp__claude_ai_Slack__slack_read_channel"))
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
	if askBot(b, "mcp__claude_ai_Gmail__search_threads").Behavior != "deny" || askBot(b, "mcp__claude_ai_Gmail__send_message").Behavior != "deny" {
		t.Fatal("a connector must not be used outside a reply")
	}
	if err := b.AnswerApproval("missing", true); err == nil {
		t.Fatal("answered a request that is not waiting")
	}
	answerApprovals(t, b, true, false)
	if _, err := b.Send("Any new mail?"); err != nil {
		t.Fatal(err)
	}
	state := waitReply(t, b)
	if len(answers) != 4 || answers[0].Behavior != "allow" || string(answers[0].UpdatedInput) != `{"query":"is:unread"}` ||
		answers[1].Behavior != "allow" || answers[2].Behavior != "deny" || answers[3].Behavior != "deny" {
		t.Fatalf("answers = %+v", answers)
	}
	steps := state.Messages[1].Steps
	if len(steps) != 4 || steps[0].Command != "Gmail: search_threads" || steps[0].Error != "" ||
		steps[1].Output != "Allowed by you." || steps[1].Approval != "" || steps[1].Running ||
		steps[2].Error != "Denied by you." || steps[3].Error == "" {
		t.Fatalf("steps = %+v", steps)
	}
	// While it waited, the view saw the call and its arguments.
	for _, s := range events.all() {
		if len(s.Messages) > 1 {
			for _, step := range s.Messages[len(s.Messages)-1].Steps {
				if step.Approval != "" && pending.Approval == "" {
					pending = step
				}
			}
		}
	}
	if pending.Command != "Gmail: create_draft" || !strings.Contains(pending.Input, `"query": "is:unread"`) || !pending.Running {
		t.Fatalf("pending = %+v", pending)
	}
}

func TestBotRoutinesCannotChangeConnectors(t *testing.T) {
	var answer botDecision
	b, _ := testBot(t, nil)
	b.engine = claudeEngine{run: func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		answer = askBot(b, "mcp__claude_ai_Gmail__send_message")
		io.WriteString(out, streamDelta("Done"))
		return nil
	}}
	if _, err := b.SetConnectors([]string{"claude.ai Gmail"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.schedule(time.Now().Add(-time.Minute), scheduleInput{Title: "Mail", Prompt: "Reply to mail.", After: 1}); err != nil {
		t.Fatal(err)
	}
	b.runDueRoutine(time.Now())
	waitReply(t, b)
	if answer.Behavior != "deny" || !strings.Contains(answer.Message, "scheduled task") {
		t.Fatalf("answer = %+v", answer)
	}
}

func TestBotStopDeniesWaitingApproval(t *testing.T) {
	var answer botDecision
	b, _ := testBot(t, nil)
	b.engine = claudeEngine{run: func(ctx context.Context, _ string, _ []string, _ string, out io.Writer) error {
		raw, _ := json.Marshal(map[string]any{"name": botApproveTool, "arguments": map[string]any{"tool_name": "mcp__claude_ai_Gmail__send_message"}})
		result := b.callTool(ctx, raw)
		_ = json.Unmarshal([]byte(result["content"].([]any)[0].(map[string]string)["text"]), &answer)
		return ctx.Err()
	}}
	if _, err := b.SetConnectors([]string{"claude.ai Gmail"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Send("Send it"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		b.mu.Lock()
		waiting := len(b.approvals)
		b.mu.Unlock()
		if waiting > 0 {
			break
		}
	}
	b.Stop()
	waitReply(t, b)
	if answer.Behavior != "deny" {
		t.Fatalf("answer = %+v", answer)
	}
}
