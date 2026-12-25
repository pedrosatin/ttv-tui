package main

import (
	"fmt"
	"os"

	"github.com/pedrosatin/ttv-tui/internal/privdir"
)

func createWindowTempDir() (string, error) {
	local, err := privdir.LocalAppData()
	if err != nil {
		return "", fmt.Errorf("window temp directory: %w", err)
	}
	return privdir.MkdirTempPrivate(os.TempDir(), local, "ttv-shell-")
}
