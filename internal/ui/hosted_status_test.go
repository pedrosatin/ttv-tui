package ui

import (
	"strings"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

func TestHostedStatusHidesRawPlayerLog(t *testing.T) {
	m := hostedModel(t, 212, 49, true)
	m.player.state = catalog.PlayerStatePlaying
	m.player.infoLine = "[plugins.twitch][info] Will skip ad segments"
	if bar := m.StatusBar(); strings.Contains(bar, "plugins.twitch") {
		t.Fatalf("log cru na barra: %q", bar)
	}
}

func TestHostedHelpDoesNotOfferTheTerminalVideo(t *testing.T) {
	m := hostedModel(t, 212, 49, true)
	m.catalog, m.keys = mustCatalog(t, i18n.LangPTBR), defaultKeys()
	m.layout.helpVisible = true
	help := strings.Join(m.renderHelpLines(400), "\n")
	if strings.Contains(help, m.t("help.video_enable")) {
		t.Fatal("a ajuda diz que o vídeo está desligado com o vídeo na janela")
	}
	// Na janela, as teclas dela vêm logo depois das de layout, sem a marca de
	// que só valem nela.
	// No mapa padrão, a linha do chat fala do painel da direita.
	chatText := "action.toggle_chat"
	for _, a := range m.keys.actions {
		if a.ID == actToggleChat {
			chatText = a.text()
		}
	}
	toggleChat, overlay := strings.Index(help, m.t(chatText)), strings.Index(help, m.t("action.chat_overlay"))
	if toggleChat < 0 || overlay < toggleChat || strings.Contains(help, m.t("help.ctx.window_only")) {
		t.Fatalf("os atalhos da janela devem vir depois dos de layout, sem marca: %d, %d\n%s", toggleChat, overlay, help)
	}
}

func TestHostedNoticeExpiresOnlyIfStillShown(t *testing.T) {
	m := hostedModel(t, 212, 49, true)
	m.announceHosted("aviso")
	stale := hostedNoticeMsg{gen: m.notices.gen}
	m.warnStatus("outro")
	next, _ := m.update(stale)
	m = next.(Model)
	if m.notices.status != "outro" {
		t.Fatalf("o timer do aviso antigo apagou outro aviso: status=%q", m.notices.status)
	}
	next, _ = m.update(hostedNoticeMsg{gen: m.notices.gen})
	if next.(Model).notices.status != "" {
		t.Fatal("o aviso devia sair e devolver o estado da reprodução à barra")
	}
}

func TestHostedNoticeSameNoticeSequenceKeepsSecond(t *testing.T) {
	m := hostedModel(t, 212, 49, true)
	m.announceHosted("aviso")
	timer1 := hostedNoticeMsg{gen: m.notices.gen}

	m.announceHosted("aviso")
	timer2 := hostedNoticeMsg{gen: m.notices.gen}

	next, _ := m.update(timer1)
	if next.(Model).notices.status != "aviso" {
		t.Fatalf("o primeiro timer apagou o segundo aviso: status=%q", next.(Model).notices.status)
	}

	next2, _ := next.(Model).update(timer2)
	if next2.(Model).notices.status != "" {
		t.Fatalf("o segundo timer não apagou o aviso: status=%q", next2.(Model).notices.status)
	}
}

var _ tea.Msg = hostedNoticeMsg{}
