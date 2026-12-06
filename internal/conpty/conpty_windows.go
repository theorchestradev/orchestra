//go:build windows

// Package conpty runs a Windows process in a pseudo console inside a job object, so
// the app and the session host can resize it, read its output, and end its whole tree.
package conpty

import (
	"os"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Process struct {
	output  *os.File
	input   *os.File
	console windows.Handle
	job     windows.Handle
	process *os.Process
	pid     int
	mu      sync.Mutex
	closed  bool
	exited  chan struct{}
	code    int
	err     error
}

// Start runs path with args (args[0] included) in a new pseudo console of cols×rows.
// env nil means the current environment.
func Start(path string, args []string, dir string, env []string, cols, rows int) (*Process, error) {
	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, err
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		return nil, err
	}
	// conhost keeps its own copies of the far ends.
	defer windows.CloseHandle(inRead)
	defer windows.CloseHandle(outWrite)
	p := &Process{
		output: os.NewFile(uintptr(outRead), "conpty-output"),
		input:  os.NewFile(uintptr(inWrite), "conpty-input"),
		exited: make(chan struct{}),
	}
	fail := func(err error) (*Process, error) {
		p.Close()
		return nil, err
	}
	if err := windows.CreatePseudoConsole(size(cols, rows), inRead, outWrite, 0, &p.console); err != nil {
		return fail(err)
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fail(err)
	}
	p.job = job
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	// Closing the job, including when its owner exits, ends anything the process left behind.
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return fail(err)
	}
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return fail(err)
	}
	defer attributes.Delete()
	// The attribute value is the HPCON itself, not a pointer to it.
	if err = attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&p.console)), unsafe.Sizeof(p.console)); err != nil {
		return fail(err)
	}
	si := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	// Without STARTF_USESTDHANDLES the child would inherit its parent's console handles.
	si.Flags = windows.STARTF_USESTDHANDLES
	application, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fail(err)
	}
	commandLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return fail(err)
	}
	var directory *uint16
	if dir != "" {
		if directory, err = windows.UTF16PtrFromString(dir); err != nil {
			return fail(err)
		}
	}
	if env == nil {
		env = os.Environ()
	}
	var info windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err = windows.CreateProcess(application, commandLine, nil, nil, false, flags, environmentBlock(env), directory, &si.StartupInfo, &info); err != nil {
		return fail(err)
	}
	defer windows.CloseHandle(info.Thread)
	defer windows.CloseHandle(info.Process)
	if err = windows.AssignProcessToJobObject(job, info.Process); err != nil {
		windows.TerminateProcess(info.Process, 1)
		return fail(err)
	}
	if p.process, err = os.FindProcess(int(info.ProcessId)); err != nil {
		windows.TerminateProcess(info.Process, 1)
		return fail(err)
	}
	p.pid = int(info.ProcessId)
	if _, err = windows.ResumeThread(info.Thread); err != nil {
		windows.TerminateJobObject(job, 1)
		return fail(err)
	}
	go p.wait()
	return p, nil
}

// wait records the exit and closes the pseudo console, which is what ends Read: ConPTY
// keeps the output pipe open after the process exits until the console closes.
func (p *Process) wait() {
	state, err := p.process.Wait()
	p.code, p.err = -1, err
	if state != nil {
		p.code = state.ExitCode()
	}
	p.mu.Lock()
	p.closeConsoleLocked()
	p.mu.Unlock()
	close(p.exited)
}

func (p *Process) closeConsoleLocked() {
	if p.console != 0 {
		windows.ClosePseudoConsole(p.console)
		p.console = 0
	}
}

func size(cols, rows int) windows.Coord { return windows.Coord{X: int16(cols), Y: int16(rows)} }

// environmentBlock builds the sorted, NUL-separated block CreateProcess expects.
func environmentBlock(env []string) *uint16 {
	sorted := append([]string(nil), env...)
	sort.Slice(sorted, func(i, j int) bool { return strings.ToUpper(sorted[i]) < strings.ToUpper(sorted[j]) })
	var block []uint16
	for _, entry := range sorted {
		if strings.ContainsRune(entry, 0) {
			continue
		}
		block = append(block, utf16.Encode([]rune(entry))...)
		block = append(block, 0)
	}
	if len(block) == 0 {
		block = append(block, 0)
	}
	block = append(block, 0)
	return &block[0]
}

func (p *Process) Pid() int                   { return p.pid }
func (p *Process) Read(b []byte) (int, error) { return p.output.Read(b) }
func (p *Process) Write(b []byte) (int, error) {
	return p.input.Write(b)
}
func (p *Process) Resize(cols, rows int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.console == 0 {
		return nil
	}
	return windows.ResizePseudoConsole(p.console, size(cols, rows))
}

// Interrupt sends Ctrl+C the way a terminal does: as input the console turns into
// CTRL_C_EVENT for the processes attached to it.
func (p *Process) Interrupt() error {
	_, err := p.input.Write([]byte{3})
	return err
}

// Kill ends the whole process tree at once.
func (p *Process) Kill() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job == 0 {
		return os.ErrClosed
	}
	return windows.TerminateJobObject(p.job, 1)
}

// Wait returns the exit code once the process has exited.
func (p *Process) Wait() (int, error) {
	<-p.exited
	return p.code, p.err
}

// Exited closes when the process has exited.
func (p *Process) Exited() <-chan struct{} { return p.exited }

// Close releases the console, the pipes and the job; closing the job ends any process
// still in it.
func (p *Process) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.closed = true
	p.closeConsoleLocked()
	p.input.Close()
	p.output.Close()
	if p.job != 0 {
		windows.CloseHandle(p.job)
		p.job = 0
	}
}
