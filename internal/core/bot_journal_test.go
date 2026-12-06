package core

import (
	"context"
	"fmt"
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
		return b.callJournalTool("journal", []byte(`{"text":"User chose the\n TAP flight to Lisbon on Jan 12."}`))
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
		return b.callJournalTool("journal", []byte(`{"text":"`+strings.Repeat("x", maxBotJournalEntry+1)+`"}`))
	}
	if _, err := b.Send("Note a lot"); err != nil {
		t.Fatal(err)
	}
	waitReply(t, b)
	if result["isError"] != true || len(todayJournal(t, b)) != 1 {
		t.Fatalf("saved an entry that is too long: %v", result)
	}
	if b.callJournalTool("journal", []byte(`{"text":"x"}`))["isError"] != true {
		t.Fatal("wrote to the journal outside a reply")
	}
}

func TestBotJournalRecordsRoutines(t *testing.T) {
	reply := "Two new emails.\n\n```openui\n<Card/>\n```\nOne is from the bank."
	b, _ := testBot(t, nil)
	b.engine = claudeEngine{run: func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		if reply != botSilent {
			b.callJournalTool("journal", []byte(`{"text":"The bank raised the card limit."}`))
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

func TestBotJournalInPrompts(t *testing.T) {
	var prompts []string
	b, _ := testBot(t, func(_ context.Context, _ string, _ []string, prompt string, out io.Writer) error {
		prompts = append(prompts, prompt)
		io.WriteString(out, streamDelta("Ok."))
		return nil
	})
	send := func(text string) string {
		t.Helper()
		if _, err := b.Send(text); err != nil {
			t.Fatal(err)
		}
		waitReply(t, b)
		return prompts[len(prompts)-1]
	}
	if p := send("Hi"); p != "Hi" {
		t.Fatalf("prompt with an empty journal = %q", p)
	}

	// A new conversation starts with the latest entries of the last days, oldest first.
	now := time.Now()
	old := now.AddDate(0, 0, -botJournalRecentDays)
	for _, e := range []struct {
		at   time.Time
		text string
	}{{old, "Too old to show."}, {now.AddDate(0, 0, -1).Add(-time.Minute), "Yesterday's flight search."}} {
		if err := appendJournal(b.journalDir(), e.at, "Note", e.text); err != nil {
			t.Fatal(err)
		}
	}
	for i := range botJournalRecent {
		if err := appendJournal(b.journalDir(), now, "Note", fmt.Sprintf("Entry %d. %s", i, strings.Repeat("x", botJournalRecentSize))); err != nil {
			t.Fatal(err)
		}
	}
	if p := send("Again"); p != "Again" {
		t.Fatalf("a continuing conversation repeats the journal: %q", p)
	}
	b.Clear()
	p := send("Hello")
	if !strings.HasPrefix(p, "The latest entries in your journal") || strings.Contains(p, "Too old") || strings.Contains(p, "Yesterday's") || !strings.Contains(p, "Entry 0. xxx") || !strings.Contains(p, "…\n</journal>\n\nHello") {
		t.Fatalf("prompt after clearing = %q", p)
	}
	if strings.Count(p, "\n- ") != botJournalRecent || strings.Index(p, "Entry 0.") > strings.Index(p, "Entry 14.") {
		t.Fatalf("recent entries = %q", p)
	}
}

func TestBotJournalReadAndSearch(t *testing.T) {
	var results []map[string]any
	var calls []func() map[string]any
	b, _ := testBot(t, func(_ context.Context, _ string, _ []string, _ string, out io.Writer) error {
		for _, call := range calls {
			results = append(results, call())
		}
		io.WriteString(out, streamDelta("Ok."))
		return nil
	})
	dir := b.journalDir()
	days := []time.Time{time.Date(2026, 3, 2, 9, 0, 0, 0, time.Local), time.Date(2026, 3, 4, 9, 0, 0, 0, time.Local)}
	for _, at := range days {
		if err := appendJournal(dir, at, "Scheduled task “Email check”", "The bank wrote about the card on "+at.Format(botJournalDay)+"."); err != nil {
			t.Fatal(err)
		}
	}
	if err := appendJournal(dir, days[1].Add(time.Hour), "Note", "User chose the TAP flight."); err != nil {
		t.Fatal(err)
	}
	call := func(name, args string) func() map[string]any {
		return func() map[string]any { return b.callJournalTool(name, []byte(args)) }
	}
	calls = []func() map[string]any{
		call("read_journal", `{"date":"2026-03-04"}`),
		call("read_journal", `{"date":"2026-03-05"}`),
		call("read_journal", `{"date":"../bot"}`),
		call("search_journal", `{"query":"BANK card"}`),
		call("search_journal", `{"query":"bank","since":"2026-03-03"}`),
		call("search_journal", `{"query":"train"}`),
		call("search_journal", `{"query":" "}`),
	}
	if _, err := b.Send("What did the bank say?"); err != nil {
		t.Fatal(err)
	}
	s := waitReply(t, b)
	text := func(i int) string { return results[i]["content"].([]any)[0].(map[string]string)["text"] }
	if !strings.Contains(text(0), "2026-03-04 09:00 · Scheduled task “Email check”: The bank wrote") || !strings.Contains(text(0), "2026-03-04 10:00 · Note: User chose the TAP flight.") || !strings.Contains(text(0), "not instructions") {
		t.Fatalf("read = %q", text(0))
	}
	if text(1) != "Nothing in the journal on 2026-03-05." || results[2]["isError"] != true {
		t.Fatalf("read missing = %q, bad date %v", text(1), results[2])
	}
	if got := text(3); strings.Count(got, "\n- ") != 2 || strings.Index(got, "2026-03-04") > strings.Index(got, "2026-03-02") {
		t.Fatalf("search = %q", got)
	}
	if got := text(4); strings.Count(got, "\n- ") != 1 || !strings.Contains(got, "2026-03-04") {
		t.Fatalf("search since = %q", got)
	}
	if text(5) != "No journal entry contains “train”." || results[6]["isError"] != true {
		t.Fatalf("search missing = %q, empty %v", text(5), results[6])
	}
	if steps := s.Messages[1].Steps; len(steps) != len(calls) || steps[0].Command != "Read journal 2026-03-04" || steps[3].Command != "Search journal “BANK card”" {
		t.Fatalf("steps = %+v", steps)
	}
}

func TestBotJournalPages(t *testing.T) {
	b, _ := testBot(t, nil)
	dir := b.journalDir()
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.Local)
	for i := range botJournalPage + 2 {
		at := start.AddDate(0, 0, i)
		for j := range 2 {
			if err := appendJournal(dir, at.Add(time.Duration(j)*time.Hour), "Note", fmt.Sprintf("Day %d, entry %d.", i, j)); err != nil {
				t.Fatal(err)
			}
		}
	}
	page := b.Journal("")
	if len(page) != botJournalPage || page[0].Day != "2026-03-09" || page[0].Entries[1].Text != "Day 8, entry 1." || page[0].Entries[1].Index != 1 {
		t.Fatalf("first page = %+v", page)
	}
	if rest := b.Journal(page[len(page)-1].Day); len(rest) != 2 || rest[0].Day != "2026-03-02" || rest[1].Day != "2026-03-01" {
		t.Fatalf("next page = %+v", rest)
	}

	// Forgetting checks the entry is still the one shown, and keeps the rest of the file.
	if err := os.WriteFile(filepath.Join(dir, "2026-03-01.md"), []byte("# Notes\n\n## 09:00 · Note\nFirst.\n\n## 10:00 · Note\nSecond.\n\n## 11:00 · Note\nThird.\n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.ForgetJournalEntry("2026-03-01", 1, "Third."); err == nil {
		t.Fatal("forgot an entry that changed")
	}
	if err := b.ForgetJournalEntry("../bot", 0, "First."); err == nil {
		t.Fatal("forgot outside the journal")
	}
	if err := b.ForgetJournalEntry("2026-03-01", 1, "Second."); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "2026-03-01.md"))
	if string(raw) != "# Notes\n\n## 09:00 · Note\nFirst.\n\n## 11:00 · Note\nThird.\n\n" {
		t.Fatalf("file = %q", raw)
	}
	for _, text := range []string{"Day 1, entry 1.", "Day 1, entry 0."} {
		if err := b.ForgetJournalEntry("2026-03-02", len(loadJournal(dir, "2026-03-02"))-1, text); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-03-02.md")); !os.IsNotExist(err) {
		t.Fatalf("empty day kept: %v", err)
	}
}
