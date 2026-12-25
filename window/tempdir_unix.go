//go:build !windows

package main

import "os"

func createWindowTempDir() (string, error) {
	return os.MkdirTemp("", "ttv-shell-")
}
