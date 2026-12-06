//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPastedImagesLiveOutsideTheWorktreeAndCloseWithTheSession(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "claude")
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	path, err := s.SavePastedImage(sess.ID, png)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, ".png") || !strings.HasPrefix(path, filepath.Dir(s.path)) {
		t.Fatalf("pasted image saved at %s", path)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(png) {
		t.Fatalf("pasted image content %q, %v", data, err)
	}
	if _, err = s.SavePastedImage(sess.ID, []byte("not an image")); err == nil {
		t.Fatal("saved text as an image")
	}
	if _, err = s.SavePastedImage(sess.ID, nil); err == nil {
		t.Fatal("saved an empty image")
	}
	if _, err = s.SavePastedImage("missing", png); err == nil {
		t.Fatal("saved an image for a missing session")
	}
	if _, err = s.CloseSession(sess.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("pasted images kept after closing the session: %v", err)
	}
}
