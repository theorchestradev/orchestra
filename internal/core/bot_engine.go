package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
)

// A bot engine runs one turn of the bot on an agent CLI or a model API. Orchestra owns
// everything that should outlive an engine: the conversation, memory, routines and tools
// (served over MCP). An engine only turns a botTurn into streamed text, so the bot can move
// to another agent or model without losing what it knows.

type botEngine interface {
	// Turn answers turn.prompt in dir, calling delta with each piece of text as it streams,
	// and returns the final result text. It returns errBotSessionLost, before streaming any
	// text, when the engine no longer has turn.conversation; the bot then starts a new one
	// with turn.fresh.
	Turn(ctx context.Context, dir string, turn botTurn, delta func(string)) (string, error)
}

var errBotSessionLost = errors.New("The bot's conversation was lost.")

// botTurn is everything an engine needs for one reply.
type botTurn struct {
	agent        string // The agent CLI that runs the turn, by its agent ID.
	conversation string
	resume       bool
	model        string
	system       string // The system prompt, sent with every turn so changes apply right away.
	prompt       string
	fresh        string   // The prompt with earlier messages, for when the session is lost.
	images       []string // Images the user attached, which the model sees with the prompt.
	tools        string   // MCP config for the computer; "" leaves the bot without tools.
	connectors   []string // MCP servers enabled for this agent.
	scheduled    bool
	known        []string // Every claude.ai connector Claude Code listed.
}

func (t botTurn) args() []string {
	args := []string{
		"--print", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		// No built-in tools, hooks or project settings, and only the computer's MCP server.
		"--tools", "", "--setting-sources=", "--settings", `{"disableAllHooks":true}`,
		"--system-prompt", t.system,
	}
	if len(t.images) > 0 {
		args = append(args, "--input-format", "stream-json")
	}
	if t.tools == "" || len(t.connectors) == 0 {
		args = append(args, "--strict-mcp-config")
	} else {
		// Claude Code loads the claude.ai connectors only without --strict-mcp-config. The
		// ones the user did not turn on stay hidden, and Orchestra checks every other call.
		args = append(args, "--permission-prompt-tool", "mcp__computer__"+botApproveTool)
		for _, name := range t.known {
			if !slices.Contains(t.connectors, name) {
				args = append(args, "--disallowedTools", strings.TrimSuffix(connectorToolPrefix(name), "__"))
			}
		}
	}
	if t.tools != "" {
		args = append(args, "--mcp-config", t.tools, "--allowedTools", "mcp__computer")
	} else {
		args = append(args, "--mcp-config", `{"mcpServers":{}}`)
	}
	if t.resume {
		args = append(args, "--resume", t.conversation)
	} else {
		args = append(args, "--session-id", t.conversation)
	}
	if t.model != "" {
		args = append(args, "--model", t.model)
	}
	return args
}

// claudeEngine runs the signed-in Claude Code CLI in print mode.
type claudeEngine struct{ run botRun }

// botRun runs one Claude Code turn and writes its stream-json output; tests replace it.
type botRun func(ctx context.Context, directory string, args []string, prompt string, output io.Writer) error

// Turn runs Claude Code once in dir, streaming text deltas, and returns the final result text.
func (e claudeEngine) Turn(ctx context.Context, dir string, turn botTurn, delta func(string)) (string, error) {
	input := turn.prompt
	if len(turn.images) > 0 {
		var err error
		if input, err = claudeImageInput(turn.prompt, turn.images); err != nil {
			return "", err
		}
	}
	reader, writer := io.Pipe()
	runErr := make(chan error, 1)
	go func() {
		err := e.run(ctx, dir, turn.args(), input, writer)
		writer.CloseWithError(err)
		runErr <- err
	}()
	result, failed, streamed := "", "", false
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for scanner.Scan() {
		var line claudeStreamMessage
		if json.Unmarshal(scanner.Bytes(), &line) != nil {
			continue
		}
		switch {
		case line.Type == "stream_event" && line.Event.Type == "content_block_delta" && line.Event.Delta.Type == "text_delta":
			streamed = true
			delta(line.Event.Delta.Text)
		case line.Type == "result" && line.IsError:
			failed = strings.TrimSpace(line.Result)
		case line.Type == "result":
			result = line.Result
		}
	}
	_, _ = io.Copy(io.Discard, reader)
	err := <-runErr
	switch {
	case ctx.Err() != nil:
		return result, ctx.Err()
	case failed != "":
		err = errors.New(failed)
	case err == nil:
		return result, nil
	}
	if turn.resume && !streamed && claudeAgent.ResumeFailed.MatchString(err.Error()) {
		return "", errBotSessionLost
	}
	return result, err
}

// runClaude finds the signed-in Claude Code CLI and runs one print-mode turn.
func runClaude(ctx context.Context, directory string, args []string, prompt string, output io.Writer) error {
	env := environmentMap()
	executable := agentExecutable(env, "claude")
	if executable == "" {
		return errors.New("Install Claude Code and sign in to talk to the bot.")
	}
	delete(env, "CLAUDECODE")
	env["CLAUDE_CODE_ENTRYPOINT"] = "sdk-ts"
	if slices.Contains(args, "--strict-mcp-config") {
		env["ENABLE_CLAUDEAI_MCP_SERVERS"] = "false"
	} else {
		// Connector tools load up front: the bot has no tool search to find deferred ones.
		// Claude Code connects connectors in the background by default, so the first turn
		// would start without them.
		env["ENABLE_TOOL_SEARCH"] = "false"
		env["MCP_CONNECTION_NONBLOCKING"] = "false"
		delete(env, "ENABLE_CLAUDEAI_MCP_SERVERS")
	}
	env["CLAUDE_CODE_AUTO_CONNECT_IDE"] = "0"
	env["CLAUDE_CODE_IDE_SKIP_AUTO_INSTALL"] = "1"
	env["DISABLE_AUTOUPDATER"] = "1"
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Dir, cmd.Env = directory, environmentList(env)
	cmd.Stdin, cmd.Stdout = strings.NewReader(prompt), output
	var stderr strings.Builder
	cmd.Stderr = &limitedWriter{w: &stderr, n: 4 << 10}
	if err := cmd.Run(); err != nil {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return errors.New(message)
		}
		return errors.New("Claude Code could not answer. Check that you are signed in.")
	}
	return nil
}
