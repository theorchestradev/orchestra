//go:build linux

package vm

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// On Linux the computer runs in QEMU with KVM, which the user installs. The app talks to
// the guest agent over vsock, as on macOS: QEMU gives the guest a vhost-vsock device with
// its own context ID, and the app connects to that ID with an AF_VSOCK socket.

type qemuMachine struct {
	cmd      *exec.Cmd
	cid      uint32
	done     chan struct{}
	stderr   *headWriter
	stopOnce sync.Once
}

// qemuNames are the QEMU programs for this architecture, the distribution-specific last.
var qemuNames = map[string][]string{
	"amd64": {"qemu-system-x86_64", "/usr/libexec/qemu-kvm"},
	"arm64": {"qemu-system-aarch64", "/usr/libexec/qemu-kvm"},
}[runtime.GOARCH]

func findQEMU() (string, error) {
	for _, name := range qemuNames {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
		for _, dir := range []string{"/usr/bin", "/usr/local/bin"} {
			if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
				return path, nil
			}
		}
	}
	return "", errors.New("Install QEMU to give the bot its computer, for example with sudo apt install qemu-system or sudo dnf install qemu-kvm, then turn it on again.")
}

// checkDevices explains what the user must change when KVM or vsock is unavailable.
func checkDevices() error {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errors.New("The bot's computer needs KVM, which this system does not offer. Turn on virtualization in the firmware settings, or use a machine that is not itself a virtual machine.")
	case errors.Is(err, os.ErrPermission):
		return errors.New("The bot's computer needs access to /dev/kvm. Run sudo usermod -aG kvm $USER, then log out and back in.")
	case err != nil:
		return fmt.Errorf("The bot's computer cannot use KVM: %v", err)
	}
	f.Close()
	f, err = os.OpenFile("/dev/vhost-vsock", os.O_RDWR, 0)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errors.New("The bot's computer needs the vhost_vsock kernel module. Run sudo modprobe vhost_vsock, then turn it on again.")
	case errors.Is(err, os.ErrPermission):
		return errors.New("The bot's computer needs access to /dev/vhost-vsock. Ask your administrator to allow it for your user.")
	case err != nil:
		return fmt.Errorf("The bot's computer cannot use vsock: %v", err)
	}
	return f.Close()
}

func qemuArgs(image Image, consolePath, diskPath string, cid uint32) []string {
	machine := "q35"
	if runtime.GOARCH == "arm64" {
		machine = "virt"
	}
	return []string{
		"-machine", machine + ",accel=kvm", "-cpu", "host", "-smp", "2", "-m", "4096",
		"-nodefaults", "-no-user-config", "-display", "none", "-monitor", "none", "-serial", "none",
		"-kernel", image.Kernel, "-initrd", image.Initrd, "-append", CommandLine,
		// hvc0, the console the kernel writes to, goes to console.log as on macOS.
		"-device", "virtio-serial-pci", "-chardev", "file,id=console,path=" + consolePath, "-device", "virtconsole,chardev=console",
		"-drive", "file=" + diskPath + ",if=none,id=disk,format=raw", "-device", "virtio-blk-pci,drive=disk",
		"-netdev", "user,id=net", "-device", "virtio-net-pci,netdev=net",
		"-object", "rng-random,id=rng,filename=/dev/urandom", "-device", "virtio-rng-pci,rng=rng",
		"-device", fmt.Sprintf("vhost-vsock-pci,guest-cid=%d", cid),
	}
}

func boot(image Image, consolePath, diskPath string) (machine, error) {
	qemu, err := findQEMU()
	if err != nil {
		return nil, err
	}
	if err := checkDevices(); err != nil {
		return nil, err
	}
	// A context ID must be unique on the host. Another VM may hold the one picked at random,
	// and QEMU then exits at once, so a few tries cover it.
	for range 3 {
		m, err := startQEMU(qemu, image, consolePath, diskPath, 3+rand.Uint32N(1<<30))
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "cid") {
			return m, err
		}
	}
	return nil, errors.New("QEMU could not give the bot's computer a vsock address.")
}

func startQEMU(qemu string, image Image, consolePath, diskPath string, cid uint32) (*qemuMachine, error) {
	m := &qemuMachine{cid: cid, done: make(chan struct{}), stderr: &headWriter{max: 4 << 10}}
	m.cmd = exec.Command(qemu, qemuArgs(image, consolePath, diskPath, cid)...)
	m.cmd.Stderr = m.stderr
	// QEMU goes away with Orchestra, even when it is killed.
	m.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	// Pdeathsig follows the thread that started the process, so keep it alive meanwhile.
	runtime.LockOSThread()
	err := m.cmd.Start()
	runtime.UnlockOSThread()
	if err != nil {
		return nil, fmt.Errorf("QEMU did not start: %v", err)
	}
	go func() {
		_ = m.cmd.Wait()
		close(m.done)
	}()
	// Configuration errors end QEMU right away; report them rather than a stopped Linux.
	select {
	case <-m.done:
		message := strings.TrimSpace(m.stderr.String())
		if message == "" {
			message = "it stopped at once"
		}
		return nil, errors.New("QEMU could not start the bot's computer: " + message)
	case <-time.After(time.Second):
	}
	return m, nil
}

func (m *qemuMachine) Done() <-chan struct{} { return m.done }

func (m *qemuMachine) Connect(port uint32) (net.Conn, error) {
	fd, err := unix.Socket(unix.AF_VSOCK, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("Could not open a vsock socket: %v", err)
	}
	// Connecting blocks for at most the kernel's vsock timeout, two seconds by default.
	if err := unix.Connect(fd, &unix.SockaddrVM{CID: m.cid, Port: port}); err != nil {
		unix.Close(fd)
		return nil, err
	}
	// A non-blocking descriptor lets the file use Go's poller, so deadlines work.
	if err := unix.SetNonblock(fd, true); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return &vsockConn{File: os.NewFile(uintptr(fd), "vsock"), local: vsockAddr{unix.VMADDR_CID_HOST, 0}, remote: vsockAddr{m.cid, port}}, nil
}

// Stop ends QEMU: politely first, then by force. Linux has already been asked to power off.
func (m *qemuMachine) Stop() error {
	m.stopOnce.Do(func() {
		select {
		case <-m.done:
			return
		default:
		}
		_ = m.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-m.done:
		case <-time.After(3 * time.Second):
			_ = m.cmd.Process.Kill()
			<-m.done
		}
	})
	return nil
}

// vsockConn is a connected vsock socket. The net package does not know AF_VSOCK, so it
// wraps the file directly.
type vsockConn struct {
	*os.File
	local, remote vsockAddr
}

func (c *vsockConn) LocalAddr() net.Addr  { return c.local }
func (c *vsockConn) RemoteAddr() net.Addr { return c.remote }

type vsockAddr struct{ cid, port uint32 }

func (vsockAddr) Network() string  { return "vsock" }
func (a vsockAddr) String() string { return fmt.Sprintf("%d:%d", a.cid, a.port) }

// headWriter keeps the start of what QEMU writes to stderr, enough to explain a failure.
type headWriter struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (w *headWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if room := w.max - len(w.buf); room > 0 {
		w.buf = append(w.buf, p[:min(len(p), room)]...)
	}
	return len(p), nil
}

func (w *headWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.buf)
}
