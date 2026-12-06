package vm

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/theorchestradev/orchestra/internal/vm/agent"
)

// Status values a Computer reports.
const (
	Off       = "off"
	Preparing = "preparing"
	Starting  = "starting"
	Running   = "running"
	Failed    = "error"
)

type State struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// DiskSize is the persistent disk's capacity; the file only uses what Linux writes.
const DiskSize = 32 << 30

// machine is a booted virtual machine.
type machine interface {
	Connect(port uint32) (net.Conn, error)
	Stop() error
	Done() <-chan struct{} // Closed when the machine stops on its own or is stopped.
}

// Computer is the bot's Linux virtual machine. It lives only while Orchestra runs.
type Computer struct {
	mu      sync.Mutex
	dir     string
	state   State
	emit    func(State)
	machine machine
	ready   chan struct{} // Closed when the current start attempt ends.
	cancel  context.CancelFunc
	boot    func(image Image, console, disk string) (machine, error)
	guest   func() ([]byte, error)
	prepare func(context.Context, string, []byte, func(string)) (Image, error)
}

// New keeps the computer's files in dir and reports every state change to emit.
func New(dir string, emit func(State)) *Computer {
	return &Computer{dir: dir, emit: emit, state: State{Status: Off}, boot: boot, guest: guestAgent, prepare: Prepare}
}

func (c *Computer) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *Computer) setLocked(s State) {
	c.state = s
	if c.emit != nil {
		c.emit(s)
	}
}

func (c *Computer) set(s State) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(s)
}

// Start boots the computer in the background and returns a channel closed when it is
// running or failed. Starting a running computer does nothing.
func (c *Computer) Start() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready != nil {
		return c.ready
	}
	ready := make(chan struct{})
	if c.machine != nil {
		close(ready)
		return ready
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.ready, c.cancel = ready, cancel
	c.setLocked(State{Status: Preparing, Message: "Preparing…"})
	go c.start(ctx, ready)
	return ready
}

func (c *Computer) start(ctx context.Context, ready chan struct{}) {
	m, err := c.bootGuest(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	defer close(ready)
	c.ready, c.cancel = nil, nil
	if err != nil {
		if m != nil {
			_ = m.Stop()
		}
		if ctx.Err() != nil {
			c.setLocked(State{Status: Off})
		} else {
			c.setLocked(State{Status: Failed, Message: err.Error()})
		}
		return
	}
	c.machine = m
	c.setLocked(State{Status: Running})
	go func() {
		<-m.Done()
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.machine == m {
			c.machine = nil
			c.setLocked(State{Status: Off})
		}
	}()
}

func (c *Computer) bootGuest(ctx context.Context) (machine, error) {
	guest, err := c.guest()
	if err != nil {
		return nil, err
	}
	image, err := c.prepare(ctx, filepath.Join(c.dir, "Image"), guest, func(message string) {
		c.set(State{Status: Preparing, Message: message})
	})
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	disk := filepath.Join(c.dir, "disk.img")
	if err := ensureDisk(disk); err != nil {
		return nil, err
	}
	c.set(State{Status: Starting, Message: "Starting Linux…"})
	m, err := c.boot(image, filepath.Join(c.dir, "console.log"), disk)
	if err != nil {
		return nil, err
	}
	// The agent answers once init has loaded the drivers and brought up the network. The
	// first boot also formats the disk and copies Linux onto it.
	deadline := time.Now().Add(3 * time.Minute)
	for {
		if err := ping(m); err == nil {
			return m, nil
		}
		select {
		case <-ctx.Done():
			return m, ctx.Err()
		case <-m.Done():
			return nil, errors.New("Linux stopped while starting. See console.log in the bot's folder.")
		case <-time.After(250 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return m, errors.New("Linux did not finish starting. See console.log in the bot's folder.")
		}
	}
}

func ping(m machine) error {
	conn, err := m.Connect(agent.Port)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := agent.Write(conn, agent.Request{Op: "ping"}); err != nil {
		return err
	}
	var res agent.Response
	return agent.Read(conn, &res)
}

func ensureDisk(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return errors.New("Could not create the computer's disk.")
	}
	defer f.Close()
	info, err := f.Stat()
	if err == nil && info.Size() < DiskSize {
		err = f.Truncate(DiskSize) // Sparse: no space is used until Linux writes.
	}
	if err != nil {
		return errors.New("Could not create the computer's disk.")
	}
	return nil
}

// Erase stops the computer and deletes its disk, so the next start begins from a fresh Linux.
func (c *Computer) Erase() error {
	c.Stop()
	if err := os.Remove(filepath.Join(c.dir, "disk.img")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("Could not erase the computer's disk.")
	}
	return nil
}

// shutdown asks Linux to sync and power off, so the disk is consistent before the machine
// is forced off.
func shutdown(m machine) {
	conn, err := m.Connect(agent.Port)
	if err == nil {
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_ = agent.Write(conn, agent.Request{Op: "exec", Command: "sync; poweroff", Timeout: 5})
		var res agent.Response
		_ = agent.Read(conn, &res)
		conn.Close()
	}
	select {
	case <-m.Done():
	case <-time.After(15 * time.Second):
	}
}

// Stop shuts the computer down. Its disk keeps what the bot installed and wrote.
func (c *Computer) Stop() {
	c.mu.Lock()
	cancel, ready, m := c.cancel, c.ready, c.machine
	c.machine = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
		<-ready
	}
	if m != nil {
		shutdown(m)
		_ = m.Stop()
		c.set(State{Status: Off})
	}
}

// Exec runs a shell command on the computer, starting it first when needed.
func (c *Computer) Exec(ctx context.Context, command string, timeout time.Duration) (agent.Response, error) {
	select {
	case <-c.Start():
	case <-ctx.Done():
		return agent.Response{}, ctx.Err()
	}
	return c.request(ctx, agent.Request{Op: "exec", Command: command, Timeout: int(timeout / time.Second)})
}

// Screenshot captures the desktop as a JPEG without starting the computer.
func (c *Computer) Screenshot(ctx context.Context) ([]byte, error) {
	res, err := c.request(ctx, agent.Request{Op: "screenshot"})
	return res.Data, err
}

func (c *Computer) request(ctx context.Context, req agent.Request) (agent.Response, error) {
	c.mu.Lock()
	m, state := c.machine, c.state
	c.mu.Unlock()
	if m == nil {
		if state.Status == Failed && state.Message != "" {
			return agent.Response{}, errors.New(state.Message)
		}
		return agent.Response{}, errors.New("The bot's computer is off.")
	}
	conn, err := m.Connect(agent.Port)
	if err != nil {
		return agent.Response{}, errors.New("Could not reach the bot's computer.")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if err := agent.Write(conn, req); err != nil {
		return agent.Response{}, errors.New("Could not reach the bot's computer.")
	}
	var res agent.Response
	if err := agent.Read(conn, &res); err != nil {
		if ctx.Err() != nil {
			return agent.Response{}, ctx.Err()
		}
		return agent.Response{}, errors.New("The bot's computer stopped answering.")
	}
	if res.Error != "" {
		return res, errors.New(res.Error)
	}
	return res, nil
}
