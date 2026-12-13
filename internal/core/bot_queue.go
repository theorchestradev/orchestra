package core

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Messages the user writes while the bot replies wait in a queue, saved with the
// conversation. Each finished reply sends the next one, so they go one turn at a time.
// Stopping a reply or pausing the bot keeps the queue; resuming sends its first message.

const maxBotQueued = 20

type BotQueued struct {
	ID        string   `json:"id"`
	Text      string   `json:"text"`
	CreatedAt int64    `json:"createdAt"` // Unix milliseconds.
	Images    []string `json:"images,omitempty"`
}

// botMessageText checks a message's text, which may be empty when it has images.
func botMessageText(text string, images bool) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" && !images {
		return "", errors.New("Write a message first.")
	}
	if len(text) > maxBotMessageSize || !utf8.ValidString(text) {
		return "", errors.New("This message is too long.")
	}
	return text, nil
}

func (b *Bot) queueLocked(text string, images []string) (BotState, error) {
	if len(b.data.Queue) >= maxBotQueued {
		return BotState{}, errors.New("The queue is full. Wait for a reply or remove a message.")
	}
	b.data.Queue = append(b.data.Queue, BotQueued{ID: uuid.NewString(), Text: text, CreatedAt: time.Now().UnixMilli(), Images: images})
	state, err := b.changedLocked()
	if err != nil {
		b.data.Queue = b.data.Queue[:len(b.data.Queue)-1]
	}
	return state, err
}

// nextQueuedLocked starts a reply to the first queued message when the bot is free.
func (b *Bot) nextQueuedLocked() {
	if len(b.data.Queue) == 0 || b.data.Paused || b.replying != "" || b.ctx.Err() != nil {
		return
	}
	next := b.data.Queue[0]
	b.data.Queue = slices.Delete(b.data.Queue, 0, 1)
	if _, err := b.startUserLocked(next.Text, next.Images); err != nil {
		b.data.Queue = slices.Insert(b.data.Queue, 0, next)
	}
}

// UpdateQueued changes the text of a queued message.
func (b *Bot) UpdateQueued(id, text string) (BotState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	i := slices.IndexFunc(b.data.Queue, func(q BotQueued) bool { return q.ID == id })
	if i < 0 {
		return BotState{}, errors.New("This message was already sent.")
	}
	text, err := botMessageText(text, len(b.data.Queue[i].Images) > 0)
	if err != nil {
		return BotState{}, err
	}
	previous := b.data.Queue[i].Text
	b.data.Queue[i].Text = text
	state, err := b.changedLocked()
	if err != nil {
		b.data.Queue[i].Text = previous
	}
	return state, err
}

// RemoveQueued drops one queued message, or all of them when id is "".
func (b *Bot) RemoveQueued(id string) (BotState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	previous := b.data.Queue
	if id == "" {
		b.data.Queue = nil
	} else {
		b.data.Queue = slices.DeleteFunc(slices.Clone(previous), func(q BotQueued) bool { return q.ID == id })
	}
	state, err := b.changedLocked()
	if err != nil {
		b.data.Queue = previous
		return state, err
	}
	for _, q := range previous {
		if !slices.ContainsFunc(b.data.Queue, func(kept BotQueued) bool { return kept.ID == q.ID }) {
			b.removeAttachments(q.Images, nil)
		}
	}
	return state, err
}

// SendNow stops the reply in progress and sends text with images, or the queued message id,
// right away. The rest of the queue keeps waiting.
func (b *Bot) SendNow(id, text string, images ...string) (BotState, error) {
	if id == "" {
		var err error
		if text, err = botMessageText(text, len(images) > 0); err != nil {
			return BotState{}, err
		}
		if images, err = b.keepImages(images); err != nil {
			return BotState{}, err
		}
	}
	// A reply that ends on its own as it is stopped may start the next queued message or a
	// routine, so stop again until the bot is free. Each pass takes a message off the queue.
	for {
		b.Stop()
		b.mu.Lock()
		if b.replying == "" {
			break
		}
		b.mu.Unlock()
	}
	defer b.mu.Unlock()
	if b.data.Paused {
		b.removeAttachments(images, nil)
		return BotState{}, errors.New("The bot is paused. Resume it to send messages.")
	}
	i := -1
	var queued BotQueued
	if id != "" {
		if i = slices.IndexFunc(b.data.Queue, func(q BotQueued) bool { return q.ID == id }); i < 0 {
			return BotState{}, errors.New("This message was already sent.")
		}
		queued, text, images = b.data.Queue[i], b.data.Queue[i].Text, b.data.Queue[i].Images
		b.data.Queue = slices.Delete(b.data.Queue, i, i+1)
	}
	state, err := b.startUserLocked(text, images)
	if err != nil && i >= 0 {
		b.data.Queue = slices.Insert(b.data.Queue, i, queued)
	} else if err != nil {
		b.removeAttachments(images, nil)
	}
	return state, err
}
