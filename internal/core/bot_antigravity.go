package core

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// antigravityBotEngine runs the bot on the signed-in Antigravity CLI over ACP, the same
// protocol its session Chat uses. Antigravity cannot turn off its built-in tools, so the bot
// runs with its own CLI settings that deny commands, files and the web, and every other
// permission request is declined. Only the computer's MCP server is allowed.
type antigravityBotEngine struct {
	// settings is the folder, under Antigravity's app data, that holds the bot's CLI settings.
	settings string
	// conversation receives the session Antigravity created, since ACP chooses its ID.
	conversation func(string)
}

const (
	// antigravityBotSettings is the bot's CLI folder under ~/.gemini/antigravity-cli.
	antigravityBotSettings = "orchestra-bot"
	antigravityBotServer   = "computer"
)

// antigravityBotPolicy denies Antigravity's own tools in every mode; deny wins over allow.
var antigravityBotPolicy = map[string]any{
	"toolPermission":          "request-review",
	"allowNonWorkspaceAccess": false,
	"permissions": map[string][]string{
		"allow": {"mcp(" + antigravityBotServer + "/*)"},
		"deny":  {"command(*)", "read_file(*)", "write_file(*)", "read_url(*)", "execute_url(*)", "download_url(*)"},
	},
}

func newAntigravityBotEngine(conversation func(string)) antigravityBotEngine {
	settings := ""
	if home, err := os.UserHomeDir(); err == nil {
		settings = filepath.Join(home, ".gemini", "antigravity-cli", antigravityBotSettings)
	}
	return antigravityBotEngine{settings: settings, conversation: conversation}
}

// writeSettings replaces the bot's CLI settings, so a change the user made there never
// gives the bot more tools.
func (e antigravityBotEngine) writeSettings() error {
	if e.settings == "" {
		return errors.New("Could not find the Antigravity CLI settings folder.")
	}
	data, err := json.Marshal(antigravityBotPolicy)
	if err == nil {
		err = os.MkdirAll(e.settings, 0700)
	}
	if err == nil {
		err = atomicWrite(filepath.Join(e.settings, "settings.json"), data, 0600)
	}
	if err != nil {
		return errors.New("Could not prepare the Antigravity bot settings.")
	}
	return nil
}

func (e antigravityBotEngine) Turn(ctx context.Context, dir string, turn botTurn, delta func(string)) (string, error) {
	env := environmentMap()
	executable := agentExecutable(env, antigravityAgent.Executable)
	if executable == "" {
		return "", errors.New("Install the Antigravity CLI and sign in with Google to use this bot engine.")
	}
	var config struct {
		Servers map[string]struct {
			URL     string
			Headers map[string]string
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(turn.tools), &config); err != nil {
		return "", errors.New("Could not configure the bot's tools.")
	}
	computer := config.Servers["computer"]
	if computer.URL == "" || !strings.HasPrefix(computer.Headers["Authorization"], "Bearer ") {
		return "", errors.New("Could not configure the bot's tools.")
	}
	prompt := []any{map[string]string{"type": "text", "text": turn.prompt}}
	for _, path := range turn.images {
		data, mediaType, err := readAttachmentImage(path)
		if err != nil {
			return "", errors.New("An attached image is no longer available.")
		}
		prompt = append(prompt, map[string]string{"type": "image", "mimeType": mediaType, "data": base64.StdEncoding.EncodeToString(data)})
	}
	if err := e.writeSettings(); err != nil {
		return "", err
	}

	runCtx, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(runCtx, executable, "acp", "--disable-telemetry", "--include-default-customizations=false",
		"--cli_dir_name", filepath.Base(e.settings), "--log-file", filepath.Join(dir, "antigravity.log"))
	cmd.Dir, cmd.Env = dir, environmentList(env)
	in, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		return "", err
	}
	var stderr strings.Builder
	cmd.Stderr = &limitedWriter{w: &stderr, n: 4 << 10}
	if err := cmd.Start(); err != nil {
		stop()
		return "", err
	}
	defer func() { stop(); _ = cmd.Wait() }()

	encoder := json.NewEncoder(in)
	send := func(id any, method string, params any) error {
		return encoder.Encode(chatRPC(true, id, method, params))
	}
	respond := func(id json.RawMessage, result any) error {
		return encoder.Encode(chatRPCResult(true, string(id), result))
	}
	if err := send(rpcInit, "initialize", map[string]any{
		"protocolVersion": 1, "clientInfo": rpcClientInfo(), "clientCapabilities": map[string]any{},
	}); err != nil {
		return "", err
	}

	sessionParams := map[string]any{
		"cwd": dir,
		"mcpServers": []any{map[string]any{
			"type": "http", "name": antigravityBotServer, "url": computer.URL,
			"headers": []any{map[string]string{"name": "Authorization", "value": computer.Headers["Authorization"]}},
		}},
		"_meta": map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]string{"append": turn.system}}},
	}
	var sessionID string
	var configure [][2]string
	var streamed bool
	var result strings.Builder
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for scanner.Scan() {
		var frame chatRPCMessage
		if json.Unmarshal(scanner.Bytes(), &frame) != nil {
			continue
		}
		if frame.Method == "" {
			id := rpcResponseID(frame.ID)
			if frame.Error != nil {
				switch {
				case id == rpcSession && turn.resume:
					return "", errBotSessionLost
				case frame.Error.Code == -32000:
					return "", errors.New("Sign in to the Antigravity CLI with Google to use this bot engine.")
				}
				return "", errors.New(frame.Error.Message)
			}
			switch id {
			case rpcInit:
				var init struct {
					ProtocolVersion   int
					AgentCapabilities struct {
						SessionCapabilities map[string]json.RawMessage
						McpCapabilities     struct{ HTTP bool }
					}
				}
				if json.Unmarshal(frame.Result, &init) != nil || init.ProtocolVersion != 1 || !init.AgentCapabilities.McpCapabilities.HTTP {
					return "", errors.New("This Antigravity CLI cannot run the bot. Update it and try again.")
				}
				method := "session/new"
				if turn.resume {
					if init.AgentCapabilities.SessionCapabilities["resume"] == nil {
						return "", errBotSessionLost
					}
					method = "session/resume"
					sessionParams["sessionId"] = turn.conversation
				}
				err = send(rpcSession, method, sessionParams)
			case rpcSession:
				var session struct {
					SessionID     string
					ConfigOptions []acpSetting
				}
				if json.Unmarshal(frame.Result, &session) != nil {
					return "", errors.New("Antigravity returned an invalid bot session.")
				}
				sessionID = session.SessionID
				if sessionID == "" && turn.resume {
					sessionID = turn.conversation // ACP permits an empty result for a resume.
				}
				if sessionID == "" {
					return "", errors.New("Antigravity returned an invalid bot session.")
				}
				if e.conversation != nil {
					e.conversation(sessionID)
				}
				if configure, err = antigravityModelOptions(session.ConfigOptions, turn.model); err != nil {
					return "", err
				}
				fallthrough
			case rpcConfig:
				if len(configure) > 0 {
					option := configure[0]
					configure = configure[1:]
					err = send(rpcConfig, "session/set_config_option", map[string]any{"sessionId": sessionID, "configId": option[0], "value": option[1]})
				} else {
					err = send("bot-prompt", "session/prompt", map[string]any{"sessionId": sessionID, "prompt": prompt})
				}
			case "bot-prompt":
				var done struct{ StopReason string }
				_ = json.Unmarshal(frame.Result, &done)
				if done.StopReason == "cancelled" && ctx.Err() != nil {
					return result.String(), ctx.Err()
				}
				return result.String(), nil
			}
			if err != nil {
				return "", err
			}
			continue
		}
		var event struct {
			SessionID string `json:"sessionId"`
			Update    struct {
				Kind    string `json:"sessionUpdate"`
				Content struct{ Type, Text string }
			} `json:"update"`
		}
		if json.Unmarshal(frame.Params, &event) != nil {
			event.SessionID = ""
		}
		if len(frame.ID) != 0 {
			// Antigravity asks before tools the bot's settings do not allow; the bot has
			// only the computer's tools, so it declines everything else.
			if frame.Method == "session/request_permission" {
				var request struct {
					Options []struct{ OptionID, Kind string }
				}
				_ = json.Unmarshal(frame.Params, &request)
				outcome := map[string]string{"outcome": "cancelled"}
				for _, option := range request.Options {
					if option.Kind == "reject_once" || option.Kind == "reject_always" {
						outcome = map[string]string{"outcome": "selected", "optionId": option.OptionID}
						break
					}
				}
				err = respond(frame.ID, map[string]any{"outcome": outcome})
			} else {
				err = encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": frame.ID, "error": map[string]any{
					"code": -32601, "message": "Use the Bot's computer tools.",
				}})
			}
			if err != nil {
				return "", err
			}
			continue
		}
		if frame.Method != "session/update" || sessionID == "" || event.SessionID != sessionID {
			continue
		}
		if event.Update.Kind == "agent_message_chunk" && event.Update.Content.Type == "text" && event.Update.Content.Text != "" {
			streamed = true
			result.WriteString(event.Update.Content.Text)
			delta(event.Update.Content.Text)
		}
	}
	if ctx.Err() != nil {
		return result.String(), ctx.Err()
	}
	if err := scanner.Err(); err != nil {
		return result.String(), err
	}
	if message := strings.TrimSpace(stderr.String()); message != "" && !streamed {
		return "", errors.New(message)
	}
	return result.String(), errors.New("Antigravity closed the connection before replying.")
}

// antigravityModelOptions turns a model from `agy models`, such as gemini-4-neon-high, into
// the session's model and thinking level options. "" keeps the CLI's defaults.
func antigravityModelOptions(settings []acpSetting, model string) ([][2]string, error) {
	if model == "" {
		return nil, nil
	}
	find := func(category string) *acpSetting {
		for i := range settings {
			if settings[i].Category == category || settings[i].ID == category {
				return &settings[i]
			}
		}
		return nil
	}
	values := func(setting *acpSetting) []string {
		var list []string
		for _, option := range setting.Options {
			if option.Value != "" {
				list = append(list, option.Value)
			}
			for _, nested := range option.Options {
				list = append(list, nested.Value)
			}
		}
		return list
	}
	models, levels := find("model"), find("thought_level")
	if models == nil {
		// A resumed session may not list its options; it keeps the model it was given.
		return nil, nil
	}
	for _, value := range values(models) {
		var options [][2]string
		if strings.EqualFold(model, value) {
			options = [][2]string{{models.ID, value}}
		} else if level, ok := strings.CutPrefix(strings.ToLower(model), strings.ToLower(value)+"-"); ok && levels != nil {
			for _, candidate := range values(levels) {
				if strings.EqualFold(candidate, level) {
					options = [][2]string{{models.ID, value}, {levels.ID, candidate}}
				}
			}
		}
		if options == nil {
			continue
		}
		var changed [][2]string
		for _, option := range options {
			current := models.CurrentValue
			if option[0] != models.ID {
				current = levels.CurrentValue
			}
			if current != option[1] {
				changed = append(changed, option)
			}
		}
		return changed, nil
	}
	return nil, errors.New("Antigravity does not offer " + model + ". Choose another model in Settings.")
}
