//go:build darwin && arm64

package vm

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Virtualization -framework Foundation
#include <stdlib.h>
char *orchestraComputerCreate(const char *kernel, const char *initrd, const char *commandLine, const char *disk,
                              int cpus, unsigned long long memory, int console, void **out);
char *orchestraComputerStart(void *handle);
int orchestraComputerRunning(void *handle);
int orchestraComputerRequestStop(void *handle);
void orchestraComputerStop(void *handle);
int orchestraComputerConnect(void *handle, unsigned int port, char **message);
void orchestraComputerRelease(void *handle);
*/
import "C"

import (
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"
)

type vzMachine struct {
	handle   unsafe.Pointer
	done     chan struct{}
	stopOnce sync.Once
}

func takeMessage(message *C.char) error {
	if message == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(message))
	text := C.GoString(message)
	if strings.Contains(strings.ToLower(text), "entitlement") {
		return errors.New("This Orchestra build is not signed for virtualization. Build it with make build.")
	}
	return errors.New("macOS could not start the bot's computer: " + text)
}

func boot(image Image, consolePath, diskPath string) (machine, error) {
	console, err := os.OpenFile(consolePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return nil, err
	}
	// The framework owns this descriptor from here on and closes it with the machine.
	fd, err := dupFD(console)
	console.Close()
	if err != nil {
		return nil, err
	}
	kernel, initrd, commandLine := C.CString(image.Kernel), C.CString(image.Initrd), C.CString(CommandLine)
	defer C.free(unsafe.Pointer(kernel))
	defer C.free(unsafe.Pointer(initrd))
	defer C.free(unsafe.Pointer(commandLine))
	disk := C.CString(diskPath)
	defer C.free(unsafe.Pointer(disk))
	m := &vzMachine{done: make(chan struct{})}
	if err := takeMessage(C.orchestraComputerCreate(kernel, initrd, commandLine, disk, 2, 4<<30, C.int(fd), &m.handle)); err != nil {
		return nil, err
	}
	if err := takeMessage(C.orchestraComputerStart(m.handle)); err != nil {
		C.orchestraComputerRelease(m.handle)
		return nil, err
	}
	go m.watch()
	return m, nil
}

// watch closes done once the machine stops, whoever stopped it.
func (m *vzMachine) watch() {
	for C.orchestraComputerRunning(m.handle) != 0 {
		time.Sleep(500 * time.Millisecond)
	}
	close(m.done)
}

func (m *vzMachine) Done() <-chan struct{} { return m.done }

func (m *vzMachine) Connect(port uint32) (net.Conn, error) {
	var message *C.char
	fd := C.orchestraComputerConnect(m.handle, C.uint(port), &message)
	if fd < 0 {
		if err := takeMessage(message); err != nil {
			return nil, err
		}
		return nil, errors.New("Could not connect to the bot's computer.")
	}
	file := os.NewFile(uintptr(fd), "vsock")
	defer file.Close()
	return net.FileConn(file)
}

// Stop asks Linux to power off and forces the machine off if it does not.
func (m *vzMachine) Stop() error {
	m.stopOnce.Do(func() {
		if C.orchestraComputerRequestStop(m.handle) != 0 {
			select {
			case <-m.done:
			case <-time.After(3 * time.Second):
			}
		}
		select {
		case <-m.done:
		default:
			C.orchestraComputerStop(m.handle)
		}
		select {
		case <-m.done:
		case <-time.After(5 * time.Second):
		}
		// The watcher may still be polling; release the machine only once it has seen the stop.
		go func() {
			<-m.done
			C.orchestraComputerRelease(m.handle)
		}()
	})
	return nil
}
