package core

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Files attached to a chat or bot message show as thumbnails or file chips in the composer
// and in the conversation. The user opens one with its default app.

// readAttachmentImage reads an attached image and returns its bytes and media type. Only the
// image types agents accept qualify; the type comes from the bytes, not the name.
func readAttachmentImage(path string) ([]byte, string, error) {
	if !filepath.IsAbs(path) {
		return nil, "", errors.New("The attachment path must be absolute.")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", errors.New("The attached file could not be opened.")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", errors.New("The attachment is not a regular file.")
	}
	if info.Size() > maxPastedImage {
		return nil, "", errors.New("The image is larger than 20 MB.")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPastedImage+1))
	if err != nil {
		return nil, "", errors.New("The attached file could not be read.")
	}
	mediaType := http.DetectContentType(data)
	if pastedImageExtensions[mediaType] == "" || len(data) > maxPastedImage {
		return nil, "", errors.New("Only PNG, JPEG, GIF and WebP images can be attached.")
	}
	return data, mediaType, nil
}

// AttachmentPreview returns an attached image as a data URL for its thumbnail.
func AttachmentPreview(path string) (string, error) {
	data, mediaType, err := readAttachmentImage(path)
	if err != nil {
		return "", err
	}
	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// AttachmentTarget checks a file the user wants to open from a message. Folders and
// executables are revealed in the file manager instead of run.
func AttachmentTarget(path string) (reveal bool, err error) {
	if !filepath.IsAbs(path) {
		return false, errors.New("The attachment path must be absolute.")
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, errors.New("The attached file no longer exists.")
	}
	runnable := info.Mode()&0111 != 0 || runnableExtensions[strings.ToLower(filepath.Ext(path))]
	return !info.Mode().IsRegular() || runnable, nil
}

// Windows has no executable bit, and macOS runs some scripts by their extension.
var runnableExtensions = map[string]bool{
	".app": true, ".bat": true, ".cmd": true, ".com": true, ".command": true, ".exe": true, ".jar": true,
	".lnk": true, ".msi": true, ".pkg": true, ".ps1": true, ".scpt": true, ".sh": true, ".terminal": true,
	".tool": true, ".vbs": true, ".workflow": true,
}
