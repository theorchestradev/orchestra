package vm

import "embed"

//go:embed guestbin/amd64
var guestFS embed.FS

const guestPath = "guestbin/amd64/orchestra-guest"
