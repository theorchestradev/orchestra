package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type botEvents struct {
	mu     sync.Mutex
	deltas []string
}

func (e *botEvents) emit(event string, data any) {
	if event == "bot-delta" {
		e.mu.Lock()
		e.deltas = append(e.deltas, data.(map[string]string)["delta"])
		e.mu.Unlock()
	}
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
	b.run = run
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
	b, _ := testBot(t, func(_ context.Context, _ string, args []string, _ string, out io.Writer) error {
		calls = append(calls, args)
		if slices.Contains(args, "--resume") {
			return fmt.Errorf("No conversation found with session ID: %s", args[len(args)-1])
		}
		io.WriteString(out, streamDelta("Fresh"))
		return nil
	})
	b.data.Conversation, b.data.Started = "lost", true
	if _, err := b.Send("Hi"); err != nil {
		t.Fatal(err)
	}
	s := waitReply(t, b)
	if len(calls) != 2 || s.Messages[1].Text != "Fresh" || b.data.Conversation == "lost" || !b.data.Started {
		t.Fatalf("calls = %q state = %+v data = %+v", calls, s, b.data)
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
	if _, err := b.Send("Again"); err == nil {
		t.Fatal("a second message must wait for the reply")
	}
	b.Stop()
	s := b.Snapshot()
	if s.Replying != "" || s.Messages[1].Text != "Partial" || s.Messages[1].Error != "" {
		t.Fatalf("state = %+v", s)
	}
}

func TestBotStateEncodesEmptyLists(t *testing.T) {
	b, _ := testBot(t, nil)
	data, _ := json.Marshal(b.Snapshot())
	if !strings.Contains(string(data), `"messages":[]`) {
		t.Fatalf("state = %s", data)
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
	if err != nil || info.Mode().Perm() != 0600 {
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
