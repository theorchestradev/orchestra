package core

import (
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/theorchestradev/orchestra/internal/telemetry"
)

//go:embed resources/*.js
var resourceFS embed.FS
var resources = func() map[string][]byte {
	m := map[string][]byte{}
	for _, name := range []string{"PiStatusExtension.js", "OpenCodeSessionPlugin.js", "OmpStatusExtension.js", "AmpStatusPlugin.js"} {
		m[name], _ = resourceFS.ReadFile("resources/" + name)
	}
	return m
}()

// terminalAgent marks a plain login shell session; it is not an agent and stays out of agentSpecs.
const terminalAgent = "terminal"

func sessionKindName(agent string) (string, bool) {
	if agent == terminalAgent {
		return "Terminal", true
	}
	if spec, ok := agentSpecs[agent]; ok {
		return spec.Name, true
	}
	return "", false
}
func loginShell() string {
	if runtime.GOOS == "windows" {
		// SHELL on Windows usually names an MSYS or WSL path that the app cannot run.
		for _, shell := range []string{"pwsh.exe", "powershell.exe"} {
			if path, err := exec.LookPath(shell); err == nil {
				return path
			}
		}
		if comspec := os.Getenv("COMSPEC"); comspec != "" {
			return comspec
		}
		return "cmd.exe"
	}
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell
	}
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	// Linux desktop sessions can start apps without SHELL; use the passwd entry instead.
	if u, err := user.Current(); err == nil {
		data, _ := os.ReadFile("/etc/passwd")
		for _, line := range strings.Split(string(data), "\n") {
			if fields := strings.Split(line, ":"); len(fields) == 7 && fields[0] == u.Username && fields[6] != "" {
				return fields[6]
			}
		}
	}
	return "/bin/sh"
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
func statusCommand(state string) string {
	return "if [ -n \"$ORCHESTRA_STATUS_FILE\" ]; then \"$ORCHESTRA_CLI_DIRECTORY/orchestra\" agent-status " + state + " >/dev/null 2>&1 || :; else /bin/cat >/dev/null; fi"
}

// sessionFiles are the status and conversation ID files of a session in the runtime folder.
func sessionFiles(runtimeDir, id string) (status, agentID string) {
	return filepath.Join(runtimeDir, id+".status"), filepath.Join(runtimeDir, id+".agent")
}
func launchCommand(sess *Session, dir string) (string, error) {
	if sess.Agent == terminalAgent {
		// A login session runs only the login command and ends with it; restarting it opens a
		// shell. A shell started after the login would read the user's rc files again, which
		// may choose another config folder.
		if command := loginCommands[sess.LoginAgent]; command != "" && !sess.HasLaunched {
			return command, nil
		}
		return terminalShell(), nil
	}
	spec, ok := agentSpecs[sess.Agent]
	if !ok {
		return "", errors.New("Unknown agent.")
	}
	l := launch{Session: sess, Flags: launchFlags(sess), Dir: dir}
	if contract := sessionContract(sess); contract != "" && spec.SystemPrompt != nil {
		l.Flags += spec.SystemPrompt(contract)
	}
	if sess.HasLaunched && !sess.ClaudeChatUnmaterialized {
		l.Resume = sess.AgentSessionID
	}
	if l.Resume == "" && sess.InitialPrompt != "" {
		if spec.NoInitialPrompt {
			return "", fmt.Errorf("%s cannot start an interactive session with an initial prompt.", spec.Name)
		}
		l.Prompt = shellQuote(sess.InitialPrompt)
	}
	if sess.InterfaceMode == "chat" {
		if spec.Chat == nil {
			return "", errors.New("This agent does not support chat yet.")
		}
		return spec.Chat.command(l), nil
	}
	return spec.Command(l), nil
}
func tomlString(v string) string {
	return "\"" + strings.ReplaceAll(strings.ReplaceAll(v, "\\", "\\\\"), "\"", "\\\"") + "\""
}
func environmentMap() map[string]string {
	m := map[string]string{}
	for _, entry := range os.Environ() {
		k, v, ok := strings.Cut(entry, "=")
		if ok {
			m[k] = v
		}
	}
	return m
}
func environmentList(m map[string]string) []string {
	out := []string{}
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	return out
}

type TerminalSession struct {
	chat               *chatRuntime
	proc               terminalProcess
	done               chan struct{}
	statusFile, idFile string
	// contextFile holds the agent's context window reading; contextData is the last one read.
	contextFile         string
	contextData         []byte
	contextConversation string
	contextRead         bool
	// agentDirectory is a folder the agent's Prepare reserved for its own files.
	agentDirectory string
	launched       time.Time
	buffer         []byte
	offset         int64
	bracketedPaste bool
	// resumed is true when the launch continued a saved conversation.
	resumed        bool
	stopped        bool
	telemetryEnded bool
	// background is true when the session host runs the process, so it can outlive the app.
	background bool
	// draft approximates how many characters the user has typed without submitting them.
	draft int
	log   *slog.Logger
}
type TerminalOutput struct {
	ID    string `json:"id"`
	Data  string `json:"data"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}

func (t *TerminalSession) output(id string) TerminalOutput {
	return TerminalOutput{id, base64.StdEncoding.EncodeToString(t.buffer), t.offset - int64(len(t.buffer)), t.offset}
}
func (t *TerminalSession) terminate() {
	if t.stopped {
		return
	}
	t.stopped = true
	t.proc.Terminate()
}
func (s *Store) StartSession(id string, newConversation bool, cols, rows int) (TerminalOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startSessionLocked(id, newConversation, cols, rows)
}

func (s *Store) startSessionLocked(id string, newConversation bool, cols, rows int) (TerminalOutput, error) {
	if s.shuttingDown {
		return TerminalOutput{}, errors.New("Orchestra is shutting down.")
	}
	_, sess, repo, err := s.sessionRepositoryLocked(id)
	if err != nil {
		return TerminalOutput{}, err
	}
	if s.closing[id] != "" {
		return TerminalOutput{}, errSessionClosing
	}
	t := s.terminals[id]
	if t != nil && sess.Running && !t.stopped {
		return t.output(id), nil
	}
	profile, err := s.profileLocked(sess.ProfileID)
	if err != nil {
		return TerminalOutput{}, errProfileRemoved
	}
	if t != nil {
		select {
		case <-t.done:
		default:
			return TerminalOutput{}, errors.New("The session is still stopping.")
		}
	}
	// A remote session without a conversation ID can still attach to its running agent.
	if sess.Agent != terminalAgent && sess.HasLaunched && sess.AgentSessionID == "" && !newConversation && sess.Host == "" {
		return TerminalOutput{}, errors.New("Conversation ID unavailable. Choose Start New Conversation explicitly.")
	}
	directory := sess.RemoteDirectory
	if sess.Host == "" {
		if directory, err = sessionFolder(repo.Directory, sess.effectiveWorktree()); err != nil {
			return TerminalOutput{}, err
		}
	}
	previous := *sess
	if newConversation {
		sess.HasLaunched = false
		sess.AgentSessionID = ""
		if presetsID(sess.Agent) {
			sess.AgentSessionID = uuid.NewString()
		}
	}
	if !sess.HasLaunched && sess.AgentSessionID == "" && presetsID(sess.Agent) {
		sess.AgentSessionID = sess.ID
	}
	started := false
	defer func() {
		if newConversation && !started {
			*sess = previous
		}
	}()
	accountAgent := sess.Agent
	if sess.Agent == terminalAgent && sess.LoginAgent != "" {
		accountAgent = sess.LoginAgent
	}
	if spec := agentSpecs[accountAgent]; profile != nil && spec != nil && spec.Account != nil && profile.Folders[accountAgent] == "" {
		return TerminalOutput{}, fmt.Errorf("This profile has no %s account folder. Reopen Orchestra to update the profile.", spec.Name)
	}
	command, err := launchCommand(sess, s.runtimeDir)
	if err != nil {
		return TerminalOutput{}, err
	}
	isolatedCursor := false
	if sess.Host != "" {
		if t, err = s.startRemoteLocked(id, sess, command, cols, rows); err != nil {
			return TerminalOutput{}, err
		}
	} else {
		env := environmentMap()
		// The profile's config folders select the agent accounts. A resumed session uses the same
		// folders, because the agent keeps the conversation there.
		folders, err := profileEnvironment(profile)
		if err != nil {
			return TerminalOutput{}, err
		}
		for key, value := range folders {
			env[key] = value
		}
		env["TERM"] = "xterm-256color"
		env["COLORTERM"] = "truecolor"
		if env["LANG"] == "" {
			env["LANG"] = "en_US.UTF-8"
		}
		statusFile, idFile := sessionFiles(s.runtimeDir, id)
		t = &TerminalSession{statusFile: statusFile, idFile: idFile, contextFile: sessionContextFile(s.runtimeDir, id), done: make(chan struct{}), launched: time.Now(), log: s.log.With("session", id)}
		env["ORCHESTRA_AGENT_KIND"] = sess.Agent
		env["ORCHESTRA_STATUS_FILE"] = t.statusFile
		env["ORCHESTRA_AGENT_ID_FILE"] = t.idFile
		env["ORCHESTRA_CONTEXT_FILE"] = t.contextFile
		collab, err := s.collaboration.environmentLocked(id)
		if err != nil {
			return TerminalOutput{}, err
		}
		for k, v := range collab {
			env[k] = v
		}
		beforePrepare := maps.Clone(env)
		if spec, ok := agentSpecs[sess.Agent]; ok && spec.Prepare != nil {
			if err = spec.Prepare(s, sess, t, env); err != nil {
				return TerminalOutput{}, err
			}
		}
		// Export launch overlays after rc files too: a saved GOOSE_MODEL or inline
		// OpenCode config must not discard the user's choice or Orchestra's plugin.
		for key, value := range env {
			if previous, ok := beforePrepare[key]; !ok || previous != value {
				folders[key] = value
			}
		}
		if spec := agentSpecs[sess.Agent]; spec != nil {
			keys := slices.Clone(spec.OverrideEnv)
			if sess.Model != "" && spec.Model != nil && spec.Model.Env != "" {
				keys = append(keys, spec.Model.Env)
			}
			for _, key := range keys {
				if value, ok := env[key]; ok {
					folders[key] = value
				}
			}
		}
		// Account folders also override rc files. env bypasses rc aliases and functions.
		setup := "export PATH=" + shellQuote(shellPath(s.runtimeDir)) + ":$PATH; "
		for _, k := range slices.Sorted(maps.Keys(folders)) {
			setup += "export " + k + "=" + shellQuote(folders[k]) + "; "
		}
		invocation := "exec /usr/bin/env " + command
		isolatedCursor = accountAgent == "cursor" && folders["CURSOR_CONFIG_DIR"] != "" &&
			(!sess.HasLaunched || sess.CursorProfileCredentials)
		if isolatedCursor {
			invocation = cursorProfileExec(folders["CURSOR_CONFIG_DIR"], invocation, false)
		}
		setup += "cd -- " + shellQuote(directory) + " && " + invocation
		argv, err := loginShellArgs(setup)
		if err != nil {
			return TerminalOutput{}, err
		}
		if cols < 2 || cols > 1000 {
			cols = 100
		}
		if rows < 2 || rows > 1000 {
			rows = 32
		}
		if sess.InterfaceMode == "chat" {
			t.chat = &chatRuntime{requests: map[string]chatRequest{}, blocks: map[int]string{}, rpc: rpcChatState{cwd: directory}}
		}
		t.resumed = sess.Agent != terminalAgent && sess.HasLaunched && sess.AgentSessionID != "" && !sess.ClaudeChatUnmaterialized
		// A reading from an earlier launch must not describe this one.
		clearContext(sess, t)
		if err = s.startProcessLocked(sess, t, argv, directory, environmentList(env), cols, rows); err != nil {
			t.log.Warn("session start failed", "agent", sess.Agent, "error", err)
			return TerminalOutput{}, err
		}
		t.log.Info("session started", "agent", sess.Agent, "worktree", sess.effectiveWorktree() != "", "resume", t.resumed, "background", t.background)
	}
	s.terminals[id] = t
	go s.readTerminal(id, t)
	if newConversation {
		sess.ChatMessages = nil
	}
	sess.HasLaunched = true
	sess.ClaudeChatUnmaterialized = sess.Agent == "claude" && t.chat != nil && !t.resumed
	if sess.Agent == "cursor" {
		sess.CursorProfileCredentials = isolatedCursor
	}
	sess.LoginAgent = ""
	sess.Restored = false
	sess.Running = true
	sess.Activity = "unknown"
	sess.ExitMessage = ""
	sess.StatusNeedsSetup = false
	sess.Background = t.background
	if err = s.saveLocked(); err != nil {
		t.terminate()
		return TerminalOutput{}, err
	}
	started = true
	if t.chat != nil {
		s.finishChatMessagesLocked(sess)
		if err = agentSpecs[sess.Agent].Chat.start(t); err != nil {
			sess.ExitMessage = err.Error()
			return TerminalOutput{}, err
		}
		time.AfterFunc(resumeFailureWindow, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.terminals[id] == t && !t.stopped && !t.chat.ready {
				sess.ExitMessage = "The agent did not complete the Chat handshake. Check the CLI version or resume in CLI."
				t.terminate()
			}
		})
	} else {
		go s.monitorTerminal(id, t)
	}
	if t.chat != nil && agentSpecs[sess.Agent].ReportsContext {
		go s.monitorContext(id, t)
	}
	s.changedLocked()
	s.trackLocked("session_started", map[string]any{"agent": sess.Agent, "worktree": sess.effectiveWorktree() != "", "from_github_item": sess.WorkItem != nil && sess.WorkItem.Provider == "github"})
	return t.output(id), nil
}

// resumeFailureWindow is how long after launch a failed resume can still be blamed on a missing conversation.
const resumeFailureWindow = 30 * time.Second

var ansiRE = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)

func (s *Store) readTerminal(id string, t *TerminalSession) {
	buf := make([]byte, 32768)
	for {
		n, err := t.proc.Read(buf)
		if n > 0 {
			s.mu.Lock()
			if s.terminals[id] == t && t.chat != nil && !t.stopped {
				s.readChatLocked(id, t, buf[:n])
			} else if s.terminals[id] == t && t.chat == nil {
				start := t.offset
				t.buffer = append(t.buffer, buf[:n]...)
				t.offset += int64(n)
				if len(t.buffer) > 4*1024*1024 {
					t.buffer = append([]byte{}, t.buffer[len(t.buffer)-4*1024*1024:]...)
				}
				t.updateBracketedPaste()
				s.emit("terminal", TerminalOutput{id, base64.StdEncoding.EncodeToString(buf[:n]), start, t.offset})
			}
			s.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	exit := t.proc.Wait()
	err := exit.err
	// done closes after the exit has been saved, so waiting for it covers the final write.
	defer close(t.done)
	s.mu.Lock()
	defer s.mu.Unlock()
	logExit(t, exit)
	if s.terminals[id] != t {
		return
	}
	_, sess, e := s.sessionLocked(id)
	if e != nil {
		return
	}
	if t.chat == nil {
		s.captureLocked(sess, t)
	} else {
		clear(t.chat.requests)
		t.chat.busy, t.chat.ready = false, false
		if !t.resumed && sess.AgentSessionID == "" {
			sess.HasLaunched = false
		}
		s.finishChatMessagesLocked(sess)
		s.emitChatLocked(sess, nil)
	}
	kind := "normal"
	if t.stopped {
		kind = "killed"
	} else if exit.signal != "" {
		kind = "killed"
	} else if err != nil {
		kind = "error"
	}
	s.trackSessionEndLocked(sess, t, kind)
	text := ansiRE.ReplaceAllString(string(t.buffer), "")
	spec := agentSpecs[sess.Agent]
	if spec != nil && spec.RecoverID != nil && sess.AgentSessionID == "" {
		matches := spec.RecoverID.FindAllStringSubmatch(text, -1)
		if len(matches) > 0 {
			sess.AgentSessionID = matches[len(matches)-1][1]
		}
	}
	sess.Running = false
	sess.Background = false
	sess.Activity = "ended"
	sess.StatusNeedsSetup = false
	clearContext(sess, t)
	requestedStop := t.stopped
	t.stopped = true
	code := exit.code
	name, _ := sessionKindName(sess.Agent)
	switch {
	case sess.ExitMessage != "":
		// Preserve errors already surfaced by the chat adapter.
	case exit.message != "" && !requestedStop:
		sess.ExitMessage = exit.message
	case code == 127 && spec != nil:
		sess.ExitMessage = fmt.Sprintf("Could not start %s. Check that the %s CLI is in your shell’s PATH.", spec.Name, spec.Executable)
	case code != 0 && t.resumed && time.Since(t.launched) < resumeFailureWindow && spec != nil && spec.ResumeFailed != nil &&
		(spec.ResumeFailed.MatchString(text) || t.chat != nil && spec.ResumeFailed.MatchString(t.chat.startupError)):
		// Resuming again would fail the same way; without the ID the session offers a new conversation.
		// A resume that fails exits right away, so a long session that merely printed the text keeps its ID.
		t.log.Info("saved conversation not found", "agent", sess.Agent)
		sess.AgentSessionID = ""
		sess.ExitMessage = fmt.Sprintf("%s has no saved conversation for this session. Start a new conversation to continue.", spec.Name)
	case requestedStop:
		sess.ExitMessage = "Session stopped."
	case code != 0 && t.chat != nil:
		sess.ExitMessage = fmt.Sprintf("%s Chat exited (code %d). Review the agent output or resume in CLI.", name, code)
	case err != nil && code < 0:
		sess.ExitMessage = "The terminal connection was closed."
	default:
		sess.ExitMessage = fmt.Sprintf("%s exited (code %d).", name, code)
	}
	_ = os.Remove(t.statusFile)
	_ = os.Remove(t.idFile)
	t.proc.Close()
	if err = s.saveLocked(); err != nil {
		t.log.Warn("workspace save failed", "error", err)
		s.state.Error = err.Error()
	}
	s.changedLocked()
}

// updateBracketedPaste follows the last bracketed paste mode switch in recent output.
func (t *TerminalSession) updateBracketedPaste() {
	tail := t.buffer
	if len(tail) > 4096 {
		tail = tail[len(tail)-4096:]
	}
	on, off := strings.LastIndex(string(tail), "\x1b[?2004h"), strings.LastIndex(string(tail), "\x1b[?2004l")
	if on >= 0 || off >= 0 {
		t.bracketedPaste = on > off
	}
}

func (s *Store) trackSessionEndLocked(sess *Session, t *TerminalSession, kind string) {
	if t.telemetryEnded {
		return
	}
	t.telemetryEnded = true
	s.trackLocked("session_ended", map[string]any{"agent": sess.Agent, "exit_kind": kind, "duration_bucket": telemetry.DurationBucket(time.Since(t.launched))})
	if kind == "error" {
		s.trackLocked("error_shown", map[string]any{"code": "session_exit_error"})
	}
}

// logExit records how a session's process ended: its exit code, or the signal that stopped it.
func logExit(t *TerminalSession, exit processExit) {
	attrs := []any{"stopped", t.stopped}
	if exit.signal != "" {
		attrs = append(attrs, "signal", exit.signal)
	} else if exit.code < 0 {
		attrs = append(attrs, "error", exit.err)
	} else {
		attrs = append(attrs, "code", exit.code)
	}
	t.log.Info("session exited", attrs...)
}
func (s *Store) captureLocked(sess *Session, t *TerminalSession) bool {
	changed := false
	if data, err := os.ReadFile(t.idFile); err == nil {
		value := strings.TrimSpace(string(data))
		if value != "" && len(value) < 1024 && sess.AgentSessionID != value {
			sess.AgentSessionID = value
			changed = true
		}
	}
	if spec := agentSpecs[sess.Agent]; spec != nil && spec.CaptureID != nil {
		if value := spec.CaptureID(t); value != "" && value != sess.AgentSessionID {
			sess.AgentSessionID = value
			changed = true
		}
	}
	return changed
}
func (s *Store) monitorTerminal(id string, t *TerminalSession) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	checks := 0
	for {
		select {
		case <-t.done:
			return
		case <-ticker.C:
			s.mu.Lock()
			_, sess, err := s.sessionLocked(id)
			if err != nil || s.terminals[id] != t || !sess.Running {
				s.mu.Unlock()
				return
			}
			changed := s.captureLocked(sess, t)
			if changed {
				if err = s.saveLocked(); err != nil {
					t.log.Warn("workspace save failed", "error", err)
					s.state.Error = err.Error()
				}
			}
			if s.readContextLocked(sess, t) {
				changed = true
			}
			if data, err := os.ReadFile(t.statusFile); err == nil {
				value := strings.TrimSpace(string(data))
				if value == "waiting" || value == "working" {
					if sess.Activity != value {
						sess.Activity = value
						changed = true
						if value == "working" {
							t.draft = 0
						}
					}
					if sess.StatusNeedsSetup {
						sess.StatusNeedsSetup = false
						changed = true
					}
					checks = 0
				}
			} else {
				checks++
				if spec := agentSpecs[sess.Agent]; spec != nil && spec.StatusSetup && checks >= 40 && !sess.StatusNeedsSetup {
					sess.StatusNeedsSetup = true
					changed = true
				}
			}
			if changed {
				s.changedLocked()
				if sess.Activity == "waiting" {
					s.deliverLocked(id)
				}
			}
			s.mu.Unlock()
		}
	}
}

// monitorContext follows the context readings of Chat sessions, whose activity comes from the chat protocol.
func (s *Store) monitorContext(id string, t *TerminalSession) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-ticker.C:
			s.mu.Lock()
			_, sess, err := s.sessionLocked(id)
			if err != nil || s.terminals[id] != t || !sess.Running {
				s.mu.Unlock()
				return
			}
			if s.readContextLocked(sess, t) {
				s.changedLocked()
			}
			s.mu.Unlock()
		}
	}
}
func (s *Store) TerminalSnapshot(id string) (TerminalOutput, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.terminals[id]; t != nil {
		return t.output(id), nil
	}
	return TerminalOutput{ID: id}, nil
}
func (s *Store) WriteTerminal(id, data string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, err := s.sessionLocked(id)
	if err != nil {
		return err
	}
	t := s.terminals[id]
	if t == nil || !sess.Running {
		return errors.New("Session is not running.")
	}
	if t.chat != nil {
		return errors.New("Use the chat composer for this session.")
	}
	if len(data) > 1024*1024 {
		return errors.New("Terminal input is too large.")
	}
	if err = t.proc.Write([]byte(data)); err != nil {
		return err
	}
	t.draft = draftLength(t.draft, data)
	return nil
}

var inputEscapeRE = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|O.|.)`)

// draftLength estimates the unsubmitted prompt after the user's input so automatic
// delivery never mixes a request with text being typed. Pastes always count as a draft.
func draftLength(draft int, data string) int {
	if strings.Contains(data, "\x1b[200~") {
		return draft + utf8.RuneCountInString(inputEscapeRE.ReplaceAllString(data, ""))
	}
	for _, r := range inputEscapeRE.ReplaceAllString(data, "") {
		switch {
		case r == '\r' || r == '\x03' || r == '\x15': // Enter, Ctrl-C, Ctrl-U
			draft = 0
		case r == '\x7f' || r == '\b':
			draft = max(draft-1, 0)
		case !unicode.IsControl(r):
			draft++
		}
	}
	return draft
}
func (s *Store) ResizeTerminal(id string, cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cols < 2 || rows < 2 || cols > 1000 || rows > 1000 {
		return errors.New("Invalid terminal dimensions.")
	}
	t := s.terminals[id]
	if t == nil || t.stopped {
		return nil
	}
	if t.chat != nil {
		return nil
	}
	return t.proc.Resize(cols, rows)
}
func prepareRequestInput(prompt string, bracketed bool) (string, error) {
	for _, r := range prompt {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
			return "", errors.New("The request contains unsupported terminal control characters.")
		}
	}
	text := strings.ReplaceAll(strings.ReplaceAll(prompt, "\r\n", "\n"), "\r", "\n")
	if bracketed {
		return "\x1b[200~" + text + "\x1b[201~\r", nil
	}
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(text) + "\r", nil
}
