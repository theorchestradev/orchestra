// Package agent is the protocol between Orchestra and the guest agent inside the bot's
// computer. Each vsock connection carries one JSON request and one JSON response.
package agent

import (
	"encoding/json"
	"io"
)

// Port is the vsock port the guest agent listens on.
const Port = 1024

// MaxOutput bounds a command's captured output so one reply cannot flood the host.
const MaxOutput = 64 << 10

type Request struct {
	Op      string `json:"op"` // "ping" or "exec"
	Command string `json:"command,omitempty"`
	Timeout int    `json:"timeout,omitempty"` // Seconds.
}

type Response struct {
	Error     string `json:"error,omitempty"`
	Output    string `json:"output,omitempty"`
	Exit      int    `json:"exit"`
	TimedOut  bool   `json:"timedOut,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

func Write(w io.Writer, v any) error { return json.NewEncoder(w).Encode(v) }

func Read(r io.Reader, v any) error {
	return json.NewDecoder(io.LimitReader(r, 4*MaxOutput)).Decode(v)
}
