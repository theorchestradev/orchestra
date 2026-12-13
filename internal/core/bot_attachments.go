package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// The bot has no access to the user's files, so attached images go to the model itself. Each
// one is copied into the bot's folder, where it stays with its message and goes away with it.

const maxBotImages = 10

func (b *Bot) attachmentFolder() string { return filepath.Join(b.dir, "attachments") }

// SaveImage keeps an image pasted into the bot's composer and returns the path to attach.
func (b *Bot) SaveImage(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("The clipboard image is empty.")
	}
	if len(data) > maxPastedImage {
		return "", errors.New("The clipboard image is larger than 20 MB.")
	}
	extension := pastedImageExtensions[http.DetectContentType(data)]
	if extension == "" {
		return "", errors.New("Only PNG, JPEG, GIF and WebP images can be pasted.")
	}
	return b.writeAttachment(data, extension)
}

func (b *Bot) writeAttachment(data []byte, extension string) (string, error) {
	folder := b.attachmentFolder()
	if err := os.MkdirAll(folder, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(folder, "image-*"+extension)
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err = f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// keepImages checks the images the user attached and copies the ones from elsewhere into the
// bot's folder, so a message keeps its images after the originals move.
func (b *Bot) keepImages(paths []string) ([]string, error) {
	if len(paths) > maxBotImages {
		return nil, errors.New("Attach up to 10 images to a message.")
	}
	kept := make([]string, 0, len(paths))
	for _, path := range paths {
		data, mediaType, err := readAttachmentImage(path)
		if err != nil {
			b.removeAttachments(kept, paths)
			return nil, err
		}
		if filepath.Dir(filepath.Clean(path)) == b.attachmentFolder() {
			kept = append(kept, filepath.Clean(path))
			continue
		}
		copied, err := b.writeAttachment(data, pastedImageExtensions[mediaType])
		if err != nil {
			b.removeAttachments(kept, paths)
			return nil, errors.New("The image could not be attached.")
		}
		kept = append(kept, copied)
	}
	return kept, nil
}

// removeAttachments deletes the bot's own copies among paths, except those in keep.
func (b *Bot) removeAttachments(paths, keep []string) {
	for _, path := range paths {
		if filepath.Dir(path) == b.attachmentFolder() && !containsPath(keep, path) {
			os.Remove(path)
		}
	}
}

func containsPath(paths []string, path string) bool {
	for _, p := range paths {
		if filepath.Clean(p) == path {
			return true
		}
	}
	return false
}

// claudeImageInput is the stream-json user message Claude Code reads when a turn has images.
func claudeImageInput(prompt string, images []string) (string, error) {
	content := make([]any, 0, len(images)+1)
	for _, path := range images {
		data, mediaType, err := readAttachmentImage(path)
		if err != nil {
			return "", errors.New("An attached image is no longer available.")
		}
		content = append(content, map[string]any{
			"type":   "image",
			"source": map[string]string{"type": "base64", "media_type": mediaType, "data": base64.StdEncoding.EncodeToString(data)},
		})
	}
	content = append(content, map[string]string{"type": "text", "text": prompt})
	line, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	if err != nil {
		return "", err
	}
	return string(line) + "\n", nil
}

// imageNote stands in for a message's images in the history a new session starts with.
func imageNote(images []string) string {
	switch len(images) {
	case 0:
		return ""
	case 1:
		return "[1 image attached]"
	default:
		return "[" + strconv.Itoa(len(images)) + " images attached]"
	}
}
