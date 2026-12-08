package core

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestNextRoutineRun(t *testing.T) {
	now := time.Date(2026, 3, 4, 10, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		in   scheduleInput
		want time.Time
	}{
		{scheduleInput{Every: 5}, now.Add(5 * time.Minute)},
		{scheduleInput{Every: 60, After: 1}, now.Add(time.Minute)},
		{scheduleInput{At: "08:30", Every: 1440}, time.Date(2026, 3, 5, 8, 30, 0, 0, time.Local)},
		{scheduleInput{At: "18:00"}, time.Date(2026, 3, 4, 18, 0, 0, 0, time.Local)},
	} {
		if got, err := nextRoutineRun(now, tc.in); err != nil || !got.Equal(tc.want) {
			t.Errorf("%+v: got %v, %v; want %v", tc.in, got, err, tc.want)
		}
	}
	for _, in := range []scheduleInput{{}, {At: "8pm"}} {
		if _, err := nextRoutineRun(now, in); err == nil {
			t.Errorf("%+v: no error", in)
		}
	}
}

func TestBotRunsDueRoutines(t *testing.T) {
	var prompts []string
	reply := "Two new emails."
	b, _ := testBot(t, func(_ context.Context, _ string, _ []string, prompt string, out io.Writer) error {
		prompts = append(prompts, prompt)
		io.WriteString(out, streamDelta(reply))
		return nil
	})
	now := time.Now()
	if _, err := b.schedule(now, scheduleInput{Title: "Email check", Prompt: "Check my email.", Every: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.schedule(now, scheduleInput{Prompt: "Say hi.", After: 60}); err != nil {
		t.Fatal(err)
	}
	if b.runDueRoutine(now) {
		t.Fatal("ran a routine before it was due")
	}

	// A repeating routine runs once however many runs it missed, then waits a full interval.
	later := now.Add(30 * time.Minute)
	if !b.runDueRoutine(later) {
		t.Fatal("did not run the due routine")
	}
	s := waitReply(t, b)
	if len(s.Messages) != 1 || s.Messages[0].Role != "assistant" || s.Messages[0].Routine != "Email check" || s.Messages[0].Text != reply || !s.Unread {
		t.Fatalf("messages = %+v, unread %v", s.Messages, s.Unread)
	}
	if !strings.Contains(prompts[0], "[Scheduled task]") || !strings.Contains(prompts[0], "Check my email.") {
		t.Fatalf("prompt = %q", prompts[0])
	}
	if len(s.Routines) != 2 || s.Routines[0].Next != later.Add(5*time.Minute).UnixMilli() {
		t.Fatalf("routines = %+v", s.Routines)
	}
	if b.runDueRoutine(later) {
		t.Fatal("ran the routine again before its interval")
	}

	// A reply with nothing to report disappears, and a one-time routine runs once.
	reply = botSilent
	b.MarkRead()
	for range 2 { // The overdue email check first, then the one-time routine.
		if !b.runDueRoutine(now.Add(61 * time.Minute)) {
			t.Fatal("did not run the due routines")
		}
		s = waitReply(t, b)
	}
	if len(s.Messages) != 1 || s.Unread || len(s.Routines) != 1 {
		t.Fatalf("messages = %+v, unread %v, routines %+v", s.Messages, s.Unread, s.Routines)
	}

	// A paused bot waits; canceled routines never run.
	b.SetPaused(true)
	if b.runDueRoutine(now.Add(time.Hour * 24)) {
		t.Fatal("ran a routine while paused")
	}
	b.SetPaused(false)
	if _, err := b.CancelRoutine(s.Routines[0].ID); err != nil {
		t.Fatal(err)
	}
	if b.runDueRoutine(now.Add(time.Hour*24)) || len(prompts) != 3 {
		t.Fatalf("ran a canceled routine: %d prompts", len(prompts))
	}
}

func TestBotSchedulesThroughItsTools(t *testing.T) {
	b, _ := testBot(t, nil)
	if result := b.callRoutineTool("schedule", []byte(`{"title":"Hi","prompt":"Say hi.","every":5}`)); result["isError"] != true {
		t.Fatalf("scheduled outside a reply: %v", result)
	}
	if _, err := b.schedule(time.Now(), scheduleInput{Prompt: "x", Every: 0}); err == nil {
		t.Fatal("scheduled without a time")
	}
	for range maxBotRoutines {
		if _, err := b.schedule(time.Now(), scheduleInput{Prompt: "x", Every: 5}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.schedule(time.Now(), scheduleInput{Prompt: "x", Every: 5}); err == nil {
		t.Fatal("scheduled past the limit")
	}
	list := b.callRoutineTool("list_schedules", nil)
	text := list["content"].([]any)[0].(map[string]string)["text"]
	if strings.Count(text, "\n") != maxBotRoutines-1 {
		t.Fatalf("list = %q", text)
	}
}

func TestBotPausedRoutinesWait(t *testing.T) {
	b, _ := testBot(t, func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		io.WriteString(out, streamDelta("Done."))
		return nil
	})
	now := time.Now()
	r, err := b.schedule(now.Add(-time.Hour), scheduleInput{Title: "Check", Prompt: "Check.", Every: 25})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetRoutinePaused(r.ID, true); err != nil {
		t.Fatal(err)
	}
	if b.runDueRoutine(now) {
		t.Fatal("ran a paused routine")
	}
	// Turned back on, it waits for its next run on the same schedule.
	s, err := b.SetRoutinePaused(r.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	next := time.UnixMilli(s.Routines[0].Next)
	if s.Routines[0].Paused || !next.After(now) || next.After(now.Add(25*time.Minute)) {
		t.Fatalf("routine = %+v", s.Routines[0])
	}
	if b.runDueRoutine(now) {
		t.Fatal("made up a skipped run")
	}
}

func TestBotUpdateRoutine(t *testing.T) {
	b, _ := testBot(t, func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		io.WriteString(out, streamDelta("Done."))
		return nil
	})
	now := time.Now()
	r, err := b.schedule(now, scheduleInput{Title: "Check", Prompt: "Check mail.", Every: 1440})
	if err != nil {
		t.Fatal(err)
	}
	// A shorter interval brings the next run closer; the title falls back to the prompt.
	s, err := b.UpdateRoutine(r.ID, "  ", "  Check mail and calendar. ", 60)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Routines[0]
	if got.Title != "Check mail and calendar." || got.Prompt != "Check mail and calendar." || got.Every != 60 {
		t.Fatalf("routine = %+v", got)
	}
	if next := time.UnixMilli(got.Next); next.After(time.Now().Add(time.Hour)) || next.Before(now) {
		t.Fatalf("next = %v", next)
	}
	// A longer interval keeps the next run.
	s, err = b.UpdateRoutine(r.ID, "Check", "Check mail.", 120)
	if err != nil || s.Routines[0].Next != got.Next {
		t.Fatalf("routine = %+v, err = %v", s.Routines[0], err)
	}
	if _, err := b.UpdateRoutine(r.ID, "Check", " ", 60); err == nil {
		t.Fatal("accepted an empty prompt")
	}
	if _, err := b.UpdateRoutine(r.ID, "Check", "Check.", maxRoutineMinutes+1); err == nil {
		t.Fatal("accepted a long interval")
	}
	if _, err := b.UpdateRoutine("missing", "Check", "Check.", 60); err == nil {
		t.Fatal("updated a missing routine")
	}
}
