// ttv-tui-window hosts the TUI (PTY + terminal emulator) and the video (libmpv) in
// one window. A shim named "mpv" on the child's PATH hands streamlink's stdin and
// the IPC path to the embedded core, so the TUI drives the player as it always did.
package main

/*
#cgo !windows,!darwin pkg-config: sdl3 mpv gl
#cgo darwin pkg-config: sdl3 mpv
#cgo darwin CFLAGS: -DGL_SILENCE_DEPRECATION
#cgo darwin LDFLAGS: -framework OpenGL
#cgo windows pkg-config: sdl3 mpv
#cgo windows LDFLAGS: -lopengl32
#include "bridge.h"
*/
import "C"

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/x/vt"
)

func init() { runtime.LockOSThread() }

// probeExitVideo is the --probe exit status when the window opened but libmpv
// could not create its render context. ttv-tui (internal/app/window.go) reads it
// to tell the user why it stayed in the terminal; both sides keep the value.
const probeExitVideo = 3

// calledAsMpv reports whether this binary runs as the shim. On Windows the
// streamlink lookup (shutil.which with PATHEXT) may call it mpv.EXE or mpv.COM.
func calledAsMpv(arg0 string) bool {
	name := strings.ToLower(filepath.Base(arg0))
	name = strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".com")
	return name == "mpv"
}

func main() {
	if calledAsMpv(os.Args[0]) {
		shimMain()
		return
	}
	var tui string
	if len(os.Args) != 2 || os.Args[1] != "--probe" {
		var err error
		tui, err = resolveTUI(os.Getenv, os.Executable, os.UserHomeDir, os.Stat)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	// Registrado antes dos outros defers, roda depois deles: a sondagem que sai
	// com um código próprio ainda fecha a janela e apaga o diretório.
	probeExit := 0
	defer func() {
		if probeExit != 0 {
			os.Exit(probeExit)
		}
	}()
	loadTheme()
	app_id := os.Getenv("TTV_WINDOW_APPID")
	if app_id == "" {
		app_id = "ttv-tui"
	}

	dir, err := os.MkdirTemp("", "ttv-shell-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	// The TUI looks up mpv only in absolute PATH entries, so a relative TMPDIR
	// would hide the shim.
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	binDir := filepath.Join(dir, "bin")
	_ = os.Mkdir(binDir, 0o755)
	exe, _ := os.Executable()
	ctlPath := filepath.Join(dir, "ctl.sock")
	testPath := testSocketPath()

	fatal := func(args ...any) {
		fmt.Fprintln(os.Stderr, args...)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}
	ctlLn, err := net.ListenUnix("unix", &net.UnixAddr{Name: ctlPath, Net: "unix"})
	if err != nil {
		fatal("control socket path:", err)
	}
	defer func() { _ = ctlLn.Close() }()
	layoutPath := filepath.Join(dir, "layout.sock")
	layoutLn, err := net.Listen("unix", layoutPath)
	if err != nil {
		fatal("layout socket path:", err)
	}
	defer func() { _ = layoutLn.Close() }()
	cApp := C.CString(app_id)
	cHint := C.CString("SDL_APP_ID")
	C.SDL_SetHint(cHint, cApp)
	if runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != "" {
		drv, wl := C.CString("SDL_VIDEO_DRIVER"), C.CString("wayland")
		C.SDL_SetHint(drv, wl)
	}
	if !C.SDL_Init(C.SDL_INIT_VIDEO | C.SDL_INIT_EVENTS) {
		fatal(C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_Quit()
	title := C.CString("ttv-tui")
	win := C.make_window(title)
	if win == nil {
		fatal("window:", C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_DestroyWindow(win)
	gl := C.SDL_GL_CreateContext(win)
	if gl == nil {
		fatal("GL context:", C.GoString(C.SDL_GetError()))
	}
	defer C.SDL_GL_DestroyContext(gl)
	C.init_gl_extensions()

	scale := float64(C.SDL_GetWindowDisplayScale(win))
	pt := fontPoints(os.Getenv("TTV_WINDOW_PT"))
	fs, err := scaledFontSet(pt, scale)
	if err != nil {
		fatal(err)
	}

	// Probe uses the same window, GL context and font metrics as normal startup,
	// and creates the libmpv render context a session would.
	if len(os.Args) == 2 && os.Args[1] == "--probe" {
		if C.probe_video(win) == 0 {
			fmt.Fprintln(os.Stderr, "probe: libmpv render context failed")
			probeExit = probeExitVideo
		}
		return
	}
	// The shim comes after the probe: on Windows it is a copy of this binary.
	if err := installShim(exe, binDir); err != nil {
		fatal("mpv shim:", err)
	}
	C.SDL_GL_SetSwapInterval(1)
	C.SDL_StartTextInput(win)
	C.reg_events()

	a := &app{win: win, fs: fs, pt: pt, ctlq: make(chan ctlMsg, 16), fbq: make(chan fbReq, 4), paintReq: make(chan struct{}, 1), dirtyY1: -1, testing: testPath != ""}
	go a.painter()
	a.readGL()
	a.term = vt.NewSafeEmulator(80, 24)
	a.relayout()
	go a.serveCtl(ctlLn)
	if testPath != "" {
		_ = os.Remove(testPath)
		a.startTest(testPath)
	}
	go a.serveLayout(layoutLn)

	a.cmd = exec.Command(tui, os.Args[1:]...)
	a.cmd.Env = append(tuiEnvironment(os.Environ()),
		"PATH="+shimPATH(binDir, filepath.Dir(exe), os.Getenv("PATH")),
		"TTV_WINDOW_SOCK="+ctlPath,
		"TTV_TUI_VIDEO_HOST="+layoutPath,
		"TERM=xterm-256color", "COLORTERM=truecolor")
	ptmx, err := startPTY(a.cmd, a.cols, a.rows, a.pw, a.ph)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pty:", err)
		os.Exit(1)
	}
	a.ptmx = ptmx
	a.inputq = make(chan []byte, 64)
	go a.pumpInput()
	defer func() { _ = ptmx.Close() }()
	go a.pumpPTY()
	go a.pumpReplies()
	tuiDone := make(chan struct{})
	go func() {
		_ = a.cmd.Wait()
		close(tuiDone)
		C.push_quit()
	}()

	var ev C.SDL_Event
	for !a.quit {
		wait := C.Sint32(-1)
		if a.panelChanged && a.activeVideo() != nil {
			wait = 8 // sem quadro de vídeo a caminho (pausa), ainda precisamos apresentar o painel
		}
		if C.SDL_WaitEventTimeout(&ev, wait) {
			a.handle(&ev)
			for C.SDL_PollEvent(&ev) {
				a.handle(&ev)
			}
		}
		a.frame()
	}

	askTUIToQuit(a.cmd, a.ptmx)
	waitTUI(tuiDone, tuiStopWait, func() { _ = a.cmd.Process.Kill() })
	a.stopSession()
}

// internal/player: defaultStopWait = 3 s e groupKillWait = 2 s.
// internal/app: orphanStopWait = 3 s. Mais 1 s para a limpeza da TUI.
const tuiStopWait = 3*time.Second + 2*time.Second + time.Second

func waitTUI(done <-chan struct{}, wait time.Duration, kill func()) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		kill()
		<-done
	}
}
