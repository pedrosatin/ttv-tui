package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/filelock"
)

func TestConfigTargetLock(t *testing.T) {
	target := filepath.Join(t.TempDir(), "config.toml")
	check := func(path string) {
		t.Helper()
		release, err := filelock.Lock(target)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := release(); err != nil {
				t.Error(err)
			}
		}()
		if err := SaveTo(path, Config{}); !errors.Is(err, os.ErrExist) {
			t.Errorf("SaveTo with target locked: %v", err)
		}
		err = Update(path, func(*Config) error { t.Error("updated while target locked"); return nil })
		if !errors.Is(err, os.ErrExist) {
			t.Errorf("Update with target locked: %v", err)
		}
	}
	check(target)
	if err := SaveTo(target, Config{}); err != nil {
		t.Fatal(err)
	}
	check(target)
	link := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Skip(err)
	}
	check(link)
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	err := Update(link, func(*Config) error { t.Error("updated dangling link"); return nil })
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Update dangling link: %v", err)
	}
}
