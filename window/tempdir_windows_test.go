package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateWindowTempDirInsideLocalAppData(t *testing.T) {
	local := t.TempDir()
	temp := filepath.Join(local, "Temp")
	if err := os.MkdirAll(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("TEMP", temp)
	t.Setenv("TMP", temp)

	dir, err := createWindowTempDir()
	if err != nil {
		t.Fatalf("createWindowTempDir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if filepath.Dir(dir) != temp {
		t.Fatalf("dir = %q, want under %q", dir, temp)
	}
}

func TestCreateWindowTempDirFallsBackWhenTempIsShared(t *testing.T) {
	local := t.TempDir()
	shared := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("TEMP", shared)
	t.Setenv("TMP", shared)

	dir, err := createWindowTempDir()
	if err != nil {
		t.Fatalf("createWindowTempDir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	wantBase := filepath.Join(local, "ttv-tui", "run")
	if filepath.Dir(dir) != wantBase {
		t.Fatalf("dir = %q, want under %q", dir, wantBase)
	}
	if entries, err := os.ReadDir(shared); err != nil || len(entries) != 0 {
		t.Fatalf("shared temp dir touched: entries=%v err=%v", entries, err)
	}
}

func TestCreateWindowTempDirRefusesMissingLocalAppData(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	shared := t.TempDir()
	t.Setenv("LOCALAPPDATA", missing)
	t.Setenv("TEMP", shared)
	t.Setenv("TMP", shared)

	if _, err := createWindowTempDir(); err == nil {
		t.Fatal("accepted missing LOCALAPPDATA")
	}
}
