//go:build !darwin || !arm64

package vm

import "errors"

func boot(Image, string, string) (machine, error) {
	return nil, errors.New("The bot's computer needs a Mac with Apple silicon.")
}
