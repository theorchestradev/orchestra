package core

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
)

// Images pasted into the chat composer have no file of their own. Orchestra saves each one
// next to its state, outside the worktree, so it stays out of the session diff and the agent
// reads it from its path like any other attachment.

const maxPastedImage = 20 << 20

var pastedImageExtensions = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

func (s *Store) pastedImageFolder(id string) string {
	return filepath.Join(filepath.Dir(s.path), "attachments", id)
}

// SavePastedImage writes a pasted image for the session and returns its path. The type comes
// from the image's bytes, not from the clipboard.
func (s *Store) SavePastedImage(id string, data []byte) (string, error) {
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.sessionLocked(id); err != nil {
		return "", err
	}
	if s.closing[id] != "" {
		return "", errSessionClosing
	}
	folder := s.pastedImageFolder(id)
	if err := os.MkdirAll(folder, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(folder, "pasted-*"+extension)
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

// removePastedImagesLocked deletes the images pasted into a session that is going away.
func (s *Store) removePastedImagesLocked(id string) {
	if err := os.RemoveAll(s.pastedImageFolder(id)); err != nil {
		s.log.Warn("pasted images kept", "session", id, "error", err)
	}
}
