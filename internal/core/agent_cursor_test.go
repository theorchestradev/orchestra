//go:build !windows

package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const fakeCursorCLI = `#!/bin/sh
if [ "$AGENT_CLI_CREDENTIAL_STORE" = file ]; then
    [ -z "$CURSOR_API_KEY$CURSOR_AUTH_TOKEN$CURSOR_AGENT_CLI_AUTHLESS_MODE" ] || exit 2
    [ "$CURSOR_CONFIG_DIR" = "$CURSOR_DATA_DIR" ] || exit 3
    case "$TEST_CURSOR_OS" in
        darwin) auth="$HOME/.cursor/auth.json" ;;
        linux) auth="${XDG_CONFIG_HOME:-"$HOME/.config"}/cursor/auth.json" ;;
        *) exit 4 ;;
    esac
    account=$(basename "$(dirname "$CURSOR_CONFIG_DIR")")
else
    auth="$TEST_CURSOR_DEFAULT_AUTH"
    account=default
fi

case "$1" in
    login) printf '%s' "$account" > "$auth" ;;
    logout) rm -f "$auth" ;;
    status)
        if [ -s "$auth" ]; then
            printf '{"isAuthenticated":true}\n'
        else
            printf '{"isAuthenticated":false}\n'
        fi
        ;;
    models|create-chat|--plugin-dir)
        account=$(cat "$auth") || exit 5
        case "$1" in
            models) printf 'Available models\n%s-model - Fixture Model\n' "$account" ;;
            create-chat) printf 'chat-%s' "$account" ;;
            --plugin-dir)
                [ "$3" = --resume ] && [ "$4" = "chat-$account" ] || exit 6
                printf 'attached-%s\n' "$account"
                ;;
        esac
        ;;
    *) exit 7 ;;
esac
`

func cursorFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	bin := t.TempDir()
	shell := filepath.Join(bin, "shell")
	files := map[string]string{
		shell:                              "#!/bin/sh\nexport CURSOR_CONFIG_DIR=wrong CURSOR_DATA_DIR=wrong AGENT_CLI_CREDENTIAL_STORE=memory\nexport CURSOR_API_KEY=wrong CURSOR_AUTH_TOKEN=wrong CURSOR_AGENT_CLI_AUTHLESS_MODE=true\nexec /bin/sh -c \"$4\"\n",
		filepath.Join(bin, "cursor-agent"): fakeCursorCLI,
	}
	for file, content := range files {
		if err := os.WriteFile(file, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SHELL", shell)
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg config"))
	t.Setenv("TEST_CURSOR_DEFAULT_AUTH", filepath.Join(home, "default-auth"))
	t.Setenv("TEST_CURSOR_OS", runtime.GOOS)
	return home
}

func TestCursorProfileCredentialPaths(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		t.Run(platform, func(t *testing.T) {
			home := cursorFixture(t)
			t.Setenv("TEST_CURSOR_OS", platform)
			hostConfig := os.Getenv("XDG_CONFIG_HOME")
			t.Setenv("GIT_CONFIG_GLOBAL", "")
			for file, content := range map[string]string{
				"xdg config/git/config":       "[user]\n email = fixture@example.test\n",
				".gitconfig":                  "[include]\n path = git-identity\n",
				"git-identity":                "[user]\n name = Fixture\n",
				".ssh/config":                 "Host fixture\n",
				".bashrc":                     "# fixture\n",
				".cursor/auth.json":           "mac-default",
				"xdg config/cursor/auth.json": "linux-default",
				"default-auth":                "default",
			} {
				path := filepath.Join(home, file)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			run := func(account, script string) string {
				t.Helper()
				folder := filepath.Join(t.TempDir(), account, "cursor")
				// The same wrapper receives the two platform-specific credential paths.
				private := filepath.Join(folder, ".orchestra-credentials")
				invocation := "export CURSOR_CONFIG_DIR=" + shellQuote(folder) + " CURSOR_DATA_DIR=" + shellQuote(folder) + "; unset GIT_CONFIG_GLOBAL; " +
					"exec /usr/bin/env -u BASH_ENV -u ENV /bin/sh -c " + shellQuote(cursorProfileSetup+"\n"+script) + " sh " + shellQuote(private) + " " + platform
				cmd := exec.Command(os.Getenv("SHELL"), "-l", "-i", "-c", invocation)
				cmd.Dir = home
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %s (%v)", account, out, err)
				}
				return strings.TrimSpace(string(out))
			}
			if got := run("team", `
set -e
test "$(git config --get user.name)" = Fixture
test "$(git config --get user.email)" = fixture@example.test
test -r "$HOME/.ssh/config"
test -r "$HOME/.bashrc"
cursor-agent status
cursor-agent login
cursor-agent models
cursor-agent logout
cursor-agent status
`); got != "{\"isAuthenticated\":false}\nAvailable models\nteam-model - Fixture Model\n{\"isAuthenticated\":false}" {
				t.Fatalf("credential lifecycle: %q", got)
			}
			for file, want := range map[string]string{
				filepath.Join(home, ".cursor", "auth.json"):      "mac-default",
				filepath.Join(hostConfig, "cursor", "auth.json"): "linux-default",
				os.Getenv("TEST_CURSOR_DEFAULT_AUTH"):            "default",
			} {
				if got, err := os.ReadFile(file); err != nil || string(got) != want {
					t.Fatalf("default credentials changed at %s: %q %v", file, got, err)
				}
			}
		})
	}
}

func TestCursorProfileAccountEntryPoints(t *testing.T) {
	cursorFixture(t)
	s := fixtureStore(t)
	w := workspaceFixture(t, s)
	a, b := profileFixture(t, s, "Alpha"), profileFixture(t, s, "Beta")

	waitFor := func(sess *Session) string {
		t.Helper()
		waitUntil(t, func() bool { return !sessionState(s, sess.ID).Running })
		return terminalText(s, sess.ID)
	}
	login := func(profileID string) {
		t.Helper()
		state, err := s.LogIn(w.ID, profileID, "cursor")
		if err != nil {
			t.Fatal(err)
		}
		sessions := state.Workspaces[0].Sessions
		sess := sessions[len(sessions)-1]
		if _, err := s.StartSession(sess.ID, false, 80, 24); err != nil {
			t.Fatal(err)
		}
		if out := waitFor(sess); !strings.Contains(sessionState(s, sess.ID).ExitMessage, "(code 0)") {
			t.Fatalf("login failed: %q", out)
		}
	}
	checkStatus := func(profile *Profile, want bool) {
		t.Helper()
		for _, status := range ProfileLogins(context.Background(), profile) {
			if status.Agent == "cursor" {
				if status.LoggedIn != want || status.Message != "" {
					t.Fatalf("unexpected Cursor status for %v: %+v", profile, status)
				}
				return
			}
		}
		t.Fatal("Cursor status missing")
	}
	checkModels := func(profile *Profile, account string) {
		t.Helper()
		models, err := agentModelsForProfile(context.Background(), "cursor", profile)
		if err != nil || len(models) != 1 || models[0].ID != account+"-model" {
			t.Fatalf("catalog for %s: %+v %v", account, models, err)
		}
	}
	login("")
	checkStatus(nil, true)
	// Create the empty profile config folder so the signed-out check actually runs the CLI.
	if err := os.MkdirAll(a.Folders["cursor"], 0700); err != nil {
		t.Fatal(err)
	}
	checkStatus(a, false)
	login(a.ID)
	checkStatus(a, true)
	checkStatus(b, false)
	login(b.ID)
	checkModels(a, "alpha")
	checkModels(b, "beta")
	checkModels(nil, "default")

	create := func(profileID string) *Session {
		t.Helper()
		state, err := s.SetWorkspaceProfile(w.ID, profileID)
		if err != nil {
			t.Fatal(err)
		}
		state, err = s.CreateSession(w.ID, "", "cursor", "", "", false, nil, "", "", state.Workspaces[0].ProfileID, "", "")
		if err != nil {
			t.Fatal(err)
		}
		sessions := state.Workspaces[0].Sessions
		return sessions[len(sessions)-1]
	}
	attach := func(sess *Session, account string, fresh bool) {
		t.Helper()
		if _, err := s.StartSession(sess.ID, fresh, 80, 24); err != nil {
			t.Fatal(err)
		}
		if out := waitFor(sess); !strings.Contains(out, "attached-"+account) ||
			sessionState(s, sess.ID).AgentSessionID != "chat-"+account {
			t.Fatalf("expected conversation for %s, got %q", account, out)
		}
	}
	first := create(a.ID)
	attach(first, "alpha", false)
	second := create(b.ID)
	attach(second, "beta", false)
	attach(first, "alpha", false)
	if !sessionState(s, first.ID).CursorProfileCredentials || sessionState(s, first.ID).ProfileID != a.ID {
		t.Fatal("resume lost the recorded credential store or profile")
	}

	legacy := create(a.ID)
	s.mu.Lock()
	_, saved, err := s.sessionLocked(legacy.ID)
	if err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	saved.HasLaunched, saved.AgentSessionID = true, "chat-default"
	s.mu.Unlock()
	attach(legacy, "default", false)
	attach(legacy, "alpha", true)

	folder := a.Folders["cursor"]
	logout := "export CURSOR_CONFIG_DIR=" + shellQuote(folder) + " CURSOR_DATA_DIR=" + shellQuote(folder) + "; " +
		cursorProfileExec(folder, "exec cursor-agent logout", false)
	if output, code, err := cliShell(context.Background(), logout); err != nil || code != 0 {
		t.Fatalf("logout: %q %d %v", output, code, err)
	}
	checkStatus(a, false)
	checkStatus(b, true)
	checkStatus(nil, true)
}
