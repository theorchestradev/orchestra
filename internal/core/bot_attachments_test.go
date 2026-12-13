package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A 1×1 PNG.
var testPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func TestBotSendsAttachedImagesToClaude(t *testing.T) {
	var args []string
	var input string
	b, _ := testBot(t, func(_ context.Context, _ string, a []string, prompt string, out io.Writer) error {
		args, input = a, prompt
		io.WriteString(out, streamDelta("A dot"))
		return nil
	})
	original := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(original, testPNG, 0600); err != nil {
		t.Fatal(err)
	}
	pasted, err := b.SaveImage(testPNG)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.SendWithImages("", []string{original, pasted}); err != nil {
		t.Fatal(err)
	}
	state := waitReply(t, b)
	images := state.Messages[0].Images
	if len(images) != 2 || images[1] != pasted || filepath.Dir(images[0]) != b.attachmentFolder() {
		t.Fatalf("images = %q", images)
	}
	if i := slices.Index(args, "--input-format"); i < 0 || args[i+1] != "stream-json" {
		t.Fatalf("args = %q", args)
	}
	var message struct {
		Type    string
		Message struct {
			Content []struct {
				Type   string
				Text   string
				Source struct {
					MediaType string `json:"media_type"`
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(input), &message); err != nil || message.Type != "user" || len(message.Message.Content) != 3 ||
		message.Message.Content[0].Source.MediaType != "image/png" || !strings.Contains(message.Message.Content[2].Text, "See the attached images.") {
		t.Fatalf("input = %s (%v)", input, err)
	}
	// A new session learns about the images from the history.
	if got := botHistoryPrompt(state.Messages, "Next"); !strings.Contains(got, "User: [2 images attached]") {
		t.Fatalf("history = %q", got)
	}
	if _, err := b.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(images[0]); !os.IsNotExist(err) {
		t.Fatalf("attachment kept after clearing: %v", err)
	}
	if _, err := os.Stat(original); err != nil {
		t.Fatalf("original removed: %v", err)
	}
}

func TestBotRejectsFilesThatAreNotImages(t *testing.T) {
	b, _ := testBot(t, func(context.Context, string, []string, string, io.Writer) error { return nil })
	text := filepath.Join(t.TempDir(), "notes.png")
	if err := os.WriteFile(text, []byte("plain text"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SendWithImages("Look", []string{text}); err == nil || !strings.Contains(err.Error(), "images") {
		t.Fatalf("err = %v", err)
	}
	if _, err := b.SaveImage([]byte("plain text")); err == nil {
		t.Fatal("saved a pasted file that is not an image")
	}
	if len(b.Snapshot().Messages) != 0 {
		t.Fatal("a rejected message was recorded")
	}
}

func TestAttachmentPreviewAndTarget(t *testing.T) {
	dir := t.TempDir()
	image := filepath.Join(dir, "a.png")
	script := filepath.Join(dir, "run.command")
	os.WriteFile(image, testPNG, 0600)
	os.WriteFile(script, []byte("echo hi"), 0600)
	if url, err := AttachmentPreview(image); err != nil || !strings.HasPrefix(url, "data:image/png;base64,") {
		t.Fatalf("preview = %.40q %v", url, err)
	}
	if _, err := AttachmentPreview(script); err == nil {
		t.Fatal("previewed a file that is not an image")
	}
	if _, err := AttachmentPreview("a.png"); err == nil {
		t.Fatal("previewed a relative path")
	}
	for path, want := range map[string]bool{image: false, script: true, dir: true} {
		if reveal, err := AttachmentTarget(path); err != nil || reveal != want {
			t.Fatalf("%s: reveal = %v %v", path, reveal, err)
		}
	}
	if _, err := AttachmentTarget(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("opened a missing file")
	}
}

func TestBotQueuedMessagesKeepTheirImages(t *testing.T) {
	b, release := gatedBot(t)
	if _, err := b.Send("first"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, b, func(s BotState) bool { return s.Replying != "" })
	kept, _ := b.SaveImage(testPNG)
	dropped, _ := b.SaveImage(testPNG)
	if _, err := b.SendWithImages("", []string{kept}); err != nil {
		t.Fatal(err)
	}
	state, err := b.SendWithImages("drop me", []string{dropped})
	if err != nil || len(state.Queue) != 2 || state.Queue[0].Images[0] != kept {
		t.Fatalf("queue = %+v %v", state.Queue, err)
	}
	if _, err := b.RemoveQueued(state.Queue[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dropped); !os.IsNotExist(err) {
		t.Fatalf("removed message kept its image: %v", err)
	}
	release <- struct{}{}
	state = waitFor(t, b, func(s BotState) bool { return len(s.Messages) == 4 })
	if images := state.Messages[2].Images; len(images) != 1 || images[0] != kept || len(state.Queue) != 0 {
		t.Fatalf("messages = %+v", state.Messages)
	}
	release <- struct{}{}
	waitReply(t, b)
}
