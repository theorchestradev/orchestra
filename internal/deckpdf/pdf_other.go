//go:build !darwin

package deckpdf

import "errors"

// Write is only available on macOS for now.
func Write(pages []string, width, height int, path string) error {
	return errors.New("Downloading a deck as PDF is only available on macOS.")
}

// Document is only available on macOS for now.
func Document(html, path string) error {
	return errors.New("Downloading a document as PDF is only available on macOS.")
}
