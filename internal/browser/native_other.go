//go:build !darwin && !linux

package browser

const supported = false

func show(string, string, Rect)      {}
func hide(string)                    {}
func closeView(string)               {}
func command(string, string, string) {}
