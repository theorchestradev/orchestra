//go:build !darwin

package deckpdf

import "errors"

// Write is only available on macOS for now.
func Write(pages []string, width, height int, path string) error {
	return errors.New("Downloading a deck as PDF is only available on macOS.")
}

// Images is only available on macOS for now.
func Images(pages []string, width, height int, folder string) error {
	return errors.New("Downloading a deck as PowerPoint is only available on macOS.")
}

// Document is only available on macOS for now.
func Document(html, path string) error {
	return errors.New("Downloading a document as PDF is only available on macOS.")
}
