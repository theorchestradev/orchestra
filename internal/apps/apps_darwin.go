//go:build darwin

package apps

/*
#cgo LDFLAGS: -framework AppKit -framework Foundation
#include <stdlib.h>
char *orchestraApplicationPath(const char *bundleID);
char *orchestraDefaultBrowserPath(void);
void *orchestraApplicationIcon(const char *path, int size, int *length);
*/
import "C"
import (
	"encoding/base64"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"
)

const fileManagerName = "Finder"

// Icons are drawn once per app location for the life of the process.
var (
	iconsMu sync.Mutex
	icons   = map[string]string{}
)

// Installed lists the known apps Launch Services can find, with their icons.
func Installed() []App {
	result := []App{}
	for _, app := range knownApps {
		if bundleID, path := resolve(app); bundleID != "" {
			result = append(result, App{ID: app.id, Name: app.name, Kind: app.kind, Icon: icon(path)})
		}
	}
	return result
}

// defaultBrowser is the location of the user's default web browser, or "".
func defaultBrowser() string {
	location := C.orchestraDefaultBrowserPath()
	if location == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(location))
	return C.GoString(location)
}

// resolve returns the first of the app's bundle identifiers that is installed, and its location.
func resolve(app known) (bundleID, path string) {
	for _, id := range app.bundleIDs {
		value := C.CString(id)
		location := C.orchestraApplicationPath(value)
		C.free(unsafe.Pointer(value))
		if location != nil {
			defer C.free(unsafe.Pointer(location))
			return id, C.GoString(location)
		}
	}
	return "", ""
}

func icon(path string) string {
	iconsMu.Lock()
	defer iconsMu.Unlock()
	if data, ok := icons[path]; ok {
		return data
	}
	value := C.CString(path)
	defer C.free(unsafe.Pointer(value))
	var length C.int
	// 32 pixels keeps 16-point icons sharp on Retina displays.
	bytes := C.orchestraApplicationIcon(value, 32, &length)
	data := ""
	if bytes != nil {
		data = "data:image/png;base64," + base64.StdEncoding.EncodeToString(C.GoBytes(bytes, length))
		C.free(bytes)
	}
	icons[path] = data
	return data
}

// Open asks Launch Services to open folder with the app, or starts the app's bundled executable
// on it without waiting for it to quit.
func Open(id, folder string) error {
	app, ok := find(id)
	if !ok {
		return errors.New("Unknown app.")
	}
	bundleID, path := resolve(app)
	if bundleID == "" {
		return errors.New(app.name + " is not installed.")
	}
	if app.bundleExecutable != "" {
		cmd := exec.Command(filepath.Join(path, app.bundleExecutable), arguments(app, folder)...)
		cmd.Dir = folder
		if err := cmd.Start(); err != nil {
			return err
		}
		go cmd.Wait()
		return nil
	}
	if out, err := exec.Command("open", "-b", bundleID, folder).CombinedOutput(); err != nil {
		if message := strings.TrimSpace(string(out)); message != "" {
			return errors.New(message)
		}
		return err
	}
	return nil
}
