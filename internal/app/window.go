package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

// windowBinary is the single-window host, installed next to ttv-tui.
const windowBinary = "ttv-tui-window"

// probeExitVideo is the --probe exit status of a window that opened but whose
// libmpv could not create the video render context (window/main.go keeps the
// same value).
const probeExitVideo = 3

// Exit statuses of a probe that never reached main because a library was
// missing or incompatible: the Windows loader (STATUS_DLL_NOT_FOUND and
// STATUS_ENTRYPOINT_NOT_FOUND) and the glibc loader (127).
const (
	exitDLLNotFound        = 0xC0000135
	exitEntryPointNotFound = 0xC0000139
	exitLoaderNotFound     = 127
)

// probeSlowAfter is when a probe still running gets a line on stderr, so a long
// first run does not look like a hang.
const probeSlowAfter = 3 * time.Second

// probeTimeout bounds the --probe. A probe that works answers in well under a
// second, so the deadline only matters when something holds it. On Windows the
// first load of the window has the antivirus scan the bundled libmpv (about
// 125 MB) before main runs, which took longer than the 5 s the probe used to
// get; macOS checks a fresh download with Gatekeeper the same way. There the
// deadline is 30 s. Elsewhere nothing scans the libraries on load, and 5 s
// keeps a stuck display server from holding the start.
func probeTimeout(goos string) time.Duration {
	switch goos {
	case "windows", "darwin":
		return 30 * time.Second
	}
	return 5 * time.Second
}

// windowOutcome tells how the attempt to open the window ended.
type windowOutcome int

const (
	// windowSkipped: the app never tried. It runs with --terminal or inside the
	// window, no display is around, or no window is installed next to it.
	windowSkipped windowOutcome = iota
	// windowOpened: the probe passed and the window took over.
	windowOpened
	// windowProbeTimeout: the probe did not answer within probeTimeout.
	windowProbeTimeout
	// windowVideoFailed: the window opened, but libmpv could not create the
	// video context on its OpenGL (a VM without a usable GPU).
	windowVideoFailed
	// windowLibraryMissing: the window did not start for lack of a library
	// (libmpv or SDL3) next to it, or with one of the wrong version.
	windowLibraryMissing
	// windowFailed: any other probe failure, or a window that did not start.
	windowFailed
)

// noticeKey is the catalog key of the status bar notice that tells why the app
// stayed in the terminal, or "" when there is nothing to tell.
func (o windowOutcome) noticeKey() string {
	switch o {
	case windowProbeTimeout:
		return "app.window_fallback_timeout"
	case windowVideoFailed:
		return "app.window_fallback_video"
	case windowLibraryMissing:
		return "app.window_fallback_library"
	case windowFailed:
		return "app.window_fallback_failed"
	default:
		return ""
	}
}

// windowNotice is the localized notice for o; the timeout one carries the
// deadline of this system in seconds.
func windowNotice(cat *i18n.Catalog, o windowOutcome) string {
	key := o.noticeKey()
	if key == "" {
		return ""
	}
	if o == windowProbeTimeout {
		return fmt.Sprintf(cat.T(key), int(probeTimeout(runtime.GOOS)/time.Second))
	}
	return cat.T(key)
}

// installedWindow returns the window executable next to this one, or "". Only the
// sibling counts: a window found on PATH could belong to another version. On
// Windows it may also sit in a ttv-tui-window folder beside this binary, with
// its DLLs, so they stay off the user's PATH.
func installedWindow() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return findInstalledWindow(filepath.Dir(exe), runtime.GOOS)
}

func findInstalledWindow(dir, goos string) string {
	candidates := []string{filepath.Join(dir, windowBinary)}
	if goos == "windows" {
		candidates = []string{
			filepath.Join(dir, windowBinary+".exe"),
			filepath.Join(dir, windowBinary, windowBinary+".exe"),
		}
	}
	for _, path := range candidates {
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path
		}
	}
	return ""
}

// openWindow starts the window and reports how the attempt ended. Anything
// short of a confirmed window leaves the app in the terminal, as it always
// worked. The probe's stderr, and a line when it is slow, go to the log.
func openWindow(opts Options, cat *i18n.Catalog) windowOutcome {
	if opts.Terminal || os.Getenv(videoHostEnv) != "" || !hasDisplay() {
		return windowSkipped
	}
	path := installedWindow()
	if path == "" {
		return windowSkipped
	}
	var log io.Writer = os.Stderr
	if opts.Log != nil {
		log = opts.Log
	}
	log = &lockedWriter{w: log}
	slow := func() {
		if cat != nil {
			_, _ = fmt.Fprintln(log, cat.T("app.window_probe_slow"))
		}
	}
	if o := runProbe(path, probeTimeout(runtime.GOOS), log, slow); o != windowOpened {
		return o
	}
	var args []string
	if opts.Lang != "" {
		args = append(args, "--lang", opts.Lang)
	}
	cmd := exec.Command(path, args...)
	// The window runs this same ttv-tui, wherever each of them is installed.
	if exe, err := os.Executable(); err == nil {
		cmd.Env = append(os.Environ(), "TTV_WINDOW_TUI="+exe)
	}
	cmd.Stderr = os.Stderr
	detachWindow(cmd)
	if cmd.Start() != nil {
		return windowFailed
	}
	_ = cmd.Process.Release()
	return windowOpened
}

// runProbe runs path --probe within timeout, with its stderr on stderr, and
// calls slow once if it is still running after probeSlowAfter.
func runProbe(path string, timeout time.Duration, stderr io.Writer, slow func()) windowOutcome {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	probe := exec.CommandContext(ctx, path, "--probe")
	probe.Stderr = stderr
	// A killed probe returns at once even if something else holds its stderr.
	probe.WaitDelay = time.Second
	if slow != nil {
		t := time.AfterFunc(probeSlowAfter, slow)
		defer t.Stop()
	}
	err := probe.Run()
	return probeOutcome(err, ctx.Err())
}

// probeOutcome classifies the result of a probe: err from running it, ctxErr
// from its deadline.
func probeOutcome(err, ctxErr error) windowOutcome {
	if err == nil {
		return windowOpened
	}
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return windowProbeTimeout
	}
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) {
		switch code := exit.ExitCode(); {
		case code == probeExitVideo:
			return windowVideoFailed
		case code == exitLoaderNotFound, uint32(code) == exitDLLNotFound, uint32(code) == exitEntryPointNotFound:
			return windowLibraryMissing
		}
	}
	return windowFailed
}

// lockedWriter serializes the probe's stderr and the slow-probe line.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// hasDisplay skips the probe where no window can open: a Linux or BSD console
// without Wayland or X11. Windows and macOS leave the answer to the probe.
func hasDisplay() bool {
	switch runtime.GOOS {
	case "windows", "darwin":
		return true
	}
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != ""
}
