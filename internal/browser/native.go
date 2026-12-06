//go:build darwin || linux

package browser

/*
#include <stdlib.h>
void orchestraBrowserShow(char *id, char *url, double x, double y, double w, double h);
void orchestraBrowserHide(char *id);
void orchestraBrowserClose(char *id);
void orchestraBrowserCommand(char *id, char *command, char *url);
*/
import "C"
import "unsafe"

const supported = true

func cstrings(values ...string) ([]*C.char, func()) {
	out := make([]*C.char, len(values))
	for i, v := range values {
		out[i] = C.CString(v)
	}
	return out, func() {
		for _, p := range out {
			C.free(unsafe.Pointer(p))
		}
	}
}

// The platform functions copy their arguments before returning, so they are freed here.
func show(id, address string, r Rect) {
	s, free := cstrings(id, address)
	defer free()
	C.orchestraBrowserShow(s[0], s[1], C.double(r.X), C.double(r.Y), C.double(r.Width), C.double(r.Height))
}

func hide(id string) {
	s, free := cstrings(id)
	defer free()
	C.orchestraBrowserHide(s[0])
}

func closeView(id string) {
	s, free := cstrings(id)
	defer free()
	C.orchestraBrowserClose(s[0])
}

func command(id, name, address string) {
	s, free := cstrings(id, name, address)
	defer free()
	C.orchestraBrowserCommand(s[0], s[1], s[2])
}

//export orchestraBrowserEvent
func orchestraBrowserEvent(id, kind, address, title, message *C.char, loading, back, forward C.int, progress C.double) {
	emit(Event{
		ID:           C.GoString(id),
		Kind:         C.GoString(kind),
		URL:          C.GoString(address),
		Title:        C.GoString(title),
		Message:      C.GoString(message),
		Loading:      loading != 0,
		CanGoBack:    back != 0,
		CanGoForward: forward != 0,
		Progress:     float64(progress),
	})
}
