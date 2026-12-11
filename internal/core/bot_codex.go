package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// codexBotEngine uses the same stdio protocol and sign-in as the session Chat.
type codexBotEngine struct {
	ask func(context.Context, string, json.RawMessage) approval
}

const botComputerServer = "orchestra_bot_computer"

func (b *Bot) listCodexConnectors(ctx context.Context) ([]BotConnector, error) {
	env := environmentMap()
	executable := agentExecutable(env, "codex")
	if executable == "" {
		return nil, errors.New("Install Codex and sign in to use connectors.")
	}
	if err := os.MkdirAll(b.dir, 0700); err != nil {
		return nil, errors.New("Could not prepare the bot's folder.")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "mcp", "list", "--json", "--disable", "apps", "--disable", "plugins")
	cmd.Dir, cmd.Env = b.dir, environmentList(env)
	output, err := cmd.Output()
	var servers []struct {
		Name       string
		Enabled    bool
		AuthStatus string `json:"auth_status"`
	}
	if err != nil || json.Unmarshal(output, &servers) != nil {
		return nil, errors.New("Codex could not list your MCP servers.")
	}
	connectors := []BotConnector{}
	for _, server := range servers {
		if !server.Enabled || server.Name == botComputerServer {
			continue
		}
		status := "configured"
		if server.AuthStatus == "notLoggedIn" || server.AuthStatus == "not_logged_in" {
			status = "needs-auth"
		}
		connectors = append(connectors, BotConnector{Name: server.Name, Status: status})
	}
	return connectors, nil
}

func (engine codexBotEngine) Turn(ctx context.Context, dir string, turn botTurn, delta func(string)) (string, error) {
	env := environmentMap()
	executable := agentExecutable(env, "codex")
	if executable == "" {
		return "", errors.New("Install Codex and sign in with ChatGPT to use this bot engine.")
	}
	delete(env, "OPENAI_API_KEY")
	delete(env, "CODEX_API_KEY")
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
	token, ok := strings.CutPrefix(computer.Headers["Authorization"], "Bearer ")
	if !ok || computer.URL == "" {
		return "", errors.New("Could not configure the bot's tools.")
	}
	env["ORCHESTRA_BOT_MCP_TOKEN"] = token
	mcp := "mcp_servers.orchestra_bot_computer={url=" + tomlString(computer.URL) + ",bearer_token_env_var=\"ORCHESTRA_BOT_MCP_TOKEN\",required=true}"
	runCtx, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(runCtx, executable, "app-server", "--listen", "stdio://",
		"-c", mcp, "-c", "web_search=\"disabled\"", "-c", "model_provider=\"openai\"",
		"--disable", "shell_tool", "--disable", "shell_snapshot", "--disable", "view_image",
		"--disable", "plugins", "--disable", "apps", "--disable", "hooks", "--disable", "multi_agent", "--disable", "multi_agent_v2",
		"--disable", "browser_use", "--disable", "computer_use", "--disable", "code_mode",
		"--disable", "skill_mcp_dependency_install", "-c", "project_doc_max_bytes=0")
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
	if err := cmd.Start(); err != nil {
		stop()
		return "", err
	}
	defer func() { stop(); _ = cmd.Wait() }()

	encoder := json.NewEncoder(in)
	send := func(id any, method string, params any) error {
		return encoder.Encode(chatRPC(false, id, method, params))
	}
	if err := send(rpcInit, "initialize", map[string]any{"clientInfo": rpcClientInfo()}); err != nil {
		return "", err
	}

	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	var threadID, final string
	selected := make(map[string]bool)
	approvalPolicy := "never"
	var streamed bool
	for scanner.Scan() {
		var frame chatRPCMessage
		if json.Unmarshal(scanner.Bytes(), &frame) != nil {
			continue
		}
		id := rpcResponseID(frame.ID)
		if frame.Method == "" {
			if frame.Error != nil {
				return "", errors.New(frame.Error.Message)
			}
			switch id {
			case rpcInit:
				if err = send(nil, "initialized", nil); err == nil {
					err = send("bot-account", "account/read", map[string]bool{"refreshToken": false})
				}
			case "bot-account":
				var account struct{ Account struct{ Type string } }
				if json.Unmarshal(frame.Result, &account) != nil || account.Account.Type != "chatgpt" {
					return "", errors.New("Sign in to Codex with ChatGPT to use this bot engine.")
				}
				err = send("bot-config", "config/read", map[string]any{"cwd": dir})
			case "bot-config":
				var effective struct {
					Config struct {
						Servers map[string]*struct {
							Enabled         *bool  `json:"enabled"`
							DefaultApproval string `json:"default_tools_approval_mode"`
							Tools           map[string]struct {
								Approval string `json:"approval_mode"`
							} `json:"tools"`
						} `json:"mcp_servers"`
					}
				}
				if json.Unmarshal(frame.Result, &effective) != nil || effective.Config.Servers[botComputerServer] == nil {
					return "", errors.New("Could not confirm Codex bot tool configuration.")
				}
				servers := make(map[string]any)
				for name, server := range effective.Config.Servers {
					if name == botComputerServer {
						continue
					}
					if server == nil || (server.Enabled != nil && !*server.Enabled) || !slices.Contains(turn.connectors, name) {
						servers[name] = map[string]bool{"enabled": false}
						continue
					}
					// Keep the user's transport and credentials, but route writes through Bot approval.
					mode := "writes"
					if server.DefaultApproval == "prompt" {
						mode = "prompt"
					}
					overrides := map[string]any{"default_tools_approval_mode": mode}
					if len(server.Tools) > 0 {
						modes := make(map[string]map[string]string, len(server.Tools))
						for tool, config := range server.Tools {
							toolMode := mode
							if config.Approval == "prompt" {
								toolMode = "prompt"
							}
							modes[tool] = map[string]string{"approval_mode": toolMode}
						}
						overrides["tools"] = modes
					}
					servers[name] = overrides
					selected[name] = true
				}
				if len(selected) > 0 && !turn.scheduled {
					approvalPolicy = "on-request"
				}
				servers[botComputerServer] = map[string]any{
					"url": computer.URL, "bearer_token_env_var": "ORCHESTRA_BOT_MCP_TOKEN", "required": true,
				}
				params := map[string]any{
					"cwd": dir, "ephemeral": true, "baseInstructions": turn.system,
					"sandbox": "read-only", "approvalPolicy": approvalPolicy, "approvalsReviewer": "user", "modelProvider": "openai", "config": map[string]any{"mcp_servers": servers},
				}
				if turn.model != "" {
					params["model"] = turn.model
				}
				err = send(rpcSession, "thread/start", params)
			case rpcSession:
				var result struct {
					Thread         struct{ ID string }
					Sandbox        struct{ Type string }
					ApprovalPolicy string
					ModelProvider  string
				}
				if json.Unmarshal(frame.Result, &result) != nil || result.Thread.ID == "" {
					return "", errors.New("Codex returned an invalid bot thread.")
				}
				if result.Sandbox.Type != "readOnly" || result.ApprovalPolicy != approvalPolicy || result.ModelProvider != "openai" {
					return "", errors.New("Codex did not accept the bot's execution settings.")
				}
				threadID = result.Thread.ID
				err = send("bot-tools", "mcpServerStatus/list", map[string]any{"threadId": threadID, "detail": "toolsAndAuthOnly"})
			case "bot-tools":
				var tools struct {
					Data       []struct{ Name, RuntimeStatus, HTTPOrigin string }
					NextCursor string
				}
				if json.Unmarshal(frame.Result, &tools) != nil || tools.NextCursor != "" {
					return "", errors.New("Could not confirm Codex bot tools.")
				}
				ready := false
				for _, server := range tools.Data {
					if server.Name == botComputerServer {
						ready = server.RuntimeStatus == "connected" && server.HTTPOrigin == strings.TrimSuffix(computer.URL, "/mcp")
					} else if !selected[server.Name] && server.RuntimeStatus != "disabled" {
						return "", errors.New("Codex did not isolate the bot's tools.")
					}
				}
				if !ready {
					return "", errors.New("Codex could not connect to the bot's tools.")
				}
				err = send("bot-turn", "turn/start", map[string]any{
					"threadId": threadID, "input": []any{map[string]any{"type": "text", "text": turn.fresh}},
				})
			}
			if err != nil {
				return "", err
			}
			continue
		}
		if len(frame.ID) != 0 {
			if frame.Method == "mcpServer/elicitation/request" {
				action := "decline"
				var request struct {
					ThreadID   string
					ServerName string
					Mode       string
					Meta       struct {
						Kind string          `json:"codex_approval_kind"`
						Tool string          `json:"tool_name"`
						Args json.RawMessage `json:"tool_params"`
					} `json:"_meta"`
				}
				if json.Unmarshal(frame.Params, &request) == nil && threadID != "" && request.ThreadID == threadID &&
					selected[request.ServerName] && !turn.scheduled && engine.ask != nil &&
					request.Mode == "form" && request.Meta.Kind == "mcp_tool_call" && request.Meta.Tool != "" {
					if engine.ask(ctx, request.ServerName+": "+request.Meta.Tool, request.Meta.Args) == approvalAllowed {
						action = "accept"
					}
				}
				if err := encoder.Encode(map[string]any{"id": frame.ID, "result": map[string]string{"action": action}}); err != nil {
					return "", err
				}
				continue
			}
			if err := encoder.Encode(map[string]any{"id": frame.ID, "error": map[string]any{
				"code": -32601, "message": "Use the Bot's computer tools.",
			}}); err != nil {
				return "", err
			}
			continue
		}
		var event struct {
			ThreadID string    `json:"threadId"`
			Delta    string    `json:"delta"`
			Item     codexItem `json:"item"`
			Turn     struct {
				Status string
				Error  *struct{ Message string }
			}
		}
		if threadID == "" || json.Unmarshal(frame.Params, &event) != nil || event.ThreadID != threadID {
			continue
		}
		switch frame.Method {
		case "item/agentMessage/delta":
			streamed = streamed || event.Delta != ""
			delta(event.Delta)
		case "item/completed":
			if event.Item.Type == "agentMessage" {
				final = event.Item.Text
			}
		case "turn/completed":
			if event.Turn.Error != nil {
				return final, errors.New(event.Turn.Error.Message)
			}
			if event.Turn.Status != "completed" {
				return final, fmt.Errorf("Codex bot turn ended with status %q.", event.Turn.Status)
			}
			if streamed {
				return "", nil
			}
			return final, nil
		}
	}
	if ctx.Err() != nil {
		return final, ctx.Err()
	}
	if err := scanner.Err(); err != nil {
		return final, err
	}
	return final, errors.New("Codex closed the connection before replying.")
}
