//go:build !darwin && !windows

package apps

import (
	"os/exec"
	"path/filepath"
)

// OpenFile opens a file with its default app, or its containing folder.
func OpenFile(path string, reveal bool) error {
	if reveal {
		path = filepath.Dir(path)
	}
	cmd := exec.Command("xdg-open", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// OpenInBrowser opens a web address or a local HTML file with the system's handler, which is
// the default browser for both.
func OpenInBrowser(target string) error {
	return OpenFile(target, false)
}
