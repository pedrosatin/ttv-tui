//go:build unix

package player

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	"github.com/pedrosatin/ttv-tui/internal/config"
)

func TestRuntimeBasePrivacy(t *testing.T) {
	for _, tc := range []struct {
		name         string
		mode         os.FileMode
		symlink      bool
		wantFallback bool
	}{
		{"shared", 0o777, false, true},
		{"sticky", os.ModeSticky | 0o777, false, true},
		{"group", 0o710, false, true},
		{"other", 0o701, false, true},
		{"symlink", 0o700, true, true},
		{"private", 0o700, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := privateDir(t)
			if err := os.Chmod(base, tc.mode); err != nil {
				t.Fatal(err)
			}
			runtimeDir := base
			if tc.symlink {
				runtimeDir = filepath.Join(privateDir(t), "link")
				if err := os.Symlink(base, runtimeDir); err != nil {
					t.Fatal(err)
				}
			}
			fallback := privateDir(t)
			restore := setFallbackBaseDirForTest(fallback)
			t.Cleanup(restore)
			mgr := newTestManager(t, "play", Options{RuntimeDir: runtimeDir})
			gen, err := mgr.Start(testTarget("privacy"))
			if err != nil {
				t.Fatal(err)
			}
			waitForState(t, mgr.Events(), gen, catalog.PlayerStatePlaying, 5*time.Second)
			mgr.mu.Lock()
			dir := mgr.session.dir
			mgr.mu.Unlock()
			wantBase := runtimeDir
			if tc.wantFallback {
				wantBase = fallback
			}
			if filepath.Dir(dir) != wantBase {
				t.Errorf("session used rejected runtime base; fallback = %v", tc.wantFallback)
			}
			if tc.wantFallback {
				entries, err := os.ReadDir(base)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Error("rejected base contains session files")
				}
			}
			mgr.Stop()
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("session directory remains after Stop: %v", err)
			}
		})
	}
}

func TestRuntimeBaseForeignOwner(t *testing.T) {
	base := privateDir(t)
	if err := os.Chown(base, os.Geteuid()+1, -1); err != nil {
		if errors.Is(err, os.ErrPermission) {
			t.Skipf("cannot create a foreign-owned base: %v", err)
		}
		t.Fatal(err)
	}
	fallback := privateDir(t)
	restore := setFallbackBaseDirForTest(fallback)
	t.Cleanup(restore)
	l, err := prepareSession(base, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(l.Dir) })
	if filepath.Dir(l.Dir) != fallback {
		t.Error("session used foreign-owned base")
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Error("rejected base contains session files")
	}
}

// squatDir cria dir com modo 0755, como faria outro usuário local. O sandbox de
// teste tem um só uid: os bits de grupo e outros caem na mesma checagem que um
// dono estranho.
func squatDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

// Outro usuário ocupa em /tmp os nomes que o app usava: o diretório de runtime
// sem XDG_RUNTIME_DIR e os fallbacks ttv-tui-<pid>-<gen>. A sessão abre mesmo
// assim, num diretório novo e privado, e o streamlink é iniciado.
func TestSessaoAbreComNomesOcupadosEmTmp(t *testing.T) {
	skipWithoutSocketFile(t)
	base, err := os.MkdirTemp("/tmp", "squat-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	useTempDir(t, base)
	t.Setenv("XDG_RUNTIME_DIR", "")

	runtimeDir := config.RuntimeDir()
	if runtimeDir != filepath.Join(base, "ttv-tui") {
		t.Fatalf("RuntimeDir = %q, want it under the isolated temp dir %q", runtimeDir, base)
	}
	squatDir(t, runtimeDir)
	for gen := 1; gen <= 3; gen++ {
		squatDir(t, filepath.Join(base, fmt.Sprintf("ttv-tui-%d-%d", os.Getpid(), gen)))
	}

	var spawned atomic.Int32
	play := helperCommand("play")
	mgr := New(Options{
		Command: func(target Target, socket string) *exec.Cmd {
			spawned.Add(1)
			return play(target, socket)
		},
		SocketWait: 5 * time.Second,
		StopWait:   500 * time.Millisecond,
	})
	t.Cleanup(mgr.Close)

	for range 2 {
		gen, err := mgr.Start(testTarget("squat"))
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		waitForState(t, mgr.Events(), gen, catalog.PlayerStatePlaying, 5*time.Second)
		mgr.mu.Lock()
		dir := mgr.session.dir
		mgr.mu.Unlock()
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Fatalf("session dir %q: %v, %v; want a 0700 directory", dir, fi, err)
		}
		if filepath.Dir(dir) != base || !strings.HasPrefix(filepath.Base(dir), fmt.Sprintf("ttv-tui-%d-", gen)) {
			t.Fatalf("session dir = %q, want %s/ttv-tui-%d-<aleatório>", dir, base, gen)
		}
	}
	if got := spawned.Load(); got != 2 {
		t.Fatalf("streamlink started %d times, want 2", got)
	}
	mgr.Stop()
}

func TestPreviewParentPrivacy(t *testing.T) {
	for _, tc := range []struct {
		name         string
		mode         os.FileMode
		symlink      bool
		wantFallback bool
	}{
		{"shared", 0o777, false, true},
		{"sticky", os.ModeSticky | 0o777, false, true},
		{"sticky_group", os.ModeSticky | 0o770, false, true},
		{"group", 0o750, false, true},
		{"other", 0o705, false, true},
		{"symlink", 0o700, true, true},
		{"private", 0o700, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			realBase := privateDir(t)
			if err := os.Chmod(realBase, tc.mode); err != nil {
				t.Fatal(err)
			}
			parentDir := realBase
			if tc.symlink {
				parentDir = filepath.Join(privateDir(t), "link")
				if err := os.Symlink(realBase, parentDir); err != nil {
					t.Fatal(err)
				}
			}
			fallback := privateDir(t)
			restore := setFallbackBaseDirForTest(fallback)
			t.Cleanup(restore)

			mgr := NewPreview(Options{
				RuntimeDir: parentDir,
				Command:    helperCommand("play"),
				SocketWait: 5 * time.Second,
				StopWait:   500 * time.Millisecond,
			})
			t.Cleanup(mgr.Close)

			gen, err := mgr.Start(testTarget("preview-privacy"))
			if err != nil {
				t.Fatal(err)
			}
			waitForState(t, mgr.Events(), gen, catalog.PlayerStatePlaying, 5*time.Second)
			mgr.mu.Lock()
			dir := mgr.session.dir
			mgr.mu.Unlock()

			if tc.wantFallback {
				if filepath.Dir(dir) != fallback {
					t.Errorf("preview used rejected parent %q: got dir %q, want under %q", parentDir, dir, fallback)
				}
				if !strings.HasPrefix(filepath.Base(dir), fmt.Sprintf("ttv-tui-preview-%d-", gen)) {
					t.Errorf("preview fallback dir = %q, want ttv-tui-preview-%d-<rand>", dir, gen)
				}
				entries, err := os.ReadDir(realBase)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Errorf("rejected parent contains entries: %v", entries)
				}
			} else {
				wantParent := filepath.Join(parentDir, previewSubdir)
				if filepath.Dir(dir) != wantParent {
					t.Errorf("preview dir = %q, want under %q", dir, wantParent)
				}
			}
			mgr.Stop()
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("preview session directory remains after Stop: %v", err)
			}
		})
	}
}

func TestPreviewAndMainWithNonPrivateSharedParent(t *testing.T) {
	skipWithoutSocketFile(t)
	for _, tc := range []struct {
		name string
		mode os.FileMode
	}{
		{"world_writable", 0o777},
		{"sticky_world_writable", os.ModeSticky | 0o777},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := os.MkdirTemp("/tmp", "shared-parent-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(base) })
			useTempDir(t, base)
			t.Setenv("XDG_RUNTIME_DIR", "")

			shared := config.RuntimeDir()
			if err := os.Mkdir(shared, 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(shared, tc.mode); err != nil {
				t.Fatal(err)
			}

			mainMgr := New(Options{
				Command:    helperCommand("play"),
				SocketWait: 5 * time.Second,
				StopWait:   500 * time.Millisecond,
			})
			t.Cleanup(mainMgr.Close)
			mainGen, err := mainMgr.Start(testTarget("main"))
			if err != nil {
				t.Fatalf("main Start: %v", err)
			}
			waitForState(t, mainMgr.Events(), mainGen, catalog.PlayerStatePlaying, 5*time.Second)
			mainMgr.mu.Lock()
			mainDir := mainMgr.session.dir
			mainMgr.mu.Unlock()
			if filepath.Dir(mainDir) != base || !strings.HasPrefix(filepath.Base(mainDir), fmt.Sprintf("ttv-tui-%d-", mainGen)) {
				t.Fatalf("main dir = %q, want fallback under %q", mainDir, base)
			}
			mainMgr.Stop()
			if _, err := os.Stat(mainDir); !os.IsNotExist(err) {
				t.Fatalf("main dir remains after Stop: %v", err)
			}

			prevMgr := NewPreview(Options{
				Command:    helperCommand("play"),
				SocketWait: 5 * time.Second,
				StopWait:   500 * time.Millisecond,
			})
			t.Cleanup(prevMgr.Close)
			prevGen, err := prevMgr.Start(testTarget("prev"))
			if err != nil {
				t.Fatalf("preview Start: %v", err)
			}
			waitForState(t, prevMgr.Events(), prevGen, catalog.PlayerStatePlaying, 5*time.Second)
			prevMgr.mu.Lock()
			prevDir := prevMgr.session.dir
			prevMgr.mu.Unlock()
			if filepath.Dir(prevDir) != base || !strings.HasPrefix(filepath.Base(prevDir), fmt.Sprintf("ttv-tui-preview-%d-", prevGen)) {
				t.Fatalf("preview dir = %q, want fallback under %q", prevDir, base)
			}
			if entries, err := os.ReadDir(shared); err != nil || len(entries) != 0 {
				t.Fatalf("shared parent %q touched: entries=%v err=%v", shared, entries, err)
			}
			prevMgr.Stop()
			if _, err := os.Stat(prevDir); !os.IsNotExist(err) {
				t.Fatalf("preview dir remains after Stop: %v", err)
			}
		})
	}
}

func TestPreviewUsesNormalXDGRuntimeDir(t *testing.T) {
	skipWithoutSocketFile(t)
	xdg, err := os.MkdirTemp("/tmp", "xdg-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(xdg) })
	t.Setenv("XDG_RUNTIME_DIR", xdg)

	mgr := NewPreview(Options{
		Command:    helperCommand("play"),
		SocketWait: 5 * time.Second,
		StopWait:   500 * time.Millisecond,
	})
	t.Cleanup(mgr.Close)
	gen, err := mgr.Start(testTarget("xdg-prev"))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitForState(t, mgr.Events(), gen, catalog.PlayerStatePlaying, 5*time.Second)
	mgr.mu.Lock()
	dir := mgr.session.dir
	mgr.mu.Unlock()
	wantParent := filepath.Join(xdg, "ttv-tui", previewSubdir)
	if filepath.Dir(dir) != wantParent {
		t.Fatalf("preview dir = %q, want under %q", dir, wantParent)
	}
	mgr.Stop()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("preview dir remains after Stop: %v", err)
	}
}
