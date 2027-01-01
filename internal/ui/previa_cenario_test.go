package ui

import "testing"

// O usuário abre a prévia, anda até o canal de baixo, volta às categorias, entra
// em outra e abre a prévia de novo: ela carrega, não falha.
func TestCenarioPreviaDepoisDeTrocarDeCategoria(t *testing.T) {
	eachSize(t, "previa-depois-de-trocar-de-categoria", func(t *testing.T, width, height int) Model {
		m, w := newScenario(t, width, height)
		m = play(t, m, "enter space down")
		m = feed(t, m, previewSwitchMsg{gen: m.preview.switchGen})
		m = play(t, m, "esc esc down enter space")
		if got := m.PreviewState(); got != PreviewStateStarting {
			t.Fatalf("prévia em %q depois de trocar de categoria, quer %q (pedidos: %q)", got, PreviewStateStarting, w.playback.previewStarted)
		}
		return m
	})
}
