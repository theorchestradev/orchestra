//go:build !darwin && !linux

package vm

import "errors"

func boot(Image, string, string) (machine, error) {
	return nil, errors.New("The bot's computer needs macOS or Linux.")
}
