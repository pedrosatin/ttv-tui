package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// O usuário abre a ajuda, digita "/ favorita" e vê só o atalho que procurava.
func TestCenarioAjudaFiltrada(t *testing.T) {
	eachSize(t, "ajuda-filtrada", func(t *testing.T, width, height int) Model {
		m, _ := newScenario(t, width, height)
		return play(t, m, "? / favorita")
	})
}

// O usuário filtra a ajuda por algo que não existe; o primeiro Esc limpa o
// filtro e o segundo fecha a ajuda.
func TestCenarioAjudaEscLimpaAntesDeFechar(t *testing.T) {
	eachSize(t, "ajuda-esc-limpa", func(t *testing.T, width, height int) Model {
		m, _ := newScenario(t, width, height)
		m = play(t, m, "? / zzz enter esc")
		if !m.helpOpen() || m.layout.helpQuery != "" {
			t.Fatalf("ajuda aberta=%v, filtro=%q", m.helpOpen(), m.layout.helpQuery)
		}
		if closed := play(t, m, "esc"); closed.helpOpen() {
			t.Fatal("o segundo Esc não fechou a ajuda")
		}
		return m
	})
}

func TestAjudaFiltradaEmTerminalMinimoNaoQuebra(t *testing.T) {
	for height := 1; height <= 8; height++ {
		m, _ := newScenario(t, 25, 24)
		m = play(t, m, "? / zz")
		m = feed(t, m, tea.WindowSizeMsg{Width: 25, Height: height})
		_ = m.View()
	}
}

func TestAjudaFiltroRemapeado(t *testing.T) {
	for _, c := range []struct{ bind, press, shown string }{
		{"g z", "/", "/ "},
		{";", ";", "; "},
	} {
		m, _ := newScenario(t, 120, 24, WithKeymapOverrides(false, map[actionID][]string{actFilter: {c.bind}}, ""))
		m = play(t, m, "? "+c.press)
		if !m.layout.helpTyping || !strings.Contains(screen(m), "\n"+c.shown+"█") {
			t.Fatalf("filtro em %q: tela %q", c.bind, screen(m))
		}
	}
}
