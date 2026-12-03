package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var codexAgent = &agentSpec{
	ID: "codex", Name: "Codex", Executable: "codex", SkillKey: "codex",
	SystemPrompt: codexInstructions,
	Command: func(l launch) string {
		command := "codex"
		if l.Resume != "" {
			command += " resume " + shellQuote(l.Resume)
		}
		command += " --approve-for-me"
		for _, event := range append(hookEvents, "Interrupt") {
			hook := fmt.Sprintf("[{hooks=[{type=\"command\",command=%s}]}]", tomlString(statusCommand(hookState(event))))
			command += " -c " + shellQuote("hooks."+event+"="+hook)
		}
		command += l.Flags
		if l.Prompt != "" {
			command += " -- " + l.Prompt
		}
		return command
	},
	RecoverID:   regexp.MustCompile(`Session ID:\s*([0-9a-fA-F-]{36})`),
	StatusSetup: true,
	Model: &agentModelSpec{
		Flag:    "-m",
		Command: []string{"codex", "debug", "models"},
		Parse:   parseCodexModels,
		// Codex lists efforts per model, so values are only checked for shape.
		EffortFlag: codexEffortFlag,
	},

	// Codex skills in ~/.agents/skills are shared by every profile.
	Account: &agentAccountSpec{
		Env:    "CODEX_HOME",
		Login:  "codex login",
		Status: "codex login status",
	},
}

func codexEffortFlag(effort string) string {
	return " -c " + shellQuote("model_reasoning_effort="+tomlString(effort))
}

func parseCodexModels(output []byte) ([]AgentModel, error) {
	// Login shells may print before the catalog.
	start := max(bytes.Index(output, []byte(`{"models"`)), 0)
	var catalog struct {
		Models []struct {
			Slug        string                    `json:"slug"`
			DisplayName string                    `json:"display_name"`
			Visibility  string                    `json:"visibility"`
			Levels      []struct{ Effort string } `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.NewDecoder(bytes.NewReader(output[start:])).Decode(&catalog); err != nil {
		return nil, err
	}
	c := modelCatalog{}
	for _, m := range catalog.Models {
		if m.Visibility != "list" {
			continue
		}
		efforts := []string{}
		for _, level := range m.Levels {
			if effortPattern.MatchString(level.Effort) {
				efforts = append(efforts, level.Effort)
			}
		}
		name := m.DisplayName
		if name == "" {
			name = m.Slug
		}
		c.add(m.Slug, name, efforts)
	}
	return c, nil
}

// codexInstructions adds text to Codex's developer instructions. TOML basic strings cannot hold
// line breaks, so they are escaped after tomlString escapes backslashes and quotes.
func codexInstructions(text string) string {
	value := strings.NewReplacer("\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(tomlString(text))
	return " -c " + shellQuote("developer_instructions="+value)
}
