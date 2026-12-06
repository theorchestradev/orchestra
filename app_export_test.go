package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenExportedFileRejectsInvalidTargets(t *testing.T) {
	app := &App{}
	dir := t.TempDir()
	text := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(text, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"deck.pdf", text, filepath.Join(dir, "missing.pdf"), dir + ".pptx"} {
		if err := app.OpenExportedFile(path, false); err == nil {
			t.Errorf("accepted invalid export %q", path)
		}
	}
	folder := filepath.Join(dir, "folder.pdf")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := app.OpenExportedFile(folder, true); err == nil {
		t.Fatal("accepted a folder as an export")
	}
}
