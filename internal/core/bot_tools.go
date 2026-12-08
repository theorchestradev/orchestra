package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/theorchestradev/orchestra/internal/vm"
)

// The computer's tools: a shell, and a desktop the bot sees through screenshots and drives
// with xdotool. Each desktop action answers with a fresh screenshot.

func schema(required []string, properties map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

func botToolList() []any {
	point := func(what string) map[string]any {
		return map[string]any{"type": "integer", "minimum": 0, "description": what + " in screenshot pixels."}
	}
	return []any{
		map[string]any{
			"name":        botToolName,
			"description": "Run a shell command as root on your own Linux computer (Alpine Linux with internet access) and return its combined output and exit code. Install software with apk add. Graphical programs you start appear on the desktop; open a web page there with `orchestra-desktop open URL`. The computer cannot reach the user's own files.",
			"inputSchema": schema([]string{"command"}, map[string]any{
				"command": map[string]string{"type": "string", "description": "The shell command to run with /bin/sh."},
				"timeout": map[string]any{"type": "integer", "description": "Seconds to wait before stopping the command, up to 600. Defaults to 120.", "minimum": 1, "maximum": 600},
			}),
		},
		map[string]any{
			"name":        "screenshot",
			"description": "See your computer's 1280×800 desktop. The user can watch it too. The desktop and a web browser are installed the first time, which takes a few minutes.",
			"inputSchema": schema([]string{}, map[string]any{}),
		},
		map[string]any{
			"name":        "click",
			"description": "Click on your computer's desktop, then see the result.",
			"inputSchema": schema([]string{"x", "y"}, map[string]any{
				"x":      point("Horizontal position"),
				"y":      point("Vertical position"),
				"button": map[string]any{"type": "string", "enum": []string{"left", "right", "middle"}, "description": "Defaults to left."},
				"double": map[string]any{"type": "boolean", "description": "Double-click."},
			}),
		},
		map[string]any{
			"name":        "type_text",
			"description": "Type text into the focused window on your computer's desktop, then see the result.",
			"inputSchema": schema([]string{"text"}, map[string]any{"text": map[string]string{"type": "string"}}),
		},
		map[string]any{
			"name":        "press_keys",
			"description": "Press keys on your computer's desktop, such as Return, Escape, ctrl+l or alt+Tab, separated by spaces, then see the result.",
			"inputSchema": schema([]string{"keys"}, map[string]any{"keys": map[string]string{"type": "string"}}),
		},
		map[string]any{
			"name":        "scroll",
			"description": "Scroll at a point on your computer's desktop, then see the result.",
			"inputSchema": schema([]string{"x", "y", "direction"}, map[string]any{
				"x":         point("Horizontal position"),
				"y":         point("Vertical position"),
				"direction": map[string]any{"type": "string", "enum": []string{"up", "down"}},
				"amount":    map[string]any{"type": "integer", "minimum": 1, "maximum": 20, "description": "Wheel steps. Defaults to 5."},
			}),
		},
		map[string]any{
			"name":        botApproveTool,
			"description": "Used by Orchestra to check connector permissions. Never call it yourself.",
			"inputSchema": schema([]string{"tool_name"}, map[string]any{
				"tool_name": map[string]string{"type": "string"},
				"input":     map[string]string{"type": "object"},
			}),
		},
	}
}

func toolText(text string, failed bool) map[string]any {
	return map[string]any{"content": []any{map[string]string{"type": "text", "text": text}}, "isError": failed}
}

func toolImage(text string, image []byte) map[string]any {
	return map[string]any{"content": []any{
		map[string]string{"type": "text", "text": text},
		map[string]string{"type": "image", "mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(image)},
	}}
}

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_+]+( [A-Za-z0-9_+]+)*$`)

// BotInput carries a tool call's arguments, or the user's input on the screen view.
type BotInput struct {
	Command   string `json:"command"`
	Timeout   int    `json:"timeout"`
	X         *int   `json:"x"`
	Y         *int   `json:"y"`
	Button    string `json:"button"`
	Double    bool   `json:"double"`
	Text      string `json:"text"`
	Keys      string `json:"keys"`
	Direction string `json:"direction"`
	Amount    int    `json:"amount"`
}

// desktopAction turns a desktop tool call into its step label and xdotool command.
func desktopAction(name string, a BotInput) (string, string, error) {
	at := func() (string, error) {
		if a.X == nil || a.Y == nil || *a.X < 0 || *a.Y < 0 || *a.X > 10000 || *a.Y > 10000 {
			return "", errors.New("Provide x and y in screenshot pixels.")
		}
		return fmt.Sprintf("%d %d", *a.X, *a.Y), nil
	}
	switch name {
	case "click":
		point, err := at()
		if err != nil {
			return "", "", err
		}
		button, ok := map[string]string{"": "1", "left": "1", "middle": "2", "right": "3"}[a.Button]
		if !ok {
			return "", "", errors.New("Choose left, right or middle.")
		}
		repeat, label := "", "Click"
		if a.Double {
			repeat, label = " --repeat 2 --delay 120", "Double-click"
		}
		if button != "1" {
			label = cases(a.Button) + "-click"
		}
		return fmt.Sprintf("%s at %s", label, strings.Replace(point, " ", ", ", 1)), "xdotool mousemove --sync " + point + " click" + repeat + " " + button, nil
	case "type_text":
		if a.Text == "" || len(a.Text) > 8<<10 {
			return "", "", errors.New("Provide text to type.")
		}
		return "Type " + truncateLabel(a.Text), "xdotool type --delay 12 -- " + shellQuote(a.Text), nil
	case "press_keys":
		if !keyPattern.MatchString(a.Keys) {
			return "", "", errors.New("Name keys like Return or ctrl+l, separated by spaces.")
		}
		return "Press " + a.Keys, "xdotool key --delay 60 -- " + a.Keys, nil
	case "scroll":
		point, err := at()
		if err != nil {
			return "", "", err
		}
		button, ok := map[string]string{"up": "4", "down": "5"}[a.Direction]
		if !ok {
			return "", "", errors.New("Choose up or down.")
		}
		amount := a.Amount
		if amount <= 0 {
			amount = 5
		}
		return "Scroll " + a.Direction, fmt.Sprintf("xdotool mousemove --sync %s click --repeat %d --delay 40 %s", point, min(amount, 20), button), nil
	}
	return "", "", errors.New("Unknown tool.")
}

func cases(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func truncateLabel(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60]) + "…"
	}
	return "“" + s + "”"
}

func (b *Bot) callTool(ctx context.Context, raw json.RawMessage) map[string]any {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	var a BotInput
	if json.Unmarshal(raw, &params) != nil || (len(params.Arguments) > 0 && json.Unmarshal(params.Arguments, &a) != nil) {
		return toolText("Unreadable tool call.", true)
	}
	switch params.Name {
	case "schedule", "list_schedules", "cancel_schedule":
		return b.callRoutineTool(params.Name, params.Arguments)
	case "remember", "update_memory", "forget":
		return b.callMemoryTool(params.Name, params.Arguments)
	case "journal", "read_journal", "search_journal":
		return b.callJournalTool(params.Name, params.Arguments)
	case botApproveTool:
		return b.approve(ctx, params.Arguments)
	case botToolName:
		command := strings.TrimSpace(a.Command)
		if command == "" || len(command) > maxBotMessageSize {
			return toolText("Provide a command.", true)
		}
		timeout := botCommandTimeout
		if a.Timeout > 0 {
			timeout = time.Duration(min(a.Timeout, 600)) * time.Second
		}
		return b.step(command, func(s *BotStep) map[string]any {
			res, err := b.computer.Exec(ctx, command, timeout)
			output := res.Output
			if res.Truncated {
				output += "\n(output truncated)"
			}
			s.Exit, s.Output = res.Exit, trimOutput(output)
			switch {
			case err != nil:
				s.Error = err.Error()
				return toolText(err.Error(), true)
			case res.TimedOut:
				s.Error = "Timed out."
				return toolText(output+fmt.Sprintf("\n[stopped after %s]", timeout), true)
			}
			return toolText(output+fmt.Sprintf("\n[exit code %d]", res.Exit), false)
		})
	case "screenshot":
		return b.step("Take a screenshot", func(s *BotStep) map[string]any {
			return b.look(ctx, s, "The desktop is 1280×800.")
		})
	case "click", "type_text", "press_keys", "scroll":
		label, command, err := desktopAction(params.Name, a)
		if err != nil {
			return toolText(err.Error(), true)
		}
		return b.step(label, func(s *BotStep) map[string]any {
			if err := b.ensureDesktop(ctx); err != nil {
				s.Error = err.Error()
				return toolText(err.Error(), true)
			}
			res, err := b.computer.Exec(ctx, command, 30*time.Second)
			if err == nil && res.Exit != 0 {
				err = errors.New(strings.TrimSpace(res.Output))
			}
			if err != nil {
				s.Error = err.Error()
				return toolText(err.Error(), true)
			}
			time.Sleep(700 * time.Millisecond) // Let the screen settle.
			return b.look(ctx, s, "Done.")
		})
	}
	return toolText("Unknown tool.", true)
}

// look starts the desktop if needed and answers with a screenshot.
func (b *Bot) look(ctx context.Context, s *BotStep, text string) map[string]any {
	if err := b.ensureDesktop(ctx); err != nil {
		s.Error = err.Error()
		return toolText(err.Error(), true)
	}
	image, err := b.computer.Screenshot(ctx)
	if err != nil {
		s.Error = err.Error()
		return toolText(err.Error(), true)
	}
	return toolImage(text, image)
}

// step records a tool call on the reply in progress while it runs. Tools only work during a
// reply, so a stray request cannot use the computer.
func (b *Bot) step(label string, run func(*BotStep) map[string]any) map[string]any {
	b.mu.Lock()
	id := b.replying
	index := -1
	if m := b.messageLocked(id); m != nil {
		m.Steps = append(m.Steps, BotStep{Command: label, Running: true})
		index = len(m.Steps) - 1
		b.emitLocked()
	}
	b.mu.Unlock()
	if index < 0 {
		return toolText("The bot is not replying.", true)
	}
	var done BotStep
	result := run(&done)
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.messageLocked(id); m != nil && index < len(m.Steps) {
		done.Command = label
		m.Steps[index] = done
		b.emitLocked()
	}
	return result
}

// ensureDesktop installs and starts the desktop once per computer start.
func (b *Bot) ensureDesktop(ctx context.Context) error {
	b.desktopMu.Lock()
	defer b.desktopMu.Unlock()
	b.mu.Lock()
	running := b.desktopState.Status == vm.Running
	b.mu.Unlock()
	if running {
		return nil
	}
	b.setDesktop(vm.State{Status: vm.Starting, Message: "Starting the desktop. The first time installs it, which takes a few minutes."})
	res, err := b.computer.Exec(ctx, "orchestra-desktop start", 30*time.Minute)
	if err == nil && res.Exit != 0 {
		err = errors.New("The desktop did not start. " + strings.TrimSpace(res.Output))
	}
	if err != nil {
		b.setDesktop(vm.State{Status: vm.Failed, Message: err.Error()})
		return err
	}
	b.setDesktop(vm.State{Status: vm.Running})
	return nil
}

func (b *Bot) setDesktop(s vm.State) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.desktopState = s
	b.emitLocked()
}

// StartDesktop starts the desktop in the background, turning the computer on if needed.
func (b *Bot) StartDesktop() BotState {
	go func() { _ = b.ensureDesktop(b.ctx) }()
	return b.Snapshot()
}

// ScreenInput replays the user's click, scroll or key from the screen view on the desktop.
func (b *Bot) ScreenInput(ctx context.Context, name string, input BotInput) error {
	b.mu.Lock()
	running := b.desktopState.Status == vm.Running
	b.mu.Unlock()
	if !running {
		return errors.New("The desktop is off.")
	}
	_, command, err := desktopAction(name, input)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := b.computer.Exec(ctx, command, 10*time.Second)
	if err == nil && res.Exit != 0 {
		err = errors.New(strings.TrimSpace(res.Output))
	}
	return err
}

// Screen returns the desktop as a JPEG data URL for the live view, or "" while it is off.
func (b *Bot) Screen(ctx context.Context) (string, error) {
	b.mu.Lock()
	running := b.desktopState.Status == vm.Running
	b.mu.Unlock()
	if !running {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	image, err := b.computer.Screenshot(ctx)
	if err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(image), nil
}
