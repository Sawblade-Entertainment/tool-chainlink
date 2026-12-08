//go:build !windows

package main

import "errors"

// addToUserPath is Windows only; other systems get a line in their rc file.
func addToUserPath(string) (bool, error) {
	return false, errors.New("the user PATH registry value only exists on Windows")
}

func userPathHas(string) bool { return false }

func keepConsoleOpen() {}
