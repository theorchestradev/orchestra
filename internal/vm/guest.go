package vm

import (
	"embed"
	"errors"
)

//go:embed guestbin
var guestFS embed.FS

// guestAgent is the Linux build of cmd/orchestra-guest that make build places in guestbin.
func guestAgent() ([]byte, error) {
	data, err := guestFS.ReadFile("guestbin/orchestra-guest")
	if err != nil {
		return nil, errors.New("This build does not include the computer's guest agent. Build Orchestra with make build.")
	}
	return data, nil
}
