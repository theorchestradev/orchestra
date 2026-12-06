//go:build windows

package core

import (
	"bytes"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func readAll(t *testing.T, p *localProcess) string {
	t.Helper()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() { io.Copy(&out, readerFunc(p.Read)); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("the console output never ended; got %q", out.String())
	}
	return out.String()
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func TestConsoleRunsAndReportsExit(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/d", "/c", "echo orchestra-ünïcode & exit 3")
	cmd.Dir = t.TempDir()
	p, err := startLocalProcess(cmd, 80, 24, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = p.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	if out := readAll(t, p); !strings.Contains(out, "orchestra-") {
		t.Fatalf("output = %q", out)
	}
	if exit := p.Wait(); exit.code != 3 {
		t.Fatalf("exit = %+v", exit)
	}
}

func TestConsoleTerminateEndsTree(t *testing.T) {
	// cmd starts a second cmd that would run for a minute.
	cmd := exec.Command("cmd.exe", "/d", "/c", "cmd.exe /d /c ping -n 60 127.0.0.1")
	p, err := startLocalProcess(cmd, 80, 24, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	time.Sleep(500 * time.Millisecond)
	p.Terminate()
	readAll(t, p)
	p.Wait()
}

func TestConsoleInput(t *testing.T) {
	cmd := exec.Command("cmd.exe", "/d", "/q", "/k")
	p, err := startLocalProcess(cmd, 80, 24, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = p.Write([]byte("echo typed-input\r\nexit 0\r\n")); err != nil {
		t.Fatal(err)
	}
	if out := readAll(t, p); !strings.Contains(out, "typed-input") {
		t.Fatalf("output = %q", out)
	}
	if exit := p.Wait(); exit.code != 0 {
		t.Fatalf("exit = %+v", exit)
	}
}

func TestShellPath(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Users\Ana Maria\.orchestra\run`: "/c/Users/Ana Maria/.orchestra/run",
		`d:\x`:                              "/d/x",
	} {
		if got := shellPath(in); got != want {
			t.Errorf("shellPath(%q) = %q, want %q", in, got, want)
		}
	}
}
