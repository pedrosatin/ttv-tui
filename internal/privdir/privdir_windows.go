package privdir

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func LocalAppData() (string, error) {
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(home, "AppData", "Local"), nil
}

func CheckInsideLocalAppData(dir, localAppData string) error {
	root, err := os.Stat(localAppData)
	if err != nil {
		return fmt.Errorf("session directory %q: %w", dir, err)
	}
	rootLink, err := os.Lstat(localAppData)
	if err != nil {
		return fmt.Errorf("session directory %q: %w", dir, err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("session directory %q: %w", dir, err)
	}
	for current := abs; ; {
		fi, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("session directory %q: %w", dir, err)
		}
		if os.SameFile(fi, root) || os.SameFile(fi, rootLink) {
			return nil
		}
		if IsReparsePoint(fi) {
			return fmt.Errorf("session directory %q goes through reparse point %q", dir, current)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return fmt.Errorf("session directory %q is outside %q", dir, localAppData)
		}
		current = parent
	}
}

func IsReparsePoint(fi os.FileInfo) bool {
	attrs, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return !ok || attrs.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func MkdirTempPrivate(tempDir, localAppData, pattern string) (string, error) {
	if tempDir == "" {
		tempDir = os.TempDir()
	}
	if err := CheckInsideLocalAppData(tempDir, localAppData); err == nil {
		dir, err := os.MkdirTemp(tempDir, pattern)
		if err != nil {
			return "", err
		}
		if err := CheckInsideLocalAppData(dir, localAppData); err != nil {
			return "", err
		}
		return dir, nil
	}
	if err := CheckInsideLocalAppData(localAppData, localAppData); err != nil {
		return "", fmt.Errorf("private temp directory unavailable: %w", err)
	}
	base := filepath.Join(localAppData, "ttv-tui", "run")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", fmt.Errorf("create private temp base %q: %w", base, err)
	}
	if err := CheckInsideLocalAppData(base, localAppData); err != nil {
		return "", fmt.Errorf("private temp base %q refused: %w", base, err)
	}
	dir, err := os.MkdirTemp(base, pattern)
	if err != nil {
		return "", fmt.Errorf("create private temp dir in %q: %w", base, err)
	}
	if err := CheckInsideLocalAppData(dir, localAppData); err != nil {
		return "", fmt.Errorf("private temp dir %q refused: %w", dir, err)
	}
	return dir, nil
}
