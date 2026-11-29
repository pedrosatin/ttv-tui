package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

// runProbeHelper is the fake ttv-tui-window of these tests, run from the test
// binary with TTV_APP_HELPER=probe. With --probe it waits
// TTV_FAKE_PROBE_DELAY and exits with TTV_FAKE_PROBE_EXIT; started as the
// window it exits at once.
func runProbeHelper() int {
	if !slices.Contains(os.Args[1:], "--probe") {
		return 0
	}
	if d, err := time.ParseDuration(os.Getenv("TTV_FAKE_PROBE_DELAY")); err == nil {
		time.Sleep(d)
	}
	code, _ := strconv.Atoi(os.Getenv("TTV_FAKE_PROBE_EXIT"))
	_, _ = fmt.Fprintln(os.Stderr, "fake probe exit", code)
	return code
}

// useProbeHelper makes the test binary answer as the fake probe.
func useProbeHelper(t *testing.T, delay time.Duration, exit int) {
	t.Helper()
	t.Setenv("TTV_APP_HELPER", "probe")
	t.Setenv("TTV_FAKE_PROBE_DELAY", delay.String())
	t.Setenv("TTV_FAKE_PROBE_EXIT", strconv.Itoa(exit))
}

type fakeExit int

func (e fakeExit) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e fakeExit) ExitCode() int { return int(e) }

func TestProbeOutcome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		ctxErr error
		want   windowOutcome
	}{
		{"passou", nil, nil, windowOpened},
		{"prazo", errors.New("signal: killed"), context.DeadlineExceeded, windowProbeTimeout},
		{"prazo com código", fakeExit(1), context.DeadlineExceeded, windowProbeTimeout},
		{"contexto de vídeo", fakeExit(probeExitVideo), nil, windowVideoFailed},
		{"contexto de vídeo embrulhado", fmt.Errorf("probe: %w", fakeExit(probeExitVideo)), nil, windowVideoFailed},
		{"DLL ausente (Windows)", fakeExit(0xC0000135), nil, windowLibraryMissing},
		{"DLL ausente (int32)", fakeExit(-1073741515), nil, windowLibraryMissing},
		{"entry point ausente", fakeExit(0xC0000139), nil, windowLibraryMissing},
		{"biblioteca ausente (ld.so)", fakeExit(127), nil, windowLibraryMissing},
		{"erro da janela", fakeExit(1), nil, windowFailed},
		{"pânico do Go", fakeExit(2), nil, windowFailed},
		{"sem executável", &exec.Error{Name: windowBinary, Err: exec.ErrNotFound}, nil, windowFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := probeOutcome(tc.err, tc.ctxErr); got != tc.want {
				t.Fatalf("probeOutcome(%v, %v) = %d, quero %d", tc.err, tc.ctxErr, got, tc.want)
			}
		})
	}
}

func TestProbeTimeoutPerSystem(t *testing.T) {
	for goos, want := range map[string]time.Duration{
		"windows": 30 * time.Second,
		"darwin":  30 * time.Second,
		"linux":   5 * time.Second,
		"freebsd": 5 * time.Second,
	} {
		if got := probeTimeout(goos); got != want {
			t.Errorf("probeTimeout(%s) = %v, quero %v", goos, got, want)
		}
	}
}

// Cada motivo de ficar no terminal tem um aviso próprio nas duas línguas; abrir a
// janela ou nem tentar não deixa aviso.
func TestWindowNoticeNamesTheReason(t *testing.T) {
	secs := strconv.Itoa(int(probeTimeout(runtime.GOOS) / time.Second))
	for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
		cat, err := i18n.New(lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range []windowOutcome{windowSkipped, windowOpened} {
			if got := windowNotice(cat, o); got != "" {
				t.Errorf("%s: aviso para %d = %q, quero nenhum", lang, o, got)
			}
		}
		seen := map[string]windowOutcome{}
		for _, tc := range []struct {
			o    windowOutcome
			want []string
		}{
			{windowProbeTimeout, []string{secs + " s", "ttv-tui"}},
			{windowVideoFailed, []string{"libmpv", "OpenGL"}},
			{windowLibraryMissing, []string{"libmpv", "SDL3", windowBinary}},
			{windowFailed, nil},
		} {
			got := windowNotice(cat, tc.o)
			if got == "" || got != strings.TrimSpace(got) || strings.Contains(got, "%!") {
				t.Errorf("%s: aviso para %d = %q", lang, tc.o, got)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("%s: aviso para %d = %q, falta %q", lang, tc.o, got, w)
				}
			}
			if prev, dup := seen[got]; dup {
				t.Errorf("%s: %d e %d dão o mesmo aviso %q", lang, prev, tc.o, got)
			}
			seen[got] = tc.o
			if strings.Contains(strings.ToLower(got), "mpv missing") || strings.Contains(got, "mpv ausente") {
				t.Errorf("%s: aviso para %d volta ao genérico: %q", lang, tc.o, got)
			}
		}
	}
}

// A sondagem lenta que termina dentro do prazo vale; a que passa do prazo é
// morta na hora e vira windowProbeTimeout; o código 3 é o contexto de vídeo.
func TestRunProbeWithAFakeWindow(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("lenta dentro do prazo", func(t *testing.T) {
		useProbeHelper(t, 300*time.Millisecond, 0)
		if got := runProbe(exe, 10*time.Second, &lockedWriter{w: &strings.Builder{}}, nil); got != windowOpened {
			t.Fatalf("runProbe = %d, quero windowOpened", got)
		}
	})
	t.Run("passou do prazo", func(t *testing.T) {
		useProbeHelper(t, time.Minute, 0)
		start := time.Now()
		if got := runProbe(exe, 500*time.Millisecond, &lockedWriter{w: &strings.Builder{}}, nil); got != windowProbeTimeout {
			t.Fatalf("runProbe = %d, quero windowProbeTimeout", got)
		}
		if took := time.Since(start); took > 10*time.Second {
			t.Fatalf("a sondagem morta levou %v para voltar", took)
		}
	})
	t.Run("contexto de vídeo", func(t *testing.T) {
		useProbeHelper(t, 0, probeExitVideo)
		var stderr strings.Builder
		if got := runProbe(exe, 10*time.Second, &lockedWriter{w: &stderr}, nil); got != windowVideoFailed {
			t.Fatalf("runProbe = %d, quero windowVideoFailed", got)
		}
		if !strings.Contains(stderr.String(), "fake probe exit 3") {
			t.Fatalf("stderr da sondagem perdido: %q", stderr.String())
		}
	})
}
