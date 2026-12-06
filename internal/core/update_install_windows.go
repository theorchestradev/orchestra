//go:build windows

package core

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// updateAsset names the Windows release asset. The zip holds a folder of the same name
// with orchestra.exe, like the Linux tarball.
func updateAsset(version string) string { return "Orchestra-" + version + "-windows-x86_64.zip" }

// installedPath returns the running executable. Windows lets a running executable be
// renamed, though not deleted, so swapInstalled can replace it in place.
func installedPath(executable string) (string, error) {
	if runtime.GOARCH != "amd64" {
		return "", errors.New("Releases include Windows builds for x86_64 only.")
	}
	return executable, nil
}

func unpackUpdate(ctx context.Context, archive, dir, version string) (string, error) {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return "", err
	}
	defer reader.Close()
	want := "Orchestra-" + version + "-windows-x86_64/orchestra.exe"
	for _, file := range reader.File {
		if file.Name != want || !file.Mode().IsRegular() {
			continue
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		src, err := file.Open()
		if err != nil {
			return "", err
		}
		defer src.Close()
		binary := filepath.Join(dir, "orchestra.exe")
		dst, err := os.OpenFile(binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if err != nil {
			return "", err
		}
		if _, err = io.Copy(dst, src); err != nil {
			dst.Close()
			return "", err
		}
		if err = dst.Close(); err != nil {
			return "", err
		}
		return binary, nil
	}
	return "", errors.New("The download does not contain orchestra.exe.")
}

// verifyUpdate checks that the executable runs and reports the expected version. Windows
// builds are not signed yet, so the checksum is their integrity check.
func verifyUpdate(ctx context.Context, path, _, version string) error {
	cmd := exec.CommandContext(ctx, path, "--version")
	hideConsole(cmd)
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != "Orchestra "+version {
		return fmt.Errorf("The update is not version %s.", version)
	}
	return nil
}

// relaunchCommand starts the executable again once this process has exited, so the new
// one can take the workspace lock. PowerShell is part of every supported Windows.
func relaunchCommand(pid int, path string) *exec.Cmd {
	script := "Wait-Process -Id " + strconv.Itoa(pid) + " -ErrorAction SilentlyContinue; Start-Process -FilePath '" + strings.ReplaceAll(path, "'", "''") + "'"
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	return cmd
}
