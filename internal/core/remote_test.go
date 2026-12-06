//go:build !windows

package core

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSSHHosts(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("config", "Include extra/*\nHost devbox gpu # comment\n  HostName 10.0.0.2\nHost *.internal !bad\nHost=build\nMatch host x\n")
	if err := os.Mkdir(filepath.Join(dir, "extra"), 0700); err != nil {
		t.Fatal(err)
	}
	write("extra/a", "Host orb\nHost devbox\n")
	got := sshHosts(filepath.Join(dir, "config"))
	if want := []string{"orb", "devbox", "gpu", "build"}; !slices.Equal(got, want) {
		t.Fatalf("hosts = %v, want %v", got, want)
	}
	if hosts := sshHosts(filepath.Join(dir, "missing")); len(hosts) != 0 {
		t.Fatalf("missing config hosts = %v", hosts)
	}
}

func TestRemoteValidation(t *testing.T) {
	for _, host := range []string{"", "-oProxyCommand=x", "a b", "a'b"} {
		if validateRemoteHost(host) == nil {
			t.Errorf("host %q accepted", host)
		}
	}
	for _, dir := range []string{"project", "", "./x", "/a\nb"} {
		if validateRemoteDirectory(dir) == nil {
			t.Errorf("folder %q accepted", dir)
		}
	}
	for _, dir := range []string{"/srv/repo", "~", "~/code/it's here"} {
		if err := validateRemoteDirectory(dir); err != nil {
			t.Errorf("folder %q: %v", dir, err)
		}
	}
	if got := remoteFolder("~/it's"); got != `"$HOME"/'it'\''s'` {
		t.Fatalf("remoteFolder = %s", got)
	}
}

// remoteFixture runs the remote script with a local sh instead of ssh, on a private tmux server.
type remoteFixture struct {
	t      *testing.T
	env    []string
	folder string
}

func newRemoteFixture(t *testing.T) *remoteFixture {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	// tmux sockets must fit in a short path, so the folder is not the test's temp dir.
	sockets, err := os.MkdirTemp("/tmp", "orq")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	f := &remoteFixture{t: t, folder: t.TempDir(), env: []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "SHELL=/bin/sh", "TERM=xterm-256color",
		"TMUX_TMPDIR=" + sockets, "TMPDIR=" + t.TempDir(),
	}}
	previousCommand, previousDelays := sshCommand, reconnectDelays
	sshCommand = func(ctx context.Context, host string, tty bool, script string) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sh", "-c", script)
	}
	reconnectDelays = []time.Duration{50 * time.Millisecond}
	t.Cleanup(func() {
		sshCommand, reconnectDelays = previousCommand, previousDelays
		f.tmux("kill-server")
		os.RemoveAll(sockets)
	})
	return f
}

func (f *remoteFixture) tmux(args ...string) error {
	cmd := exec.Command("tmux", append([]string{"-L", tmuxSocket}, args...)...)
	cmd.Env = f.env
	return cmd.Run()
}

func (f *remoteFixture) start(name, command string, create bool) *remoteProcess {
	p, err := startRemoteProcess("devbox", name, f.folder, command, f.env, 80, 24, create, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}

// output reads p until it ends or until contains is seen, failing after a timeout.
func readUntil(t *testing.T, p *remoteProcess, out *bytes.Buffer, contains string) error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			out.Write(buf[:n])
			if err != nil {
				done <- err
				return
			}
			if contains != "" && strings.Contains(out.String(), contains) {
				done <- nil
				return
			}
		}
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(15 * time.Second):
		t.Fatalf("timed out waiting for %q; output: %q", contains, out.String())
		return nil
	}
}

func TestRemoteProcessReportsExitCode(t *testing.T) {
	f := newRemoteFixture(t)
	p := f.start("orchestra-exit", `sh -c 'pwd; echo remote-hello; exit 7'`, true)
	var out bytes.Buffer
	if err := readUntil(t, p, &out, ""); err != io.EOF {
		t.Fatalf("read error = %v", err)
	}
	if !strings.Contains(out.String(), "remote-hello") || !strings.Contains(out.String(), filepath.Base(f.folder)) {
		t.Fatalf("output = %q", out.String())
	}
	if exit := p.Wait(); exit.code != 7 {
		t.Fatalf("exit = %+v, want code 7", exit)
	}
}

func TestRemoteProcessReconnectsWithoutStartingTwice(t *testing.T) {
	f := newRemoteFixture(t)
	starts := filepath.Join(f.folder, "starts")
	p := f.start("orchestra-reconnect", `sh -c 'echo start >> starts; echo ready; read line; echo got-$line; exit 3'`, true)
	var out bytes.Buffer
	if err := readUntil(t, p, &out, "ready"); err != nil {
		t.Fatal(err)
	}
	// Detaching the client is what a dropped connection looks like on the host.
	if err := f.tmux("detach-client", "-s", "=orchestra-reconnect"); err != nil {
		t.Fatal(err)
	}
	if err := readUntil(t, p, &out, "Reconnecting"); err != nil {
		t.Fatal(err)
	}
	// Input reaches the same agent once the client attached again.
	deadline := time.Now().Add(10 * time.Second)
	for {
		if err := p.Write([]byte("abc\r")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("never reconnected")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := readUntil(t, p, &out, ""); err != io.EOF {
		t.Fatalf("read error = %v", err)
	}
	if !strings.Contains(out.String(), "got-abc") {
		t.Fatalf("output = %q", out.String())
	}
	if exit := p.Wait(); exit.code != 3 {
		t.Fatalf("exit = %+v, want code 3", exit)
	}
	if data, _ := os.ReadFile(starts); string(data) != "start\n" {
		t.Fatalf("agent started %q", data)
	}
}

func TestRemoteProcessAttachesRunningSession(t *testing.T) {
	f := newRemoteFixture(t)
	first := f.start("orchestra-attach", `sh -c 'echo start >> starts; echo ready; sleep 30'`, true)
	var out bytes.Buffer
	if err := readUntil(t, first, &out, "ready"); err != nil {
		t.Fatal(err)
	}
	// Quitting Orchestra detaches; starting the session again attaches instead of creating it.
	first.detach()
	if err := readUntil(t, first, &out, ""); err != io.EOF {
		t.Fatalf("read error = %v", err)
	}
	if err := f.tmux("has-session", "-t", "=orchestra-attach"); err != nil {
		t.Fatal("detaching ended the remote session")
	}
	second := f.start("orchestra-attach", `sh -c 'echo start >> starts; echo ready; sleep 30'`, true)
	out.Reset()
	if err := readUntil(t, second, &out, "ready"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(f.folder, "starts")); string(data) != "start\n" {
		t.Fatalf("agent started %q", data)
	}
	// Stop ends the remote session as well.
	second.Terminate()
	if err := readUntil(t, second, &out, ""); err != io.EOF {
		t.Fatalf("read error = %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for f.tmux("has-session", "-t", "=orchestra-attach") == nil {
		if time.Now().After(deadline) {
			t.Fatal("Stop left the remote session running")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRemoteProcessDoesNotRecreateEndedSession(t *testing.T) {
	f := newRemoteFixture(t)
	p := f.start("orchestra-gone", "sh -c 'echo start >> starts'", false)
	var out bytes.Buffer
	if err := readUntil(t, p, &out, ""); err != io.EOF {
		t.Fatalf("read error = %v", err)
	}
	if exit := p.Wait(); exit.err == nil || !strings.Contains(exit.err.Error(), "no longer runs on devbox") {
		t.Fatalf("exit = %+v", exit)
	}
	if _, err := os.Stat(filepath.Join(f.folder, "starts")); err == nil {
		t.Fatal("attaching started the agent")
	}
}

func TestRemoteProcessMissingFolder(t *testing.T) {
	f := newRemoteFixture(t)
	p, err := startRemoteProcess("devbox", "orchestra-folder", "/nonexistent/orchestra", "true", f.env, 80, 24, true, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := readUntil(t, p, &out, ""); err != io.EOF {
		t.Fatalf("read error = %v", err)
	}
	if exit := p.Wait(); exit.message != "The folder /nonexistent/orchestra does not exist on devbox." {
		t.Fatalf("exit = %+v", exit)
	}
}

func TestCreateRemoteSessionKeepsRunningAfterQuit(t *testing.T) {
	f := newRemoteFixture(t)
	for _, entry := range f.env {
		key, value, _ := strings.Cut(entry, "=")
		// A long TMPDIR would not fit Store's own sockets.
		if key == "TMUX_TMPDIR" || key == "SHELL" || key == "HOME" {
			t.Setenv(key, value)
		}
	}
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	if _, err := s.CreateRemoteSession(p.ID, "", "pi", "", "devbox", f.folder, "", ""); err == nil {
		t.Fatal("an agent without remote support was accepted")
	}
	if _, err := s.CreateRemoteSession(p.ID, "", terminalAgent, "", "devbox", "relative", "", ""); err == nil {
		t.Fatal("a relative folder was accepted")
	}
	if _, err := s.CreateRemoteSession(p.ID, "", terminalAgent, "", "devbox", "/nonexistent/orchestra", "", ""); err == nil || !strings.Contains(err.Error(), "does not exist on devbox") {
		t.Fatalf("missing folder error = %v", err)
	}
	state, err := s.CreateRemoteSession(p.ID, "", terminalAgent, "Remote", "devbox", f.folder, "", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	if sess.Host != "devbox" || sess.RemoteDirectory != f.folder || sess.WorktreeDirectory != "" {
		t.Fatalf("session = %+v", sess)
	}
	if _, err = s.StartSession(sess.ID, false, 80, 24); err != nil {
		t.Fatal(err)
	}
	name := remoteSessionName(sess.ID)
	deadline := time.Now().Add(10 * time.Second)
	for f.tmux("has-session", "-t", "="+name) != nil {
		if time.Now().After(deadline) {
			t.Fatal("remote session did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	shutdownAndWait(t, s)
	if err := f.tmux("has-session", "-t", "="+name); err != nil {
		t.Fatal("quitting stopped the remote session")
	}
}

func TestCheckRemoteHostFindsMissingAgent(t *testing.T) {
	f := newRemoteFixture(t)
	t.Setenv("SHELL", "/bin/sh")
	agentSpecs["remote-test"] = &agentSpec{ID: "remote-test", Name: "Remote Test", Executable: "orchestra-missing-cli"}
	t.Cleanup(func() { delete(agentSpecs, "remote-test") })
	err := checkRemoteHost("devbox", f.folder, "remote-test")
	if err == nil || !strings.Contains(err.Error(), "Remote Test is not installed on devbox") {
		t.Fatalf("error = %v", err)
	}
	if err := checkRemoteHost("devbox", f.folder, terminalAgent); err != nil {
		t.Fatal(err)
	}
}
