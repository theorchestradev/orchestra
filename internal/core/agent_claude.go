package core

import (
	"encoding/json"
	"regexp"
)

var claudeEfforts = []string{"low", "medium", "high", "xhigh", "max"}

var claudeAgent = &agentSpec{
	ID: "claude", Name: "Claude Code", Executable: "claude", SkillKey: "claude-code",
	SystemPrompt: quotedFlag("--append-system-prompt"),
	Command:      func(l launch) string { return claudeCommand(l, "auto") },
	PresetID:     true,
	// Claude Code keeps no transcript for a conversation that never received a prompt, or
	// one it cleaned up, so --resume can fail for an ID Orchestra preset.
	ResumeFailed: regexp.MustCompile(`No conversation found with session ID`),

	Model: &agentModelSpec{
		Flag:       "--model",
		Catalog:    []AgentModel{{"fable", "Fable", claudeEfforts}, {"opus", "Opus", claudeEfforts}, {"sonnet", "Sonnet", claudeEfforts}, {"haiku", "Haiku", []string{}}},
		EffortFlag: quotedFlag("--effort"),
		Efforts:    claudeEfforts,
	},

	Account: &agentAccountSpec{
		Env:      "CLAUDE_CONFIG_DIR",
		Login:    "claude auth login",
		Status:   "claude auth status --json",
		SkillDir: ".claude",
	},
}

func claudeCommand(l launch, permissionMode string) string {
	hooks := map[string]any{}
	for _, event := range append(hookEvents, "PermissionRequest", "StopFailure") {
		group := map[string]any{"hooks": []any{map[string]string{"type": "command", "command": statusCommand(hookState(event))}}}
		if event == "PreToolUse" || event == "PermissionRequest" {
			group["matcher"] = "*"
		}
		hooks[event] = []any{group}
	}
	data, _ := json.Marshal(map[string]any{"hooks": hooks})
	command := "claude"
	if l.Resume != "" {
		command += " --resume " + shellQuote(l.Resume)
	} else {
		command += " --session-id " + shellQuote(l.conversationID())
	}
	command += " --permission-mode " + permissionMode + " --settings " + shellQuote(string(data)) + l.Flags
	if l.Prompt != "" {
		command += " -- " + l.Prompt
	}
	return command
}
