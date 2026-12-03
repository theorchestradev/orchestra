package core

import (
	"path/filepath"
	"regexp"
)

var piEfforts = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// Pi reports status and context usage and forwards Inbox replies through PiStatusExtension.js.
var piAgent = &agentSpec{
	ID: "pi", Name: "Pi", Executable: "pi", SkillKey: "pi",
	SystemPrompt: quotedFlag("--append-system-prompt"),
	Command: func(l launch) string {
		id := l.Resume
		sessionFlag := " --session-id "
		if id == "" {
			id = l.conversationID()
		} else if l.Session.InterfaceMode != "" {
			// --session-id creates an empty session when the ID is missing.
			sessionFlag = " --session "
		}
		command := "pi" + sessionFlag + shellQuote(id) + " --extension " + shellQuote(filepath.Join(l.Dir, "PiStatusExtension.js")) + l.Flags
		if l.Prompt != "" {
			command += " -- " + l.Prompt
		}
		return command
	},
	PresetID:        true,
	ResumeFailed:    regexp.MustCompile(`No session found matching`),
	ForwardsReplies: true,
	ReportsContext:  true,

	Model: &agentModelSpec{
		Flag:    "--model",
		Command: []string{"pi", "--list-models"},
		Parse: func(output []byte) ([]AgentModel, error) {
			return scanModels(output, func(c *modelCatalog, _ string, fields []string) {
				// provider  model  context  max-out  thinking  images
				if len(fields) >= 6 && fields[0] != "provider" {
					efforts := []string{}
					if fields[4] == "yes" {
						efforts = piEfforts
					}
					c.add(fields[0]+"/"+fields[1], fields[0]+"/"+fields[1], efforts)
				}
			})
		},
		EffortFlag: quotedFlag("--thinking"),
		Efforts:    piEfforts,
	},
}
