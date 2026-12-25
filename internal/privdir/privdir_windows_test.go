package privdir

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func junctionOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("cannot create junctions here: %v: %s", err, out)
	}
	fi, err := os.Lstat(link)
	if err != nil || !IsReparsePoint(fi) {
		t.Skipf("mklink /J made no reparse point: %v, %v", fi, err)
	}
}

func TestMkdirTempPrivateUsesTempInsideLocalAppData(t *testing.T) {
	local := t.TempDir()
	temp := filepath.Join(local, "Temp")
	if err := os.MkdirAll(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	dir, err := MkdirTempPrivate(temp, local, "ttv-shell-")
	if err != nil {
		t.Fatalf("MkdirTempPrivate: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if filepath.Dir(dir) != temp {
		t.Fatalf("dir = %q, want under %q", dir, temp)
	}
}

func TestMkdirTempPrivateFallsBackWhenTempOutsideLocalAppData(t *testing.T) {
	local := t.TempDir()
	sharedTemp := t.TempDir()
	dir, err := MkdirTempPrivate(sharedTemp, local, "ttv-shell-")
	if err != nil {
		t.Fatalf("MkdirTempPrivate: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	wantBase := filepath.Join(local, "ttv-tui", "run")
	if filepath.Dir(dir) != wantBase {
		t.Fatalf("dir = %q, want under %q", dir, wantBase)
	}
	if entries, err := os.ReadDir(sharedTemp); err != nil || len(entries) != 0 {
		t.Fatalf("sharedTemp touched: entries=%v err=%v", entries, err)
	}
}

func TestMkdirTempPrivateRefusesMissingLocalAppData(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	sharedTemp := t.TempDir()
	_, err := MkdirTempPrivate(sharedTemp, missing, "ttv-shell-")
	if err == nil {
		t.Fatal("accepted missing LOCALAPPDATA")
	}
	if entries, err := os.ReadDir(sharedTemp); err != nil || len(entries) != 0 {
		t.Fatalf("sharedTemp touched on error: entries=%v err=%v", entries, err)
	}
}

func TestMkdirTempPrivateRefusesJunctionFallback(t *testing.T) {
	local := t.TempDir()
	outside := t.TempDir()
	sharedTemp := t.TempDir()
	ttvDir := filepath.Join(local, "ttv-tui")
	if err := os.MkdirAll(ttvDir, 0o700); err != nil {
		t.Fatal(err)
	}
	junctionOrSkip(t, outside, filepath.Join(ttvDir, "run"))
	_, err := MkdirTempPrivate(sharedTemp, local, "ttv-shell-")
	if err == nil || !strings.Contains(err.Error(), "reparse point") {
		t.Fatalf("err = %v, want reparse point refusal", err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("wrote outside through junction: entries=%v err=%v", entries, err)
	}
}
