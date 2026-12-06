//go:build !windows

package sessionhost

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/creack/pty"
)

var errLocked = errors.New("The session host is locked by another process.")

// lockFile takes an exclusive lock that lasts until f is closed, without waiting.
func lockFile(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errLocked
	}
	return err
}

func restrictSocket(path string) error { return os.Chmod(path, 0600) }

// ptyProcess is a session in a Unix PTY.
type ptyProcess struct {
	cmd *exec.Cmd
	pty *os.File
}

func startProcess(argv []string, dir string, env []string, cols, rows int) (hostProcess, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = env
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	if f, err = pollable(f); err != nil {
		_ = cmd.Process.Kill()
		go func() { _ = cmd.Wait() }()
		return nil, err
	}
	return &ptyProcess{cmd: cmd, pty: f}, nil
}

func (p *ptyProcess) Pid() int                    { return p.cmd.Process.Pid }
func (p *ptyProcess) Read(b []byte) (int, error)  { return p.pty.Read(b) }
func (p *ptyProcess) Write(b []byte) (int, error) { return p.pty.Write(b) }
func (p *ptyProcess) Resize(cols, rows int) error { return setSize(p.pty, cols, rows) }
func (p *ptyProcess) Close() error                { return p.pty.Close() }
func (p *ptyProcess) Kill() error                 { return p.Signal(syscall.SIGKILL) }

func (p *ptyProcess) Stop() error {
	err := p.Signal(syscall.SIGTERM)
	if closeErr := p.pty.Close(); err == nil {
		err = closeErr
	}
	return err
}

// Signal sends sig to the session's process group. A group that already exited is
// expected: macOS returns EPERM instead of ESRCH when the group's only member is an
// exited leader that has not been reaped yet.
func (p *ptyProcess) Signal(sig syscall.Signal) error {
	err := syscall.Kill(-p.cmd.Process.Pid, sig)
	if errors.Is(err, syscall.ESRCH) || runtime.GOOS == "darwin" && errors.Is(err, syscall.EPERM) {
		return nil
	}
	return err
}

func (p *ptyProcess) Wait() *Exit {
	err := p.cmd.Wait()
	exit := &Exit{Code: -1}
	if state := p.cmd.ProcessState; state == nil {
		exit.Error = err.Error()
	} else if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		exit.Signal = status.Signal().String()
	} else {
		exit.Code = state.ExitCode()
	}
	return exit
}

// pollable replaces a PTY with a non-blocking copy. creack/pty leaves the master in
// blocking mode, where closing it cannot end a write that waits for the terminal to read;
// on Linux that write would never return once the session stopped.
func pollable(f *os.File) (*os.File, error) {
	defer f.Close()
	syscall.ForkLock.RLock()
	fd, err := syscall.Dup(int(f.Fd()))
	if err == nil {
		syscall.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, err
	}
	if err = syscall.SetNonblock(fd, true); err != nil {
		syscall.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), f.Name()), nil
}

// setSize resizes a PTY without f.Fd(), which would switch it back to blocking mode.
func setSize(f *os.File, cols, rows int) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	size := pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)}
	var errno syscall.Errno
	if err = conn.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&size)))
	}); err != nil {
		return err
	}
	if errno != 0 {
		return errno
	}
	return nil
}
