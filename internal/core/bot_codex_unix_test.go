//go:build !windows

package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBotCodexUsesChatGPTAndIsolatedTools(t *testing.T) {
	for _, account := range []string{"apiKey", "chatgpt", "selected", "scheduled"} {
		t.Run(account, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			selected := account == "selected" || account == "scheduled"
			accountType := account
			if selected {
				accountType = "chatgpt"
				t.Setenv("ORCHESTRA_TEST_CODEX_CONNECTOR", account)
			}
			t.Setenv("ORCHESTRA_TEST_CODEX_ACCOUNT", accountType)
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
      printf '%s\n' '{"id":"bot-config","result":{"config":{"mcp_servers":{"orchestra_bot_computer":{},"external":{"enabled":true,"tools":{"create":{"approval_mode":"approve"}}},"other":{"enabled":true}}}}}' ;;
    *'"method":"thread/start"'*)
      case "$frame" in *'"other":{"enabled":false}'*) ;; *) exit 1 ;; esac
      policy=never
      if [ -n "$ORCHESTRA_TEST_CODEX_CONNECTOR" ]; then
        case "$frame" in *'"external":{"default_tools_approval_mode":"writes","tools":{"create":{"approval_mode":"writes"}}}'*) ;; *) exit 1 ;; esac
        if [ "$ORCHESTRA_TEST_CODEX_CONNECTOR" = selected ]; then policy=on-request; fi
      else
        case "$frame" in *'"external":{"enabled":false}'*) ;; *) exit 1 ;; esac
      fi
      case "$frame" in *\"approvalPolicy\":\"$policy\"*) ;; *) exit 1 ;; esac
      case "$frame" in *'"model":"fixture-model"'*) ;; *) exit 1 ;; esac
      printf '{"id":"session","result":{"thread":{"id":"bot"},"sandbox":{"type":"readOnly"},"approvalPolicy":"%s","modelProvider":"openai"}}\n' "$policy" ;;
    *'"method":"mcpServerStatus/list"'*)
      status=disabled
      if [ -n "$ORCHESTRA_TEST_CODEX_CONNECTOR" ]; then status=connected; fi
      printf '{"id":"bot-tools","result":{"data":[{"name":"external","runtimeStatus":"%s"},{"name":"other","runtimeStatus":"disabled"},{"name":"orchestra_bot_computer","runtimeStatus":"connected","httpOrigin":"http://127.0.0.1:1234"}]}}\n' "$status" ;;
    *'"method":"turn/start"'*)
      case "$frame" in *'previous messages'*) ;; *) exit 1 ;; esac
      if [ -n "$ORCHESTRA_TEST_CODEX_CONNECTOR" ]; then
        printf '%s\n' '{"id":9,"method":"mcpServer/elicitation/request","params":{"threadId":"bot","serverName":"external","mode":"form","_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"create","tool_params":{"title":"test"}}}}'
        IFS= read -r answer
        action=decline
        if [ "$ORCHESTRA_TEST_CODEX_CONNECTOR" = selected ]; then action=accept; fi
        case "$answer" in *\"action\":\"$action\"*) ;; *) exit 1 ;; esac
      fi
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
			if selected {
				turn.connectors = []string{"external"}
				turn.scheduled = account == "scheduled"
			}
			var prompted bool
			engine := codexBotEngine{ask: func(_ context.Context, label string, input json.RawMessage) approval {
				prompted = true
				if label != "external: create" || string(input) != `{"title":"test"}` {
					t.Fatalf("Wrong approval prompt: %q %s", label, input)
				}
				return approvalAllowed
			}}
			var streamed strings.Builder
			_, err := engine.Turn(t.Context(), dir, turn, func(delta string) { streamed.WriteString(delta) })
			if prompted != (account == "selected") {
				t.Fatalf("Unexpected approval prompt state: %v", prompted)
			}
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
