package vm

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// The bot's computer boots Alpine Linux's virt kernel with a RAM root file system built
// from the Alpine mini root file system, the kernel modules the devices need, and the guest
// agent. Everything is assembled by the app, so no disk image tools are needed.

const (
	alpineMirror = "https://dl-cdn.alpinelinux.org/alpine/"
	alpineBranch = "v3.24"
	// CommandLine starts guestStage, which boots from the persistent disk.
	CommandLine = "console=hvc0 rdinit=/init"
)

// alpineArch is Alpine Linux's name for the host's architecture: the computer runs natively.
var alpineArch = map[string]string{"arm64": "aarch64", "amd64": "x86_64"}[runtime.GOARCH]

// guestModules are loaded at boot; their dependencies come from modules.dep.
var guestModules = []string{"virtio_net", "af_packet", "vmw_vsock_virtio_transport", "virtio-rng", "virtio_blk", "ext4"}

type Image struct {
	Kernel string `json:"kernel"`
	Initrd string `json:"initrd"`
	Key    string `json:"key"`
}

// fetch downloads a URL; tests replace it.
var fetch = func(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Could not download the computer's Linux image. Check your connection.")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("Downloading the computer's Linux image failed (%s).", res.Status)
	}
	return res.Body, nil
}

func fetchAll(ctx context.Context, url string, limit int64) ([]byte, error) {
	body, err := fetch(ctx, url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, limit))
	if err != nil {
		return nil, errors.New("The computer's Linux image download was interrupted.")
	}
	return data, nil
}

// Prepare returns a ready image in dir, building one when the guest agent changed or none
// exists. Building needs the network; an existing image starts offline.
func Prepare(ctx context.Context, dir string, guest []byte, progress func(string)) (Image, error) {
	guestKey := recipeKey(guest)
	var image Image
	if raw, err := os.ReadFile(filepath.Join(dir, "image.json")); err == nil && json.Unmarshal(raw, &image) == nil && strings.HasSuffix(image.Key, "/"+guestKey) {
		if _, err := os.Stat(image.Kernel); err == nil {
			if _, err := os.Stat(image.Initrd); err == nil {
				return image, nil
			}
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Image{}, err
	}
	progress("Downloading Linux…")
	base := alpineMirror + alpineBranch + "/"
	releases, err := fetchAll(ctx, base+"releases/"+alpineArch+"/latest-releases.yaml", 1<<20)
	if err != nil {
		return Image{}, err
	}
	rootfsName, rootfsSum, err := minirootfs(releases)
	if err != nil {
		return Image{}, err
	}
	rootfs, err := fetchAll(ctx, base+"releases/"+alpineArch+"/"+rootfsName, 64<<20)
	if err != nil {
		return Image{}, err
	}
	if sum := sha256.Sum256(rootfs); hex.EncodeToString(sum[:]) != rootfsSum {
		return Image{}, errors.New("The downloaded Linux image failed its checksum.")
	}
	index, err := fetchAll(ctx, base+"main/"+alpineArch+"/APKINDEX.tar.gz", 16<<20)
	if err != nil {
		return Image{}, err
	}
	kernelVersion, err := packageVersion(index, "linux-virt")
	if err != nil {
		return Image{}, err
	}
	progress("Downloading the Linux kernel…")
	kernelPackage, err := fetchAll(ctx, base+"main/"+alpineArch+"/linux-virt-"+kernelVersion+".apk", 256<<20)
	if err != nil {
		return Image{}, err
	}
	progress("Preparing the computer…")
	kernel, modules, err := readKernelPackage(kernelPackage)
	if err != nil {
		return Image{}, err
	}
	initrd, err := buildInitrd(rootfs, modules, guest)
	if err != nil {
		return Image{}, err
	}
	image = Image{Kernel: filepath.Join(dir, "kernel"), Initrd: filepath.Join(dir, "initrd.gz"), Key: rootfsName + "/" + kernelVersion + "/" + guestKey}
	if err := os.WriteFile(image.Kernel, kernel, 0600); err != nil {
		return Image{}, err
	}
	if err := os.WriteFile(image.Initrd, initrd, 0600); err != nil {
		return Image{}, err
	}
	raw, _ := json.Marshal(image)
	return image, os.WriteFile(filepath.Join(dir, "image.json"), raw, 0600)
}

// minirootfs finds the mini root file system and its checksum in latest-releases.yaml.
func minirootfs(yaml []byte) (string, string, error) {
	var flavor, file, sum string
	for line := range strings.Lines(string(yaml) + "-\n") {
		line = strings.TrimSpace(line)
		if line == "-" {
			if flavor == "alpine-minirootfs" && file != "" && len(sum) == 64 {
				return file, sum, nil
			}
			flavor, file, sum = "", "", ""
			continue
		}
		key, value, _ := strings.Cut(line, ":")
		switch value = strings.TrimSpace(value); key {
		case "flavor":
			flavor = value
		case "file":
			file = value
		case "sha256":
			sum = value
		}
	}
	return "", "", errors.New("Alpine Linux did not list a root file system.")
}

func packageVersion(index []byte, name string) (string, error) {
	gz, err := gzip.NewReader(bytes.NewReader(index))
	if err != nil {
		return "", errors.New("The Alpine package index is unreadable.")
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			return "", errors.New("The Alpine package index is unreadable.")
		}
		if h.Name != "APKINDEX" {
			continue
		}
		scanner := bufio.NewScanner(tr)
		scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
		found := false
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "P:"+name:
				found = true
			case line == "":
				found = false
			case found && strings.HasPrefix(line, "V:"):
				return line[2:], nil
			}
		}
		return "", fmt.Errorf("Alpine Linux does not list %s.", name)
	}
}

// readKernelPackage returns the uncompressed kernel and the module files by path.
func readKernelPackage(apk []byte) ([]byte, map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(apk)) // An apk is several gzip streams in a row.
	if err != nil {
		return nil, nil, errors.New("The Linux kernel package is unreadable.")
	}
	tr := tar.NewReader(gz)
	var kernel []byte
	modules := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, errors.New("The Linux kernel package is unreadable.")
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		switch {
		case h.Name == "boot/vmlinuz-virt":
			kernel, err = io.ReadAll(tr)
		case strings.HasPrefix(h.Name, "lib/modules/") && (strings.HasSuffix(h.Name, ".ko.gz") || strings.HasSuffix(h.Name, "/modules.dep")):
			modules[h.Name], err = io.ReadAll(tr)
		}
		if err != nil {
			return nil, nil, errors.New("The Linux kernel package is unreadable.")
		}
	}
	if kernel == nil {
		return nil, nil, errors.New("The Linux kernel package has no kernel.")
	}
	image, err := unzboot(kernel)
	return image, modules, err
}

// unzboot unwraps an arm64 EFI zboot kernel, which Virtualization.framework cannot boot,
// into the plain Image it carries. Other kernels, such as an x86_64 bzImage, boot as they are.
func unzboot(kernel []byte) ([]byte, error) {
	if len(kernel) < 64 || string(kernel[4:8]) != "zimg" {
		return kernel, nil
	}
	start, size := binary.LittleEndian.Uint32(kernel[8:12]), binary.LittleEndian.Uint32(kernel[12:16])
	if strings.TrimRight(string(kernel[24:32]), "\x00") != "gzip" || uint64(start)+uint64(size) > uint64(len(kernel)) {
		return nil, errors.New("The Linux kernel uses an unsupported compression.")
	}
	gz, err := gzip.NewReader(bytes.NewReader(kernel[start : start+size]))
	if err != nil {
		return nil, errors.New("The Linux kernel is unreadable.")
	}
	image, err := io.ReadAll(io.LimitReader(gz, 256<<20))
	if err != nil || len(image) < 64 || string(image[56:60]) != "ARM\x64" {
		return nil, errors.New("The Linux kernel is unreadable.")
	}
	return image, nil
}

// recipeKey changes whenever what the app puts in the image changes, so an update rebuilds it.
func recipeKey(guest []byte) string {
	h := sha256.New()
	h.Write(guest)
	for _, part := range append([]string{guestStage, guestInit, guestInittab, guestDesktop}, guestModules...) {
		h.Write([]byte{0})
		h.Write([]byte(part))
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// guestStage is the initramfs's /init. It formats the computer's disk on first use, copies
// Linux onto it, refreshes Orchestra's own files there on every boot, and switches to it.
// Without a usable disk, the computer runs from memory.
const guestStage = `#!/bin/sh
mount -t proc proc /proc
mount -t sysfs sysfs /sys
mount -t devtmpfs devtmpfs /dev
modprobe virtio_blk
modprobe ext4
# The ext2/3/4 superblock magic is 0xEF53 at byte 1080; anything else is a new disk.
if [ -b /dev/vda ] && [ "$(dd if=/dev/vda bs=1 skip=1080 count=2 2>/dev/null | od -An -tx1 | tr -d ' ')" != "53ef" ]; then
	echo "orchestra: formatting the disk"
	modprobe virtio_net
	modprobe af_packet
	ip link set lo up
	ip link set eth0 up
	udhcpc -i eth0 -q -n -t 10 -T 2 && apk add --no-cache e2fsprogs && mkfs.ext4 -q -L orchestra /dev/vda
	ip addr flush dev eth0
	ip link set eth0 down
fi
mkdir -p /newroot
if [ -b /dev/vda ] && mount -t ext4 /dev/vda /newroot; then
	if [ ! -e /newroot/etc/orchestra-root ]; then
		echo "orchestra: copying Linux to the disk"
		for entry in /*; do
			case "$entry" in
			/proc | /sys | /dev | /newroot) mkdir -p "/newroot$entry" ;;
			*) cp -a "$entry" /newroot/ ;;
			esac
		done
		touch /newroot/etc/orchestra-root
	fi
	cp /usr/bin/orchestra-guest /newroot/usr/bin/orchestra-guest
	cp /etc/inittab /etc/orchestra-init /newroot/etc/
	mkdir -p /newroot/usr/local/bin
	cp /usr/local/bin/orchestra-desktop /newroot/usr/local/bin/orchestra-desktop
	rm -rf /newroot/lib/modules
	cp -a /lib/modules /newroot/lib/
	umount /proc /sys /dev
	exec switch_root /newroot /sbin/init
fi
echo "orchestra: running from memory"
umount /proc /sys /dev
exec /sbin/init
`

// guestDesktop manages the bot's desktop: a virtual X display running Xfce, installed on the
// persistent disk the first time it starts.
const guestDesktop = `#!/bin/sh
export DISPLAY=:0 HOME=/root
case "$1" in
start)
	missing=
	for tool in Xvfb xfce4-session xfwm4 xfce4-panel xfdesktop xfce4-terminal dbus-launch scrot xdotool chromium; do
		command -v "$tool" >/dev/null || missing=1
	done
	if [ -n "$missing" ]; then
		apk add --no-cache xvfb xfce4 xfce4-terminal dbus-x11 adwaita-icon-theme scrot xdotool chromium font-dejavu >/var/log/orchestra-desktop.log 2>&1 || {
			tail -n 5 /var/log/orchestra-desktop.log
			exit 1
		}
	fi
	# Without a saved layout, the panel asks how to set itself up on first start.
	panel=/root/.config/xfce4/xfconf/xfce-perchannel-xml/xfce4-panel.xml
	if [ ! -e "$panel" ] && [ -e /etc/xdg/xfce4/panel/default.xml ]; then
		mkdir -p "${panel%/*}"
		cp /etc/xdg/xfce4/panel/default.xml "$panel"
	fi
	if ! pgrep -x Xvfb >/dev/null; then
		rm -f /tmp/.X0-lock /tmp/.X11-unix/X0
		setsid Xvfb :0 -screen 0 1280x800x24 -nolisten tcp </dev/null >/var/log/xvfb.log 2>&1 &
		i=0
		while [ ! -e /tmp/.X11-unix/X0 ] && [ $i -lt 100 ]; do
			sleep 0.1
			i=$((i + 1))
		done
	fi
	pkill -x openbox 2>/dev/null
	if ! pgrep -x xfce4-session >/dev/null; then
		setsid dbus-launch --exit-with-session xfce4-session </dev/null >/var/log/xfce4-session.log 2>&1 &
	fi
	# A browser opened before the window manager is ready would not be maximized.
	i=0
	while ! pgrep -x xfwm4 >/dev/null && [ $i -lt 150 ]; do
		sleep 0.1
		i=$((i + 1))
	done
	sleep 1
	# A browser makes the desktop useful to look at and click from the start.
	pgrep -x chromium >/dev/null || "$0" open
	true
	;;
open)
	shift
	setsid chromium --no-sandbox --no-first-run --no-default-browser-check --test-type --disable-dev-shm-usage --start-maximized "$@" </dev/null >/var/log/chromium.log 2>&1 &
	;;
*)
	echo "usage: orchestra-desktop start | open [url]" >&2
	exit 2
	;;
esac
`

const guestInit = `#!/bin/sh
mount -t proc proc /proc
mount -t sysfs sysfs /sys
mount -t devtmpfs devtmpfs /dev
mount -o remount,rw /
mkdir -p /dev/pts /dev/shm
mount -t devpts devpts /dev/pts
mount -t tmpfs tmpfs /dev/shm
mount -t tmpfs tmpfs /run
mount -t tmpfs tmpfs /tmp
hostname -F /etc/hostname
for module in %s; do modprobe "$module"; done
ip link set lo up
ip link set eth0 up
udhcpc -i eth0 -q -n -t 10 -T 2
`

const guestInittab = `::sysinit:/etc/orchestra-init
::respawn:/usr/bin/orchestra-guest
::shutdown:/bin/umount -a -r
`

// buildInitrd turns the root file system tarball into a gzip-compressed initramfs.
func buildInitrd(rootfs []byte, modules map[string][]byte, guest []byte) ([]byte, error) {
	var out bytes.Buffer
	gzw, _ := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	c := newCPIO(gzw)
	gz, err := gzip.NewReader(bytes.NewReader(rootfs))
	if err != nil {
		return nil, errors.New("The Linux root file system is unreadable.")
	}
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	replaced := map[string]bool{"etc/inittab": true, "etc/hostname": true}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("The Linux root file system is unreadable.")
		}
		name := strings.TrimPrefix(path.Clean(h.Name), "/")
		if name == "." || replaced[name] {
			continue
		}
		perm := int(h.Mode & 0o7777)
		switch h.Typeflag {
		case tar.TypeDir:
			c.Dir(name, perm)
		case tar.TypeSymlink:
			c.Symlink(name, h.Linkname)
		case tar.TypeLink:
			c.File(name, perm, files[strings.TrimPrefix(path.Clean(h.Linkname), "/")])
		case tar.TypeReg:
			data, err := io.ReadAll(tr)
			if err != nil {
				return nil, errors.New("The Linux root file system is unreadable.")
			}
			files[name] = data
			c.File(name, perm, data)
		}
	}
	if err := addModules(c, modules); err != nil {
		return nil, err
	}
	c.File("etc/inittab", 0o644, []byte(guestInittab))
	c.File("etc/hostname", 0o644, []byte("computer\n"))
	c.File("init", 0o755, []byte(guestStage))
	c.File("etc/orchestra-init", 0o755, []byte(fmt.Sprintf(guestInit, strings.Join(guestModules, " "))))
	c.Dir("root", 0o700)
	c.File("usr/bin/orchestra-guest", 0o755, guest)
	c.File("usr/local/bin/orchestra-desktop", 0o755, []byte(guestDesktop))
	if err := c.Close(); err != nil {
		return nil, err
	}
	if err := gzw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// addModules copies guestModules and their dependencies with a matching modules.dep.
func addModules(c *cpioWriter, modules map[string][]byte) error {
	var root string
	deps := map[string][]string{}
	for name, data := range modules {
		if !strings.HasSuffix(name, "/modules.dep") {
			continue
		}
		root = strings.TrimSuffix(name, "modules.dep")
		for line := range strings.Lines(string(data)) {
			module, list, ok := strings.Cut(strings.TrimSpace(line), ":")
			if ok {
				deps[module] = strings.Fields(list)
			}
		}
	}
	if root == "" {
		return errors.New("The Linux kernel package has no module list.")
	}
	byName := map[string]string{}
	for module := range deps {
		base := strings.TrimSuffix(path.Base(module), ".ko.gz")
		byName[base], byName[strings.ReplaceAll(base, "-", "_")] = module, module
	}
	keep := map[string]bool{}
	var visit func(string) error
	visit = func(module string) error {
		if keep[module] {
			return nil
		}
		if _, ok := modules[root+module]; !ok {
			return fmt.Errorf("The Linux kernel package is missing %s.", module)
		}
		keep[module] = true
		for _, dep := range deps[module] {
			if err := visit(dep); err != nil {
				return err
			}
		}
		return nil
	}
	for _, name := range guestModules {
		module, ok := byName[strings.ReplaceAll(name, "-", "_")]
		if !ok {
			return fmt.Errorf("The Linux kernel has no %s module.", name)
		}
		if err := visit(module); err != nil {
			return err
		}
	}
	var dep strings.Builder
	for _, module := range slices.Sorted(maps.Keys(keep)) {
		c.File(root+module, 0o644, modules[root+module])
		fmt.Fprintf(&dep, "%s: %s\n", module, strings.Join(deps[module], " "))
	}
	c.File(root+"modules.dep", 0o644, []byte(dep.String()))
	return nil
}
