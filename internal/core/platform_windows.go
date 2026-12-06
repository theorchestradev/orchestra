//go:build windows

package core

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// extraToolPath is empty: Windows installers put gh and git on PATH themselves.
const extraToolPath = ""

// errLocked reports that another process holds a lock file.
var errLocked = errors.New("The file is locked by another process.")

// lockFile takes an exclusive lock on the first byte that lasts until f is closed, without waiting.
func lockFile(f *os.File) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errLocked
	}
	return err
}

// setProcessGroup starts cmd in its own process group without a console window.
// killProcessGroup ends only cmd itself: stopping a whole tree needs a job object, which
// the ConPTY session work will add.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}
}
func killProcessGroup(cmd *exec.Cmd) error { return cmd.Process.Kill() }

// hideConsole keeps a helper command from opening a console window beside the app.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

// writableDirectory reports whether the app can create files in dir. Windows has no
// access(2); ACLs decide, so the check creates and removes a file.
func writableDirectory(dir string) bool {
	f, err := os.CreateTemp(dir, ".orchestra-write-")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// errGitBashMissing names the one prerequisite sessions have on Windows.
var errGitBashMissing = errors.New("Orchestra needs Git for Windows to start sessions. Install it from https://git-scm.com/download/win and reopen Orchestra.")

// loginShellArgs runs script through Git Bash, which Git for Windows installs and which
// Claude Code on Windows also requires. The launch scripts and agent commands are written
// for a POSIX shell, so they run there unchanged.
func loginShellArgs(script string) ([]string, error) {
	bash := gitBash()
	if bash == "" {
		return nil, errGitBashMissing
	}
	return []string{bash, "-l", "-i", "-c", script}, nil
}

// gitBash finds bash.exe from Git for Windows. It never returns System32\bash.exe, which
// starts WSL.
func gitBash() string {
	if path := os.Getenv("CLAUDE_CODE_GIT_BASH_PATH"); path != "" && fileExists(path) {
		return path
	}
	var roots []string
	if git, err := exec.LookPath("git.exe"); err == nil {
		// git.exe lives in <root>\cmd or <root>\bin; <root>\mingw64\bin is rarer.
		dir := filepath.Dir(git)
		roots = append(roots, filepath.Dir(dir), filepath.Dir(filepath.Dir(dir)))
	}
	for _, variable := range []string{"ProgramFiles", "ProgramW6432", "LOCALAPPDATA"} {
		if base := os.Getenv(variable); base != "" {
			roots = append(roots, filepath.Join(base, "Git"), filepath.Join(base, "Programs", "Git"))
		}
	}
	for _, root := range roots {
		if path := filepath.Join(root, "bin", "bash.exe"); fileExists(path) {
			return path
		}
	}
	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// shellPath writes a Windows path the way Git Bash reads it in PATH: C:\a\b becomes /c/a/b.
func shellPath(path string) string {
	path = filepath.ToSlash(path)
	if len(path) >= 2 && path[1] == ':' {
		path = "/" + strings.ToLower(path[:1]) + path[2:]
	}
	return path
}

// terminalShell is the command a plain terminal session runs.
func terminalShell() string { return shellQuote(shellPath(loginShell())) + " -NoLogo" }
