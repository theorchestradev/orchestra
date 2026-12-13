package core

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// gatedBot replies with the prompt's last line once release receives, so tests decide
// when each reply ends.
func gatedBot(t *testing.T) (*Bot, chan struct{}) {
	t.Helper()
	release := make(chan struct{}, 10)
	b, _ := testBot(t, func(ctx context.Context, _ string, _ []string, prompt string, out io.Writer) error {
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		lines := strings.Split(strings.TrimSpace(prompt), "\n")
		io.WriteString(out, streamDelta("re: "+lines[len(lines)-1]))
		return nil
	})
	return b, release
}

func waitFor(t *testing.T, b *Bot, ok func(BotState) bool) BotState {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if s := b.Snapshot(); ok(s) {
			return s
		}
	}
	t.Fatalf("state never matched: %+v", b.Snapshot())
	return BotState{}
}

func userTexts(s BotState) []string {
	var texts []string
	for _, m := range s.Messages {
		if m.Role == "user" {
			texts = append(texts, m.Text)
		}
	}
	return texts
}

func TestBotQueueSendsOneMessagePerReply(t *testing.T) {
	b, release := gatedBot(t)
	if _, err := b.Send("one"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"two", "three"} {
		if _, err := b.Send(text); err != nil {
			t.Fatal(err)
		}
	}
	if s := b.Snapshot(); len(s.Queue) != 2 || s.Queue[0].Text != "two" || len(userTexts(s)) != 1 {
		t.Fatalf("queued state = %+v", s)
	}
	release <- struct{}{}
	s := waitFor(t, b, func(s BotState) bool { return len(userTexts(s)) == 2 })
	if len(s.Queue) != 1 || s.Replying == "" || userTexts(s)[1] != "two" {
		t.Fatalf("after first reply = %+v", s)
	}
	release <- struct{}{}
	release <- struct{}{}
	s = waitFor(t, b, func(s BotState) bool { return len(userTexts(s)) == 3 && s.Replying == "" })
	if len(s.Queue) != 0 || strings.Join(userTexts(s), ",") != "one,two,three" {
		t.Fatalf("final = %+v", s)
	}
}

func TestBotQueueEditRemoveAndPersist(t *testing.T) {
	b, release := gatedBot(t)
	b.Send("one")
	b.Send("two")
	s, _ := b.Send("three")
	if _, err := b.UpdateQueued(s.Queue[0].ID, "  second  "); err != nil {
		t.Fatal(err)
	}
	if _, err := b.UpdateQueued("missing", "x"); err == nil {
		t.Fatal("editing a sent message must fail")
	}
	if _, err := b.UpdateQueued(s.Queue[0].ID, " "); err == nil {
		t.Fatal("an empty edit must fail")
	}
	s, err := b.RemoveQueued(s.Queue[1].ID)
	if err != nil || len(s.Queue) != 1 || s.Queue[0].Text != "second" {
		t.Fatalf("after remove = %+v %v", s.Queue, err)
	}
	reopened, err := OpenBot(t.Context(), b.path, nil)
	if err != nil || len(reopened.Snapshot().Queue) != 1 {
		t.Fatalf("reopened queue = %+v %v", reopened.Snapshot().Queue, err)
	}
	if s, err := b.RemoveQueued(""); err != nil || len(s.Queue) != 0 {
		t.Fatalf("clear = %+v %v", s.Queue, err)
	}
	release <- struct{}{}
	if s := waitReply(t, b); len(userTexts(s)) != 1 {
		t.Fatalf("a cleared queue must send nothing: %+v", s)
	}
}

func TestBotSendNowStopsTheReply(t *testing.T) {
	b, release := gatedBot(t)
	b.Send("one")
	b.Send("two")
	s, _ := b.Send("three")
	s, err := b.SendNow(s.Queue[1].ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(userTexts(s), ",") != "one,three" || len(s.Queue) != 1 || s.Queue[0].Text != "two" || s.Replying == "" {
		t.Fatalf("after send now = %+v", s)
	}
	if s.Messages[1].Error != "Stopped." {
		t.Fatalf("the interrupted reply = %+v", s.Messages[1])
	}
	s, err = b.SendNow("", "steer")
	if err != nil || strings.Join(userTexts(s), ",") != "one,three,steer" || len(s.Queue) != 1 {
		t.Fatalf("steer = %+v %v", s, err)
	}
	if _, err := b.SendNow("", "  "); err == nil {
		t.Fatal("an empty message must fail")
	}
	// The remaining queued message follows the steered reply.
	release <- struct{}{}
	release <- struct{}{}
	s = waitFor(t, b, func(s BotState) bool { return len(s.Queue) == 0 && s.Replying == "" })
	if strings.Join(userTexts(s), ",") != "one,three,steer,two" {
		t.Fatalf("final = %v", userTexts(s))
	}
}

func TestBotPauseHoldsTheQueueAndResumeSendsIt(t *testing.T) {
	b, release := gatedBot(t)
	b.Send("one")
	b.Send("two")
	if s, err := b.SetPaused(true); err != nil || len(s.Queue) != 1 || s.Replying != "" {
		t.Fatalf("paused = %+v %v", s, err)
	}
	if _, err := b.SendNow("", "x"); err == nil {
		t.Fatal("a paused bot must refuse Send Now")
	}
	s, err := b.SetPaused(false)
	if err != nil || len(s.Queue) != 0 || s.Replying == "" || userTexts(s)[1] != "two" {
		t.Fatalf("resumed = %+v %v", s, err)
	}
	release <- struct{}{}
	waitReply(t, b)
}

func TestBotQueueIsBounded(t *testing.T) {
	b, release := gatedBot(t)
	defer func() { release <- struct{}{} }()
	b.Send("first")
	for i := range maxBotQueued {
		if _, err := b.Send("more"); err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
	}
	if _, err := b.Send("too many"); err == nil {
		t.Fatal("a full queue must refuse more")
	}
	if s, _ := b.Clear(); len(s.Queue) != 0 {
		t.Fatalf("clear must drop the queue: %+v", s.Queue)
	}
}

// Send Now must win even when the reply ends on its own and starts the next message.
func TestBotSendNowRacesAFinishingReply(t *testing.T) {
	b, release := gatedBot(t)
	b.Send("one")
	b.Send("two")
	var wg sync.WaitGroup
	wg.Go(func() { release <- struct{}{} })
	s, err := b.SendNow("", "now")
	wg.Wait()
	if err != nil || s.Replying == "" || userTexts(s)[len(userTexts(s))-1] != "now" {
		t.Fatalf("send now = %+v %v", s, err)
	}
	release <- struct{}{}
	release <- struct{}{}
	waitFor(t, b, func(s BotState) bool { return s.Replying == "" && len(s.Queue) == 0 })
}
