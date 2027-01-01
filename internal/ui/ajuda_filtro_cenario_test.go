package ui

import "testing"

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
