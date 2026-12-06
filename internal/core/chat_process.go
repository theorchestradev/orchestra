package core

import (
	"log/slog"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// A structured session is still owned by TerminalSession, but speaks through pipes.
// stderr never enters the protocol parser, even when it happens to contain JSON.
type chatProcess struct {
	*localProcess
	input *os.File
}

type chatDiagnosticWriter struct{ write func([]byte) }

func (w chatDiagnosticWriter) Write(data []byte) (int, error) { w.write(data); return len(data), nil }

func startChatProcess(cmd *exec.Cmd, log *slog.Logger, diagnostic func([]byte)) (*chatProcess, error) {
	childInput, input, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	output, childOutput, err := os.Pipe()
	if err != nil {
		input.Close()
		childInput.Close()
		return nil, err
	}
	cmd.Stdin, cmd.Stdout = childInput, childOutput
	defer childInput.Close()
	defer childOutput.Close()
	cmd.WaitDelay = time.Second
	cmd.Stderr = chatDiagnosticWriter{diagnostic}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err = cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	return &chatProcess{&localProcess{cmd: cmd, pty: output, exited: make(chan struct{}), log: log}, input}, nil
}
func (p *chatProcess) Write(data []byte) error {
	if err := p.input.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	_, err := p.input.Write(data)
	return err
}
func (p *chatProcess) Terminate() { p.input.Close(); p.localProcess.Terminate() }
func (p *chatProcess) Close()     { p.input.Close(); p.localProcess.Close() }
