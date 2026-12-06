//go:build !arm64 && !amd64

package vm

import "embed"

// No guest agent is built for other architectures.
var guestFS embed.FS

const guestPath = "guestbin/orchestra-guest"
