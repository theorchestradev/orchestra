//go:build darwin || linux

package vm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestBootComputer boots a real virtual machine. It downloads Alpine Linux and, on macOS,
// needs a test binary signed with com.apple.security.virtualization; on Linux it needs QEMU,
// KVM and vhost_vsock. It only runs when ORCHESTRA_VM_TEST names a folder to keep the
// computer's files in.
func TestBootComputer(t *testing.T) {
	dir := os.Getenv("ORCHESTRA_VM_TEST")
	if dir == "" {
		t.Skip("set ORCHESTRA_VM_TEST to boot a real virtual machine")
	}
	var states []string
	c := New(dir, func(s State) { states = append(states, s.Status+" "+s.Message) })
	defer c.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res, err := c.Exec(ctx, "uname -sm && cat /etc/alpine-release && ip -4 -o addr show eth0 && wget -q -O /dev/null https://dl-cdn.alpinelinux.org/ && echo online", 60*time.Second)
	t.Logf("states: %q", states)
	if err != nil {
		console, _ := os.ReadFile(dir + "/console.log")
		t.Fatalf("exec: %v\nconsole:\n%s", err, console)
	}
	t.Logf("output:\n%s", res.Output)
	if res.Exit != 0 || !strings.Contains(res.Output, "Linux "+alpineArch) || !strings.Contains(res.Output, "online") {
		t.Fatalf("unexpected result %+v", res)
	}
	// What the bot writes survives a restart on the persistent disk.
	if res, err = c.Exec(ctx, "findmnt -n -o SOURCE,FSTYPE / || mount | grep ' / '; date > /root/persist.txt", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	t.Logf("root: %s", res.Output)
	c.Stop()
	res, err = c.Exec(ctx, "cat /root/persist.txt", 30*time.Second)
	if err != nil || res.Exit != 0 || res.Output == "" {
		console, _ := os.ReadFile(dir + "/console.log")
		t.Fatalf("after restart: %+v %v\nconsole:\n%s", res, err, console)
	}
	t.Logf("states: %q", states)
}

// TestDesktop installs and starts the desktop on a real computer and saves a screenshot of
// a browser window to ORCHESTRA_VM_TEST/screen.jpg.
func TestDesktop(t *testing.T) {
	dir := os.Getenv("ORCHESTRA_VM_TEST")
	if dir == "" {
		t.Skip("set ORCHESTRA_VM_TEST to boot a real virtual machine")
	}
	c := New(dir, nil)
	defer c.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	start := time.Now()
	res, err := c.Exec(ctx, "orchestra-desktop start", 30*time.Minute)
	if err != nil || res.Exit != 0 {
		t.Fatalf("start: %+v %v", res, err)
	}
	t.Logf("desktop ready after %s", time.Since(start))
	if res, err = c.Exec(ctx, "orchestra-desktop open https://example.com && sleep 8", time.Minute); err != nil || res.Exit != 0 {
		t.Fatalf("open: %+v %v", res, err)
	}
	image, err := c.Screenshot(ctx)
	if err != nil || len(image) < 1000 {
		t.Fatalf("screenshot: %d bytes, %v", len(image), err)
	}
	if err := os.WriteFile(dir+"/screen.jpg", image, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("screenshot: %d bytes", len(image))
}
