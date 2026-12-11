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
	for _, account := range []string{"apiKey", "chatgpt", "selected", "scheduled", "app", "scheduledApp"} {
		t.Run(account, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			app := account == "app" || account == "scheduledApp"
			selected := account == "selected" || account == "scheduled"
			accountType := account
			if selected || app {
				accountType = "chatgpt"
				t.Setenv("ORCHESTRA_TEST_CODEX_CONNECTOR", account)
			}
			t.Setenv("ORCHESTRA_TEST_CODEX_ACCOUNT", accountType)
			t.Setenv("OPENAI_API_KEY", "fixture-api-key")
			script := `#!/bin/sh
[ -z "$OPENAI_API_KEY" ] && [ "$ORCHESTRA_BOT_MCP_TOKEN" = fixture-token ] || exit 1
case "$ORCHESTRA_TEST_CODEX_CONNECTOR" in
  app|scheduledApp) case " $* " in *' --enable apps '*) ;; *) exit 1 ;; esac ;;
  *) case " $* " in *' --disable apps '*) ;; *) exit 1 ;; esac ;;
esac
while IFS= read -r frame; do
  case "$frame" in
    *'"method":"initialize"'*)
      printf '%s\n' '{"id":"initialize","result":{}}' ;;
    *'"method":"account/read"'*)
      printf '{"id":"bot-account","result":{"account":{"type":"%s"}}}\n' "$ORCHESTRA_TEST_CODEX_ACCOUNT" ;;
    *'"method":"config/read"'*)
      printf '%s\n' '{"id":"bot-config","result":{"config":{"apps":{"unselected":{"enabled":true},"gmail":{"enabled":true,"links":{"work":{"default_tools_approval_mode":"approve"}}}},"mcp_servers":{"orchestra_bot_computer":{},"external":{"enabled":true,"tools":{"create":{"approval_mode":"approve"}}},"other":{"enabled":true}}}}}' ;;
    *'"method":"thread/start"'*)
      case "$frame" in *'"other":{"enabled":false}'*) ;; *) exit 1 ;; esac
      policy=never
      server=external
      case "$ORCHESTRA_TEST_CODEX_CONNECTOR" in
        app|scheduledApp)
          server=codex_apps
          case "$frame" in *'"_default":{"approvals_reviewer":"user","enabled":false}'*'"gmail":{"approvals_reviewer":"user","default_tools_approval_mode":"writes","enabled":true,"links":{"work":{"approvals_reviewer":"user","default_tools_approval_mode":"writes"}}}'*'"unselected":{"enabled":false}'*) ;; *) exit 1 ;; esac
          if [ "$ORCHESTRA_TEST_CODEX_CONNECTOR" = app ]; then policy=on-request; fi ;;
      esac
      if [ "$server" = external ] && [ -n "$ORCHESTRA_TEST_CODEX_CONNECTOR" ]; then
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
      printf '{"id":"bot-tools","result":{"data":[{"name":"%s","runtimeStatus":"%s"},{"name":"other","runtimeStatus":"disabled"},{"name":"orchestra_bot_computer","runtimeStatus":"connected","httpOrigin":"http://127.0.0.1:1234"}]}}\n' "$server" "$status" ;;
    *'"method":"turn/start"'*)
      case "$frame" in *'previous messages'*) ;; *) exit 1 ;; esac
      if [ "$server" = codex_apps ]; then
        printf '%s\n' '{"id":8,"method":"mcpServer/elicitation/request","params":{"threadId":"bot","serverName":"codex_apps","mode":"form","_meta":{"codex_approval_kind":"mcp_tool_call","connector_id":"unselected","tool_name":"create"}}}'
        IFS= read -r answer
        case "$answer" in *'"action":"decline"'*) ;; *) exit 1 ;; esac
      fi
      if [ -n "$ORCHESTRA_TEST_CODEX_CONNECTOR" ]; then
        printf '{"id":9,"method":"mcpServer/elicitation/request","params":{"threadId":"bot","serverName":"%s","mode":"form","_meta":{"codex_approval_kind":"mcp_tool_call","connector_id":"gmail","connector_name":"Gmail","tool_name":"create","tool_params":{"title":"test"}}}}\n' "$server"
        IFS= read -r answer
        action=decline
        case "$ORCHESTRA_TEST_CODEX_CONNECTOR" in selected|app) action=accept ;; esac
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
			if app {
				turn.connectors = []string{"app://gmail"}
				turn.scheduled = account == "scheduledApp"
			}
			var prompted bool
			engine := codexBotEngine{ask: func(_ context.Context, label string, input json.RawMessage) approval {
				prompted = true
				expected := "external: create"
				if app {
					expected = "Gmail: create"
				}
				if label != expected || string(input) != `{"title":"test"}` {
					t.Fatalf("Wrong approval prompt: %q %s", label, input)
				}
				return approvalAllowed
			}}
			var streamed strings.Builder
			_, err := engine.Turn(t.Context(), dir, turn, func(delta string) { streamed.WriteString(delta) })
			if prompted != (account == "selected" || account == "app") {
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

func TestBotCodexListsConnectedApps(t *testing.T) {
	dir := t.TempDir()
	executable := filepath.Join(dir, "codex")
	script := `#!/bin/sh
while IFS= read -r frame; do
  case "$frame" in
    *'"method":"initialize"'*)
      case "$frame" in *'"experimentalApi":true'*) ;; *) exit 1 ;; esac
      printf '%s\n' '{"id":"initialize","result":{}}' ;;
    *'"method":"app/list"'*'"cursor":"next"'*)
      printf '%s\n' '{"id":"apps","result":{"data":[{"id":"disabled","name":"Disabled","isAccessible":true,"isEnabled":false}]}}' ;;
    *'"method":"app/list"'*)
      printf '%s\n' '{"id":"apps","result":{"data":[{"id":"gmail","name":"Gmail","isAccessible":true,"isEnabled":true},{"id":"unlinked","name":"Unlinked","isAccessible":false,"isEnabled":true}],"nextCursor":"next"}}' ;;
  esac
done
`
	if err := os.WriteFile(executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	connectors, err := listCodexApps(t.Context(), executable, dir, environmentMap())
	if err != nil || len(connectors) != 1 || connectors[0] != (BotConnector{Name: "app://gmail", Label: "Gmail", Status: "connected"}) {
		t.Fatalf("Connected apps = %+v, %v", connectors, err)
	}
}
