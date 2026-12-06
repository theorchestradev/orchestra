package sessionhost

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// hostProcess is a session's process and its terminal: a PTY on macOS and Linux, a
// ConPTY in a job object on Windows.
type hostProcess interface {
	Pid() int
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Resize(cols, rows int) error
	// Signal delivers a Unix signal number, or its closest Windows equivalent.
	Signal(sig syscall.Signal) error
	// Stop asks the process to end and closes its terminal; Kill ends it for good.
	Stop() error
	Kill() error
	// Wait reports how the process ended, once Read has returned an error.
	Wait() *Exit
	Close() error
}

type server struct {
	mu       sync.Mutex
	sessions map[string]*session
	clients  map[*client]bool
	version  string
	log      *slog.Logger
	options  Options
	// quiet is when the host last had a client or a running session.
	quiet time.Time
}
type session struct {
	id      string
	meta    json.RawMessage
	proc    hostProcess
	started time.Time
	buffer  []byte
	offset  int64
	exit    *Exit
	exited  time.Time
	done    chan struct{}
	// input feeds the session's writer, so a terminal that stops reading blocks only its
	// own writes and never the host's lock.
	input    chan input
	stopped  bool
	watchers map[*client]bool
}
type input struct {
	client *client
	seq    int64
	data   []byte
}
type client struct {
	conn net.Conn
	out  chan Message
	// gone closes when the client disconnects. out is never closed, because the session
	// goroutines may still be sending to it.
	gone chan struct{}
	once sync.Once
}

// Run serves the host in dir until it has been unused for Options.Idle. It returns nil
// at once when another host already serves dir.
func Run(dir, version string, log *slog.Logger, options Options) error {
	if options.Idle == 0 {
		options.Idle = 30 * time.Second
	}
	if options.Retain == 0 {
		options.Retain = time.Hour
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(lockPath(dir), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = lockFile(lock); err != nil {
		if errors.Is(err, errLocked) {
			log.Info("session host already running")
			return nil
		}
		return err
	}
	socket := SocketPath(dir)
	_ = os.Remove(socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer os.Remove(socket)
	if err = restrictSocket(socket); err != nil {
		listener.Close()
		return err
	}
	// The app that started the host may quit at any time; only an explicit stop ends sessions.
	// The host has no controlling terminal, so this only guards against a stray SIGHUP.
	// signal.Ignore would be inherited across exec and keep the session's processes from
	// ever receiving SIGHUP when their terminal closes; a handled signal is reset instead.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGHUP)
	s := &server{sessions: map[string]*session{}, clients: map[*client]bool{}, version: version, log: log, options: options, quiet: time.Now()}
	log.Info("session host started", "pid", os.Getpid(), "responsible", responsiblePID(os.Getpid()))
	go s.exitWhenUnused(listener)
	for {
		conn, err := listener.Accept()
		if err != nil {
			break
		}
		go s.serve(conn)
	}
	log.Info("session host stopped")
	return nil
}

func (s *server) exitWhenUnused(listener net.Listener) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		busy := len(s.clients) > 0
		for id, sess := range s.sessions {
			if sess.exit == nil {
				busy = true
			} else if time.Since(sess.exited) > s.options.Retain {
				delete(s.sessions, id)
			} else {
				busy = true
			}
		}
		if busy {
			s.quiet = time.Now()
		}
		unused := time.Since(s.quiet) > s.options.Idle
		s.mu.Unlock()
		if unused {
			listener.Close()
			return
		}
	}
}

func (s *server) serve(conn net.Conn) {
	c := &client{conn: conn, out: make(chan Message, 1024), gone: make(chan struct{})}
	s.mu.Lock()
	s.clients[c] = true
	s.mu.Unlock()
	go c.write(s.log)
	reader := bufio.NewReaderSize(conn, 64*1024)
	decoder := json.NewDecoder(reader)
	for {
		var m Message
		if err := decoder.Decode(&m); err != nil {
			break
		}
		if reply, later := s.handle(c, m); !later {
			reply.Seq = m.Seq
			s.send(c, reply)
		}
	}
	c.close()
	s.mu.Lock()
	delete(s.clients, c)
	for _, sess := range s.sessions {
		delete(sess.watchers, c)
	}
	s.quiet = time.Now()
	s.mu.Unlock()
}

func (c *client) write(log *slog.Logger) {
	encoder := json.NewEncoder(c.conn)
	for {
		select {
		case m := <-c.out:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := encoder.Encode(m); err != nil {
				log.Debug("session host write failed", "error", err)
				c.close()
				return
			}
		case <-c.gone:
			return
		}
	}
}
func (c *client) close() {
	c.once.Do(func() {
		c.conn.Close()
		close(c.gone)
	})
}

// send queues m without blocking; a client that stops reading is disconnected and
// catches up from the buffer when it attaches again.
func (s *server) send(c *client, m Message) {
	select {
	case <-c.gone:
	case c.out <- m:
	default:
		s.log.Warn("session host client too slow; disconnecting")
		c.close()
	}
}

// handle answers m; later is true when the reply is sent once the request completes.
func (s *server) handle(c *client, m Message) (reply Message, later bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.Op == "write" {
		sess := s.sessions[m.ID]
		if sess == nil || sess.exit != nil {
			return Message{Error: "Session is not running."}, false
		}
		select {
		case sess.input <- input{c, m.Seq, m.Data}:
			return Message{}, true
		default:
			return Message{Error: "The session is not reading its input."}, false
		}
	}
	return s.handleLocked(c, m), false
}

func (s *server) handleLocked(c *client, m Message) Message {
	if m.Op == "hello" {
		return Message{Protocol: Protocol, Version: s.version}
	}
	if m.Op == "list" {
		infos := []Info{}
		for _, sess := range s.sessions {
			infos = append(infos, Info{ID: sess.id, PID: sess.proc.Pid(), Started: sess.started, End: sess.offset, Meta: sess.meta, Exit: sess.exit})
		}
		return Message{Sessions: infos}
	}
	if m.Op == "spawn" {
		return s.spawnLocked(c, m)
	}
	sess := s.sessions[m.ID]
	if sess == nil {
		return Message{Error: "Session is not running."}
	}
	switch m.Op {
	case "attach":
		// The reply and later events share c.out, so the client sees no gap or overlap.
		start := min(max(m.Start, sess.offset-int64(len(sess.buffer))), sess.offset)
		reply := Message{ID: sess.id, Data: sess.buffer[len(sess.buffer)-int(sess.offset-start):], Start: start, End: sess.offset, PID: sess.proc.Pid(), Meta: sess.meta, Exit: sess.exit}
		if sess.exit == nil {
			sess.watchers[c] = true
		}
		return reply
	case "resize":
		if sess.exit == nil && !sess.stopped {
			if err := sess.proc.Resize(m.Cols, m.Rows); err != nil {
				return Message{Error: err.Error()}
			}
		}
	case "signal":
		s.signalLocked(sess, syscall.Signal(m.Signal))
	case "terminate":
		s.terminateLocked(sess)
	case "release":
		s.terminateLocked(sess)
		delete(s.sessions, sess.id)
	default:
		return Message{Error: fmt.Sprintf("Unknown session host request %q.", m.Op)}
	}
	return Message{}
}

func (s *server) spawnLocked(c *client, m Message) Message {
	if old := s.sessions[m.ID]; old != nil {
		if old.exit == nil {
			return Message{Error: ErrRunning.Error()}
		}
		delete(s.sessions, m.ID)
	}
	if len(m.Argv) == 0 {
		return Message{Error: "Missing command."}
	}
	proc, err := startProcess(m.Argv, m.Dir, m.Env, m.Cols, m.Rows)
	if err != nil {
		return Message{Error: err.Error()}
	}
	sess := &session{id: m.ID, meta: m.Meta, proc: proc, started: time.Now(), done: make(chan struct{}), input: make(chan input, 64), watchers: map[*client]bool{c: true}}
	s.sessions[m.ID] = sess
	s.log.Info("session process started", "session", m.ID, "pid", proc.Pid())
	go s.read(sess)
	go s.write(sess)
	return Message{ID: m.ID, PID: proc.Pid()}
}

func (s *server) read(sess *session) {
	buf := make([]byte, 32768)
	for {
		n, err := sess.proc.Read(buf)
		if n > 0 {
			s.mu.Lock()
			start := sess.offset
			sess.buffer = append(sess.buffer, buf[:n]...)
			sess.offset += int64(n)
			if len(sess.buffer) > bufferLimit {
				sess.buffer = append([]byte{}, sess.buffer[len(sess.buffer)-bufferLimit:]...)
			}
			event := Message{Op: "output", ID: sess.id, Data: append([]byte{}, buf[:n]...), Start: start, End: sess.offset}
			for c := range sess.watchers {
				s.send(c, event)
			}
			s.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	exit := sess.proc.Wait()
	_ = sess.proc.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess.exit = exit
	sess.exited = time.Now()
	close(sess.done)
	s.log.Info("session process exited", "session", sess.id, "code", exit.Code, "signal", exit.Signal)
	event := Message{Op: "exit", ID: sess.id, End: sess.offset, Exit: exit}
	for c := range sess.watchers {
		s.send(c, event)
	}
	sess.watchers = map[*client]bool{}
}

// write passes input to the session in order, without the host's lock. Closing the PTY
// ends a write that is waiting for the terminal to read.
func (s *server) write(sess *session) {
	for {
		select {
		case in := <-sess.input:
			reply := Message{Seq: in.seq}
			if _, err := sess.proc.Write(in.data); err != nil {
				reply.Error = err.Error()
			}
			s.send(in.client, reply)
		case <-sess.done:
			// The exit is recorded under the lock that queues input, so nothing arrives later.
			for {
				select {
				case in := <-sess.input:
					s.send(in.client, Message{Seq: in.seq, Error: "Session is not running."})
				default:
					return
				}
			}
		}
	}
}

// terminateLocked stops a session like Orchestra always has: SIGTERM to its process
// group, then SIGKILL if it is still running a second later. Windows ends it at once.
func (s *server) terminateLocked(sess *session) {
	if sess.stopped || sess.exit != nil {
		return
	}
	sess.stopped = true
	if err := sess.proc.Stop(); err != nil {
		s.log.Debug("session stop failed", "session", sess.id, "error", err)
	}
	go func() {
		select {
		case <-sess.done:
		case <-time.After(time.Second):
			s.log.Info("session did not stop after SIGTERM; sending SIGKILL", "session", sess.id)
			s.mu.Lock()
			if sess.exit == nil {
				if err := sess.proc.Kill(); err != nil {
					s.log.Debug("session kill failed", "session", sess.id, "error", err)
				}
			}
			s.mu.Unlock()
		}
	}()
}

// signalLocked sends sig to the session. A process that already exited is expected.
func (s *server) signalLocked(sess *session, sig syscall.Signal) {
	if sess.exit != nil {
		return
	}
	if err := sess.proc.Signal(sig); err != nil {
		s.log.Warn("session signal failed", "session", sess.id, "signal", sig.String(), "error", err)
	}
}
