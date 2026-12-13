//go:build !windows

package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const antigravityBotScript = `#!/bin/sh
case " $* " in *' acp '*' --cli_dir_name orchestra-bot '*) ;; *) exit 1 ;; esac
grep -q '"deny":\["command(\*)","read_file(\*)","write_file(\*)","read_url(\*)","execute_url(\*)","download_url(\*)"\]' "$ORCHESTRA_TEST_AGY_SETTINGS" || exit 1
while IFS= read -r frame; do
  case "$frame" in
    *'"method":"initialize"'*)
      printf '%s\n' '{"jsonrpc":"2.0","id":"initialize","result":{"protocolVersion":1,"agentCapabilities":{"sessionCapabilities":{"resume":{}},"mcpCapabilities":{"http":true}}}}' ;;
    *'"method":"session/resume"'*)
      printf '%s\n' '{"jsonrpc":"2.0","id":"session","error":{"code":-32603,"message":"Conversation not found"}}' ;;
    *'"method":"session/new"'*)
      case "$frame" in *'"headers":[{"name":"Authorization","value":"Bearer fixture-token"}]'*'"name":"computer","type":"http","url":"http://127.0.0.1:1234/mcp"'*) ;; *) exit 1 ;; esac
      case "$frame" in *'"_meta":{"antigravity":{"systemPrompt":{"append":"fixture system"}}}'*) ;; *) exit 1 ;; esac
      printf '%s\n' '{"jsonrpc":"2.0","id":"session","result":{"sessionId":"agy-1","configOptions":[{"id":"model","category":"model","currentValue":"gemini-4-neon","options":[{"value":"gemini-4-neon"},{"value":"gemini-4-carbon"}]},{"id":"thought_level","category":"thought_level","currentValue":"high","options":[{"value":"low"},{"value":"high"}]}]}}' ;;
    *'"method":"session/set_config_option"'*'"configId":"model"'*'"value":"gemini-4-carbon"'*|*'"method":"session/set_config_option"'*'"configId":"thought_level"'*'"value":"low"'*)
      printf '%s\n' '{"jsonrpc":"2.0","id":"configuration","result":{}}' ;;
    *'"method":"session/set_config_option"'*)
      exit 1 ;;
    *'"method":"session/prompt"'*)
      case "$frame" in *'"text":"fixture prompt"'*'"sessionId":"agy-1"'*) ;; *) exit 1 ;; esac
      printf '%s\n' '{"jsonrpc":"2.0","id":7,"method":"session/request_permission","params":{"sessionId":"agy-1","toolCall":{"toolCallId":"t","title":"run_command"},"options":[{"optionId":"yes","kind":"allow_once"},{"optionId":"no","kind":"reject_once"}]}}'
      IFS= read -r answer
      case "$answer" in *'"optionId":"no"'*) ;; *) exit 1 ;; esac
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"other","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ignored"}}}}'
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"agy-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello"}}}}'
      printf '%s\n' '{"jsonrpc":"2.0","id":"bot-prompt","result":{"stopReason":"end_turn"}}' ;;
  esac
done
`

func TestBotAntigravityRunsIsolatedSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	settings := filepath.Join(dir, "orchestra-bot")
	t.Setenv("ORCHESTRA_TEST_AGY_SETTINGS", filepath.Join(settings, "settings.json"))
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(antigravityBotScript), 0700); err != nil {
		t.Fatal(err)
	}
	turn := botTurn{
		model:  "gemini-4-carbon-low",
		system: "fixture system",
		prompt: "fixture prompt",
		tools:  `{"mcpServers":{"computer":{"url":"http://127.0.0.1:1234/mcp","headers":{"Authorization":"Bearer fixture-token"}}}}`,
	}
	var conversation string
	engine := antigravityBotEngine{settings: settings, conversation: func(id string) { conversation = id }}
	var streamed strings.Builder
	result, err := engine.Turn(t.Context(), dir, turn, func(delta string) { streamed.WriteString(delta) })
	if err != nil || streamed.String() != "Hello" || result != "Hello" || conversation != "agy-1" {
		t.Fatalf("Turn = %q, streamed %q, conversation %q, %v", result, streamed.String(), conversation, err)
	}

	turn.resume, turn.conversation = true, "agy-0"
	streamed.Reset()
	if _, err := engine.Turn(t.Context(), dir, turn, func(delta string) { streamed.WriteString(delta) }); !errors.Is(err, errBotSessionLost) || streamed.Len() != 0 {
		t.Fatalf("Resuming a lost conversation = %q, %v", streamed.String(), err)
	}
}

func TestAntigravityModelOptions(t *testing.T) {
	settings := []acpSetting{
		{ID: "model", Category: "model", CurrentValue: "gemini-4-neon", Options: []struct {
			Value   string
			Options []struct{ Value string }
		}{{Value: "gemini-4-neon"}, {Value: "gemini-4-carbon"}}},
		{ID: "thought_level", Category: "thought_level", CurrentValue: "high", Options: []struct {
			Value   string
			Options []struct{ Value string }
		}{{Value: "low"}, {Value: "high"}}},
	}
	for _, test := range []struct {
		model string
		want  string
	}{
		{"", ""},
		{"gemini-4-neon-high", ""},
		{"gemini-4-neon-low", "thought_level=low"},
		{"gemini-4-carbon", "model=gemini-4-carbon"},
		{"gemini-4-carbon-low", "model=gemini-4-carbon thought_level=low"},
	} {
		options, err := antigravityModelOptions(settings, test.model)
		var got []string
		for _, option := range options {
			got = append(got, option[0]+"="+option[1])
		}
		if err != nil || strings.Join(got, " ") != test.want {
			t.Errorf("%q = %v, %v; want %q", test.model, got, err, test.want)
		}
	}
	if _, err := antigravityModelOptions(settings, "gemini-9"); err == nil {
		t.Error("An unknown model was accepted.")
	}
	if options, err := antigravityModelOptions(nil, "gemini-9"); err != nil || options != nil {
		t.Errorf("A session without options = %v, %v", options, err)
	}
}

func TestBotAntigravityAgentResumesConversation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	log := filepath.Join(dir, "methods")
	t.Setenv("ORCHESTRA_TEST_AGY_LOG", log)
	script := `#!/bin/sh
while IFS= read -r frame; do
  case "$frame" in
    *'"method":"initialize"'*)
      printf '%s\n' '{"jsonrpc":"2.0","id":"initialize","result":{"protocolVersion":1,"agentCapabilities":{"sessionCapabilities":{"resume":{}},"mcpCapabilities":{"http":true}}}}' ;;
    *'"method":"session/new"'*)
      echo new >> "$ORCHESTRA_TEST_AGY_LOG"
      printf '%s\n' '{"jsonrpc":"2.0","id":"session","result":{"sessionId":"agy-1"}}' ;;
    *'"method":"session/resume"'*'"sessionId":"agy-1"'*)
      echo resume >> "$ORCHESTRA_TEST_AGY_LOG"
      printf '%s\n' '{"jsonrpc":"2.0","id":"session","result":{}}' ;;
    *'"method":"session/prompt"'*)
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"agy-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hi"}}}}'
      printf '%s\n' '{"jsonrpc":"2.0","id":"bot-prompt","result":{"stopReason":"end_turn"}}' ;;
    *) exit 1 ;;
  esac
done
`
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	b, _ := testBot(t, nil)
	b.antigravity = antigravityBotEngine{settings: filepath.Join(dir, "orchestra-bot")}
	if state, err := b.SetAgent("antigravity"); err != nil || state.Agent != "antigravity" || state.Model != "" || len(state.Models) != 0 {
		t.Fatalf("Antigravity selection: %+v, %v", state, err)
	}
	if state, err := b.SetModel("gemini-4-neon-high"); err != nil || state.Model != "gemini-4-neon-high" {
		t.Fatalf("Antigravity model: %q, %v", state.Model, err)
	}
	if _, err := b.SetConnectors([]string{"claude.ai Gmail"}); err == nil {
		t.Fatal("The Antigravity bot accepted connectors.")
	}
	for _, text := range []string{"One", "Two"} {
		if _, err := b.Send(text); err != nil {
			t.Fatal(err)
		}
		state := waitReply(t, b)
		if last := state.Messages[len(state.Messages)-1]; last.Text != "Hi" || last.Error != "" {
			t.Fatalf("Reply to %s: %+v", text, last)
		}
	}
	methods, _ := os.ReadFile(log)
	if string(methods) != "new\nresume\n" || b.data.Conversation != "agy-1" {
		t.Fatalf("Sessions = %q, conversation %q", methods, b.data.Conversation)
	}
	if state, err := b.SetAgent("claude"); err != nil || b.data.Conversation != "" || state.Model == "gemini-4-neon-high" {
		t.Fatalf("Switching back kept the Antigravity conversation: %q, %v", b.data.Conversation, err)
	}
}
