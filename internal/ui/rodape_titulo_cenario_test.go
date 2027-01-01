package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// O usuário abre um canal: o rodapé diz o título da live.
func TestCenarioRodapeMostraTituloDaLive(t *testing.T) {
	eachSize(t, "rodape-titulo-da-live", func(t *testing.T, width, height int) Model {
		m, _ := newScenario(t, width, height)
		return play(t, m, "enter enter")
	})
}

// Num terminal largo o título cabe no rodapé; faltando pouco, ele é cortado.
func TestCenarioRodapeTituloEmTerminalLargo(t *testing.T) {
	for _, width := range []int{140, 180} {
		m, _ := newScenario(t, width, 24)
		m = chatLines(t, play(t, m, "enter enter"))
		bar := ansi.Strip(m.StatusBar())
		if !strings.Contains(bar, "MAJOR DE CS2") {
			t.Errorf("%d colunas: rodapé sem o título: %q", width, bar)
		}
		if got := ansi.StringWidth(bar); got > width {
			t.Errorf("%d colunas: rodapé com %d", width, got)
		}
		t.Log(bar)
	}
}
