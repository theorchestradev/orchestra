package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Remote sessions run an agent on another machine over the user's own ssh. The app only
// runs `ssh -t`; tmux on the remote machine owns the process, so it keeps running when the
// connection drops or Orchestra quits, and the same tmux session is attached again later.

// remoteAgents are the agents a remote session can run. Their commands need no local files.
var remoteAgents = []string{terminalAgent, "claude", "codex"}

// tmuxSocket keeps Orchestra's tmux server apart from the user's own tmux sessions.
const tmuxSocket = "orchestra"

// Remote script exit codes, chosen above the range agents use.
const (
	remoteNoTmux    = 196 // tmux is not installed on the host.
	remoteNoFolder  = 197 // The session folder does not exist on the host.
	remoteGone      = 198 // The tmux session ended and left no exit code.
	remoteNoAgent   = 199 // The agent's CLI is not in the login shell's PATH.
	remoteSSHFailed = 255 // ssh itself failed: no connection, authentication or a dropped link.
)

// RemoteOptions is what New Session offers for remote sessions.
type RemoteOptions struct {
	Hosts  []string `json:"hosts"`
	Agents []string `json:"agents"`
}

// RemoteOptions lists the hosts in ~/.ssh/config and the agents remote sessions can run.
func (s *Store) RemoteOptions() RemoteOptions {
	home, _ := os.UserHomeDir()
	return RemoteOptions{Hosts: sshHosts(filepath.Join(home, ".ssh", "config")), Agents: remoteAgents}
}

// sshHosts reads the concrete Host aliases of an OpenSSH config, following Include. Patterns
// with wildcards or negation name no single machine, so they are left out.
func sshHosts(path string) []string {
	hosts := []string{}
	seen := map[string]bool{}
	var read func(string, int)
	read = func(path string, depth int) {
		if depth > 8 {
			return
		}
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			fields := strings.Fields(strings.ReplaceAll(scanner.Text(), "=", " "))
			if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
				continue
			}
			switch strings.ToLower(fields[0]) {
			case "include":
				for _, pattern := range fields[1:] {
					if strings.HasPrefix(pattern, "~/") {
						home, _ := os.UserHomeDir()
						pattern = filepath.Join(home, pattern[2:])
					} else if !filepath.IsAbs(pattern) {
						pattern = filepath.Join(filepath.Dir(path), pattern)
					}
					matches, _ := filepath.Glob(pattern)
					for _, match := range matches {
						read(match, depth+1)
					}
				}
			case "host":
				for _, host := range fields[1:] {
					if strings.HasPrefix(host, "#") {
						break
					}
					if !strings.ContainsAny(host, "*?!") && !seen[host] {
						seen[host] = true
						hosts = append(hosts, host)
					}
				}
			}
		}
	}
	read(path, 0)
	return hosts
}

// validRemoteHost accepts an ssh destination that cannot be read as an ssh option.
func validateRemoteHost(host string) error {
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \t\r\n'\"\\") {
		return errors.New("Choose an SSH host.")
	}
	return nil
}

// validRemoteDirectory accepts an absolute folder or one under the remote home (~/...).
func validateRemoteDirectory(dir string) error {
	if !strings.HasPrefix(dir, "/") && dir != "~" && !strings.HasPrefix(dir, "~/") {
		return errors.New("Enter an absolute folder on the remote machine, such as /home/me/project or ~/project.")
	}
	if strings.ContainsAny(dir, "\x00\r\n") {
		return errors.New("The remote folder contains unsupported characters.")
	}
	return nil
}

// remoteFolder is a shell word for dir: ~/ stays unquoted so the remote shell expands it.
func remoteFolder(dir string) string {
	if dir == "~" {
		return `"$HOME"`
	}
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		return `"$HOME"/` + shellQuote(rest)
	}
	return shellQuote(dir)
}

// remoteScript is the POSIX sh script ssh runs on the host. It attaches to the session's tmux
// session and, when create is true and none exists, creates it running command in dir first.
// It exits with the agent's exit code once the tmux session ends.
func remoteScript(name, dir, command string, cols, rows int, create bool) string {
	exitFile := `"${TMPDIR:-/tmp}/` + name + `.exit"`
	// The login shell reads the user's profile, so the agent finds the same PATH as in a terminal.
	agent := `"${SHELL:-/bin/sh}" -l -i -c ` + shellQuote("export COLORTERM=truecolor; cd -- "+remoteFolder(dir)+" && exec "+command) + `; echo $? > ` + exitFile
	t := "tmux -L " + tmuxSocket + " -f /dev/null"
	var b strings.Builder
	fmt.Fprintf(&b, "command -v tmux >/dev/null 2>&1 || { echo 'tmux is not installed on this machine.' >&2; exit %d; }\n", remoteNoTmux)
	fmt.Fprintf(&b, "if ! %s has-session -t =%s 2>/dev/null; then\n", t, name)
	if create {
		fmt.Fprintf(&b, "  [ -d %s ] || { echo 'Folder not found: '%s >&2; exit %d; }\n", remoteFolder(dir), shellQuote(dir), remoteNoFolder)
		fmt.Fprintf(&b, "  rm -f %s\n", exitFile)
		fmt.Fprintf(&b, "  %s new-session -d -s %s -x %d -y %d %s || exit 1\n", t, name, cols, rows, shellQuote("exec sh -c "+shellQuote(agent)))
	} else {
		fmt.Fprintf(&b, "  code=$(cat %s 2>/dev/null) && rm -f %s && exit \"$code\"\n  exit %d\n", exitFile, exitFile, remoteGone)
	}
	b.WriteString("fi\n")
	// No status bar, no prefix key and Escape without delay keep tmux out of the agent's way. Without
	// the alternate screen, Orchestra's terminal keeps scrollback and the last output after the end.
	fmt.Fprintf(&b, "%s set -g status off \\; set -g prefix None \\; set -g escape-time 0 \\; set -ga terminal-overrides ',xterm*:Tc:smcup@:rmcup@' >/dev/null 2>&1\n", t)
	fmt.Fprintf(&b, "%s attach-session -t =%s\n", t, name)
	fmt.Fprintf(&b, "code=$(cat %s 2>/dev/null) && rm -f %s && exit \"$code\"\n", exitFile, exitFile)
	// attach returned while the session still runs: the client was detached, not the agent ended.
	fmt.Fprintf(&b, "%s has-session -t =%s 2>/dev/null && exit %d\nexit 0\n", t, name, remoteSSHFailed)
	return b.String()
}

// remoteSessionName is the tmux session of an Orchestra session.
func remoteSessionName(id string) string { return "orchestra-" + id }

// sshCommand runs script with sh on host. The remote login shell parses the joined
// arguments, so the script is one quoted word.
var sshCommand = func(ctx context.Context, host string, tty bool, script string) *exec.Cmd {
	// LogLevel=ERROR drops "Connection to … closed." but keeps authentication and host key errors.
	args := []string{"-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3", "-o", "ConnectTimeout=15", "-o", "LogLevel=ERROR"}
	if tty {
		args = append(args, "-tt")
	} else {
		args = append(args, "-T", "-o", "BatchMode=yes")
	}
	args = append(args, host, "sh -c "+shellQuote(script))
	return exec.CommandContext(ctx, "ssh", args...)
}

// remoteProcess is a remote session seen through a local ssh PTY. When the connection drops it
// reports it in the terminal and attaches the same tmux session again; it never starts the agent
// a second time.
type remoteProcess struct {
	host, name, dir, command string
	env                      []string
	log                      *slog.Logger

	mu         sync.Mutex
	current    *localProcess
	cols, rows int
	// stopped is set by Terminate or detach; the next exit ends the session.
	stopped bool
	// kill ends the tmux session as well when stopping.
	kill    bool
	exit    processExit
	pending []byte
	wake    chan struct{}
}

func startRemoteProcess(host, name, dir, command string, env []string, cols, rows int, create bool, log *slog.Logger) (*remoteProcess, error) {
	r := &remoteProcess{host: host, name: name, dir: dir, command: command, env: env, cols: cols, rows: rows, log: log, wake: make(chan struct{})}
	if err := r.connect(create); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *remoteProcess) connect(create bool) error {
	cmd := sshCommand(context.Background(), r.host, true, remoteScript(r.name, r.dir, r.command, r.cols, r.rows, create))
	cmd.Env = r.env
	p, err := startLocalProcess(cmd, r.cols, r.rows, r.log)
	if err != nil {
		return err
	}
	r.current = p
	return nil
}

// reconnectDelays is how long to wait before each attempt to attach again.
var reconnectDelays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second, 30 * time.Second}

func (r *remoteProcess) Read(b []byte) (int, error) {
	attempt := 0
	for {
		r.mu.Lock()
		if len(r.pending) > 0 {
			n := copy(b, r.pending)
			r.pending = r.pending[n:]
			r.mu.Unlock()
			return n, nil
		}
		current := r.current
		r.mu.Unlock()
		n, err := current.Read(b)
		if n > 0 {
			attempt = 0
			return n, nil
		}
		if err == nil {
			continue
		}
		exit := current.Wait()
		current.Close()
		r.mu.Lock()
		if r.stopped || exit.code != remoteSSHFailed {
			r.exit = r.describe(exit)
			r.mu.Unlock()
			return 0, io.EOF
		}
		// ssh failed: the agent may still run in tmux, so attach it again without creating anything.
		if attempt == 0 {
			r.pending = []byte("\r\n\x1b[2m[Orchestra] Disconnected from " + r.host + ". Reconnecting…\x1b[0m\r\n")
		}
		delay := reconnectDelays[min(attempt, len(reconnectDelays)-1)]
		attempt++
		r.log.Info("remote session disconnected", "host", r.host, "retry", delay)
		r.mu.Unlock()
		select {
		case <-time.After(delay):
		case <-r.wake:
		}
		r.mu.Lock()
		if r.stopped {
			r.exit = processExit{code: -1, err: errors.New("stopped")}
			r.mu.Unlock()
			return 0, io.EOF
		}
		if err := r.connect(false); err != nil {
			r.exit = processExit{code: -1, err: err}
			r.mu.Unlock()
			return 0, io.EOF
		}
		r.mu.Unlock()
	}
}

// describe turns the remote script's exit codes into what Store reports.
func (r *remoteProcess) describe(exit processExit) processExit {
	message := ""
	switch exit.code {
	case remoteNoTmux:
		message = fmt.Sprintf("tmux is not installed on %s. Install it there to run remote sessions.", r.host)
	case remoteNoFolder:
		message = fmt.Sprintf("The folder %s does not exist on %s.", r.dir, r.host)
	case remoteGone:
		message = fmt.Sprintf("The session no longer runs on %s.", r.host)
	case 127:
		message = fmt.Sprintf("The command was not found on %s. Install the agent's CLI there and check that it is in the login shell's PATH.", r.host)
		return processExit{code: 127, err: errors.New(message), message: message}
	default:
		return exit
	}
	return processExit{code: -1, err: errors.New(message), message: message}
}

func (r *remoteProcess) Write(b []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.current.Write(b); err != nil {
		return fmt.Errorf("Not connected to %s.", r.host)
	}
	return nil
}

func (r *remoteProcess) Resize(cols, rows int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cols, r.rows = cols, rows
	_ = r.current.Resize(cols, rows)
	return nil
}

// Terminate ends the tmux session on the host and the local ssh. A host that cannot be reached
// keeps the session; starting it again attaches to it instead of starting a second agent.
func (r *remoteProcess) Terminate() {
	r.stop(true)
}

// detach closes the local connection and leaves the agent running on the host.
func (r *remoteProcess) detach() {
	r.stop(false)
}

func (r *remoteProcess) stop(kill bool) {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.stopped, r.kill = true, kill
	current := r.current
	close(r.wake)
	r.mu.Unlock()
	if kill {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := sshCommand(ctx, r.host, false, "tmux -L "+tmuxSocket+" kill-session -t ="+r.name+" 2>/dev/null; :")
			cmd.Env = r.env
			if out, err := cmd.CombinedOutput(); err != nil {
				r.log.Warn("remote session stop failed", "host", r.host, "error", err, "output", strings.TrimSpace(string(out)))
			}
		}()
	}
	current.Terminate()
}

func (r *remoteProcess) Wait() processExit {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.exit
}

func (r *remoteProcess) Close() {}

// remoteCapable reports whether agent can run in a remote session.
func remoteCapable(agent string) bool { return slices.Contains(remoteAgents, agent) }

// startRemoteLocked starts or attaches the remote session's tmux session over ssh. Remote
// sessions skip the local profile folders, agent hooks and worktrees: those are local files.
func (s *Store) startRemoteLocked(id string, sess *Session, command string, cols, rows int) (*TerminalSession, error) {
	if !remoteCapable(sess.Agent) {
		name, _ := sessionKindName(sess.Agent)
		return nil, fmt.Errorf("%s cannot run in a remote session yet.", name)
	}
	if sess.InterfaceMode == "chat" {
		return nil, errors.New("Remote sessions support the CLI interface only.")
	}
	if err := validateRemoteHost(sess.Host); err != nil {
		return nil, err
	}
	if sess.Agent == terminalAgent {
		command = `"${SHELL:-/bin/sh}" -l`
	}
	// Without a conversation ID the agent cannot be resumed, so only a running one is attached.
	create := sess.Agent == terminalAgent || !sess.HasLaunched || sess.AgentSessionID != ""
	if cols < 2 || cols > 1000 {
		cols = 100
	}
	if rows < 2 || rows > 1000 {
		rows = 32
	}
	env := environmentMap()
	env["TERM"] = "xterm-256color"
	if env["LANG"] == "" {
		env["LANG"] = "en_US.UTF-8"
	}
	statusFile, idFile := sessionFiles(s.runtimeDir, id)
	t := &TerminalSession{statusFile: statusFile, idFile: idFile, contextFile: sessionContextFile(s.runtimeDir, id), done: make(chan struct{}), launched: time.Now(), log: s.log.With("session", id)}
	t.resumed = sess.Agent != terminalAgent && sess.HasLaunched && sess.AgentSessionID != ""
	clearContext(sess, t)
	p, err := startRemoteProcess(sess.Host, remoteSessionName(id), sess.RemoteDirectory, command, environmentList(env), cols, rows, create, t.log)
	if err != nil {
		t.log.Warn("remote session start failed", "agent", sess.Agent, "error", err)
		return nil, err
	}
	t.proc = p
	sess.LaunchID = ""
	t.log.Info("remote session started", "agent", sess.Agent, "resume", t.resumed, "create", create)
	return t, nil
}

// CreateRemoteSession adds a session that runs agent in dir on an ~/.ssh/config host. It belongs
// to the workspace repository like any session, but never gets a worktree or a profile.
func (s *Store) CreateRemoteSession(workspaceID, repositoryID, agent, sessionName, host, dir, model, effort string) (State, error) {
	host, dir = strings.TrimSpace(host), strings.TrimSpace(dir)
	if err := validateRemoteHost(host); err != nil {
		return State{}, err
	}
	if err := validateRemoteDirectory(dir); err != nil {
		return State{}, err
	}
	if !remoteCapable(agent) {
		name, _ := sessionKindName(agent)
		return State{}, fmt.Errorf("%s cannot run in a remote session yet.", name)
	}
	// The check connects over the network, so it runs before taking the lock.
	if err := checkRemoteHost(host, dir, agent); err != nil {
		return State{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	count := len(p.Sessions)
	if _, err = s.createSessionLocked(workspaceID, repositoryID, agent, sessionName, "", false, nil, model, effort, "", "", "", "", true, "cli"); err != nil {
		return State{}, err
	}
	if len(p.Sessions) != count+1 {
		return State{}, errors.New("The session was not created.")
	}
	sess := p.Sessions[count]
	sess.Host, sess.RemoteDirectory = host, dir
	if err = s.saveLocked(); err != nil {
		p.Sessions = slices.Delete(p.Sessions, count, count+1)
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

// checkRemoteHost confirms that host has tmux, dir and the agent's CLI before New Session creates
// a session there. The CLI is looked up in the same login shell the session starts it from.
// ssh cannot ask for a password or passphrase here, so a host that needs one is not refused: its
// terminal asks when the session starts.
func checkRemoteHost(host, dir, agent string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	script := fmt.Sprintf("command -v tmux >/dev/null 2>&1 || exit %d; [ -d %s ] || exit %d", remoteNoTmux, remoteFolder(dir), remoteNoFolder)
	spec := agentSpecs[agent]
	if spec != nil && spec.Executable != "" {
		lookup := "command -v " + shellQuote(spec.Executable) + " >/dev/null 2>&1"
		script += fmt.Sprintf("; \"${SHELL:-/bin/sh}\" -l -i -c %s </dev/null >/dev/null 2>&1 || exit %d", shellQuote(lookup), remoteNoAgent)
	}
	var stderr bytes.Buffer
	cmd := sshCommand(ctx, host, false, script)
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	switch {
	case err == nil:
		return nil
	case code == remoteNoTmux:
		return fmt.Errorf("tmux is not installed on %s. Install it there to run remote sessions.", host)
	case code == remoteNoFolder:
		return fmt.Errorf("The folder %s does not exist on %s.", dir, host)
	case code == remoteNoAgent:
		return fmt.Errorf("%s is not installed on %s: %s is not in the login shell's PATH there. Install it on %s and sign in there first.", spec.Name, host, spec.Executable, host)
	case ctx.Err() != nil:
		return fmt.Errorf("Could not connect to %s: the connection timed out.", host)
	}
	text := strings.TrimSpace(stderr.String())
	for _, prompt := range []string{"Permission denied", "passphrase", "Host key verification failed", "password"} {
		if strings.Contains(text, prompt) {
			return nil
		}
	}
	if text == "" {
		text = err.Error()
	}
	return fmt.Errorf("Could not connect to %s: %s", host, text)
}
