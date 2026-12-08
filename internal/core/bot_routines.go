package core

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Routines let the bot write to the user on its own: the bot schedules a task with its
// tools, and Orchestra starts a reply for it when it is due. Routines run only while
// Orchestra is open; one missed while it was closed runs once when it opens.

const (
	maxBotRoutines    = 20
	maxRoutineMinutes = 7 * 24 * 60
	botRoutineTick    = 15 * time.Second
	// botSilent is how a routine reply says there is nothing worth telling the user.
	botSilent = "[silent]"
)

// BotRoutine is a task the bot does on a schedule.
type BotRoutine struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Prompt string `json:"prompt"`           // What the bot does when the routine is due.
	Every  int    `json:"every,omitempty"`  // Minutes between runs; 0 runs once.
	Next   int64  `json:"next"`             // Unix milliseconds of the next run.
	Paused bool   `json:"paused,omitempty"` // The user turned it off; it keeps its schedule.
}

const botRoutinesPrompt = "You can write to the user later on your own. When the user asks for a reminder, a check, a summary or anything else at a later time or repeatedly, use the schedule tool instead of asking them to come back; list_schedules and cancel_schedule manage what you scheduled. When a scheduled task runs, its message starts with [Scheduled task]: the user did not just write it."

// runRoutines starts due routines until the bot closes.
func (b *Bot) runRoutines(ctx context.Context) {
	ticker := time.NewTicker(botRoutineTick)
	defer ticker.Stop()
	for {
		b.runDueRoutine(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// runDueRoutine starts the earliest due routine when the bot is free. A routine that comes
// due while the bot is paused or replying waits; a repeating one runs once however many
// runs it missed.
func (b *Bot) runDueRoutine(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.data.Paused || b.replying != "" || b.ctx.Err() != nil {
		return false
	}
	due := -1
	for i, r := range b.data.Routines {
		if !r.Paused && r.Next <= now.UnixMilli() && (due < 0 || r.Next < b.data.Routines[due].Next) {
			due = i
		}
	}
	if due < 0 {
		return false
	}
	r := b.data.Routines[due]
	if r.Every > 0 {
		b.data.Routines[due].Next = now.Add(time.Duration(r.Every) * time.Minute).UnixMilli()
	} else {
		b.data.Routines = slices.Delete(b.data.Routines, due, due+1)
	}
	prompt := "[Scheduled task] " + now.Format("Monday, January 2, 2006, 15:04 MST") + ". " +
		"You scheduled this earlier for the user: " + r.Prompt + "\n\n" +
		"Do it now. If there is nothing worth telling the user this time, reply with exactly " + botSilent + " and nothing else."
	if _, err := b.startLocked("", prompt, r.Title); err != nil {
		_, _ = b.changedLocked()
	}
	return true
}

// scheduleInput is the schedule tool's arguments.
type scheduleInput struct {
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Every  int    `json:"every"`
	After  int    `json:"after"`
	At     string `json:"at"`
	ID     string `json:"id"`
}

// nextRoutineRun is when a new routine first runs: at a local time of day, after some
// minutes, or one interval from now.
func nextRoutineRun(now time.Time, in scheduleInput) (time.Time, error) {
	switch {
	case in.At != "":
		at, err := time.ParseInLocation("15:04", strings.TrimSpace(in.At), now.Location())
		if err != nil {
			return time.Time{}, errors.New("Give at as a 24-hour local time, such as 08:30.")
		}
		next := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		return next, nil
	case in.After > 0:
		return now.Add(time.Duration(in.After) * time.Minute), nil
	case in.Every > 0:
		return now.Add(time.Duration(in.Every) * time.Minute), nil
	}
	return time.Time{}, errors.New("Give every, after or at.")
}

func (b *Bot) schedule(now time.Time, in scheduleInput) (BotRoutine, error) {
	in.Title, in.Prompt = strings.TrimSpace(in.Title), strings.TrimSpace(in.Prompt)
	switch {
	case in.Prompt == "" || len(in.Prompt) > maxBotMessageSize:
		return BotRoutine{}, errors.New("Describe the task in prompt.")
	case in.Every < 0 || in.Every > maxRoutineMinutes || in.After < 0 || in.After > maxRoutineMinutes:
		return BotRoutine{}, fmt.Errorf("Use from 1 to %d minutes.", maxRoutineMinutes)
	}
	next, err := nextRoutineRun(now, in)
	if err != nil {
		return BotRoutine{}, err
	}
	if in.Title == "" {
		in.Title = in.Prompt
	}
	r := BotRoutine{ID: uuid.NewString()[:8], Title: strings.Trim(truncateLabel(in.Title), "“”"), Prompt: in.Prompt, Every: in.Every, Next: next.UnixMilli()}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.data.Routines) >= maxBotRoutines {
		return BotRoutine{}, errors.New("You have too many scheduled tasks. Cancel one first.")
	}
	b.data.Routines = append(b.data.Routines, r)
	if _, err := b.changedLocked(); err != nil {
		return BotRoutine{}, err
	}
	return r, nil
}

// SetRoutinePaused turns a scheduled task off or back on. A repeating task turned back on
// waits for its next run instead of making up the ones it skipped.
func (b *Bot) SetRoutinePaused(id string, paused bool) (BotState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.data.Routines, func(r BotRoutine) bool { return r.ID == id })
	if i < 0 {
		return BotState{}, errors.New("This scheduled task no longer exists.")
	}
	r := &b.data.Routines[i]
	r.Paused = paused
	if now := time.Now(); !paused && r.Every > 0 && r.Next < now.UnixMilli() {
		every := time.Duration(r.Every) * time.Minute
		missed := now.Sub(time.UnixMilli(r.Next))/every + 1
		r.Next = time.UnixMilli(r.Next).Add(missed * every).UnixMilli()
	}
	return b.changedLocked()
}

// UpdateRoutine changes a scheduled task's title, prompt and interval for the user. A new
// interval keeps the next run unless that is further away than one new interval from now; a
// task that runs once keeps its time.
func (b *Bot) UpdateRoutine(id, title, prompt string, every int) (BotState, error) {
	title, prompt = strings.TrimSpace(title), strings.TrimSpace(prompt)
	switch {
	case prompt == "" || len(prompt) > maxBotMessageSize:
		return BotState{}, errors.New("Describe what the task does.")
	case every < 0 || every > maxRoutineMinutes:
		return BotState{}, fmt.Errorf("Repeat from every 1 to %d minutes.", maxRoutineMinutes)
	}
	if title == "" {
		title = prompt
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.data.Routines, func(r BotRoutine) bool { return r.ID == id })
	if i < 0 {
		return BotState{}, errors.New("This scheduled task no longer exists.")
	}
	r := &b.data.Routines[i]
	if every > 0 && every != r.Every {
		r.Next = min(r.Next, time.Now().Add(time.Duration(every)*time.Minute).UnixMilli())
	}
	r.Title, r.Prompt, r.Every = strings.Trim(truncateLabel(title), "“”"), prompt, every
	return b.changedLocked()
}

// CancelRoutine removes a scheduled task, for the user or the bot.
func (b *Bot) CancelRoutine(id string) (BotState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.data.Routines, func(r BotRoutine) bool { return r.ID == id })
	if i < 0 {
		return BotState{}, errors.New("This scheduled task no longer exists.")
	}
	b.data.Routines = slices.Delete(b.data.Routines, i, i+1)
	return b.changedLocked()
}

func describeRoutine(r BotRoutine) string {
	when := time.UnixMilli(r.Next).Format("Mon Jan 2 15:04")
	if r.Paused {
		when += " (turned off by the user)"
	}
	if r.Every > 0 {
		return fmt.Sprintf("%s: %q every %d minutes, next %s. Task: %s", r.ID, r.Title, r.Every, when, r.Prompt)
	}
	return fmt.Sprintf("%s: %q once at %s. Task: %s", r.ID, r.Title, when, r.Prompt)
}

// callRoutineTool answers the bot's schedule, list_schedules and cancel_schedule tools.
func (b *Bot) callRoutineTool(name string, raw json.RawMessage) map[string]any {
	var in scheduleInput
	if len(raw) > 0 && json.Unmarshal(raw, &in) != nil {
		return toolText("Unreadable tool call.", true)
	}
	switch name {
	case "schedule":
		return b.step("Schedule: "+cmp.Or(strings.TrimSpace(in.Title), strings.TrimSpace(in.Prompt)), func(s *BotStep) map[string]any {
			r, err := b.schedule(time.Now(), in)
			if err != nil {
				s.Error = err.Error()
				return toolText(err.Error(), true)
			}
			return toolText("Scheduled "+describeRoutine(r), false)
		})
	case "list_schedules":
		b.mu.Lock()
		routines := slices.Clone(b.data.Routines)
		b.mu.Unlock()
		if len(routines) == 0 {
			return toolText("Nothing is scheduled.", false)
		}
		lines := make([]string, len(routines))
		for i, r := range routines {
			lines[i] = describeRoutine(r)
		}
		return toolText(strings.Join(lines, "\n"), false)
	case "cancel_schedule":
		return b.step("Cancel scheduled task", func(s *BotStep) map[string]any {
			if _, err := b.CancelRoutine(strings.TrimSpace(in.ID)); err != nil {
				s.Error = err.Error()
				return toolText(err.Error(), true)
			}
			return toolText("Canceled.", false)
		})
	}
	return toolText("Unknown tool.", true)
}

func routineToolList() []any {
	minutes := func(what string) map[string]any {
		return map[string]any{"type": "integer", "minimum": 1, "maximum": maxRoutineMinutes, "description": what}
	}
	return []any{
		map[string]any{
			"name":        "schedule",
			"description": "Schedule a task you will do later on your own, once or repeatedly, such as a reminder or a check you report on. When it is due, Orchestra sends you its prompt and your reply appears in the chat. Give every for a repeating task, and after or at for when it first runs.",
			"inputSchema": schema([]string{"title", "prompt"}, map[string]any{
				"title":  map[string]string{"type": "string", "description": "A short name the user sees, such as \"Email check\"."},
				"prompt": map[string]string{"type": "string", "description": "What to do when it runs, written so you understand it without this conversation."},
				"every":  minutes("Minutes between runs, such as 60 for hourly or 1440 for daily. Leave out to run once."),
				"after":  minutes("Minutes from now until the first run. Defaults to every."),
				"at":     map[string]string{"type": "string", "description": "A 24-hour local time of day for the first run, such as 08:30. With every 1440, it runs daily at that time."},
			}),
		},
		map[string]any{
			"name":        "list_schedules",
			"description": "List the tasks you scheduled, with their ids.",
			"inputSchema": schema([]string{}, map[string]any{}),
		},
		map[string]any{
			"name":        "cancel_schedule",
			"description": "Cancel a task you scheduled.",
			"inputSchema": schema([]string{"id"}, map[string]any{"id": map[string]string{"type": "string"}}),
		},
	}
}
