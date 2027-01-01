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

func TestRodapeTituloNaoAcompanhaAPrevia(t *testing.T) {
	m, _ := newScenario(t, 180, 24)
	m = play(t, m, "enter enter down space")
	if bar := ansi.Strip(m.StatusBar()); m.PreviewState() == PreviewStateClosed || strings.Contains(bar, "MAJOR DE CS2") {
		t.Fatalf("prévia %q, rodapé %q", m.PreviewState(), bar)
	}
}

func TestRodapeTituloNaoEncobreChatAnonimo(t *testing.T) {
	m, w := newScenario(t, 180, 24)
	w.chat.hasToken, w.chat.username = false, ""
	m = chatLines(t, play(t, m, "enter enter"))
	bar, status := ansi.Strip(m.StatusBar()), m.chatStatusSummary()
	if !m.chat.showsAnonymous() || !strings.Contains(bar, status) {
		t.Fatalf("anônimo=%v, quer %q no rodapé %q", m.chat.showsAnonymous(), status, bar)
	}
}

func TestRodapeTituloCortadoNaoViraRefDoCanal(t *testing.T) {
	m, _ := newScenario(t, 100, 24)
	m = chatLines(t, play(t, m, "enter enter"))
	title := "título bem comprido citando #gaules no fim da frase"
	shown, _, _ := m.fitStatusParts([]string{title}, 30, title)
	if len(shown) != 1 || !strings.HasPrefix(shown[0], "título") {
		t.Fatalf("mostrado %q", shown)
	}
}
