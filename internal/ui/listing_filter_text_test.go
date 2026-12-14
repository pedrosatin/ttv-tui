package ui

import (
	"fmt"
	"sync"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/i18n"
	"github.com/pedrosatin/ttv-tui/internal/store"
)

func TestListingFilterTextReusesPreparedFields(t *testing.T) {
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "1", Login: "streamer", DisplayName: "Streamer", Title: catalog.StringPtr("❤️ Ranked"), Availability: catalog.AvailabilityLive},
		{ID: "2", Login: "other", DisplayName: "Other", Title: catalog.StringPtr("chat"), Availability: catalog.AvailabilityLive},
	}
	m.list.filter = "❤ ranked"

	if got := m.list.ensureChannelFilterText(); len(got) != 2 {
		t.Fatalf("prepared len=%d, want 2", len(got))
	}
	first := m.list.filterCache.channelText
	if got := m.list.ensureChannelFilterText(); &got[0] != &first[0] {
		t.Fatal("second ensure rebuilt prepared fields for the same listing")
	}

	items := m.VisibleItems()
	if len(items) != 1 || items[0].Channel == nil || items[0].Channel.Login != "streamer" {
		t.Fatalf("VisibleItems = %+v, want só streamer", items)
	}
	if items[0].Channel.Title == nil || *items[0].Channel.Title != "❤️ Ranked" {
		t.Fatalf("texto original do título mudou: %+v", items[0].Channel.Title)
	}
}

func TestListingFilterTextIgnoraIndiceObsoletoAposMutacao(t *testing.T) {
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "1", Login: "streamer", DisplayName: "Streamer", Title: catalog.StringPtr("antes"), Availability: catalog.AvailabilityLive},
		{ID: "2", Login: "other", DisplayName: "Other", Title: catalog.StringPtr("chat"), Availability: catalog.AvailabilityLive},
	}
	m.list.filter = "antes"
	if len(m.VisibleItems()) != 1 {
		t.Fatalf("filtro inicial: %+v", m.VisibleItems())
	}
	if len(m.list.filterCache.channelText) != 2 {
		t.Fatal("cache deveria ter sido preparado")
	}

	// Fixture mutates the title in place without replacing the slice.
	m.list.channels[0].Title = catalog.StringPtr("depois")
	if items := m.VisibleItems(); len(items) != 0 {
		t.Fatalf("índice obsoleto ainda casou com %q: %+v", "antes", items)
	}

	m.list.filter = "depois"
	if items := m.VisibleItems(); len(items) != 1 || items[0].Channel.Login != "streamer" {
		t.Fatalf("fallback ao vivo = %+v, want streamer", items)
	}
}

func TestListingFilterTextReconstroiQuandoAFatiaTroca(t *testing.T) {
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "1", Login: "alpha", DisplayName: "Alpha", Title: catalog.StringPtr("one"), Availability: catalog.AvailabilityLive},
	}
	m.list.filter = "alpha"
	_ = m.VisibleItems()
	oldPtr := &m.list.filterCache.channelText[0]

	m.list.channels = []catalog.Channel{
		{ID: "2", Login: "beta", DisplayName: "Beta", Title: catalog.StringPtr("two"), Availability: catalog.AvailabilityLive},
	}
	items := m.VisibleItems()
	if len(items) != 0 {
		t.Fatalf("listagem trocada ainda mostrou %v", items)
	}
	m.list.filter = "beta"
	items = m.VisibleItems()
	if len(items) != 1 || items[0].Channel.Login != "beta" {
		t.Fatalf("VisibleItems = %+v, want beta", items)
	}
	if &m.list.filterCache.channelText[0] == oldPtr {
		t.Fatal("cache não foi reconstruído após trocar a fatia")
	}
}

func TestListingFilterTextPaginaAnexaReconstroi(t *testing.T) {
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "1", Login: "alpha", DisplayName: "Alpha", Availability: catalog.AvailabilityLive},
	}
	m.list.filter = "beta"
	_ = m.VisibleItems()

	m.list.channels = append(m.list.channels, catalog.Channel{
		ID: "2", Login: "beta", DisplayName: "Beta", Availability: catalog.AvailabilityLive,
	})
	items := m.VisibleItems()
	if len(items) != 1 || items[0].Channel.Login != "beta" {
		t.Fatalf("após append VisibleItems = %+v, want beta", items)
	}
	if len(m.list.filterCache.channelText) != 2 {
		t.Fatalf("cache len=%d, want 2", len(m.list.filterCache.channelText))
	}
}

func TestListingFilterTextCategoriasESalvos(t *testing.T) {
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeCategories
	m.list.categories = []catalog.Category{
		{ID: "c-jc", Name: "Just Chatting"},
		{ID: "c-music", Name: "❤️ Music"},
	}
	m.list.favoriteCategories = []store.Category{
		{Platform: m.ListPlatform(), ID: "c-music", Name: "❤️ Music"},
	}
	m.list.favorites = []catalog.Channel{
		{ID: "f1", Login: "gaules", DisplayName: "Gaules", Title: catalog.StringPtr("an\u200ftes"), Availability: catalog.AvailabilityLive},
	}
	m.list.filter = "antes"

	items := m.VisibleItems()
	if len(items) != 1 || items[0].Channel == nil || items[0].Channel.Login != "gaules" {
		t.Fatalf("favorito filtrado = %+v, want gaules", items)
	}

	m.list.filter = "❤ mu"
	items = m.VisibleItems()
	if len(items) != 1 || items[0].Category == nil || items[0].Category.ID != "c-music" || items[0].Type != ItemTypePinnedCategory {
		t.Fatalf("categoria fixada filtrada = %+v, want c-music", items)
	}
	if items[0].Category.Name != "❤️ Music" {
		t.Fatalf("nome original da categoria mudou: %q", items[0].Category.Name)
	}
}

func TestListingFilterTextConsultaVaziaNaoPrepara(t *testing.T) {
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "1", Login: "streamer", DisplayName: "Streamer", Availability: catalog.AvailabilityLive},
	}
	m.list.filter = ""
	_ = m.VisibleItems()
	if m.list.filterCache != nil && len(m.list.filterCache.channelText) != 0 {
		t.Fatalf("consulta vazia preparou cache: %+v", m.list.filterCache.channelText)
	}
}

func TestListingFilterTextLiberaCacheQuandoListagemSome(t *testing.T) {
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeChannels
	m.list.channels = []catalog.Channel{
		{ID: "1", Login: "streamer", DisplayName: "Streamer", Availability: catalog.AvailabilityLive},
	}
	m.list.filter = "stream"
	_ = m.VisibleItems()
	if len(m.list.filterCache.channelText) == 0 {
		t.Fatal("cache deveria existir com listagem carregada")
	}

	m.list.channels = nil
	m.list.mode = ModeCategories
	m.list.filter = ""
	_ = m.VisibleItems()
	if m.list.filterCache.channels != nil || len(m.list.filterCache.channelText) != 0 {
		t.Fatalf("cache retido sem canais: channels=%v text=%d", m.list.filterCache.channels, len(m.list.filterCache.channelText))
	}
}

func TestListingFilterTextLiberaCacheQuandoListagemTroca(t *testing.T) {
	m := channelsModelForTest(t, 20).SetFilter("streamer")
	m.VisibleItems()
	m.list.channels = append([]catalog.Channel(nil), m.list.channels[:5]...)
	m.list.filter = ""
	m.VisibleItems()
	if c := m.list.filterCache; c.channels != nil || c.channelText != nil {
		t.Fatalf("cache reteve a listagem anterior: %d linhas", len(c.channelText))
	}
}

func TestListingFilterTextCopiasDoModeloSemRace(t *testing.T) {
	m := channelsModelForTest(t, 200).SetFilter("streamer")
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func(m Model) {
			defer wg.Done()
			for range 20 {
				m.VisibleItems()
			}
		}(m)
	}
	wg.Wait()
}

func channelsModelForTest(t *testing.T, n int) Model {
	t.Helper()
	m := newClassicModel(testCatalog(t, i18n.LangEN))
	m.list.mode = ModeChannels
	m.list.channels = make([]catalog.Channel, n)
	for i := range n {
		m.list.channels[i] = catalog.Channel{
			ID:           fmt.Sprint(i),
			Login:        fmt.Sprintf("streamer_%d", i),
			DisplayName:  fmt.Sprintf("Streamer_%d", i),
			Availability: catalog.AvailabilityLive,
		}
	}
	return m
}
