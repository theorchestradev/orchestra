//go:build windows

package sessionhost

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

func serveWindowsHost(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = Run(dir, "test", slog.New(slog.DiscardHandler), Options{Idle: 200 * time.Millisecond, Retain: time.Millisecond})
	}()
	// Windows cannot delete the lock file while the host holds it, so TempDir's cleanup,
	// which runs after this one, waits for the unused host to exit.
	t.Cleanup(func() {
		select {
		case <-stopped:
		case <-time.After(10 * time.Second):
			t.Error("the session host did not exit")
		}
	})
	until := time.Now().Add(5 * time.Second)
	for {
		c, err := Connect(dir)
		if err == nil {
			c.Close()
			return dir
		}
		if time.Now().After(until) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func readWindows(t *testing.T, p *Process, want string) string {
	t.Helper()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for !strings.Contains(out.String(), want) {
			n, err := p.Read(buf)
			out.Write(buf[:n])
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatalf("output %q never contained %q", out.String(), want)
	}
	return out.String()
}

func TestWindowsSessionSurvivesClientAndReattaches(t *testing.T) {
	dir := serveWindowsHost(t)
	first, err := Connect(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := first.Spawn("one", []string{"cmd.exe", "/d", "/q", "/k"}, os.TempDir(), os.Environ(), 80, 24, []byte(`{"launched":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Write([]byte("echo got-hello\r\n")); err != nil {
		t.Fatal(err)
	}
	readWindows(t, p, "got-hello")
	if err = p.Resize(120, 40); err != nil {
		t.Fatal(err)
	}
	first.Close()

	second, err := Connect(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	p, snapshot, err := second.Attach("one")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(snapshot.Data), "got-hello") || snapshot.Exit != nil {
		t.Fatalf("snapshot %q, exit %+v", snapshot.Data, snapshot.Exit)
	}
	if err = p.Write([]byte("echo got-again\r\n")); err != nil {
		t.Fatal(err)
	}
	readWindows(t, p, "got-again")
	if err = p.Terminate(); err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadAll(p); err != nil {
		t.Fatal(err)
	}
	if exit := p.Wait(); exit == nil || exit.Code == 0 {
		t.Fatalf("terminated exit %+v", exit)
	}
}

func TestWindowsExitCode(t *testing.T) {
	dir := serveWindowsHost(t)
	c, err := Connect(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p, err := c.Spawn("done", []string{"cmd.exe", "/d", "/c", "echo bye & exit 3"}, os.TempDir(), os.Environ(), 80, 24, nil)
	if err != nil {
		t.Fatal(err)
	}
	if exit := p.Wait(); exit == nil || exit.Code != 3 {
		t.Fatalf("exit %+v", exit)
	}
}
