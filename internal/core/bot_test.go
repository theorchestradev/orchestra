package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/theorchestradev/orchestra/internal/vm"
	"github.com/theorchestradev/orchestra/internal/vm/agent"
)

type botEvents struct {
	mu     sync.Mutex
	deltas []string
	states []BotState
}

func (e *botEvents) emit(event string, data any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch event {
	case "bot-delta":
		e.deltas = append(e.deltas, data.(map[string]string)["delta"])
	case "bot":
		e.states = append(e.states, data.(BotState))
	}
}

func (e *botEvents) all() []BotState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.states)
}

func (e *botEvents) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.deltas)
}

func testBot(t *testing.T, run botRun) (*Bot, *botEvents) {
	t.Helper()
	events := &botEvents{}
	b, err := OpenBot(t.Context(), filepath.Join(t.TempDir(), "bot.json"), events.emit)
	if err != nil {
		t.Fatal(err)
	}
	b.engine = claudeEngine{run: run}
	b.computer = &fakeComputer{}
	t.Cleanup(b.Close)
	return b, events
}

func streamDelta(text string) string {
	data, _ := json.Marshal(map[string]any{"type": "stream_event", "event": map[string]any{"type": "content_block_delta", "delta": map[string]string{"type": "text_delta", "text": text}}})
	return string(data) + "\n"
}

func waitReply(t *testing.T, b *Bot) BotState {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if s := b.Snapshot(); s.Replying == "" {
			return s
		}
	}
	t.Fatal("reply did not finish")
	return BotState{}
}

func TestBotStreamsAndResumesConversation(t *testing.T) {
	var calls [][]string
	var prompts []string
	b, events := testBot(t, func(_ context.Context, dir string, args []string, prompt string, out io.Writer) error {
		if filepath.Base(dir) != "Bot" {
			t.Errorf("dir = %s", dir)
		}
		calls, prompts = append(calls, args), append(prompts, prompt)
		io.WriteString(out, `{"type":"system","subtype":"init"}`+"\n")
		io.WriteString(out, streamDelta("Hello"))
		io.WriteString(out, "not json\n")
		io.WriteString(out, streamDelta(" there"))
		io.WriteString(out, `{"type":"result","is_error":false,"result":"Hello there"}`+"\n")
		return nil
	})
	if _, err := b.Send("  Hi  "); err != nil {
		t.Fatal(err)
	}
	state := waitReply(t, b)
	if len(state.Messages) != 2 || state.Messages[0].Text != "Hi" || state.Messages[1].Text != "Hello there" || state.Messages[1].Error != "" {
		t.Fatalf("messages = %+v", state.Messages)
	}
	if strings.Join(events.deltas, "|") != "Hello| there" || prompts[0] != "Hi" {
		t.Fatalf("deltas = %q prompts = %q", events.deltas, prompts)
	}
	first := calls[0]
	tools := slices.Index(first, "--tools")
	if tools < 0 || first[tools+1] != "" || !slices.Contains(first, "--session-id") || slices.Contains(first, "--model") {
		t.Fatalf("first args = %q", first)
	}
	conversation := first[slices.Index(first, "--session-id")+1]
	if _, err := b.SetModel("opus"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Send("Again"); err != nil {
		t.Fatal(err)
	}
	waitReply(t, b)
	second := calls[1]
	if i := slices.Index(second, "--resume"); i < 0 || second[i+1] != conversation || second[slices.Index(second, "--model")+1] != "opus" {
		t.Fatalf("second args = %q", second)
	}
	// The conversation survives a restart and keeps resuming.
	reopened, err := OpenBot(t.Context(), b.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := reopened.Snapshot(); len(s.Messages) != 4 || s.Model != "opus" || !reopened.data.Started || reopened.data.Conversation != conversation {
		t.Fatalf("reopened = %+v", reopened.data)
	}
	if _, err := b.Clear(); err != nil || b.data.Conversation != "" {
		t.Fatalf("clear: %v %+v", err, b.data)
	}
}

func TestBotReportsErrors(t *testing.T) {
	for _, test := range []struct {
		name string
		run  botRun
		want string
	}{
		{"result error", func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
			io.WriteString(out, `{"type":"result","is_error":true,"result":"Not logged in · Please run /login"}`+"\n")
			return errors.New("exit status 1")
		}, "Not logged in"},
		{"process error", func(context.Context, string, []string, string, io.Writer) error {
			return errors.New("Install Claude Code and sign in to talk to the bot.")
		}, "Install Claude Code"},
		{"empty", func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
			io.WriteString(out, `{"type":"result","is_error":false,"result":""}`+"\n")
			return nil
		}, "empty reply"},
	} {
		t.Run(test.name, func(t *testing.T) {
			b, _ := testBot(t, test.run)
			if _, err := b.Send("Hi"); err != nil {
				t.Fatal(err)
			}
			if got := waitReply(t, b).Messages[1].Error; !strings.Contains(got, test.want) {
				t.Fatalf("error = %q", got)
			}
		})
	}
}

func TestBotStartsNewConversationWhenResumeFails(t *testing.T) {
	var calls [][]string
	var prompts []string
	b, _ := testBot(t, func(_ context.Context, _ string, args []string, prompt string, out io.Writer) error {
		calls, prompts = append(calls, args), append(prompts, prompt)
		if slices.Contains(args, "--resume") {
			return fmt.Errorf("No conversation found with session ID: %s", args[len(args)-1])
		}
		io.WriteString(out, streamDelta("Fresh"))
		return nil
	})
	b.data.Conversation, b.data.Started = "lost", true
	b.data.System = botSystemID(b.systemPromptLocked())
	b.data.Messages = []BotMessage{{ID: "a", Role: "user", Text: "Remember 42"}, {ID: "b", Role: "assistant", Text: "Noted."}}
	if _, err := b.Send("Hi"); err != nil {
		t.Fatal(err)
	}
	s := waitReply(t, b)
	if len(calls) != 2 || s.Messages[3].Text != "Fresh" || b.data.Conversation == "lost" || !b.data.Started {
		t.Fatalf("calls = %q state = %+v data = %+v", calls, s, b.data)
	}
	// The resumed turn sends only the message; the new session gets the earlier ones too.
	if prompts[0] != "Hi" || !strings.Contains(prompts[1], "User: Remember 42\n\nYou: Noted.") || !strings.HasSuffix(prompts[1], "</history>\n\nHi") {
		t.Fatalf("prompts = %q", prompts)
	}
}

func TestBotStopKeepsPartialReply(t *testing.T) {
	b, events := testBot(t, func(ctx context.Context, _ string, _ []string, _ string, out io.Writer) error {
		io.WriteString(out, streamDelta("Partial"))
		<-ctx.Done()
		return ctx.Err()
	})
	if _, err := b.Send("Hi"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); events.count() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no delta")
		}
	}
	if s, err := b.Send("Again"); err != nil || len(s.Queue) != 1 || len(s.Messages) != 2 {
		t.Fatalf("a second message must wait in the queue: %+v %v", s, err)
	}
	b.Stop()
	s := b.Snapshot()
	if s.Replying != "" || s.Messages[1].Text != "Partial" || s.Messages[1].Error != "" || s.Unread {
		t.Fatalf("state = %+v", s)
	}
	// Stopping keeps the queue instead of sending it.
	if len(s.Queue) != 1 || len(s.Messages) != 2 {
		t.Fatalf("stopped state = %+v", s)
	}
}

func TestBotCountsUnreadReplies(t *testing.T) {
	fail := false
	b, _ := testBot(t, func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		if fail {
			return errors.New("offline")
		}
		io.WriteString(out, streamDelta("Hello"))
		return nil
	})
	for _, failing := range []bool{false, true} {
		fail = failing
		if _, err := b.Send("Hi"); err != nil {
			t.Fatal(err)
		}
		if !waitReply(t, b).Unread {
			t.Fatalf("a reply (failing: %v) must be unread", failing)
		}
		if s, err := b.MarkRead(); err != nil || s.Unread {
			t.Fatalf("mark read: %v %v", s.Unread, err)
		}
	}
	if _, err := b.Send("Hi"); err != nil {
		t.Fatal(err)
	}
	waitReply(t, b)
	// The mark survives a restart until the user reads the reply.
	reopened, err := OpenBot(t.Context(), b.path, nil)
	if err != nil || !reopened.Snapshot().Unread {
		t.Fatalf("reopened unread = %v, %v", reopened.Snapshot().Unread, err)
	}
	if s, err := b.Clear(); err != nil || s.Unread {
		t.Fatalf("clear: %v %v", s.Unread, err)
	}
}

func TestBotStateEncodesEmptyLists(t *testing.T) {
	b, _ := testBot(t, nil)
	data, _ := json.Marshal(b.Snapshot())
	if !strings.Contains(string(data), `"messages":[]`) {
		t.Fatalf("state = %s", data)
	}
}

func TestBotMessageHistoryPages(t *testing.T) {
	b, _ := testBot(t, nil)
	for i := range botMessagePageSize + 2 {
		b.data.Messages = append(b.data.Messages, BotMessage{ID: strconv.Itoa(i)})
	}

	state := b.Snapshot()
	if state.MessageCount != botMessagePageSize+2 || len(state.Messages) != botMessagePageSize || state.Messages[0].ID != "2" {
		t.Fatalf("unexpected recent page: %d of %d messages, starting at %q", len(state.Messages), state.MessageCount, state.Messages[0].ID)
	}
	older := b.MessagesBefore(state.Messages[0].ID)
	if len(older) != 2 || older[0].ID != "0" || older[1].ID != "1" {
		t.Fatalf("unexpected older page: %+v", older)
	}
	if len(b.MessagesBefore("0")) != 0 || len(b.MessagesBefore("missing")) != 0 {
		t.Fatal("expected empty history before the first or an unknown message")
	}
}

func TestBotRules(t *testing.T) {
	b, _ := testBot(t, func(context.Context, string, []string, string, io.Writer) error {
		t.Error("no run expected")
		return nil
	})
	if _, err := b.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Send("Hi"); err == nil || !strings.Contains(err.Error(), "paused") {
		t.Fatalf("paused: %v", err)
	}
	if _, err := b.Send("   "); err == nil {
		t.Fatal("blank message accepted")
	}
	for _, model := range []string{"gpt", "--help", "claude-opus"} {
		if _, err := b.SetModel(model); err == nil {
			t.Fatalf("model %q accepted", model)
		}
	}
	if s, err := b.SetModel(""); err != nil || s.Model != "" || len(s.Models) == 0 {
		t.Fatalf("default model: %v %+v", err, s)
	}
	info, err := os.Stat(b.path)
	// Windows has no permission bits; the profile folder's ACL keeps the file private.
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("conversation file must be private: %v %v", err, info)
	}
}

func TestBotMarksInterruptedReply(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bot.json")
	data, _ := json.Marshal(botFile{Messages: []BotMessage{{ID: "1", Role: "user", Text: "Hi"}, {ID: "2", Role: "assistant"}}})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	b, err := OpenBot(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := b.Snapshot(); s.Messages[1].Error == "" {
		t.Fatalf("state = %+v", s)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenBot(t.Context(), path, nil); err == nil {
		t.Fatal("unreadable file accepted")
	}
}

type fakeComputer struct {
	mu       sync.Mutex
	commands []string
	started  int
	stopped  int
}

func (f *fakeComputer) Start() <-chan struct{} {
	f.mu.Lock()
	f.started++
	f.mu.Unlock()
	ready := make(chan struct{})
	close(ready)
	return ready
}
func (f *fakeComputer) Stop()                                      { f.mu.Lock(); f.stopped++; f.mu.Unlock() }
func (f *fakeComputer) Screenshot(context.Context) ([]byte, error) { return []byte("jpeg"), nil }
func (f *fakeComputer) Erase() error {
	f.Stop()
	return nil
}
func (f *fakeComputer) Exec(_ context.Context, command string, timeout time.Duration) (agent.Response, error) {
	f.mu.Lock()
	f.commands = append(f.commands, fmt.Sprintf("%s@%s", command, timeout))
	f.mu.Unlock()
	if command == "fail" {
		return agent.Response{}, errors.New("The bot's computer is off.")
	}
	if strings.HasPrefix(command, "orchestra-desktop") || strings.HasPrefix(command, "xdotool") {
		return agent.Response{}, nil
	}
	return agent.Response{Output: "Linux\n", Exit: 3}, nil
}

// mcpCall posts one JSON-RPC request the way Claude Code's HTTP transport does.
func mcpCall(t *testing.T, config, auth string, body string) (int, map[string]any) {
	t.Helper()
	var parsed struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(config), &parsed); err != nil {
		t.Fatal(err)
	}
	server := parsed.MCPServers["computer"]
	if auth == "" {
		auth = server.Headers["Authorization"]
	}
	req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader(body))
	req.Header.Set("Authorization", auth)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestBotRunsCommandsOnItsComputer(t *testing.T) {
	computer := &fakeComputer{}
	var config string
	var outside map[string]any
	b, _ := testBot(t, func(_ context.Context, _ string, args []string, _ string, out io.Writer) error {
		config = args[slices.Index(args, "--mcp-config")+1]
		if args[slices.Index(args, "--allowedTools")+1] != "mcp__computer" {
			t.Errorf("args = %q", args)
		}
		if code, _ := mcpCall(t, config, "Bearer wrong", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != http.StatusNotFound {
			t.Errorf("wrong token answered %d", code)
		}
		if code, _ := mcpCall(t, config, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
			t.Errorf("notification answered %d", code)
		}
		_, init := mcpCall(t, config, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
		if init["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
			t.Errorf("initialize = %v", init)
		}
		_, list := mcpCall(t, config, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		if !strings.Contains(fmt.Sprint(list), "run_command") {
			t.Errorf("tools = %v", list)
		}
		_, call := mcpCall(t, config, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"uname","timeout":5}}}`)
		if text := fmt.Sprint(call["result"]); !strings.Contains(text, "Linux") || !strings.Contains(text, "exit code 3") {
			t.Errorf("call = %v", call)
		}
		_, failed := mcpCall(t, config, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"fail"}}}`)
		if failed["result"].(map[string]any)["isError"] != true {
			t.Errorf("failed call = %v", failed)
		}
		_, unknown := mcpCall(t, config, "", `{"jsonrpc":"2.0","id":5,"method":"resources/list"}`)
		if unknown["error"] == nil {
			t.Errorf("unknown method = %v", unknown)
		}
		io.WriteString(out, streamDelta("Done"))
		return nil
	})
	b.computer = computer
	if _, err := b.Send("What OS?"); err != nil {
		t.Fatal(err)
	}
	s := waitReply(t, b)
	steps := s.Messages[1].Steps
	if len(steps) != 2 || steps[0].Command != "uname" || steps[0].Output != "Linux\n" || steps[0].Exit != 3 || steps[0].Running || steps[1].Error == "" {
		t.Fatalf("steps = %+v", steps)
	}
	if strings.Join(computer.commands, ",") != "uname@5s,fail@2m0s" {
		t.Fatalf("commands = %q", computer.commands)
	}
	// Outside a reply the computer refuses commands.
	_, outside = mcpCall(t, config, "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"run_command","arguments":{"command":"id"}}}`)
	if outside["result"].(map[string]any)["isError"] != true || len(computer.commands) != 2 {
		t.Fatalf("outside = %v", outside)
	}
	b.Close()
	if computer.stopped == 0 {
		t.Fatal("closing the bot must stop its computer")
	}
}

func TestTrimOutputKeepsTheEnd(t *testing.T) {
	long := strings.Repeat("é", botStepOutputSize) + "tail"
	got := trimOutput(long)
	if !strings.HasSuffix(got, "tail") || len(got) > botStepOutputSize+len("…") || !utf8.ValidString(got) {
		t.Fatalf("trimmed to %d bytes", len(got))
	}
}

func TestDesktopActions(t *testing.T) {
	x, y := 640, 400
	for _, test := range []struct {
		name  string
		args  BotInput
		label string
		cmd   string
	}{
		{"click", BotInput{X: &x, Y: &y}, "Click at 640, 400", "xdotool mousemove --sync 640 400 click 1"},
		{"click", BotInput{X: &x, Y: &y, Double: true}, "Double-click at 640, 400", "xdotool mousemove --sync 640 400 click --repeat 2 --delay 120 1"},
		{"click", BotInput{X: &x, Y: &y, Button: "right"}, "Right-click at 640, 400", "xdotool mousemove --sync 640 400 click 3"},
		{"type_text", BotInput{Text: "it's $HOME"}, "Type “it's $HOME”", `xdotool type --delay 12 -- 'it'\''s $HOME'`},
		{"press_keys", BotInput{Keys: "ctrl+l Return"}, "Press ctrl+l Return", "xdotool key --delay 60 -- ctrl+l Return"},
		{"scroll", BotInput{X: &x, Y: &y, Direction: "down"}, "Scroll down", "xdotool mousemove --sync 640 400 click --repeat 5 --delay 40 5"},
	} {
		label, cmd, err := desktopAction(test.name, test.args)
		if err != nil || label != test.label || cmd != test.cmd {
			t.Errorf("%s %+v = %q %q %v", test.name, test.args, label, cmd, err)
		}
	}
	for _, bad := range []struct {
		name string
		args BotInput
	}{
		{"click", BotInput{X: &x}},
		{"click", BotInput{X: &x, Y: &y, Button: "side"}},
		{"press_keys", BotInput{Keys: "ctrl+l; rm -rf /"}},
		{"type_text", BotInput{}},
		{"scroll", BotInput{X: &x, Y: &y, Direction: "left"}},
	} {
		if _, _, err := desktopAction(bad.name, bad.args); err == nil {
			t.Errorf("%s %+v accepted", bad.name, bad.args)
		}
	}
}

func TestBotDrivesTheDesktop(t *testing.T) {
	computer := &fakeComputer{}
	var click map[string]any
	b, _ := testBot(t, func(_ context.Context, _ string, args []string, _ string, out io.Writer) error {
		config := args[slices.Index(args, "--mcp-config")+1]
		_, list := mcpCall(t, config, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		for _, name := range []string{"screenshot", "click", "type_text", "press_keys", "scroll"} {
			if !strings.Contains(fmt.Sprint(list), "name:"+name) {
				t.Errorf("missing tool %s", name)
			}
		}
		_, click = mcpCall(t, config, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"click","arguments":{"x":10,"y":20}}}`)
		io.WriteString(out, streamDelta("Clicked"))
		return nil
	})
	b.computer = computer
	if _, err := b.Send("Click it"); err != nil {
		t.Fatal(err)
	}
	s := waitReply(t, b)
	content := click["result"].(map[string]any)["content"].([]any)
	if image := content[1].(map[string]any); image["type"] != "image" || image["data"] != "anBlZw==" {
		t.Fatalf("click result = %v", click)
	}
	if steps := s.Messages[1].Steps; len(steps) != 1 || steps[0].Command != "Click at 10, 20" || steps[0].Error != "" {
		t.Fatalf("steps = %+v", steps)
	}
	if strings.Join(computer.commands, ",") != "orchestra-desktop start@30m0s,xdotool mousemove --sync 10 20 click 1@30s" {
		t.Fatalf("commands = %q", computer.commands)
	}
	if s.Desktop.Status != vm.Running {
		t.Fatalf("desktop = %+v", s.Desktop)
	}
	if screen, err := b.Screen(t.Context()); err != nil || screen != "data:image/jpeg;base64,anBlZw==" {
		t.Fatalf("screen = %q %v", screen, err)
	}
	// The desktop stops with the computer.
	b.computerChanged(vm.State{Status: vm.Off})
	if b.Snapshot().Desktop.Status != vm.Off {
		t.Fatal("desktop must reset when the computer stops")
	}
	if screen, _ := b.Screen(t.Context()); screen != "" {
		t.Fatal("no screen while the desktop is off")
	}
	if err := b.ScreenInput(t.Context(), "press_keys", BotInput{Keys: "Return"}); err == nil {
		t.Fatal("input needs the desktop")
	}
	b.setDesktop(vm.State{Status: vm.Running})
	if err := b.ScreenInput(t.Context(), "press_keys", BotInput{Keys: "ctrl+c"}); err != nil {
		t.Fatal(err)
	}
	if err := b.ScreenInput(t.Context(), "press_keys", BotInput{Keys: "x; reboot"}); err == nil {
		t.Fatal("unsafe keys accepted")
	}
	if last := computer.commands[len(computer.commands)-1]; last != "xdotool key --delay 60 -- ctrl+c@10s" {
		t.Fatalf("last command = %q", last)
	}
}

func TestBotProfileShapesTheSystemPrompt(t *testing.T) {
	var systems []string
	b, _ := testBot(t, func(_ context.Context, _ string, args []string, _ string, out io.Writer) error {
		systems = append(systems, args[slices.Index(args, "--system-prompt")+1])
		io.WriteString(out, streamDelta("Hi"))
		return nil
	})
	if _, err := b.Send("Hello"); err != nil {
		t.Fatal(err)
	}
	waitReply(t, b)
	if !strings.HasPrefix(systems[0], "Your name is Bot.\n\n"+BotDefaultPrompt) || !strings.Contains(systems[0], "run_command") || !strings.HasSuffix(systems[0], strings.TrimSpace(botUIPrompt)) || !strings.Contains(systems[0], "NewsCard(") {
		t.Fatalf("default system prompt = %q", systems[0])
	}
	s, err := b.SetProfile(BotProfile{Name: "  Ada   Lovelace ", Color: "#3B82F6", Prompt: "  Answer like a pirate.  "})
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "Ada Lovelace" || s.Color != "#3b82f6" || s.Prompt != "Answer like a pirate." {
		t.Fatalf("profile = %q %q %q", s.Name, s.Color, s.Prompt)
	}
	if _, err := b.Send("Again"); err != nil {
		t.Fatal(err)
	}
	waitReply(t, b)
	if !strings.HasPrefix(systems[1], "Your name is Ada Lovelace.\n\nAnswer like a pirate.\n\n") || strings.Contains(systems[1], BotDefaultPrompt) || !strings.Contains(systems[1], "run_command") {
		t.Fatalf("custom system prompt = %q", systems[1])
	}
	// The profile is saved with the conversation, and the defaults are stored as empty.
	reopened, err := OpenBot(t.Context(), b.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := reopened.Snapshot(); s.Name != "Ada Lovelace" || s.Prompt != "Answer like a pirate." {
		t.Fatalf("reopened = %+v", s)
	}
	if s, _ := b.SetProfile(BotProfile{Name: "Bot", Prompt: BotDefaultPrompt}); s.Name != "Bot" || s.Prompt != "" || s.Color != "" {
		t.Fatalf("reset = %+v", s)
	}
	for _, p := range []BotProfile{{Name: strings.Repeat("a", 41)}, {Color: "blue"}, {Prompt: strings.Repeat("a", maxBotPromptSize+1)}} {
		if _, err := b.SetProfile(p); err == nil {
			t.Errorf("SetProfile(%.20v) accepted", p)
		}
	}
}

func TestBotDebugDefaultsOffAndPersists(t *testing.T) {
	b, _ := testBot(t, nil)
	if b.Snapshot().Debug {
		t.Fatal("debug should default to off")
	}
	for _, debug := range []bool{true, false} {
		state, err := b.SetDebug(debug)
		if err != nil || state.Debug != debug {
			t.Fatalf("SetDebug(%t) returned %t, %v", debug, state.Debug, err)
		}
		reopened, err := OpenBot(t.Context(), b.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		persisted := reopened.Snapshot().Debug
		reopened.Close()
		if persisted != debug {
			t.Fatalf("reopened debug = %t, want %t", persisted, debug)
		}
	}
}

func TestBotMascotPersistsIndependentlyOfProfile(t *testing.T) {
	b, _ := testBot(t, nil)
	if state, err := b.SetMascot("wizard"); err != nil || state.Mascot != "wizard" {
		t.Fatalf("SetMascot(wizard) = %q, %v", state.Mascot, err)
	}
	if _, err := b.SetMascot("../fox"); err == nil {
		t.Fatal("SetMascot accepted an unknown mascot")
	}
	if _, err := b.SetProfile(BotProfile{Name: "Ada"}); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenBot(t.Context(), b.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if state := reopened.Snapshot(); state.Mascot != "wizard" || state.Name != "Ada" {
		t.Fatalf("reopened identity = %q, %q", state.Mascot, state.Name)
	}
}

func TestBotStartsNewSessionWhenSystemPromptChanges(t *testing.T) {
	var calls [][]string
	var prompts []string
	b, _ := testBot(t, func(_ context.Context, _ string, args []string, prompt string, out io.Writer) error {
		calls, prompts = append(calls, args), append(prompts, prompt)
		io.WriteString(out, streamDelta("Ok"))
		return nil
	})
	send := func(text string) {
		t.Helper()
		if _, err := b.Send(text); err != nil {
			t.Fatal(err)
		}
		waitReply(t, b)
	}
	send("One")
	send("Two")
	first := b.data.Conversation
	if !slices.Contains(calls[1], "--resume") || prompts[1] != "Two" {
		t.Fatalf("second turn = %q %q", calls[1], prompts[1])
	}
	if _, err := b.SetProfile(BotProfile{Name: "Ada"}); err != nil {
		t.Fatal(err)
	}
	send("Three")
	if slices.Contains(calls[2], "--resume") || b.data.Conversation == first {
		t.Fatalf("a changed system prompt resumed the old session: %q", calls[2])
	}
	if !strings.Contains(prompts[2], "User: One\n\nYou: Ok\n\nUser: Two\n\nYou: Ok\n</history>\n\nThree") {
		t.Fatalf("history prompt = %q", prompts[2])
	}
	send("Four")
	if !slices.Contains(calls[3], "--resume") || prompts[3] != "Four" {
		t.Fatalf("the new session did not resume: %q %q", calls[3], prompts[3])
	}
}

func TestBotAgentKeepsEachModel(t *testing.T) {
	b, _ := testBot(t, nil)
	initial := b.Snapshot()
	if initial.Agent != "claude" || len(initial.Models) == 0 {
		t.Fatalf("initial agent: %q, models: %v", initial.Agent, initial.Models)
	}
	claudeModel := initial.Models[0].ID
	if _, err := b.SetModel(claudeModel); err != nil {
		t.Fatal(err)
	}
	if state, err := b.SetAgent("codex"); err != nil || state.Agent != "codex" || state.Model != "" {
		t.Fatalf("Codex selection: %q %q, %v", state.Agent, state.Model, err)
	}
	if _, err := b.SetModel("fixture-model"); err != nil {
		t.Fatal(err)
	}
	if state, err := b.SetAgent("claude"); err != nil || state.Model != claudeModel {
		t.Fatalf("Claude model: %q, %v", state.Model, err)
	}
	if state, err := b.SetAgent("codex"); err != nil || state.Model != "fixture-model" {
		t.Fatalf("Codex model: %q, %v", state.Model, err)
	}
	reopened, err := OpenBot(t.Context(), b.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if state := reopened.Snapshot(); state.Agent != "codex" || state.Model != "fixture-model" {
		t.Fatalf("reopened selection: %q %q", state.Agent, state.Model)
	}
}

func TestBotMovesSavedProviderToAgent(t *testing.T) {
	for provider, agent := range map[string]string{"": "claude", "anthropic": "claude", "openai": "codex"} {
		path := filepath.Join(t.TempDir(), "bot.json")
		data, _ := json.Marshal(map[string]any{"provider": provider, "codexModel": "fixture-model", "messages": []any{}})
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		b, err := OpenBot(t.Context(), path, nil)
		if err != nil {
			t.Fatal(err)
		}
		state := b.Snapshot()
		b.Close()
		if state.Agent != agent || agent == "codex" && state.Model != "fixture-model" {
			t.Errorf("Provider %q opened as %q %q", provider, state.Agent, state.Model)
		}
	}
}
