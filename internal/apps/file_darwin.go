package apps

import "os/exec"

// OpenFile opens a file with its default app, or selects it in Finder.
func OpenFile(path string, reveal bool) error {
	args := []string{path}
	if reveal {
		args = []string{"-R", path}
	}
	return exec.Command("open", args...).Run()
}
