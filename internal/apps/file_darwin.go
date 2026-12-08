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

// OpenInBrowser opens a web address or a local HTML file in the default browser. A file
// would otherwise open in whatever app handles HTML files, which may be an editor.
func OpenInBrowser(target string) error {
	if browser := defaultBrowser(); browser != "" {
		return exec.Command("open", "-a", browser, target).Run()
	}
	return exec.Command("open", target).Run()
}
