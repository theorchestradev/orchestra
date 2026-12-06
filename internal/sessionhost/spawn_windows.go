//go:build windows

package sessionhost

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// startHost runs executable as the host without a console and outside the app's job, if
// the app runs in one, so it keeps running after the app quits.
func startHost(executable, dir string, env []string) error {
	start := func(flags uint32) error {
		cmd := exec.Command(executable, Flag, dir)
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
		if err := cmd.Start(); err != nil {
			return err
		}
		// Reap the host if it exits while the app is open, for example when another host won.
		go func() { _ = cmd.Wait() }()
		return nil
	}
	flags := uint32(windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS)
	// A job that forbids breakaway refuses the flag; the host then ends with that job.
	if err := start(flags | windows.CREATE_BREAKAWAY_FROM_JOB); err == nil {
		return nil
	}
	return start(flags)
}

// responsiblePID is 0 where no process answers for another one's privacy permissions.
func responsiblePID(int) int { return 0 }
