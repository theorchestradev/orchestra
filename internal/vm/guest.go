package vm

import "errors"

// guestAgent is the Linux build of cmd/orchestra-guest for this app's architecture, which
// make build places in guestbin/<arch> and guest_<arch>.go embeds.
func guestAgent() ([]byte, error) {
	data, err := guestFS.ReadFile(guestPath)
	if err != nil {
		return nil, errors.New("This build does not include the computer's guest agent. Build Orchestra with make build.")
	}
	return data, nil
}
