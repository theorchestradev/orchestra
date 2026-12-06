package core

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
)

// Cursor creates an empty chat locally before attaching its interactive CLI. The
// ID is captured through the same file hooks use; no model prompt is sent here.
var cursorAgent = &agentSpec{
	ID: "cursor", Name: "Cursor CLI", Executable: "cursor-agent", SkillKey: "cursor",
	Command: func(l launch) string {
		plugin := " --plugin-dir " + shellQuote(filepath.Join(l.Dir, "cursor-status"))
		if l.Resume == "" {
			return l.command(`cursor-agent`+plugin+` --resume "$(id=$(command cursor-agent create-chat) && [ -n "$id" ] && printf %s "$id" | tee "$ORCHESTRA_AGENT_ID_FILE" || printf orchestra-chat-creation-failed)"`, "", "--")
		}
		return l.command("cursor-agent"+plugin, "--resume", "--")
	},
	Prepare: func(s *Store, _ *Session, _ *TerminalSession, _ map[string]string) error {
		dir := filepath.Join(s.runtimeDir, "cursor-status")
		if err := writeAgentJSON(filepath.Join(dir, ".cursor-plugin", "plugin.json"), map[string]string{"name": "orchestra-session-status", "version": "1.0.0"}); err != nil {
			return err
		}
		hooks := map[string]any{}
		for event, state := range map[string]string{"sessionStart": "waiting", "beforeSubmitPrompt": "working", "postToolUse": "working", "postToolUseFailure": "working", "stop": "waiting"} {
			command := agentStatusCommand("cursor", state, event)
			if event == "beforeSubmitPrompt" {
				command += `; printf '{"continue":true}'`
			}
			hooks[event] = []any{map[string]string{"command": command}}
		}
		return writeAgentJSON(filepath.Join(dir, "hooks", "hooks.json"), map[string]any{"hooks": hooks})
	},

	Model: &agentModelSpec{
		Flag:    "--model",
		Command: []string{"cursor-agent", "models"},
		Parse:   parseCursorModels,
	},

	Account: &agentAccountSpec{
		Env:     "CURSOR_CONFIG_DIR",
		Aliases: []string{"CURSOR_DATA_DIR"},
		Login:   "cursor-agent login",
		Status:  "cursor-agent status --format json",
		ParseStatus: func(output []byte) bool {
			var result struct {
				Authenticated bool `json:"isAuthenticated"`
			}
			start := strings.IndexByte(string(output), '{')
			return start >= 0 && json.Unmarshal(output[start:], &result) == nil && result.Authenticated
		},
		SkillDir:  ".cursor",
		CopySkill: true,
	},
}

// cursorProfileExec runs after the login shell has loaded PATH and user settings.
// Cursor's file store ignores CURSOR_CONFIG_DIR: it uses ~/.cursor on macOS
// and $XDG_CONFIG_HOME/cursor on Linux. Keep those paths private to the profile.
func cursorProfileExec(folder, script string, query bool) string {
	if folder == "" {
		return script
	}
	mode := "session"
	if query {
		mode = "query"
	}
	return "exec /usr/bin/env -u BASH_ENV -u ENV /bin/sh -c " +
		shellQuote(cursorProfileSetup+"\n"+script) + " sh " +
		shellQuote(filepath.Join(folder, ".orchestra-credentials")) + " " + shellQuote(runtime.GOOS) + " " + mode
}

const cursorProfileSetup = `
private_dir=$1
platform=$2
# Status and model queries run in a temporary working directory. An untouched
# profile must stay untouched, including when the CLI initializes its file store.
if [ "$3" = query ] && [ ! -e "$private_dir" ] && [ ! -L "$private_dir" ]; then
    private_dir="$PWD/.orchestra-credentials"
fi
(
    umask 077
    credential_dir="$private_dir/cursor"
    if [ "$platform" = darwin ]; then
        credential_dir="$private_dir/.cursor"
    fi
    [ ! -L "$private_dir" ] && [ ! -L "$credential_dir" ] &&
        mkdir -p "$credential_dir" && [ ! -L "$credential_dir/auth.json" ]
) || { printf '%s\n' 'Could not prepare the private Cursor credential store.' >&2; exit 1; }

forward_config() {
    if [ ! -e "$2" ] && [ ! -L "$2" ]; then
        ln -sn "$1" "$2" || [ -L "$2" ] || exit 1
    fi
}

host_config=${XDG_CONFIG_HOME:-"$HOME/.config"}
if [ "$platform" = darwin ]; then
    for entry in .ssh .bash_profile .bash_login .bashrc .profile .git-credentials .gitignore_global .gnupg .npmrc; do
        if [ -e "$HOME/$entry" ]; then
            forward_config "$HOME/$entry" "$private_dir/$entry"
        fi
    done
    # Git resolves relative includes from the containing config file. Include the
    # original by path, so its includes and the XDG Git config still work.
    if [ -z "${GIT_CONFIG_GLOBAL:-}" ] && [ -f "$HOME/.gitconfig" ] && [ ! -e "$private_dir/.gitconfig" ]; then
        git_config=$(mktemp "$private_dir/gitconfig.XXXXXXXX") || exit 1
        if ! git config --file "$git_config" include.path "$HOME/.gitconfig" ||
            ! mv -f "$git_config" "$private_dir/.gitconfig"; then
            rm -f "$git_config"
            exit 1
        fi
    fi
    export ZDOTDIR="${ZDOTDIR:-$HOME}"
    export XDG_CONFIG_HOME="$host_config" XDG_CACHE_HOME="${XDG_CACHE_HOME:-$HOME/.cache}"
    export XDG_DATA_HOME="${XDG_DATA_HOME:-$HOME/.local/share}" XDG_STATE_HOME="${XDG_STATE_HOME:-$HOME/.local/state}"
    export HOME="$private_dir"
else
    for config in "$host_config"/* "$host_config"/.[!.]* "$host_config"/..?*; do
        [ -e "$config" ] || continue
        entry=${config##*/}
        case "$entry" in cursor|cursor-dev) continue ;; esac
        forward_config "$config" "$private_dir/$entry"
    done
    export XDG_CONFIG_HOME="$private_dir"
fi
unset CURSOR_API_KEY CURSOR_AUTH_TOKEN CURSOR_AGENT_CLI_AUTHLESS_MODE
export AGENT_CLI_CREDENTIAL_STORE=file
`

func parseCursorModels(output []byte) ([]AgentModel, error) {
	listed := false
	return scanModels(output, func(c *modelCatalog, line string, fields []string) {
		line = ansiRE.ReplaceAllString(line, "")
		if strings.TrimSpace(line) == "Available models" {
			listed = true
			return
		}
		if !listed {
			return
		}
		id, name, ok := strings.Cut(line, " - ")
		if !ok {
			return
		}
		name = strings.TrimSuffix(strings.TrimSuffix(name, " (current)"), " (default)")
		c.add(strings.TrimSpace(id), strings.TrimSpace(name), []string{})
	})
}
