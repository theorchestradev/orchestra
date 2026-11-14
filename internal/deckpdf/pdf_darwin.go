//go:build darwin

// Package deckpdf prints a deck's HTML slides into one PDF with WebKit, so text stays text.
package deckpdf

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework Foundation -framework PDFKit -framework WebKit
#include <stdlib.h>
char *orchestraDeckPDF(const char **pages, int count, int width, int height, const char *path);
*/
import "C"
import (
	"errors"
	"unsafe"
)

// Write renders each HTML page at width×height points and saves them as one PDF at path.
func Write(pages []string, width, height int, path string) error {
	if len(pages) == 0 {
		return errors.New("The deck has no slides yet.")
	}
	list := make([]*C.char, len(pages))
	for i, page := range pages {
		list[i] = C.CString(page)
		defer C.free(unsafe.Pointer(list[i]))
	}
	target := C.CString(path)
	defer C.free(unsafe.Pointer(target))
	if message := C.orchestraDeckPDF(&list[0], C.int(len(pages)), C.int(width), C.int(height), target); message != nil {
		defer C.free(unsafe.Pointer(message))
		return errors.New(C.GoString(message))
	}
	return nil
}
