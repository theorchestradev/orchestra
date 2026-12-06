package core

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func todayJournal(t *testing.T, b *Bot) []BotJournalEntry {
	t.Helper()
	return loadJournal(b.journalDir(), time.Now().Format(botJournalDay))
}

func TestBotJournalTool(t *testing.T) {
	var result map[string]any
	var tool func() map[string]any
	b, _ := testBot(t, func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		result = tool()
		io.WriteString(out, streamDelta("Ok."))
		return nil
	})
	if !strings.Contains(b.systemPromptLocked(), "keeps a journal") {
		t.Fatal("the system prompt does not explain the journal")
	}
	tool = func() map[string]any {
		return b.callJournalTool([]byte(`{"text":"User chose the\n TAP flight to Lisbon on Jan 12."}`))
	}
	if _, err := b.Send("Book the TAP one"); err != nil {
		t.Fatal(err)
	}
	s := waitReply(t, b)
	if result["isError"] != false || s.Messages[1].Steps[0].Command != "Journal “User chose the TAP flight to Lisbon on Jan 12.”" {
		t.Fatalf("journal = %v, steps %+v", result, s.Messages[1].Steps)
	}
	entries := todayJournal(t, b)
	if len(entries) != 1 || entries[0].Title != "Note" || entries[0].Text != "User chose the TAP flight to Lisbon on Jan 12." || len(entries[0].Time) != 5 {
		t.Fatalf("entries = %+v", entries)
	}

	tool = func() map[string]any {
		return b.callJournalTool([]byte(`{"text":"` + strings.Repeat("x", maxBotJournalEntry+1) + `"}`))
	}
	if _, err := b.Send("Note a lot"); err != nil {
		t.Fatal(err)
	}
	waitReply(t, b)
	if result["isError"] != true || len(todayJournal(t, b)) != 1 {
		t.Fatalf("saved an entry that is too long: %v", result)
	}
	if b.callJournalTool([]byte(`{"text":"x"}`))["isError"] != true {
		t.Fatal("wrote to the journal outside a reply")
	}
}

func TestBotJournalRecordsRoutines(t *testing.T) {
	reply := "Two new emails.\n\n```openui\n<Card/>\n```\nOne is from the bank."
	b, _ := testBot(t, nil)
	b.engine = claudeEngine{run: func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		if reply != botSilent {
			b.callJournalTool([]byte(`{"text":"The bank raised the card limit."}`))
		}
		io.WriteString(out, streamDelta(reply))
		return nil
	}}
	now := time.Now()
	if _, err := b.schedule(now, scheduleInput{Title: "Email check", Prompt: "Check my email.", Every: 5}); err != nil {
		t.Fatal(err)
	}
	if !b.runDueRoutine(now.Add(10 * time.Minute)) {
		t.Fatal("did not run the routine")
	}
	waitReply(t, b)
	reply = botSilent
	if !b.runDueRoutine(now.Add(20 * time.Minute)) {
		t.Fatal("did not run the routine again")
	}
	if s := waitReply(t, b); len(s.Messages) != 1 {
		t.Fatalf("the silent run shows in the chat: %+v", s.Messages)
	}
	entries := todayJournal(t, b)
	want := []BotJournalEntry{
		{Title: "Note during “Email check”", Text: "The bank raised the card limit."},
		{Title: "Scheduled task “Email check”", Text: "Two new emails. One is from the bank."},
		{Title: "Scheduled task “Email check”", Text: "Nothing to report."},
	}
	if len(entries) != len(want) {
		t.Fatalf("entries = %+v", entries)
	}
	for i, w := range want {
		if entries[i].Title != w.Title || entries[i].Text != w.Text {
			t.Fatalf("entry %d = %+v, want %+v", i, entries[i], w)
		}
	}
}

func TestBotJournalFiles(t *testing.T) {
	dir := t.TempDir()
	day := "2026-03-04"
	hand := "# March 4\n\nIntro.\n\n## 09:00 · Scheduled task “Email check”\nTwo new\nemails.\n\n## 14:32 · Note\nHas a dentist appointment.\n"
	if err := os.WriteFile(filepath.Join(dir, day+".md"), []byte(hand), 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 3, 4, 18, 5, 0, 0, time.Local)
	if err := appendJournal(dir, at, "Note", journalText(strings.Repeat("é", maxBotJournalEntry+10))); err != nil {
		t.Fatal(err)
	}
	entries := loadJournal(dir, day)
	if len(entries) != 3 || entries[0].Time != "09:00" || entries[0].Text != "Two new emails." || entries[1].Title != "Note" || entries[2].Time != "18:05" {
		t.Fatalf("entries = %+v", entries)
	}
	if text := entries[2].Text; !strings.HasSuffix(text, "…") || len([]rune(text)) != maxBotJournalEntry {
		t.Fatalf("long entry = %d characters", len([]rune(text)))
	}

	// Days past the limit go; recent days and other files stay.
	for _, name := range []string{"2025-11-01.md", "notes.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("## 10:00 · Note\nOld.\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pruneJournal(dir, at)
	for name, kept := range map[string]bool{"2025-11-01.md": false, "notes.md": true, day + ".md": true} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != kept {
			t.Errorf("%s kept = %v, want %v", name, err == nil, kept)
		}
	}
}
