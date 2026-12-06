//go:build windows

package sessionhost

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/theorchestradev/orchestra/internal/conpty"
)

var errLocked = errors.New("The session host is locked by another process.")

// lockFile takes an exclusive lock on the first byte that lasts until f is closed, without waiting.
func lockFile(f *os.File) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errLocked
	}
	return err
}

// restrictSocket does nothing: the socket inherits the ACL of the host folder under the
// user's profile, which keeps other users out. Windows has no mode bits to set.
func restrictSocket(string) error { return nil }

// consoleProcess is a session in a ConPTY inside a job object.
type consoleProcess struct{ *conpty.Process }

func startProcess(argv []string, dir string, env []string, cols, rows int) (hostProcess, error) {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, err
	}
	p, err := conpty.Start(path, argv, dir, env, cols, rows)
	if err != nil {
		return nil, err
	}
	return consoleProcess{p}, nil
}

// Stop ends the whole tree at once: Windows has no SIGTERM a console program reliably
// receives.
func (p consoleProcess) Stop() error { return p.Process.Kill() }
func (p consoleProcess) Kill() error {
	if err := p.Process.Kill(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	return nil
}
func (p consoleProcess) Close() error { p.Process.Close(); return nil }

// Signal maps SIGINT to Ctrl+C and SIGTERM or SIGKILL to ending the tree.
func (p consoleProcess) Signal(sig syscall.Signal) error {
	switch sig {
	case syscall.SIGINT:
		return p.Interrupt()
	case syscall.SIGTERM, syscall.SIGKILL:
		return p.Kill()
	}
	return fmt.Errorf("Signal %d is not available on Windows.", int(sig))
}

func (p consoleProcess) Wait() *Exit {
	code, err := p.Process.Wait()
	exit := &Exit{Code: code}
	if err != nil {
		exit.Code, exit.Error = -1, err.Error()
	}
	return exit
}
