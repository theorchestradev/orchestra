//go:build linux

// orchestra-guest runs inside the bot's computer and executes commands the host sends over
// vsock. busybox init starts and respawns it.
package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/theorchestradev/orchestra/internal/vm/agent"
	"golang.org/x/sys/unix"
)

func main() {
	fd, err := unix.Socket(unix.AF_VSOCK, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		log.Fatal(err)
	}
	if err := unix.Bind(fd, &unix.SockaddrVM{CID: unix.VMADDR_CID_ANY, Port: agent.Port}); err != nil {
		log.Fatal(err)
	}
	if err := unix.Listen(fd, 16); err != nil {
		log.Fatal(err)
	}
	for {
		conn, _, err := unix.Accept4(fd, unix.SOCK_CLOEXEC)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			log.Fatal(err)
		}
		go serve(os.NewFile(uintptr(conn), "vsock"))
	}
}

func serve(conn *os.File) {
	defer conn.Close()
	var req agent.Request
	if err := agent.Read(conn, &req); err != nil {
		_ = agent.Write(conn, agent.Response{Error: "unreadable request"})
		return
	}
	switch req.Op {
	case "ping":
		_ = agent.Write(conn, agent.Response{})
	case "exec":
		_ = agent.Write(conn, run(req))
	case "screenshot":
		_ = agent.Write(conn, screenshot())
	default:
		_ = agent.Write(conn, agent.Response{Error: "unknown operation"})
	}
}

type capped struct {
	bytes.Buffer
	truncated bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := agent.MaxOutput - c.Len(); room < len(p) {
		c.truncated = true
		c.Buffer.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.Buffer.Write(p)
}

// screenshot captures the desktop as a JPEG.
func screenshot() agent.Response {
	file, err := os.CreateTemp("", "orchestra-screen-*.jpg")
	if err != nil {
		return agent.Response{Error: err.Error()}
	}
	file.Close()
	defer os.Remove(file.Name())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "scrot", "--overwrite", "--quality", "70", file.Name())
	cmd.Env = []string{"DISPLAY=" + agent.Display, "PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil {
		return agent.Response{Error: "The desktop is not running. " + strings.TrimSpace(string(out))}
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		return agent.Response{Error: err.Error()}
	}
	return agent.Response{Data: data}
}

func run(req agent.Request) agent.Response {
	timeout := time.Duration(min(max(req.Timeout, 1), 3600)) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-lc", req.Command)
	cmd.Dir = "/root"
	cmd.Env = []string{"HOME=/root", "USER=root", "TERM=dumb", "LANG=C.UTF-8", "DISPLAY=" + agent.Display, "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	// A new process group lets a timeout stop everything the command started.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	var out capped
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	resp := agent.Response{Output: out.String(), Truncated: out.truncated}
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		resp.TimedOut, resp.Exit = true, -1
	case errors.As(err, &exit):
		resp.Exit = exit.ExitCode()
	case err != nil:
		resp.Error = err.Error()
	}
	return resp
}
