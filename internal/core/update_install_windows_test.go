//go:build windows

package core

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestUnpackWindowsUpdate(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, updateAsset("1.2.3"))
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	entry, _ := w.Create("Orchestra-1.2.3-windows-x86_64/orchestra.exe")
	entry.Write([]byte("binary"))
	w.Close()
	f.Close()
	stage := t.TempDir()
	path, err := unpackUpdate(context.Background(), archive, stage, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "binary" {
		t.Fatalf("unpacked %q", data)
	}
	if _, err = unpackUpdate(context.Background(), archive, t.TempDir(), "9.9.9"); err == nil {
		t.Fatal("unpacked an archive for another version")
	}
}

// The running test binary is renamed the way an update renames the running app.
func TestSwapReplacesRunningExecutable(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The stage sits beside the executable, as it does beside the installed app.
	dir := filepath.Dir(self)
	target := self
	update := filepath.Join(dir, "update.exe")
	if err = os.WriteFile(update, []byte("new"), 0755); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(dir, "previous.exe")
	if err = swapInstalled(target, update, previous); err != nil {
		t.Fatal(err)
	}
	// Put the test binary back, so go test can clean up its folder.
	t.Cleanup(func() { os.Rename(target, update); os.Rename(previous, target) })
	if got, _ := os.ReadFile(target); string(got) != "new" {
		t.Fatalf("target holds %d bytes", len(got))
	}
}
