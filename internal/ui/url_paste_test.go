package ui

import (
	"strings"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
	"github.com/pedrosatin/ttv-tui/internal/store"
)

func TestPasteTwitchURLInSearchOpensChannelWithChat(t *testing.T) {
	pb := &fakePlayback{}
	fc := &fakeChat{}
	fs := &fakeStore{}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithChat(fc), WithStore(fs))

	// Open search with Ctrl+F
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if !m.Searching() || cmd != nil {
		t.Fatalf("expected search to be active, searching=%v", m.Searching())
	}

	// Type/paste Twitch channel URL
	m = typeRunes(m, "https://www.twitch.tv/gaules")
	m, cmd = pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = drainCmd(t, m, cmd)

	if m.Searching() {
		t.Fatalf("search prompt should be closed after submitting URL")
	}

	// Should not have switched to search listing mode; instead directly opened channel
	if m.Mode() == ModeSearch {
		t.Fatalf("mode should not be ModeSearch for URL paste, got %q", m.Mode())
	}

	// Check player was started with Twitch login
	if len(pb.started) != 1 || pb.started[0] != "gaules" {
		t.Fatalf("playback started = %v, want [gaules]", pb.started)
	}

	// Chat was started for gaules
	if len(fc.joined) != 1 || fc.joined[0] != "gaules" {
		t.Fatalf("chat joined = %v, want [gaules]", fc.joined)
	}

	// Recents contain the channel
	recents := m.list.toStoreState().Recents
	if len(recents) != 1 || recents[0].Login != "gaules" {
		t.Fatalf("recents = %+v, want [gaules]", recents)
	}
}

func TestPasteKickURLInSearchPlaysDirectlyWithoutChat(t *testing.T) {
	for _, lang := range []string{i18n.LangEN, i18n.LangPTBR} {
		t.Run(lang, func(t *testing.T) {
			cat := mustCatalog(t, lang)
			pb := &fakePlayback{}
			fc := &fakeChat{}
			fs := &fakeStore{}
			m := newClassicModel(cat, WithPlayback(pb), WithChat(fc), WithStore(fs))

			// Open search with Ctrl+F
			m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyCtrlF})

			// Type/paste Kick channel URL
			kickURL := "https://kick.com/xqc"
			m = typeRunes(m, kickURL)
			m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
			m = drainCmd(t, m, cmd)

			// Player started with qualified label kick:xqc and target URL
			if len(pb.started) != 1 || pb.started[0] != "kick:xqc" {
				t.Fatalf("playback started = %v, want [kick:xqc]", pb.started)
			}
			if len(pb.targets) != 1 || pb.targets[0].Channel.URL != kickURL || pb.targets[0].Channel.Platform != store.PlatformKick {
				t.Fatalf("playback target = %+v, want URL %q, platform kick", pb.targets, kickURL)
			}

			// Chat is unsupported: did not join IRC
			if len(fc.joined) != 0 {
				t.Fatalf("chat joined = %v, want empty for non-Twitch stream", fc.joined)
			}

			// Chat view shows the localized notice
			view := ansi.Strip(m.View())
			wantNotice := cat.T("chat.unsupported")
			if !strings.Contains(view, wantNotice) {
				t.Fatalf("view missing unsupported chat notice %q:\n%s", wantNotice, view)
			}

			// Recents contain the Kick channel with URL
			recents := m.list.toStoreState().Recents
			if len(recents) != 1 || recents[0].Platform != store.PlatformKick || recents[0].URL != kickURL {
				t.Fatalf("recents = %+v, want kick channel with URL", recents)
			}
		})
	}
}

func TestPasteYouTubeURLInSearchPlaysDirectly(t *testing.T) {
	pb := &fakePlayback{}
	fc := &fakeChat{}
	fs := &fakeStore{}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithChat(fc), WithStore(fs))

	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	ytURL := "https://www.youtube.com/watch?v=5qap5aO4i9A"
	m = typeRunes(m, ytURL)
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	_ = drainCmd(t, m, cmd)

	if len(pb.started) != 1 || pb.started[0] != "youtube:5qap5aO4i9A" {
		t.Fatalf("playback started = %v, want [youtube:5qap5aO4i9A]", pb.started)
	}
	if len(pb.targets) != 1 || pb.targets[0].Channel.URL != ytURL || pb.targets[0].Channel.Platform != store.PlatformYouTube {
		t.Fatalf("playback target = %+v, want YouTube target", pb.targets)
	}
}

func TestFilterInputWithURLOpensDirectlyOnEnter(t *testing.T) {
	pb := &fakePlayback{}
	fc := &fakeChat{}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithChat(fc))

	// Open filter with /
	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = typeRunes(m, "https://kick.com/xqc")
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	_ = drainCmd(t, m, cmd)

	if len(pb.started) != 1 || pb.started[0] != "kick:xqc" {
		t.Fatalf("playback started = %v, want [kick:xqc]", pb.started)
	}
}

func TestReopeningNonTwitchChannelFromRecentsPlaysURL(t *testing.T) {
	pb := &fakePlayback{}
	fs := &fakeStore{}
	initialRecents := []store.Channel{
		{
			Platform:    store.PlatformKick,
			ID:          "kick:xqc",
			Login:       "xqc",
			DisplayName: "xqc",
			URL:         "https://kick.com/xqc",
		},
	}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithStore(fs), WithRecents(store.ToChannels(initialRecents)), WithPlatformCatalog(store.PlatformKick, kickCatalog(), nil))

	// Highlight the recent item and press Enter
	items := m.VisibleItems()
	var recentItem *ListItem
	for i, it := range items {
		if it.Type == ItemTypeRecent && it.Channel != nil && it.Channel.Login == "xqc" {
			recentItem = &items[i]
			break
		}
	}
	if recentItem == nil {
		t.Fatalf("recent item xqc not found in visible items: %+v", items)
	}

	m.list.highlightedID = recentItem.ID()
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		if sel, ok := cmd().(ChannelSelectedMsg); ok {
			updated, startCmd := m.Update(sel)
			m = updated.(Model)
			m = drainCmd(t, m, startCmd)
		}
	}

	if len(pb.started) != 1 || pb.started[0] != "kick:xqc" {
		t.Fatalf("playback started = %v, want [kick:xqc]", pb.started)
	}
	if len(pb.targets) != 1 || pb.targets[0].Channel.URL != "https://kick.com/xqc" {
		t.Fatalf("playback target = %+v, want URL https://kick.com/xqc", pb.targets)
	}
}

func TestFavoritingNonTwitchChannelWorks(t *testing.T) {
	pb := &fakePlayback{}
	fs := &fakeStore{}
	initialRecents := []store.Channel{
		{
			Platform:    store.PlatformKick,
			ID:          "kick:xqc",
			Login:       "xqc",
			DisplayName: "xqc",
			URL:         "https://kick.com/xqc",
		},
	}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithStore(fs), WithRecents(store.ToChannels(initialRecents)), WithPlatformCatalog(store.PlatformKick, kickCatalog(), nil))

	// Highlight the recent item and press 'f' to favorite
	items := m.VisibleItems()
	var recentItem *ListItem
	for i, it := range items {
		if it.Type == ItemTypeRecent && it.Channel != nil && it.Channel.Login == "xqc" {
			recentItem = &items[i]
			break
		}
	}
	if recentItem == nil {
		t.Fatalf("recent item xqc not found")
	}

	m.list.highlightedID = recentItem.ID()
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = drainCmd(t, m, cmd)

	favs := m.Favorites()
	found := false
	for _, f := range favs {
		if f.Login == "xqc" && f.Platform == store.PlatformKick {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected xqc on kick to be in favorites: %+v", favs)
	}

	// Verify state saved to store contains the platform and URL in favorites
	st := m.list.toStoreState()
	if len(st.Favorites) != 1 || st.Favorites[0].Platform != store.PlatformKick || st.Favorites[0].URL != "https://kick.com/xqc" {
		t.Fatalf("store state favorites = %+v, want platform kick and URL preserved", st.Favorites)
	}
}

func TestReopeningYouTubeWithoutCatalogFromRecentsPlaysURL(t *testing.T) {
	pb := &fakePlayback{}
	fs := &fakeStore{}
	initialRecents := []store.Channel{
		{
			Platform:    store.PlatformYouTube,
			ID:          "youtube:video",
			Login:       "video",
			DisplayName: "video",
			URL:         "https://youtube.com/watch?v=video",
		},
	}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithStore(fs), WithRecents(store.ToChannels(initialRecents)))

	items := m.VisibleItems()
	var recentItem *ListItem
	for i, it := range items {
		if it.Type == ItemTypeRecent && it.Channel != nil && it.Channel.Login == "video" {
			recentItem = &items[i]
			break
		}
	}
	if recentItem == nil {
		t.Fatalf("recente do YouTube ausente nos itens visíveis %v", items)
	}

	m.list.highlightedID = recentItem.ID()
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		if sel, ok := cmd().(ChannelSelectedMsg); ok {
			updated, startCmd := m.Update(sel)
			m = updated.(Model)
			m = drainCmd(t, m, startCmd)
		}
	}

	if len(pb.started) != 1 || pb.started[0] != "youtube:video" {
		t.Fatalf("playback started = %v, want [youtube:video]", pb.started)
	}
	if len(pb.targets) != 1 || pb.targets[0].Channel.URL != "https://youtube.com/watch?v=video" {
		t.Fatalf("playback target = %+v, want URL https://youtube.com/watch?v=video", pb.targets)
	}
}

func TestFavoritingYouTubeWithoutCatalogWorks(t *testing.T) {
	pb := &fakePlayback{}
	fs := &fakeStore{}
	initialRecents := []store.Channel{
		{
			Platform:    store.PlatformYouTube,
			ID:          "youtube:video",
			Login:       "video",
			DisplayName: "video",
			URL:         "https://youtube.com/watch?v=video",
		},
	}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithStore(fs), WithRecents(store.ToChannels(initialRecents)))

	items := m.VisibleItems()
	var recentItem *ListItem
	for i, it := range items {
		if it.Type == ItemTypeRecent && it.Channel != nil && it.Channel.Login == "video" {
			recentItem = &items[i]
			break
		}
	}
	if recentItem == nil {
		t.Fatalf("recente do YouTube ausente")
	}

	m.list.highlightedID = recentItem.ID()
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = drainCmd(t, m, cmd)

	favs := m.Favorites()
	found := false
	for _, f := range favs {
		if f.Login == "video" && f.Platform == store.PlatformYouTube {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("vídeo do YouTube ausente nos favoritos %v", favs)
	}

	st := m.list.toStoreState()
	if len(st.Favorites) != 1 || st.Favorites[0].Platform != store.PlatformYouTube || st.Favorites[0].URL != "https://youtube.com/watch?v=video" {
		t.Fatalf("favoritos persistidos = %+v, esperados YouTube e URL preservados", st.Favorites)
	}
}

func TestRetryKeepsNonTwitchTarget(t *testing.T) {
	pb := &fakePlayback{}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb))

	// Open Kick URL
	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	m = typeRunes(m, "https://kick.com/xqc")
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = drainCmd(t, m, cmd)

	// Fail playback on generation 1
	m = failWith(t, m, m.PlayerGeneration(), catalog.PlayerFailureNetwork, "connection refused")
	if m.PlayerState() != catalog.PlayerStateError {
		t.Fatalf("player state = %q, want erro", m.PlayerState())
	}

	// Press 'r' to retry
	_, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if len(pb.started) != 2 || pb.started[1] != "kick:xqc" {
		t.Fatalf("retry playback started = %v, want second start of kick:xqc", pb.started)
	}
	if len(pb.targets) != 2 || pb.targets[1].Channel.URL != "https://kick.com/xqc" {
		t.Fatalf("retry target = %+v, want URL preserved", pb.targets)
	}
}

func TestPasteURLForaDaGramaticaViraBusca(t *testing.T) {
	links := []string{
		"https://twitch.tv/a%0D%0Ab",
		"https://twitch.tv/a,%23b",
		"https://kick.com/a%2e%2e",
		"https://kick.com/x?clip=%1b",
	}
	for _, link := range links {
		t.Run(link, func(t *testing.T) {
			pb := &fakePlayback{}
			fc := &fakeChat{}
			m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithChat(fc), WithStore(&fakeStore{}))

			m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyCtrlF})
			m = typeRunes(m, link)
			m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
			m = drainCmd(t, m, cmd)

			if len(pb.started) != 0 || len(fc.joined) != 0 {
				t.Fatalf("playback %v, chat %v, want nada aberto", pb.started, fc.joined)
			}
			if m.Mode() != ModeSearch {
				t.Fatalf("mode = %q, want ModeSearch", m.Mode())
			}
		})
	}
}

// Link colado no filtro de uma vez (bracketed paste) com CR/LF ou vírgula no
// login não chega ao Join do chat, ao player nem aos recentes.
func TestColarLinkComInjecaoIRCNoFiltroNaoChamaJoin(t *testing.T) {
	for _, link := range []string{
		"https://www.twitch.tv/dummychan%0D%0Aprivmsg%20%23x%20:y",
		"https://www.twitch.tv/dummychan%0D%0Aprivmsg%20%23victimchan%20:injected%20text%0D%0Aping",
		"https://www.twitch.tv/dummychan%0Aprivmsg%20%23victimchan%20:lf",
		"https://twitch.tv/dummychan,%23victimchan",
		"https://www.twitch.tv/dummychan%00x",
	} {
		t.Run(link, func(t *testing.T) {
			pb := &fakePlayback{}
			fc := &fakeChat{hasToken: true, username: "tester"}
			fs := &fakeStore{}
			m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(pb), WithChat(fc), WithStore(fs))

			m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
			m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(link), Paste: true})
			m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
			m = drainCmd(t, m, cmd)

			if len(fc.joinedChannels) != 0 {
				t.Fatalf("Join recebeu %+v", fc.joinedChannels)
			}
			if len(pb.started) != 0 {
				t.Fatalf("playback %v, want nada aberto", pb.started)
			}
			if len(fs.savedState.Recents) != 0 || len(m.list.toStoreState().Recents) != 0 {
				t.Fatalf("recentes gravados: %+v / %+v", fs.savedState.Recents, m.list.toStoreState().Recents)
			}
		})
	}

	// Controle: o mesmo caminho com um link válido chega ao Join.
	fc := &fakeChat{hasToken: true, username: "tester"}
	m := newClassicModel(mustCatalog(t, i18n.LangEN), WithPlayback(&fakePlayback{}), WithChat(fc), WithStore(&fakeStore{}))
	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("https://www.twitch.tv/dummychan"), Paste: true})
	m, cmd := pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	_ = drainCmd(t, m, cmd)
	if len(fc.joinedChannels) != 1 || fc.joinedChannels[0].Login != "dummychan" {
		t.Fatalf("link válido: Join recebeu %+v, want dummychan", fc.joinedChannels)
	}
}
