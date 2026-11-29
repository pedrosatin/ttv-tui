package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

// No Windows o binário de teste também faz o papel do ttv-tui-window falso
// (TTV_APP_HELPER=probe); os outros papéis de shutdown_test.go são só Unix.
func TestMain(m *testing.M) {
	if os.Getenv("TTV_APP_HELPER") == "probe" {
		os.Exit(runProbeHelper())
	}
	os.Exit(m.Run())
}

// Na primeira execução o antivírus examina a libmpv antes de a janela chegar ao
// main, e a sondagem demora mais que os 5 s de antes. Com 7 s de atraso a janela
// ainda abre, e o log avisa que a espera é a primeira carga.
func TestOpenWindowWaitsForTheFirstLoadOnWindows(t *testing.T) {
	t.Setenv(videoHostEnv, "")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(exe), windowBinary+".exe")
	copyFile(t, exe, path)
	t.Cleanup(func() {
		// A janela falsa sai logo, mas o Windows só solta o .exe quando ela some.
		for range 50 {
			if err := os.Remove(path); err == nil || os.IsNotExist(err) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	useProbeHelper(t, 7*time.Second, 0)
	cat, err := i18n.New(i18n.LangEN)
	if err != nil {
		t.Fatal(err)
	}
	log := &lockedWriter{w: &strings.Builder{}}
	start := time.Now()
	if got := openWindow(Options{Log: log}, cat); got != windowOpened {
		t.Fatalf("openWindow = %d depois de %v, quero windowOpened", got, time.Since(start))
	}
	if took := time.Since(start); took < 7*time.Second {
		t.Fatalf("a sondagem falsa voltou em %v, antes do atraso", took)
	}
	out := log.w.(*strings.Builder).String()
	if !strings.Contains(out, cat.T("app.window_probe_slow")) {
		t.Fatalf("sondagem lenta sem aviso no log: %q", out)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
}
