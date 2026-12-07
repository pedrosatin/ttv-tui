package ui

import (
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"

	"github.com/pedrosatin/ttv-tui/internal/i18n"
)

func TestVisibleItems_MalformedData(t *testing.T) {
	catEN, _ := i18n.New(i18n.LangEN)

	t.Run("empty logins do not match different channels", func(t *testing.T) {
		m := newClassicModel(catEN,
			WithFavorites([]catalog.Channel{
				{ID: "1", Login: ""},
			}),
		)
		m.list.mode = ModeChannels
		m.list.channels = []catalog.Channel{
			{ID: "2", Login: "", Viewers: catalog.IntPtr(1)},
		}

		// A categoria lista só os canais dela; o favorito de login vazio não
		// marca com ★ o canal 2, que também não tem login.
		items := m.VisibleItems()
		if len(items) != 1 {
			t.Fatalf("expected 1 visible item, got %d", len(items))
		}
		if items[0].ID() != "2" || items[0].Favorite {
			t.Fatalf("items[0] = %+v, want channel 2 without ★", items[0])
		}
	})

	t.Run("duplicate favorites", func(t *testing.T) {
		m := newClassicModel(catEN,
			WithFavorites([]catalog.Channel{
				{ID: "1", Login: "a"},
				{ID: "1", Login: "a"},
			}),
		)
		items := m.VisibleItems()
		if len(items) != 1 {
			t.Fatalf("expected 1 favorite item, got %d", len(items))
		}
	})

	t.Run("case 3 recent resolving to duplicate favorite login", func(t *testing.T) {
		m := newClassicModel(catEN,
			WithFavorites([]catalog.Channel{
				{ID: "10", Login: "a"},
			}),
			WithRecents([]catalog.Channel{
				{ID: "11", Login: ""},
			}),
		)
		m.list.mode = ModeChannels
		m.list.channels = []catalog.Channel{
			{ID: "10", Login: "a", Viewers: catalog.IntPtr(5)},
			{ID: "11", Login: "a", Viewers: catalog.IntPtr(6)},
		}

		items := m.VisibleItems()
		if len(items) != 1 {
			t.Fatalf("expected 1 item with login %q, got %d", "a", len(items))
		}
		if items[0].Login() != "a" {
			t.Fatalf("items[0].Login() = %q, want %q", items[0].Login(), "a")
		}
	})

	t.Run("empty favorite ignored", func(t *testing.T) {
		m := newClassicModel(catEN,
			WithFavorites([]catalog.Channel{
				{ID: "", Login: ""},
			}),
		)
		if len(m.VisibleItems()) != 0 {
			t.Fatalf("expected empty favorite to be ignored, got %d items", len(m.VisibleItems()))
		}
	})

	t.Run("empty recents ignored", func(t *testing.T) {
		m := newClassicModel(catEN,
			WithRecents([]catalog.Channel{
				{ID: "", Login: ""},
				{ID: "", Login: ""},
			}),
		)
		items := m.VisibleItems()
		if len(items) != 0 {
			t.Fatalf("expected empty recents to be ignored, got %d items", len(items))
		}
	})
}

func TestVisibleItems_ReclaimedLoginPreservesListingChannel(t *testing.T) {
	catEN, _ := i18n.New(i18n.LangEN)
	m := newClassicModel(catEN,
		WithFavorites([]catalog.Channel{
			{ID: "1", Login: "old"},
		}),
	)
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "1", Login: "new", Viewers: catalog.IntPtr(5)},
		{ID: "9", Login: "old", Viewers: catalog.IntPtr(6)},
	}

	items := m.VisibleItems()
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	// O favorito é o canal 1, que trocou o login para "new": ele leva a ★.
	// O canal 9, que pegou o login antigo, não.
	if items[0].Type != ItemTypeChannel || !items[0].Favorite || items[0].ID() != "1" || items[0].Login() != "new" {
		t.Fatalf("items[0] = %+v, want starred channel 1/new", items[0])
	}
	if items[1].Type != ItemTypeChannel || items[1].Favorite || items[1].ID() != "9" || items[1].Login() != "old" {
		t.Fatalf("items[1] = %+v, want channel 9/old without ★", items[1])
	}
}
