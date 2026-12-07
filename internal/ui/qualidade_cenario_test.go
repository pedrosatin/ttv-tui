package ui

import (
	"slices"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
)

// playingWithQualities abre gaules e entrega o que o player informa quando o
// vídeo começa: as qualidades da live, da menor para a maior, e a que toca.
func playingWithQualities(t *testing.T, m Model) Model {
	t.Helper()
	m = play(t, m, "enter enter")
	return feed(t, m, PlayerStatusMsg{
		Generation: 1, State: catalog.PlayerStatePlaying, Login: "gaules", Volume: 60,
		Qualities: []string{"audio_only", "160p", "480p", "720p60", "1080p60"},
		Quality:   "1080p60",
	})
}

// Com gaules tocando, o usuário aperta Q: o menu lista as qualidades da live,
// da maior para a menor, com a que toca marcada e o cursor nela.
func TestCenarioQualidadeMenuAberto(t *testing.T) {
	eachSize(t, "qualidade-menu-aberto", func(t *testing.T, width, height int) Model {
		m, _ := newScenario(t, width, height)
		m = play(t, playingWithQualities(t, m), "Q")
		if !m.QualityMenuOpen() {
			t.Fatal("Q não abriu o menu de qualidade")
		}
		return m
	})
}

// O usuário desce até 720p60 e confirma: só o vídeo reinicia, na qualidade
// escolhida. O chat continua na sala, sem entrar de novo.
func TestCenarioQualidadeTrocaSoOVideo(t *testing.T) {
	eachSize(t, "qualidade-troca-so-o-video", func(t *testing.T, width, height int) Model {
		m, w := newScenario(t, width, height)
		m = play(t, playingWithQualities(t, m), "Q j enter")

		if m.QualityMenuOpen() {
			t.Fatal("o menu ficou aberto depois da escolha")
		}
		if !slices.Equal(w.playback.started, []string{"gaules", "gaules"}) {
			t.Fatalf("player abriu %q, quer gaules duas vezes", w.playback.started)
		}
		if got := w.playback.targets[1].Quality; got != "720p60" {
			t.Fatalf("segunda abertura pediu %q, quer 720p60", got)
		}
		if w.playback.targets[0].Quality != "" {
			t.Fatalf("a primeira abertura pediu %q; o canal abre com o padrão do config", w.playback.targets[0].Quality)
		}
		if !slices.Equal(w.chat.joined, []string{"gaules"}) {
			t.Fatalf("chat entrou em %q, quer só uma vez em gaules", w.chat.joined)
		}
		if m.PlayerState() != catalog.PlayerStateStarting {
			t.Fatalf("estado %q, quer iniciando", m.PlayerState())
		}
		return m
	})
}

// Escolher a qualidade que já toca, ou fechar com Esc ou Q, não reinicia nada.
func TestQualidadeSemTrocaNaoReinicia(t *testing.T) {
	for _, keys := range []string{"Q enter", "Q esc", "Q Q", "Q j esc"} {
		m, w := newScenario(t, 120, 40)
		m = play(t, playingWithQualities(t, m), keys)
		if m.QualityMenuOpen() {
			t.Fatalf("%q: o menu ficou aberto", keys)
		}
		if len(w.playback.started) != 1 {
			t.Fatalf("%q: player abriu %q, quer só a primeira vez", keys, w.playback.started)
		}
	}
}

// A troca de qualidade vale só para a live atual: o próximo canal abre com o
// padrão, e o r de uma falha depois da troca repete a qualidade escolhida.
func TestQualidadeValeSoParaALiveAtual(t *testing.T) {
	m, w := newScenario(t, 120, 40)
	m = play(t, playingWithQualities(t, m), "Q j enter")
	m = feed(t, m, PlayerStatusMsg{Generation: 2, State: catalog.PlayerStateError, Login: "gaules", Failure: catalog.PlayerFailureNetwork})
	m = play(t, m, "r")
	if got := w.playback.targets[2].Quality; got != "720p60" {
		t.Fatalf("r pediu %q, quer a qualidade escolhida 720p60", got)
	}
	m = play(t, m, "j enter")
	last := w.playback.targets[len(w.playback.targets)-1]
	if last.Channel.Login == "gaules" || last.Quality != "" {
		t.Fatalf("próximo canal abriu %q com %q; quer outro canal no padrão", last.Channel.Login, last.Quality)
	}
	if len(m.PlayerQualities()) != 0 {
		t.Fatalf("qualidades da live anterior ficaram: %q", m.PlayerQualities())
	}
}

// Sem vídeo, com o vídeo começando ou sem a lista do player, Q explica na
// barra e não abre menu vazio.
func TestQualidadeSemVideoAvisa(t *testing.T) {
	m, _ := newScenario(t, 120, 40)
	m = play(t, m, "Q")
	if m.QualityMenuOpen() || m.notices.status != m.t("quality.no_video") {
		t.Fatalf("sem vídeo: menu %v, aviso %q", m.QualityMenuOpen(), m.notices.status)
	}

	m, _ = newScenario(t, 120, 40)
	m = play(t, m, "enter enter Q")
	if m.QualityMenuOpen() || m.notices.status != m.t("quality.not_ready") {
		t.Fatalf("iniciando: menu %v, aviso %q", m.QualityMenuOpen(), m.notices.status)
	}

	m, _ = newScenario(t, 120, 40)
	m = play(t, m, "enter enter")
	m = feed(t, m, PlayerStatusMsg{Generation: 1, State: catalog.PlayerStatePlaying, Login: "gaules", Volume: 100})
	m = play(t, m, "Q")
	if m.QualityMenuOpen() || m.notices.status != m.t("quality.unknown") {
		t.Fatalf("sem lista: menu %v, aviso %q", m.QualityMenuOpen(), m.notices.status)
	}
}

// Ctrl+X com o menu aberto para o vídeo e fecha o menu, sem trocar a
// qualidade de nada.
func TestQualidadeDepoisDeParar(t *testing.T) {
	m, w := newScenario(t, 120, 40)
	m = play(t, playingWithQualities(t, m), "Q j ctrl+x")
	if m.QualityMenuOpen() {
		t.Fatal("Ctrl+X deixou o menu aberto")
	}
	if w.playback.stopped != 1 || len(w.playback.started) != 1 {
		t.Fatalf("parado %d, aberturas %q; quer parado uma vez e só a primeira abertura", w.playback.stopped, w.playback.started)
	}
}

// O vídeo que falha ou termina com o menu aberto fecha o menu: não há mais o
// que trocar.
func TestQualidadeFechaQuandoOVideoAcaba(t *testing.T) {
	for _, state := range []catalog.PlayerState{catalog.PlayerStateError, catalog.PlayerStateEnded} {
		m, _ := newScenario(t, 120, 40)
		m = play(t, playingWithQualities(t, m), "Q")
		m = feed(t, m, PlayerStatusMsg{Generation: 1, State: state, Login: "gaules", Failure: catalog.PlayerFailureNetwork})
		if m.QualityMenuOpen() {
			t.Fatalf("%s: o menu ficou aberto", state)
		}
	}
}
