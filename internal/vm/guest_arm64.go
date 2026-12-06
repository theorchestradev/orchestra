package vm

import "embed"

//go:embed guestbin/arm64
var guestFS embed.FS

const guestPath = "guestbin/arm64/orchestra-guest"
