package core

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/theorchestradev/orchestra/internal/vm"
	"github.com/theorchestradev/orchestra/internal/vm/agent"
)

// The bot's computer is a Linux virtual machine. Claude Code reaches it only through the
// run_command tool of a local MCP server that Bot serves on loopback with a per-launch
// token, and only while a reply is in progress. Nothing runs on the user's computer itself.

const (
	botToolName       = "run_command"
	botStepOutputSize = 4 << 10
	botCommandTimeout = 120 * time.Second
)

// BotStep is a command the bot ran on its computer while writing a reply.
type BotStep struct {
	Command string `json:"command"`
	Output  string `json:"output,omitempty"`
	Exit    int    `json:"exit"`
	Error   string `json:"error,omitempty"`
	Running bool   `json:"running,omitempty"`
	// Approval is set while a connector call that changes something waits for the user to
	// allow or deny it, and Input holds that call's arguments for them to check.
	Approval string `json:"approval,omitempty"`
	Input    string `json:"input,omitempty"`
}

type botComputer interface {
	Start() <-chan struct{}
	Stop()
	Erase() error
	Exec(ctx context.Context, command string, timeout time.Duration) (agent.Response, error)
	Screenshot(ctx context.Context) ([]byte, error)
}

type botTools struct {
	server *http.Server
	config string // The --mcp-config Claude Code receives.
}

func (b *Bot) computerChanged(s vm.State) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.computerState = s
	if s.Status != vm.Running { // The desktop stops with the computer.
		b.desktopState = vm.State{Status: vm.Off}
	}
	b.emitLocked()
}

func (b *Bot) emitLocked() {
	if b.emit != nil {
		b.emit("bot", b.snapshotLocked())
	}
}

func (b *Bot) StartComputer() BotState {
	b.computer.Start()
	return b.Snapshot()
}

func (b *Bot) StopComputer() BotState {
	b.computer.Stop()
	return b.Snapshot()
}

// EraseComputer deletes the computer's disk; a reply in progress is stopped first.
func (b *Bot) EraseComputer() (BotState, error) {
	b.Stop()
	if err := b.computer.Erase(); err != nil {
		return BotState{}, err
	}
	return b.Snapshot(), nil
}

// Close stops the reply, the tool server and the computer when Orchestra quits.
func (b *Bot) Close() {
	b.Stop()
	b.mu.Lock()
	tools := b.tools
	b.tools = nil
	b.mu.Unlock()
	if tools != nil {
		_ = tools.server.Close()
	}
	b.computer.Stop()
}

// toolsLocked starts the MCP server on first use and returns Claude Code's MCP config.
func (b *Bot) toolsLocked() (string, error) {
	if b.tools != nil {
		return b.tools.config, nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", errors.New("Could not start the bot's computer tools.")
	}
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	b.token = hex.EncodeToString(secret)
	config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"computer": map[string]any{
		"type":    "http",
		"url":     "http://" + listener.Addr().String() + "/mcp",
		"headers": map[string]string{"Authorization": "Bearer " + b.token},
	}}})
	server := &http.Server{Handler: http.HandlerFunc(b.serveTools), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	b.tools = &botTools{server: server, config: string(config)}
	return b.tools.config, nil
}

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func (b *Bot) serveTools(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	token := b.token
	b.mu.Unlock()
	if r.URL.Path != "/mcp" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if len(req.ID) == 0 || string(req.ID) == "null" { // Notifications need no answer.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any
	var rpcErr *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := params.ProtocolVersion
		if version == "" {
			version = "2025-06-18"
		}
		result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "orchestra-computer", "version": "1"},
		}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": append(append(append(botToolList(), routineToolList()...), memoryToolList()...), journalToolList()...)}
	case "tools/call":
		result = b.callTool(r.Context(), req.Params)
	default:
		rpcErr = &struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}{-32601, "Method not found"}
	}
	response := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if rpcErr != nil {
		response["error"] = rpcErr
	} else {
		response["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func (b *Bot) messageLocked(id string) *BotMessage {
	if id == "" {
		return nil
	}
	if i := slices.IndexFunc(b.data.Messages, func(m BotMessage) bool { return m.ID == id }); i >= 0 {
		return &b.data.Messages[i]
	}
	return nil
}

// trimOutput keeps the end of long output, where errors usually are.
func trimOutput(s string) string {
	if len(s) <= botStepOutputSize {
		return s
	}
	cut := len(s) - botStepOutputSize
	for cut < len(s) && !utf8RuneStart(s[cut]) {
		cut++
	}
	return "…" + s[cut:]
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }
