//go:build darwin && arm64

package vm

import (
	"os"
	"syscall"
)

func dupFD(f *os.File) (int, error) { return syscall.Dup(int(f.Fd())) }
