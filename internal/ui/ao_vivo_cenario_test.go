package ui

import (
	"strings"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
)

// O usuário pausa o vídeo: o rodapé oferece voltar ao vivo, e continua
// oferecendo depois de despausar. Com v, o canal reabre e a dica some.
func TestCenarioVoltarAoVivo(t *testing.T) {
	eachSize(t, "voltar-ao-vivo", func(t *testing.T, width, height int) Model {
		m, w := newScenario(t, width, height)
		m = play(t, m, "enter enter")
		status := func(state catalog.PlayerState) {
			m = feed(t, m, PlayerStatusMsg{Generation: m.PlayerGeneration(), State: state, Login: "gaules", Volume: 100})
		}
		status(catalog.PlayerStatePlaying)
		for _, state := range []catalog.PlayerState{catalog.PlayerStatePaused, catalog.PlayerStatePlaying} {
			status(state)
			if !strings.Contains(m.Footer(), "v voltar ao vivo") {
				t.Fatalf("%s sem a dica: %q", state, m.Footer())
			}
		}
		m = play(t, m, "v")
		if len(w.playback.started) != 2 || w.playback.started[1] != "gaules" {
			t.Fatalf("player abriu %q, quer gaules duas vezes", w.playback.started)
		}
		if strings.Contains(m.Footer(), "voltar ao vivo") {
			t.Fatalf("dica ficou depois de reabrir: %q", m.Footer())
		}
		return m
	})
}

func TestVoltarAoVivoNaoAgeNoAnuncioNemSemVideo(t *testing.T) {
	m, w := newScenario(t, 120, 24)
	m = play(t, m, "enter enter")
	for _, msg := range []PlayerStatusMsg{
		{State: catalog.PlayerStatePaused, AdHold: true},
		{State: catalog.PlayerStateBreak, AdHold: true},
		{State: catalog.PlayerStateEnded},
	} {
		msg.Generation, msg.Login = m.PlayerGeneration(), "gaules"
		m = play(t, feed(t, m, msg), "v")
		if len(w.playback.started) != 1 || strings.Contains(m.Footer(), "voltar ao vivo") {
			t.Fatalf("%s: abriu %q, rodapé %q", msg.State, w.playback.started, m.Footer())
		}
	}
}
