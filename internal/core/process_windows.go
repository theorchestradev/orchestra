//go:build windows

package core

import (
	"errors"
	"log/slog"
	"os"
	"os/exec"

	"github.com/theorchestradev/orchestra/internal/conpty"
)

// localProcess runs in the app and stops with it. A terminal session runs in a ConPTY
// inside a job object, so stopping it, or the app exiting, ends the whole process tree.
// A chat session uses the pipes and the exec.Cmd that startChatProcess set up.
type localProcess struct {
	cmd     *exec.Cmd
	pty     *os.File
	exited  chan struct{}
	log     *slog.Logger
	console *conpty.Process
}

func startLocalProcess(cmd *exec.Cmd, cols, rows int, log *slog.Logger) (*localProcess, error) {
	console, err := conpty.Start(cmd.Path, cmd.Args, cmd.Dir, cmd.Env, cols, rows)
	if err != nil {
		return nil, err
	}
	return &localProcess{console: console, log: log}, nil
}

func (p *localProcess) Read(b []byte) (int, error) {
	if p.console != nil {
		return p.console.Read(b)
	}
	return p.pty.Read(b)
}
func (p *localProcess) Write(b []byte) error {
	_, err := p.console.Write(b)
	return err
}
func (p *localProcess) Resize(cols, rows int) error {
	if p.console == nil {
		return nil
	}
	return p.console.Resize(cols, rows)
}

// Terminate ends the whole tree at once: Windows has no SIGTERM that a console program
// reliably receives, so it does what the Unix SIGKILL a second later does.
func (p *localProcess) Terminate() {
	var err error
	if p.console != nil {
		err = p.console.Kill()
	} else {
		err = p.cmd.Process.Kill()
	}
	if err != nil && !errors.Is(err, os.ErrProcessDone) {
		p.log.Debug("session kill failed", "error", err)
	}
}
func (p *localProcess) Wait() processExit {
	if p.console != nil {
		code, err := p.console.Wait()
		return processExit{code: code, err: err}
	}
	err := p.cmd.Wait()
	exit := processExit{code: -1, err: err}
	if state := p.cmd.ProcessState; state != nil {
		exit.code = state.ExitCode()
	}
	return exit
}
func (p *localProcess) Close() {
	if p.console != nil {
		p.console.Close()
		return
	}
	if err := p.pty.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		p.log.Debug("terminal close failed", "error", err)
	}
}
