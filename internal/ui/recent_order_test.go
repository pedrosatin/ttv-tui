package ui

import (
	"context"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

// openChannel drives Enter on the highlighted row through ChannelSelectedMsg,
// matching the real Bubble Tea path after selectHighlighted.
func openChannel(t *testing.T, m Model) Model {
	t.Helper()
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected ChannelSelectedMsg cmd from Enter")
	}
	msg := cmd()
	sel, ok := msg.(ChannelSelectedMsg)
	if !ok {
		t.Fatalf("got %T, want ChannelSelectedMsg", msg)
	}
	updated, cmd = m.Update(sel)
	m = updated.(Model)
	if cmd != nil {
		_ = cmd()
	}
	return m
}

func TestOpenChannelDoesNotReorderVisibleList(t *testing.T) {
	catEN, _ := i18n.New(i18n.LangEN)
	fs := &fakeStore{}

	m := newClassicModel(catEN,
		WithStore(fs),
		WithFavorites([]catalog.Channel{
			{ID: "fav-1", Login: "fav_one", DisplayName: "Fav One"},
		}),
		WithRecents([]catalog.Channel{
			{ID: "rec-a", Login: "alice", DisplayName: "Alice"},
			{ID: "rec-b", Login: "bob", DisplayName: "Bob"},
			{ID: "rec-c", Login: "carol", DisplayName: "Carol"},
		}),
	)
	// Os recentes ficam na tela inicial, acima das categorias.
	m.list.mode = ModeCategories
	m.list.categories = []catalog.Category{{ID: "cat-1", Name: "Just Chatting"}}
	m.list.highlightedID = "rec-c"
	m.reconcileHighlight()

	before := visibleLogins(m.VisibleItems())
	wantBefore := []string{"fav_one", "alice", "bob", "carol", "Just Chatting"}
	if !equalStringSlices(before, wantBefore) {
		t.Fatalf("setup order = %v, want %v", before, wantBefore)
	}

	m = openChannel(t, m)

	after := visibleLogins(m.VisibleItems())
	if !equalStringSlices(after, before) {
		t.Fatalf("opening carol reordered the list: before=%v after=%v", before, after)
	}
	if m.HighlightedID() != "rec-c" {
		t.Fatalf("highlight = %q, want rec-c (same channel, same place)", m.HighlightedID())
	}
	if fs.saveCalls != 1 {
		t.Fatalf("store save calls = %d, want 1", fs.saveCalls)
	}
	if got := fs.savedState.Recents; len(got) < 1 || got[0].Login != "carol" {
		t.Fatalf("store recents = %+v, want carol first", got)
	}
	if m.Recents()[0].Login != "alice" {
		t.Fatalf("visible Recents()[0] = %q, want alice until next load", m.Recents()[0].Login)
	}
}

func TestEnterRightAfterOpenDoesNotReopenSameChannelByShift(t *testing.T) {
	catEN, _ := i18n.New(i18n.LangEN)

	m := newClassicModel(catEN,
		WithRecents([]catalog.Channel{
			{ID: "rec-a", Login: "alice", DisplayName: "Alice"},
			{ID: "rec-b", Login: "bob", DisplayName: "Bob"},
			{ID: "rec-c", Login: "carol", DisplayName: "Carol"},
		}),
	)
	m.list.mode = ModeCategories
	m.list.categories = []catalog.Category{{ID: "cat-1", Name: "Just Chatting"}}
	m.list.highlightedID = "rec-b"
	m.reconcileHighlight()

	m = openChannel(t, m)
	if m.SelectedChannel() == nil || m.SelectedChannel().Login != "bob" {
		t.Fatalf("first open selected %+v, want bob", m.SelectedChannel())
	}

	// Move one row down: with a frozen list this is carol, not a shifted alice.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updated.(Model)
	if m.HighlightedID() != "rec-c" {
		t.Fatalf("after j highlight = %q, want rec-c", m.HighlightedID())
	}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("expected ChannelSelectedMsg")
	}
	sel, ok := cmd().(ChannelSelectedMsg)
	if !ok || sel.Channel.Login != "carol" {
		t.Fatalf("second Enter selected %+v, want carol (not bob again)", sel)
	}
}

func TestPendingRecentsApplyOnRefreshAndBackToCategories(t *testing.T) {
	catEN, _ := i18n.New(i18n.LangEN)
	src := &fakeSource{
		categoriesFn: func(context.Context, catalog.PageRequest) (catalog.Page[catalog.Category], error) {
			return catalog.Page[catalog.Category]{Items: []catalog.Category{{ID: "cat-1", Name: "Just Chatting"}}}, nil
		},
		channelsFn: func(context.Context, string, catalog.PageRequest) (catalog.Page[catalog.Channel], error) {
			return catalog.Page[catalog.Channel]{Items: []catalog.Channel{
				{ID: "ch-x", Login: "xqc", DisplayName: "xQc", Viewers: catalog.IntPtr(10)},
			}}, nil
		},
	}
	fs := &fakeStore{}

	m := newClassicModel(catEN,
		WithSource(src),
		WithStore(fs),
		WithFavorites([]catalog.Channel{
			{ID: "fav-1", Login: "fav_one", DisplayName: "Fav One"},
		}),
		WithRecents([]catalog.Channel{
			{ID: "rec-a", Login: "alice", DisplayName: "Alice"},
			{ID: "rec-b", Login: "bob", DisplayName: "Bob"},
		}),
	)
	// Os recentes ficam na tela inicial: bob abre de lá.
	m.list.mode = ModeCategories
	m.list.categories = []catalog.Category{{ID: "cat-1", Name: "Just Chatting"}}
	m.list.highlightedID = "rec-b"
	m.reconcileHighlight()

	frozen := visibleLogins(m.VisibleItems())
	m = openChannel(t, m)
	if got := visibleLogins(m.VisibleItems()); !equalStringSlices(got, frozen) {
		t.Fatalf("list moved before refresh: before=%v after=%v", frozen, got)
	}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = updated.(Model)
	if m.Recents()[0].Login != "bob" {
		t.Fatalf("after refresh Recents()[0] = %q, want bob", m.Recents()[0].Login)
	}
	if cmd != nil {
		m = feedLoadedMsgs(t, m, cmd)
	}
	got := visibleLogins(m.VisibleItems())
	want := []string{"fav_one", "bob", "alice", "Just Chatting"}
	if !equalStringSlices(got, want) {
		t.Fatalf("after refresh order = %v, want %v", got, want)
	}
	if m.Favorites()[0].Login != "fav_one" {
		t.Fatalf("favorite moved: %+v", m.Favorites())
	}

	// Abre a categoria e xqc dentro dela: a listagem não mexe, e Esc de volta à
	// tela inicial aplica o recente novo.
	m.list.highlightedID = "cat-1"
	m.reconcileHighlight()
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = feedLoadedMsgs(t, updated.(Model), cmd)
	if m.Mode() != ModeChannels || m.HighlightedID() != "ch-x" {
		t.Fatalf("mode=%q highlight=%q, want channels on ch-x", m.Mode(), m.HighlightedID())
	}
	beforeBack := visibleLogins(m.VisibleItems())
	m = openChannel(t, m)
	if got := visibleLogins(m.VisibleItems()); !equalStringSlices(got, beforeBack) {
		t.Fatalf("open before Esc reordered: before=%v after=%v", beforeBack, got)
	}

	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Mode() != ModeCategories {
		t.Fatalf("mode=%q, want categories", m.Mode())
	}
	if m.Recents()[0].Login != "xqc" {
		t.Fatalf("after Esc Recents()[0] = %q, want xqc", m.Recents()[0].Login)
	}
	if cmd != nil {
		m = feedLoadedMsgs(t, m, cmd)
	}
	got = visibleLogins(m.VisibleItems())
	wantCats := []string{"fav_one", "xqc", "bob", "alice", "Just Chatting"}
	if !equalStringSlices(got, wantCats) {
		t.Fatalf("after Esc order = %v, want %v", got, wantCats)
	}
}

func TestOpenChannelKeepsFavoritePositionAndDedup(t *testing.T) {
	catEN, _ := i18n.New(i18n.LangEN)
	fs := &fakeStore{}

	m := newClassicModel(catEN,
		WithStore(fs),
		WithFavorites([]catalog.Channel{
			{ID: "fav-shared", Login: "shared", DisplayName: "Shared"},
			{ID: "fav-two", Login: "second_fav", DisplayName: "Second Fav"},
		}),
		WithRecents([]catalog.Channel{
			{ID: "rec-1", Login: "recent_one", DisplayName: "Recent One"},
		}),
	)
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "fav-shared", Login: "shared", DisplayName: "Shared", Viewers: catalog.IntPtr(1)},
		{ID: "ch-new", Login: "brand_new", DisplayName: "Brand New", Viewers: catalog.IntPtr(2)},
	}
	m.list.highlightedID = "ch-new"
	m.reconcileHighlight()

	// Na categoria, o favorito shared fica no lugar dele, com ★.
	before := visibleLogins(m.VisibleItems())
	wantBefore := []string{"shared", "brand_new"}
	if !equalStringSlices(before, wantBefore) {
		t.Fatalf("setup = %v, want %v", before, wantBefore)
	}

	m = openChannel(t, m)
	if got := visibleLogins(m.VisibleItems()); !equalStringSlices(got, before) {
		t.Fatalf("visible order changed: before=%v after=%v", before, got)
	}
	favs := m.Favorites()
	if len(favs) != 2 || favs[0].Login != "shared" || favs[1].Login != "second_fav" {
		t.Fatalf("favorites moved: %+v", favs)
	}
	if len(fs.savedState.Recents) == 0 || fs.savedState.Recents[0].Login != "brand_new" {
		t.Fatalf("store recents[0] = %+v, want brand_new", fs.savedState.Recents)
	}

	// Na tela inicial, o recente novo não repete o favorito.
	m.applyPendingRecents()
	m.list.mode = ModeCategories
	items := m.VisibleItems()
	logins := visibleLogins(items)
	want := []string{"shared", "second_fav", "brand_new", "recent_one"}
	if !equalStringSlices(logins, want) {
		t.Fatalf("after apply order = %v, want %v", logins, want)
	}
	var sharedCount int
	for _, it := range items {
		if it.Login() == "shared" {
			sharedCount++
			if it.Type != ItemTypeFavorite {
				t.Fatalf("shared must stay a favorite row, got %s", it.Type)
			}
		}
	}
	if sharedCount != 1 {
		t.Fatalf("shared appeared %d times, want 1 (dedup)", sharedCount)
	}
}

// feedLoadedMsgs runs a fetch/hydrate cmd tree into Update so channel and
// category pages land on the model.
func feedLoadedMsgs(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, c := range v {
			m = feedLoadedMsgs(t, m, c)
		}
	case CategoriesLoadedMsg, ChannelsLoadedMsg, SearchLoadedMsg, SavedAvailabilityMsg:
		updated, next := m.Update(v)
		m = updated.(Model)
		if next != nil {
			m = feedLoadedMsgs(t, m, next)
		}
	}
	return m
}
