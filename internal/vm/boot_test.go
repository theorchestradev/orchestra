//go:build darwin && arm64

package vm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestBootComputer boots a real virtual machine. It downloads Alpine Linux and needs a test
// binary signed with com.apple.security.virtualization, so it only runs when
// ORCHESTRA_VM_TEST names a folder to keep the computer's files in.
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
	if res.Exit != 0 || !strings.Contains(res.Output, "Linux aarch64") || !strings.Contains(res.Output, "online") {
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
