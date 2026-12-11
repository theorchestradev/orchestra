//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBotCodexUsesChatGPTAndIsolatedTools(t *testing.T) {
	for _, account := range []string{"apiKey", "chatgpt"} {
		t.Run(account, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("ORCHESTRA_TEST_CODEX_ACCOUNT", account)
			t.Setenv("OPENAI_API_KEY", "fixture-api-key")
			script := `#!/bin/sh
[ -z "$OPENAI_API_KEY" ] && [ "$ORCHESTRA_BOT_MCP_TOKEN" = fixture-token ] || exit 1
while IFS= read -r frame; do
  case "$frame" in
    *'"method":"initialize"'*)
      printf '%s\n' '{"id":"initialize","result":{}}' ;;
    *'"method":"account/read"'*)
      printf '{"id":"bot-account","result":{"account":{"type":"%s"}}}\n' "$ORCHESTRA_TEST_CODEX_ACCOUNT" ;;
    *'"method":"config/read"'*)
      printf '%s\n' '{"id":"bot-config","result":{"config":{"mcp_servers":{"orchestra_bot_computer":{},"external":{}}}}}' ;;
    *'"method":"thread/start"'*)
      case "$frame" in *'"external":{"enabled":false}'*) ;; *) exit 1 ;; esac
      case "$frame" in *'"model":"fixture-model"'*) ;; *) exit 1 ;; esac
      printf '%s\n' '{"id":"session","result":{"thread":{"id":"bot"},"sandbox":{"type":"readOnly"},"approvalPolicy":"never","modelProvider":"openai"}}' ;;
    *'"method":"mcpServerStatus/list"'*)
      printf '%s\n' '{"id":"bot-tools","result":{"data":[{"name":"external","runtimeStatus":"disabled"},{"name":"orchestra_bot_computer","runtimeStatus":"connected","httpOrigin":"http://127.0.0.1:1234"}]}}' ;;
    *'"method":"turn/start"'*)
      case "$frame" in *'previous messages'*) ;; *) exit 1 ;; esac
      printf '%s\n' '{"method":"item/agentMessage/delta","params":{"threadId":"bot","delta":"Hello"}}' '{"method":"turn/completed","params":{"threadId":"bot","turn":{"status":"completed"}}}' ;;
  esac
done
`
			if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			turn := botTurn{
				model: "fixture-model",
				fresh: "previous messages",
				tools: `{"mcpServers":{"computer":{"url":"http://127.0.0.1:1234/mcp","headers":{"Authorization":"Bearer fixture-token"}}}}`,
			}
			var streamed strings.Builder
			_, err := (codexBotEngine{}).Turn(t.Context(), dir, turn, func(delta string) { streamed.WriteString(delta) })
			if account == "apiKey" {
				if err == nil || !strings.Contains(err.Error(), "Sign in to Codex with ChatGPT") || streamed.Len() != 0 {
					t.Fatalf("API key turn: %q, %v", streamed.String(), err)
				}
			} else if err != nil || streamed.String() != "Hello" {
				t.Fatalf("ChatGPT turn: %q, %v", streamed.String(), err)
			}
		})
	}
}
