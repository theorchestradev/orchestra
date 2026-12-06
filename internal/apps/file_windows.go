package apps

import "os/exec"

// OpenFile opens a file with its default app, or selects it in File Explorer.
func OpenFile(path string, reveal bool) error {
	args := []string{path}
	if reveal {
		args = []string{"/select," + path}
	}
	cmd := exec.Command("explorer.exe", args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
