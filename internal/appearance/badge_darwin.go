//go:build darwin

package appearance

/*
#include <stdlib.h>
void orchestraSetDockBadge(const char *label);
*/
import "C"
import "unsafe"

// SetDockBadge shows label on the Dock icon; "" removes the badge.
func SetDockBadge(label string) {
	text := C.CString(label)
	defer C.free(unsafe.Pointer(text))
	C.orchestraSetDockBadge(text)
}
