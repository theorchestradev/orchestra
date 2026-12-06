package vm

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/theorchestradev/orchestra/internal/vm/agent"
)

// readCPIO parses a newc archive into name -> mode and data.
func readCPIO(t *testing.T, data []byte) map[string][2]string {
	t.Helper()
	out := map[string][2]string{}
	for off := 0; ; {
		h := string(data[off : off+110])
		if h[:6] != "070701" {
			t.Fatalf("bad magic at %d", off)
		}
		field := func(i int) int {
			v, _ := strconv.ParseUint(h[6+8*i:14+8*i], 16, 32)
			return int(v)
		}
		mode, size, nameSize := field(1), field(6), field(11)
		name := string(data[off+110 : off+110+nameSize-1])
		off += 110 + nameSize
		off += (4 - off%4) % 4
		body := string(data[off : off+size])
		off += size
		off += (4 - off%4) % 4
		if name == "TRAILER!!!" {
			return out
		}
		out[name] = [2]string{strconv.FormatInt(int64(mode), 8), body}
	}
}

func TestCPIOWritesParentsOnce(t *testing.T) {
	var buf bytes.Buffer
	c := newCPIO(&buf)
	c.File("a/b/c.txt", 0o644, []byte("hello"))
	c.Dir("a/b", 0o700)
	c.Symlink("a/link", "b/c.txt")
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if buf.Len()%4 != 0 {
		t.Fatal("archive must stay aligned")
	}
	got := readCPIO(t, buf.Bytes())
	want := map[string][2]string{"a": {"40755", ""}, "a/b": {"40755", ""}, "a/b/c.txt": {"100644", "hello"}, "a/link": {"120777", "b/c.txt"}}
	if len(got) != len(want) {
		t.Fatalf("entries = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %v, want %v", k, got[k], v)
		}
	}
}

func TestAlpineMetadata(t *testing.T) {
	yaml := "-\n  flavor: alpine-netboot\n  file: netboot.tar.gz\n  sha256: " + strings.Repeat("a", 64) + "\n-\n  flavor: alpine-minirootfs\n  file: alpine-minirootfs-3.24.4-aarch64.tar.gz\n  sha256: " + strings.Repeat("b", 64) + "\n"
	file, sum, err := minirootfs([]byte(yaml))
	if err != nil || file != "alpine-minirootfs-3.24.4-aarch64.tar.gz" || sum != strings.Repeat("b", 64) {
		t.Fatalf("minirootfs = %q %q %v", file, sum, err)
	}
	if _, _, err := minirootfs([]byte("-\n  flavor: alpine-netboot\n")); err == nil {
		t.Fatal("missing root file system accepted")
	}
	index := tarGz(t, map[string]string{"APKINDEX": "P:linux-lts\nV:6.1-r0\n\nP:linux-virt\nA:aarch64\nV:6.18.65-r0\n\n"})
	if v, err := packageVersion(index, "linux-virt"); err != nil || v != "6.18.65-r0" {
		t.Fatalf("version = %q %v", v, err)
	}
	if _, err := packageVersion(index, "linux-edge"); err == nil {
		t.Fatal("missing package accepted")
	}
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		io.WriteString(tw, body)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestUnzboot(t *testing.T) {
	image := make([]byte, 128)
	copy(image[56:], "ARM\x64")
	var payload bytes.Buffer
	gz := gzip.NewWriter(&payload)
	gz.Write(image)
	gz.Close()
	kernel := make([]byte, 64)
	copy(kernel, "MZ\x00\x00zimg")
	binary.LittleEndian.PutUint32(kernel[8:], 64)
	binary.LittleEndian.PutUint32(kernel[12:], uint32(payload.Len()))
	copy(kernel[24:], "gzip")
	kernel = append(kernel, payload.Bytes()...)
	got, err := unzboot(kernel)
	if err != nil || !bytes.Equal(got, image) {
		t.Fatalf("unzboot: %v", err)
	}
	if got, err := unzboot(image); err != nil || !bytes.Equal(got, image) {
		t.Fatal("a plain Image must pass through")
	}
	copy(kernel[24:], "zstd")
	if _, err := unzboot(kernel); err == nil {
		t.Fatal("unsupported compression accepted")
	}
}

func TestModulesIncludeDependencies(t *testing.T) {
	root := "lib/modules/6.18-virt/"
	modules := map[string][]byte{
		root + "modules.dep": []byte(strings.Join([]string{
			"kernel/drivers/net/virtio_net.ko.gz: kernel/drivers/net/net_failover.ko.gz kernel/net/core/failover.ko.gz",
			"kernel/drivers/net/net_failover.ko.gz: kernel/net/core/failover.ko.gz",
			"kernel/net/core/failover.ko.gz:",
			"kernel/net/packet/af_packet.ko.gz:",
			"kernel/net/vmw_vsock/vmw_vsock_virtio_transport.ko.gz: kernel/net/vmw_vsock/vsock.ko.gz",
			"kernel/net/vmw_vsock/vsock.ko.gz:",
			"kernel/drivers/char/hw_random/virtio-rng.ko.gz:",
			"kernel/drivers/block/virtio_blk.ko.gz:",
			"kernel/fs/ext4/ext4.ko.gz: kernel/fs/jbd2/jbd2.ko.gz",
			"kernel/fs/jbd2/jbd2.ko.gz:",
			"kernel/unused.ko.gz:",
		}, "\n")),
	}
	for line := range strings.Lines(string(modules[root+"modules.dep"])) {
		name, _, _ := strings.Cut(line, ":")
		modules[root+name] = []byte(name)
	}
	var buf bytes.Buffer
	c := newCPIO(&buf)
	if err := addModules(c, modules); err != nil {
		t.Fatal(err)
	}
	c.Close()
	got := readCPIO(t, buf.Bytes())
	if _, ok := got[root+"kernel/unused.ko.gz"]; ok {
		t.Fatal("unneeded module copied")
	}
	for _, name := range []string{"kernel/fs/jbd2/jbd2.ko.gz", "kernel/net/core/failover.ko.gz", "kernel/net/vmw_vsock/vsock.ko.gz", "kernel/drivers/char/hw_random/virtio-rng.ko.gz"} {
		if _, ok := got[root+name]; !ok {
			t.Fatalf("missing %s", name)
		}
	}
	if dep := got[root+"modules.dep"][1]; strings.Contains(dep, "unused") || !strings.Contains(dep, "virtio_net.ko.gz: kernel/drivers/net/net_failover.ko.gz") {
		t.Fatalf("modules.dep = %q", dep)
	}
	delete(modules, root+"kernel/net/vmw_vsock/vsock.ko.gz")
	if err := addModules(newCPIO(io.Discard), modules); err == nil {
		t.Fatal("missing dependency accepted")
	}
}

// fakeMachine answers the agent protocol over in-memory pipes.
type fakeMachine struct {
	done    chan struct{}
	pings   int
	failing int // Pings that fail before the agent is ready.
}

func (f *fakeMachine) Connect(uint32) (net.Conn, error) {
	if f.failing > 0 {
		f.failing--
		return nil, errors.New("not yet")
	}
	host, guest := net.Pipe()
	go func() {
		defer guest.Close()
		var req agent.Request
		if agent.Read(guest, &req) != nil {
			return
		}
		if req.Op == "ping" {
			f.pings++
			agent.Write(guest, agent.Response{})
			return
		}
		agent.Write(guest, agent.Response{Output: "ran " + req.Command + " " + strconv.Itoa(req.Timeout), Exit: 0})
		if strings.Contains(req.Command, "poweroff") {
			f.Stop()
		}
	}()
	return host, nil
}
func (f *fakeMachine) Stop() error {
	select {
	case <-f.done:
	default:
		close(f.done)
	}
	return nil
}
func (f *fakeMachine) Done() <-chan struct{} { return f.done }

func testComputer(t *testing.T, m *fakeMachine, prepareErr error) (*Computer, *[]string) {
	t.Helper()
	var states []string
	c := New(t.TempDir(), func(s State) { states = append(states, s.Status) })
	c.guest = func() ([]byte, error) { return []byte("agent"), nil }
	c.prepare = func(_ context.Context, _ string, guest []byte, progress func(string)) (Image, error) {
		progress("Downloading Linux…")
		return Image{}, prepareErr
	}
	c.boot = func(Image, string, string) (machine, error) { return m, nil }
	return c, &states
}

func TestComputerStartsOnDemandAndStops(t *testing.T) {
	m := &fakeMachine{done: make(chan struct{}), failing: 2}
	c, states := testComputer(t, m, nil)
	res, err := c.Exec(context.Background(), "uname", 30*time.Second)
	if err != nil || res.Output != "ran uname 30" {
		t.Fatalf("exec = %+v %v", res, err)
	}
	if c.State().Status != Running || m.pings != 1 {
		t.Fatalf("state = %+v pings = %d", c.State(), m.pings)
	}
	if <-c.Start(); m.pings != 1 {
		t.Fatal("starting a running computer must not boot again")
	}
	c.Stop()
	if c.State().Status != Off || strings.Join(*states, ",") != "preparing,preparing,starting,running,off" {
		t.Fatalf("states = %q", *states)
	}
	if info, err := os.Stat(filepath.Join(c.dir, "disk.img")); err != nil || info.Size() != DiskSize {
		t.Fatalf("disk: %v %v", info, err)
	}
	if err := c.Erase(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(c.dir, "disk.img")); !os.IsNotExist(err) {
		t.Fatal("erase must delete the disk")
	}
}

func TestComputerReportsFailures(t *testing.T) {
	c, _ := testComputer(t, &fakeMachine{done: make(chan struct{})}, errors.New("Could not download the computer's Linux image."))
	if _, err := c.Exec(context.Background(), "uname", time.Second); err == nil || !strings.Contains(err.Error(), "download") {
		t.Fatalf("exec error = %v", err)
	}
	if s := c.State(); s.Status != Failed || !strings.Contains(s.Message, "download") {
		t.Fatalf("state = %+v", s)
	}
	// A machine that stops on its own turns the computer off.
	m := &fakeMachine{done: make(chan struct{})}
	c, _ = testComputer(t, m, nil)
	<-c.Start()
	m.Stop()
	for deadline := time.Now().Add(2 * time.Second); c.State().Status != Off; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("state = %+v", c.State())
		}
	}
}
