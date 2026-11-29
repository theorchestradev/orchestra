package vm

import (
	"fmt"
	"io"
	"path"
	"strings"
)

// cpioWriter writes the "newc" archive format the Linux kernel unpacks as an initramfs.
type cpioWriter struct {
	w    io.Writer
	ino  int
	dirs map[string]bool
	err  error
}

func newCPIO(w io.Writer) *cpioWriter { return &cpioWriter{w: w, dirs: map[string]bool{"": true}} }

const (
	modeDir     = 0o040000
	modeFile    = 0o100000
	modeSymlink = 0o120000
)

func (c *cpioWriter) entry(name string, mode int, data []byte) {
	if c.err != nil {
		return
	}
	c.ino++
	nlink := 1
	if mode&0o170000 == modeDir {
		nlink = 2
	}
	header := fmt.Sprintf("070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X",
		c.ino, mode, 0, 0, nlink, 0, len(data), 0, 0, 0, 0, len(name)+1, 0)
	_, c.err = io.WriteString(c.w, header+name+"\x00"+pad(len(header)+len(name)+1))
	if c.err == nil {
		_, c.err = c.w.Write(data)
	}
	if c.err == nil {
		_, c.err = io.WriteString(c.w, pad(len(data)))
	}
}

func pad(n int) string { return strings.Repeat("\x00", (4-n%4)%4) }

// parents adds the folders above name that the archive has not created yet.
func (c *cpioWriter) parents(name string) {
	dir := path.Dir(name)
	if dir == "." || c.dirs[dir] {
		return
	}
	c.parents(dir)
	c.dirs[dir] = true
	c.entry(dir, modeDir|0o755, nil)
}

func (c *cpioWriter) Dir(name string, perm int) {
	c.parents(name)
	if !c.dirs[name] {
		c.dirs[name] = true
		c.entry(name, modeDir|perm, nil)
	}
}

func (c *cpioWriter) File(name string, perm int, data []byte) {
	c.parents(name)
	c.entry(name, modeFile|perm, data)
}

func (c *cpioWriter) Symlink(name, target string) {
	c.parents(name)
	c.entry(name, modeSymlink|0o777, []byte(target))
}

func (c *cpioWriter) Close() error {
	c.entry("TRAILER!!!", 0, nil)
	return c.err
}
