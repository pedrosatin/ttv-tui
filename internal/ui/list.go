package ui

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/pedrosatin/ttv-tui/internal/catalog"
	"github.com/pedrosatin/ttv-tui/internal/platform"
	"github.com/pedrosatin/ttv-tui/internal/store"
)

// hydrationTimeout limita a espera pela disponibilidade dos canais salvos
// (favoritos e recentes). Fica no mesmo valor do prazo de uma requisição da
// Twitch: vencido o prazo, a busca é cancelada e os itens seguem como não
// verificados, com a lista usável. É variável só para o teste encurtá-lo.
var hydrationTimeout = 10 * time.Second

const defaultMaxRecents = 50

// homeRecentsLimit é quantos recentes a tela inicial mostra antes da linha
// "mais…".
const homeRecentsLimit = 6

// ListItemType identifies the typed category of a list item.
type ListItemType string

const (
	ItemTypePinnedCategory ListItemType = "CategoriaFixada"
	ItemTypeCategory       ListItemType = "Categoria"
	ItemTypeChannel        ListItemType = "Canal"
	ItemTypeFavorite       ListItemType = "CanalFavorito"
	ItemTypeRecent         ListItemType = "CanalRecente"
	// ItemTypeExactChannel is a search hit whose login or display name equals
	// the query. It renders in its own section, ahead of the categories.
	ItemTypeExactChannel ListItemType = "CanalExato"
	// ItemTypeMoreRecents é a linha "mais…" da tela inicial, depois dos
	// primeiros recentes. Enter nela mostra o resto.
	ItemTypeMoreRecents ListItemType = "MaisRecentes"
	// ItemTypeFewerRecents é a linha "menos…" no fim dos recentes expandidos.
	// Enter nela volta aos primeiros, com a linha "mais…" de novo.
	ItemTypeFewerRecents ListItemType = "MenosRecentes"
	// ItemTypeYouTubeOffer é a última linha da busca por um @canal: Enter nela
	// abre o canal no YouTube, que não tem catálogo próprio.
	ItemTypeYouTubeOffer ListItemType = "OfertaYouTube"
)

// youtubeOfferIDPrefix separa o ID da oferta do YouTube do de qualquer canal.
const youtubeOfferIDPrefix = "oferta:youtube:"

// moreRecentsID é o ID estável da linha "mais…".
const moreRecentsID = "recentes:mais"

// fewerRecentsID é o ID estável da linha "menos…".
const fewerRecentsID = "recentes:menos"

// ListItem represents a strongly-typed item in the navigation list.
// Availability is the honest stream state for channel items: unknown unless
// something (the playing player, a loaded listing, a search) proved it.
type ListItem struct {
	Type         ListItemType
	Category     *catalog.Category
	Channel      *catalog.Channel
	Availability catalog.Availability
	// Favorite marca com ★ um canal da listagem ou da busca que está nos
	// favoritos: ele fica no lugar dele, sem ir para a seção Favoritos.
	Favorite bool
	// Hidden é quantos recentes a linha "mais…" esconde, ou quantos a linha
	// "menos…" vai esconder.
	Hidden int
}

// Offline reports whether there is explicit evidence that the channel is not broadcasting.
func (it ListItem) Offline() bool {
	return it.Availability == catalog.AvailabilityOffline
}

// ID returns the stable identifier of the list item.
func (it ListItem) ID() string {
	switch it.Type {
	case ItemTypeMoreRecents:
		return moreRecentsID
	case ItemTypeFewerRecents:
		return fewerRecentsID
	case ItemTypePinnedCategory, ItemTypeCategory, ItemTypeChannel, ItemTypeFavorite, ItemTypeRecent, ItemTypeExactChannel, ItemTypeYouTubeOffer:
	}
	if it.Type == ItemTypeYouTubeOffer && it.Channel != nil {
		return youtubeOfferIDPrefix + it.Channel.Login
	}
	if it.Category != nil {
		return it.Category.ID
	}
	if it.Channel != nil {
		if plat := it.Channel.CanonicalPlatform(); plat != platform.Twitch {
			return plat + ":" + it.Channel.StableID()
		}
		if it.Channel.ID != "" {
			return it.Channel.ID
		}
		return it.Channel.Login
	}
	return ""
}

// Login returns the Twitch channel login, or empty string for categories.
func (it ListItem) Login() string {
	if it.Channel != nil {
		return it.Channel.Login
	}
	return ""
}

// DisplayName returns the user-facing name for the item.
func (it ListItem) DisplayName() string {
	if it.Category != nil {
		return it.Category.Name
	}
	if it.Channel != nil {
		if it.Channel.DisplayName != "" {
			return it.Channel.DisplayName
		}
		return it.Channel.Login
	}
	return ""
}

// Categories returns a copy of all loaded categories.
func (m Model) Categories() []catalog.Category {
	out := make([]catalog.Category, len(m.list.categories))
	copy(out, m.list.categories)
	return out
}

// VisibleCategories returns the categories matching the current filter.
func (m Model) VisibleCategories() []catalog.Category {
	q := filterQuery(m.list.filter)
	if q == "" {
		return m.Categories()
	}
	out := make([]catalog.Category, 0, len(m.list.categories))
	for _, c := range m.list.categories {
		if filterContains(c.Name, q) {
			out = append(out, c)
		}
	}
	return out
}

// Channels returns a copy of all loaded channels for the active category or search.
func (m Model) Channels() []catalog.Channel {
	out := make([]catalog.Channel, len(m.list.channels))
	copy(out, m.list.channels)
	return out
}

// VisibleChannels returns the channels matching the text filter and the
// language/audience preference filters.
func (m Model) VisibleChannels() []catalog.Channel {
	q := filterQuery(m.list.filter)
	out := make([]catalog.Channel, 0, len(m.list.channels))
	for _, c := range m.list.channels {
		if !m.list.prefs.passes(c) {
			continue
		}
		if q == "" {
			out = append(out, c)
			continue
		}
		title := ""
		if c.Title != nil {
			title = *c.Title
		}
		if filterContains(c.DisplayName, q) ||
			filterContains(c.Login, q) ||
			(title != "" && filterContains(title, q)) {
			out = append(out, c)
		}
	}
	return out
}

// Favorites returns a copy of all favorite channels.
func (m Model) Favorites() []catalog.Channel {
	out := make([]catalog.Channel, len(m.list.favorites))
	copy(out, m.list.favorites)
	return out
}

// Recents returns a copy of all recent channels.
func (m Model) Recents() []catalog.Channel {
	out := make([]catalog.Channel, len(m.list.recents))
	copy(out, m.list.recents)
	return out
}

func channelMatches(a, b catalog.Channel) bool {
	return a.Matches(b)
}

// VisibleItems returns the deduplicated list of items in strict order.
//
// A tela inicial mostra Favoritos, os primeiros recentes (com a linha "mais…"
// quando sobram) e as categorias; um canal dos favoritos não se repete nos
// recentes. A busca e os canais de uma categoria mostram só os resultados: um
// favorito entre eles fica no lugar dele, marcado com ★, e os favoritos e
// recentes que não são resultado ficam na tela inicial.
func (m Model) VisibleItems() []ListItem {
	return m.visibleItems(0)
}

// hasVisibleItems reports whether VisibleItems would return at least one item,
// stopping at the first.
func (m Model) hasVisibleItems() bool {
	return len(m.visibleItems(1)) > 0
}

// visibleItems is VisibleItems that stops once it holds limit items (0: no limit).
func (m Model) visibleItems(limit int) []ListItem {
	m.list.syncFilterCacheToListings()
	p := itemPass{
		limit:      limit,
		query:      filterQuery(m.list.filter),
		prefs:      m.list.prefs,
		seenStable: make(map[seenChannelKey]struct{}),
		seenIDs:    make(map[seenChannelKey]struct{}),
	}
	if m.Mode() != ModeCategories {
		p.starred = m.starredListing()
		return m.appendContent(nil, p)
	}
	items := m.appendPinnedCategories(nil, p)
	items = m.appendFavorites(items, p)
	items = m.appendRecents(items, p)
	return m.appendContent(items, p)
}

// itemPass is the state of one VisibleItems call: the filters a row has to
// pass and the channels already listed, which a later origin skips.
type itemPass struct {
	query      string // text filter, trimmed and lowercased
	limit      int    // stops the pass at this many items; 0 means no limit
	prefs      channelPrefs
	seenStable map[seenChannelKey]struct{}
	seenIDs    map[seenChannelKey]struct{}
	// starred são os índices de m.list.channels que são favoritos e ganham ★.
	starred map[int]bool
	// listedText and categoryText are prepared fields for the listing slices
	// this pass walks. An entry is used only while its src* still match.
	listedText   []listingFilterText
	categoryText []listingCategoryFilterText
}

// seenChannelKey separa os identificadores por plataforma canônica.
type seenChannelKey struct {
	platform string
	id       string
}

// channelSeenKeys retorna StableID (em minúsculas fora do YouTube) e ID sem prefixo.
func channelSeenKeys(ch catalog.Channel) (seenChannelKey, seenChannelKey) {
	plat := ch.CanonicalPlatform()
	stable := ch.StableID()
	if plat != platform.YouTube {
		stable = strings.ToLower(stable)
	}
	return seenChannelKey{plat, stable},
		seenChannelKey{plat, catalog.StableID(plat, ch.ID, "")}
}

func (p itemPass) markSeen(ch catalog.Channel) {
	stable, id := channelSeenKeys(ch)
	if stable.id != "" {
		p.seenStable[stable] = struct{}{}
	}
	if id.id != "" {
		p.seenIDs[id] = struct{}{}
	}
}

func (p itemPass) isSeen(ch catalog.Channel) bool {
	stable, id := channelSeenKeys(ch)
	if stable.id != "" {
		if _, ok := p.seenStable[stable]; ok {
			return true
		}
	}
	if id.id != "" {
		if _, ok := p.seenIDs[id]; ok {
			return true
		}
	}
	return false
}

// matchesFilter reports whether one of the fields contains the text filter.
// Both sides are compared as the screen shows them (filterText), so a title
// like "an\u200ftes" matches "antes" and "❤️ live" matches "❤ live".
func (p itemPass) matchesFilter(name, login, title string) bool {
	if p.query == "" {
		return true
	}
	return filterContains(name, p.query) ||
		filterContains(login, p.query) ||
		(title != "" && filterContains(title, p.query))
}

// matchesListed reports whether the channel at index i passes the text filter,
// preferring prepared fields when they still describe ch.
func (p itemPass) matchesListed(i int, ch catalog.Channel) bool {
	if p.query == "" {
		return true
	}
	if i >= 0 && i < len(p.listedText) {
		if fields, ok := p.listedText[i].preparedFor(ch); ok {
			return fields.contains(p.query)
		}
	}
	return p.matchesFilter(ch.DisplayName, ch.Login, channelTitleText(ch))
}

func (p itemPass) full(items []ListItem) bool {
	return p.limit > 0 && len(items) >= p.limit
}

// matchesCategory reports whether name passes the text filter, preferring
// prepared fields when they still describe name.
func (p itemPass) matchesCategory(i int, name string) bool {
	if p.query == "" {
		return true
	}
	if i >= 0 && i < len(p.categoryText) {
		if prepared, ok := p.categoryText[i].preparedFor(name); ok {
			return strings.Contains(prepared, p.query)
		}
	}
	return filterContains(name, p.query)
}

// passes reports whether ch survives the text filter and the language and
// audience preference filters.
func (p itemPass) passes(ch catalog.Channel) bool {
	return p.matchesFilter(ch.DisplayName, ch.Login, channelTitleText(ch)) && p.prefs.passes(ch)
}

// passesListed is passes for a channel still at index i of the loaded listing.
func (p itemPass) passesListed(i int, ch catalog.Channel) bool {
	return p.matchesListed(i, ch) && p.prefs.passes(ch)
}

// channelItem builds a channel row that owns its copy of ch.
func channelItem(itemType ListItemType, ch catalog.Channel, avail catalog.Availability) ListItem {
	return ListItem{Type: itemType, Channel: &ch, Availability: avail}
}

// findLoaded returns the loaded copy of ch when the current listing has
// evidence about its availability.
func (m Model) findLoaded(ch catalog.Channel) (catalog.Channel, bool) {
	for _, c := range m.list.channels {
		if channelMatches(c, ch) && m.listingAvailability(c) != catalog.AvailabilityUnknown {
			return c, true
		}
	}
	return ch, false
}

// resolveSaved returns the channel and the availability to show for a favorite
// or a recent: the loaded copy when the listing has one, the stored one
// otherwise.
func (m Model) resolveSaved(saved catalog.Channel) (catalog.Channel, catalog.Availability) {
	ch := saved
	avail := saved.Availability
	if loaded, ok := m.findLoaded(saved); ok {
		ch = loaded
		avail = m.listingAvailability(loaded)
	}
	if m.player.isPlaying(ch) {
		avail = catalog.AvailabilityLive
	}
	return ch, avail
}

// appendFavorites appends the favorites that pass the filters. A filtered
// favorite is not marked as seen, so it does not hide a later row.
func (m Model) appendFavorites(items []ListItem, p itemPass) []ListItem {
	// Na tela inicial, o filtro de idioma não esconde favoritos. Texto e audiência continuam valendo.
	if m.Mode() == ModeCategories {
		p.prefs.languages = nil
	}

	for _, fav := range m.list.favorites {
		if !m.savedOnList(fav) || (fav.ID == "" && fav.Login == "") {
			continue
		}
		ch, avail := m.resolveSaved(fav)
		if p.isSeen(ch) || !p.passes(ch) {
			continue
		}
		items = append(items, channelItem(ItemTypeFavorite, ch, avail))
		p.markSeen(ch)
	}
	return items
}

// appendRecents appends the recents that are not favorites. The seen check
// runs on the stored channel and on the resolved one; the seen mark comes
// from the resolved one. Sem filtro de texto e sem o usuário ter pedido o
// resto, vão homeRecentsLimit deles e a linha "mais…" com quantos sobram.
// Depois do "mais…", a lista inteira termina na linha "menos…", que recolhe.
func (m Model) appendRecents(items []ListItem, p itemPass) []ListItem {
	limited := p.query == "" && !m.list.recentsExpanded
	shown, hidden := 0, 0
	for _, rec := range m.list.recents {
		if !m.savedOnList(rec) || (rec.ID == "" && rec.Login == "") {
			continue
		}
		if p.isSeen(rec) {
			continue
		}
		ch, avail := m.resolveSaved(rec)
		if p.isSeen(ch) || !p.passes(ch) {
			continue
		}
		if limited && shown == homeRecentsLimit {
			hidden++
			continue
		}
		items = append(items, channelItem(ItemTypeRecent, ch, avail))
		p.markSeen(ch)
		shown++
	}
	switch {
	case hidden > 0:
		items = append(items, ListItem{Type: ItemTypeMoreRecents, Hidden: hidden})
	case p.query == "" && shown > homeRecentsLimit:
		items = append(items, ListItem{Type: ItemTypeFewerRecents, Hidden: shown - homeRecentsLimit})
	}
	return items
}

// appendContent appends what the current screen lists below the saved
// channels.
func (m Model) appendContent(items []ListItem, p itemPass) []ListItem {
	switch m.Mode() {
	case ModeCategories:
		if p.query != "" {
			p.categoryText = m.list.ensureCategoryFilterText()
		}
		items = m.appendCategories(items, m.list.categories, p)
	case ModeSearch:
		// An exact channel hit first (v1.9 ticket 11), then categories, then the
		// other channels (ticket 09).
		if p.query != "" {
			p.listedText = m.list.ensureChannelFilterText()
			p.categoryText = m.list.ensureSearchCategoryFilterText()
		}
		items = m.appendListed(items, p, ItemTypeExactChannel)
		items = m.appendCategories(items, m.list.search.categories, p)
		items = m.appendListed(items, p, ItemTypeChannel)
		items = m.appendYouTubeOffer(items, p)
	case ModeChannels:
		if p.query != "" {
			p.listedText = m.list.ensureChannelFilterText()
		}
		items = m.appendListed(items, p, ItemTypeChannel)
	}
	return items
}

// appendYouTubeOffer põe, depois dos resultados da plataforma, a linha que
// oferece abrir no YouTube o @canal buscado. Ela fica mesmo sem resultado.
func (m Model) appendYouTubeOffer(items []ListItem, p itemPass) []ListItem {
	ch, ok := m.youtubeOffer()
	if !ok || !p.matchesFilter(ch.Login, "", "") {
		return items
	}
	return append(items, ListItem{Type: ItemTypeYouTubeOffer, Channel: &ch})
}

// appendCategories aplica o filtro e marca as fixadas na busca. Na tela
// inicial, elas já aparecem na seção própria e não se repetem no catálogo.
func (m Model) appendCategories(items []ListItem, cats []catalog.Category, p itemPass) []ListItem {
	for i, cat := range cats {
		if p.full(items) {
			break
		}
		if !p.matchesCategory(i, cat.Name) {
			continue
		}
		pinned := m.categoryPinned(cat.ID)
		if m.Mode() == ModeCategories && pinned {
			continue
		}
		items = append(items, ListItem{Type: ItemTypeCategory, Category: &cat, Favorite: pinned})
	}
	return items
}

// appendListed appends the channels of the loaded listing that are not in the
// list yet and pass the filters. With ItemTypeExactChannel it takes only the
// channels the search query names exactly.
func (m Model) appendListed(items []ListItem, p itemPass, itemType ListItemType) []ListItem {
	for i, ch := range m.list.channels {
		if p.full(items) {
			break
		}
		if itemType == ItemTypeExactChannel && !catalog.ExactChannelMatch(platformSearchQuery(m.list.search.query), ch) {
			continue
		}
		if !p.passesListed(i, ch) || p.isSeen(ch) {
			continue
		}
		avail := m.listingAvailability(ch)
		if m.player.isPlaying(ch) {
			avail = catalog.AvailabilityLive
		}
		it := channelItem(itemType, ch, avail)
		it.Favorite = p.starred[i]
		items = append(items, it)
		p.markSeen(ch)
	}
	return items
}

// starredListing devolve os índices dos canais da listagem que são favoritos.
// Cada favorito marca um canal só: o de mesmo ID e, sem ele, o primeiro que
// casa pelo login. Um login retomado por outro canal não leva a ★ do favorito.
func (m Model) starredListing() map[int]bool {
	if len(m.list.favorites) == 0 || len(m.list.channels) == 0 {
		return nil
	}
	out := make(map[int]bool)
	for _, fav := range m.list.favorites {
		idx := -1
		if fav.ID != "" {
			idx = slices.IndexFunc(m.list.channels, func(ch catalog.Channel) bool {
				return ch.ID == fav.ID && channelMatches(fav, ch)
			})
		}
		if idx < 0 {
			idx = slices.IndexFunc(m.list.channels, func(ch catalog.Channel) bool { return channelMatches(fav, ch) })
		}
		if idx >= 0 {
			out[idx] = true
		}
	}
	return out
}

// listingAvailability resolves the availability of a channel from the loaded
// listing: explicit evidence from the Source wins; a viewer count only exists
// for an active stream; a category listing only contains live streams.
// Anything else is unknown — a missing viewer count is never offline.
func (m Model) listingAvailability(ch catalog.Channel) catalog.Availability {
	if ch.Availability != catalog.AvailabilityUnknown {
		return ch.Availability
	}
	if ch.Viewers != nil {
		return catalog.AvailabilityLive
	}
	if m.Mode() == ModeChannels {
		return catalog.AvailabilityLive
	}
	return catalog.AvailabilityUnknown
}

// isPlaying reports whether ch is the channel the player is showing now.
// A channel being played is live regardless of what the store says.
func (p playbackState) isPlaying(ch catalog.Channel) bool {
	if p.login == "" || ch.Login == "" {
		return false
	}
	switch p.state {
	case catalog.PlayerStatePlaying, catalog.PlayerStatePaused, catalog.PlayerStateBreak:
		if platform.IsNonTwitch(ch.Platform) {
			return samePlayerLabel(ch.Platform, p.login, ch.PlayerLabel())
		}
		return strings.EqualFold(p.login, ch.Login)
	default:
		return false
	}
}

// markChannelOffline records explicit offline evidence for the channel identified by label
// in the channels listing, favorites and recents. Only the matching channel is
// touched: viewers of other channels stay intact. The slices are copied so
// earlier Model values that share a backing array are not mutated.
func (m *Model) markChannelOffline(label string) {
	if strings.TrimSpace(label) == "" {
		return
	}
	apply := func(chs []catalog.Channel) []catalog.Channel {
		out := make([]catalog.Channel, len(chs))
		copy(out, chs)
		for i := range out {
			if !samePlayerLabel(out[i].CanonicalPlatform(), out[i].PlayerLabel(), label) {
				continue
			}
			out[i].Availability = catalog.AvailabilityOffline
			out[i].Viewers = nil
		}
		return out
	}
	m.list.channels = apply(m.list.channels)
	m.list.favorites = apply(m.list.favorites)
	m.list.recents = apply(m.list.recents)
	if m.list.pendingRecents != nil {
		m.list.pendingRecents = apply(m.list.pendingRecents)
	}
}

// refreshSavedAvailability copies the stream state of freshly loaded channels
// into the matching favorites and recents, so the evidence survives leaving the
// listing. Identity is preserved; availability, viewers, title and category
// change. Channels absent from the listing keep what they had: absence is not
// evidence.
func (m *Model) refreshSavedAvailability(loaded []catalog.Channel) {
	m.list.favorites = m.withLoadedAvailability(m.list.favorites, loaded)
	m.list.recents = m.withLoadedAvailability(m.list.recents, loaded)
	if m.list.pendingRecents != nil {
		m.list.pendingRecents = m.withLoadedAvailability(m.list.pendingRecents, loaded)
	}
}

// withLoadedAvailability returns a copy of saved with the evidence from loaded
// applied. It never mutates saved, whose backing array may be shared with
// earlier Model values.
func (m Model) withLoadedAvailability(saved, loaded []catalog.Channel) []catalog.Channel {
	out := make([]catalog.Channel, len(saved))
	copy(out, saved)
	for i := range out {
		for _, c := range loaded {
			if !channelMatches(out[i], c) {
				continue
			}
			avail := m.listingAvailability(c)
			if avail == catalog.AvailabilityUnknown {
				break
			}
			out[i].Availability = avail
			out[i].Viewers = c.Viewers
			out[i].Title = c.Title
			if out[i].CanonicalPlatform() == platform.YouTube && strings.TrimSpace(c.DisplayName) != "" {
				out[i].DisplayName = c.DisplayName
			}
			if c.CategoryID != nil {
				out[i].CategoryID = c.CategoryID
			}
			if c.CategoryName != nil {
				out[i].CategoryName = c.CategoryName
			}
			if c.Language != nil {
				out[i].Language = c.Language
			}
			if avail == catalog.AvailabilityOffline {
				out[i].Viewers = nil
			}
			break
		}
	}
	return out
}

// HighlightedID returns the stable ID of the currently highlighted item.
func (m Model) HighlightedID() string {
	return m.list.highlightedID
}

// HighlightedItem returns the currently highlighted ListItem, if any.
// A load error replaces the rows on screen, so no row is highlighted under it;
// an unavailable catalog leaves them there.
func (m Model) HighlightedItem() (ListItem, bool) {
	if m.list.highlightedID == "" || m.list.hardErr() {
		return ListItem{}, false
	}
	for _, it := range m.VisibleItems() {
		if it.ID() == m.list.highlightedID {
			return it, true
		}
	}
	return ListItem{}, false
}

// HighlightedCategory returns the currently highlighted category by ID.
func (m Model) HighlightedCategory() (catalog.Category, bool) {
	it, ok := m.HighlightedItem()
	if !ok || (it.Type != ItemTypeCategory && it.Type != ItemTypePinnedCategory) || it.Category == nil {
		return catalog.Category{}, false
	}
	return *it.Category, true
}

// HighlightedChannel returns the currently highlighted channel by ID.
func (m Model) HighlightedChannel() (catalog.Channel, bool) {
	it, ok := m.HighlightedItem()
	if !ok || it.Channel == nil {
		return catalog.Channel{}, false
	}
	return *it.Channel, true
}

// SelectedCategory returns the last category confirmed with Enter, or nil if none.
func (m Model) SelectedCategory() *catalog.Category {
	if m.list.selectedCategory == nil {
		return nil
	}
	c := *m.list.selectedCategory
	return &c
}

// SelectedChannel returns the last channel confirmed with Enter, or nil if none.
func (m Model) SelectedChannel() *catalog.Channel {
	if m.list.selectedChannel == nil {
		return nil
	}
	ch := *m.list.selectedChannel
	return &ch
}

func (m Model) returnToCategories() (tea.Model, tea.Cmd) {
	m.list.tracker.cancelActive()
	m.list.generation++
	m.list.hydrateGen++
	m.applyPendingRecents()
	m.list.mode = ModeCategories
	m.list.search = searchState{}
	m.list.quickOpen = quickOpenState{}
	m.list.filtering = false
	m.list.prefs.menuOpen = false
	m.list.filter = ""
	m.list.channels = nil
	m.clearStaleStatusErrors()
	m.list.nextCursor = ""
	m.list.hasMore = false
	m.list.focusResults = false
	if m.list.selectedCategory != nil && m.list.selectedCategory.ID != "" {
		m.list.highlightedID = m.list.selectedCategory.ID
		m.list.highlightedLogin = ""
		m.list.highlightedPlatform = ""
	}
	m.reconcileHighlight()
	if m.browser == nil {
		m.list.loading = false
		// No Browser to reload, but the hydrate generation moved: ask again so
		// saved channels do not stay unverified.
		return m, m.withHydrate(nil)
	}
	m.list.loading = true
	return m, m.withHydrate(m.fetchCategoriesCmd(m.list.generation, "", false))
}

// canReturnToSearch indica se a categoria em exibição foi aberta a partir dos
// resultados da busca, caso em que o primeiro Esc volta aos resultados.
func (m Model) canReturnToSearch() bool {
	return m.list.search.categoryOpened
}

// returnToSearch restaura a lista de resultados da busca preservada quando a
// categoria foi aberta com Enter.
func (m Model) returnToSearch() (tea.Model, tea.Cmd) {
	m.list.tracker.cancelActive()
	m.list.generation++
	m.list.hydrateGen++
	m.applyPendingRecents()
	m.list.mode = ModeSearch
	m.list.channels = m.list.search.savedChannels
	m.list.nextCursor = m.list.search.savedNextCursor
	m.list.hasMore = m.list.search.savedHasMore
	m.list.highlightedID = m.list.search.savedHighlightedID
	m.list.highlightedLogin = ""
	m.list.highlightedPlatform = ""
	m.list.selectedCategory = m.list.search.originCategory
	m.list.search.savedChannels = nil
	m.list.search.savedNextCursor = ""
	m.list.search.savedHasMore = false
	m.list.search.savedHighlightedID = ""
	m.list.search.categoryOpened = false
	m.list.filtering = false
	m.list.search.active = false
	m.list.quickOpen = quickOpenState{}
	m.list.prefs.menuOpen = false
	m.list.filter = ""
	m.list.search.input = ""
	m.clearStaleStatusErrors()
	m.list.focusResults = false
	m.list.loading = false
	m.reconcileHighlight()
	return m, m.withHydrate(nil)
}

// returnFromSearch steps back from search results to the list that started the
// search. A search opened inside a category reloads that category's channels;
// a search opened from the categories list returns to categories.
func (m Model) returnFromSearch() (tea.Model, tea.Cmd) {
	if m.list.search.origin == ModeChannels && m.list.selectedCategory != nil {
		return m.returnToChannels()
	}
	return m.returnToCategories()
}

func (m Model) returnToChannels() (tea.Model, tea.Cmd) {
	if m.list.selectedCategory == nil {
		return m.returnToCategories()
	}
	cat := *m.list.selectedCategory
	m.list.tracker.cancelActive()
	m.list.generation++
	m.list.hydrateGen++
	m.applyPendingRecents()
	m.list.mode = ModeChannels
	m.list.search = searchState{}
	m.list.quickOpen = quickOpenState{}
	m.list.filtering = false
	m.list.prefs.menuOpen = false
	m.list.filter = ""
	m.clearStaleStatusErrors()
	m.list.nextCursor = ""
	m.list.hasMore = false
	m.list.channels = nil
	m.clearHighlight()
	m.list.focusResults = true
	if m.browser == nil {
		m.list.loading = false
		// No Browser to reload, but the hydrate generation moved: ask again so
		// saved channels do not stay unverified.
		return m, m.withHydrate(nil)
	}
	m.list.loading = true
	return m, m.withHydrate(m.fetchChannelsCmd(m.list.generation, cat, "", false))
}

func (m Model) retryCurrentMode() (tea.Model, tea.Cmd) {
	if m.browser == nil && m.searcher == nil && len(m.resolvers) == 0 {
		return m, nil
	}
	m.list.tracker.cancelActive()
	m.list.generation++
	m.list.hydrateGen++
	m.applyPendingRecents()
	m.reconcileHighlight()
	m.list.loading = true
	m.list.err = nil
	m.list.nextCursor = ""
	m.list.hasMore = false

	switch m.Mode() {
	case ModeChannels:
		if m.list.selectedCategory != nil {
			if m.browser == nil {
				m.list.loading = false
				return m, m.withHydrate(nil)
			}
			return m, m.withHydrate(m.fetchChannelsCmd(m.list.generation, *m.list.selectedCategory, "", false))
		}
		m.list.mode = ModeCategories
		m.list.channels = nil
		if m.browser == nil {
			m.list.loading = false
			return m, m.withHydrate(nil)
		}
		return m, m.withHydrate(m.fetchCategoriesCmd(m.list.generation, "", false))
	case ModeSearch:
		if strings.TrimSpace(m.list.search.query) != "" {
			if m.searcher == nil && m.browser == nil {
				m.list.loading = false
				return m, m.withHydrate(nil)
			}
			return m, m.withHydrate(m.fetchSearchCmd(m.list.generation, m.list.search.query))
		}
		m.list.mode = ModeCategories
		m.list.channels = nil
		if m.browser == nil {
			m.list.loading = false
			return m, m.withHydrate(nil)
		}
		return m, m.withHydrate(m.fetchCategoriesCmd(m.list.generation, "", false))
	default:
		if m.browser == nil {
			m.list.loading = false
			return m, m.withHydrate(nil)
		}
		return m, m.withHydrate(m.fetchCategoriesCmd(m.list.generation, "", false))
	}
}

// queueRecent records ch as the newest recent for persistence without changing
// the visible list. VisibleItems keeps using m.recents until applyPendingRecents
// runs on the next list load.
func (m *Model) queueRecent(ch catalog.Channel) {
	base := m.list.recents
	if m.list.pendingRecents != nil {
		base = m.list.pendingRecents
	}
	filtered := make([]catalog.Channel, 0, len(base))
	for _, r := range base {
		if !channelMatches(r, ch) {
			filtered = append(filtered, r)
		}
	}
	m.list.pendingRecents = append([]catalog.Channel{ch}, filtered...)
	if len(m.list.pendingRecents) > defaultMaxRecents {
		m.list.pendingRecents = m.list.pendingRecents[:defaultMaxRecents]
	}
	m.list.recentLog.Opened(store.FromChannel(ch))
}

// applyPendingRecents promotes the store-ordered recents into the visible list.
func (m *Model) applyPendingRecents() {
	if m.list.pendingRecents == nil {
		return
	}
	m.list.recents = m.list.pendingRecents
	m.list.pendingRecents = nil
}

// ToggleFavorite toggles ch in favorites. If present, removes it; if absent, adds it.
// Returns true if added, false if removed.
func (m *Model) ToggleFavorite(ch catalog.Channel) bool {
	for i, fav := range m.list.favorites {
		if channelMatches(fav, ch) {
			m.list.favorites = slices.Concat(m.list.favorites[:i], m.list.favorites[i+1:])
			return false
		}
	}
	m.list.favorites = append(m.list.favorites, ch)
	return true
}

func (l listState) toStoreState() store.State {
	recs := l.recents
	if l.pendingRecents != nil {
		recs = l.pendingRecents
	}
	return store.State{
		Favorites:          store.FromChannels(l.favorites),
		FavoriteCategories: append([]store.Category(nil), l.favoriteCategories...),
		Recents:            store.FromChannels(recs),
		RecentLog:          l.recentLog,
	}
}

type storeSavedMsg struct {
	Err    error
	Notice string
	Name   string
	// RecentsAcked é o último evento de recente do estado gravado; com a
	// gravação bem-sucedida, o diário da UI descarta os eventos até ele.
	RecentsAcked uint64
}

func (m Model) saveStoreCmd(notice ...string) tea.Cmd {
	if m.store == nil {
		return nil
	}
	st := m.list.toStoreState()
	s := m.store
	confirmation := ""
	if len(notice) > 0 {
		confirmation = notice[0]
	}
	return m.storeSaves.cmd(func() tea.Msg {
		name := ""
		if len(notice) > 1 {
			name = notice[1]
		}
		return storeSavedMsg{Err: s.Save(st), Notice: confirmation, Name: name, RecentsAcked: st.RecentLog.LastSeq()}
	})
}

func (m Model) toggleFavoriteHighlighted() (tea.Model, tea.Cmd) {
	it, ok := m.HighlightedItem()
	if !ok {
		return m, nil
	}
	if it.Category != nil {
		return m.toggleCategory(*it.Category)
	}
	if it.Channel == nil || it.Type == ItemTypeYouTubeOffer {
		return m, nil
	}
	ch := *it.Channel
	added := m.ToggleFavorite(ch)
	notice := "favorites.removed_named"
	if added {
		notice = "favorites.added_named"
	}
	m.clearStatusNotice()
	cmd := m.saveStoreCmd(notice, m.channelShortLabel(ch))
	m.reconcileHighlight()
	return m, cmd
}

// forgetRecentHighlighted tira dos recentes o canal destacado na seção Recentes
// e grava a lista. O destaque fica na mesma linha, agora no recente seguinte;
// sem recente abaixo, vai ao de cima; sem nenhum, à linha que veio para o
// lugar, já da seção seguinte.
func (m Model) forgetRecentHighlighted() (tea.Model, tea.Cmd) {
	it, ok := m.HighlightedItem()
	if m.Focus() == FocusChat || !ok || it.Type != ItemTypeRecent || it.Channel == nil {
		m.warnStatus(m.t("feedback.forget_recent"))
		return m, nil
	}
	ch := *it.Channel
	idx := m.list.indexOfHighlighted(m.VisibleItems())
	forget := func(recents []catalog.Channel) []catalog.Channel {
		return slices.DeleteFunc(slices.Clone(recents), func(r catalog.Channel) bool { return channelMatches(r, ch) })
	}
	m.list.recents = forget(m.list.recents)
	if m.list.pendingRecents != nil {
		m.list.pendingRecents = forget(m.list.pendingRecents)
	}
	m.list.recentLog.Forgot(store.FromChannel(ch))
	m.settleRecentsExpanded()
	items := m.VisibleItems()
	isRecent := func(i int) bool { return i >= 0 && i < len(items) && items[i].Type == ItemTypeRecent }
	if !isRecent(idx) && isRecent(idx-1) {
		idx--
	}
	m.setHighlightToItem(items, idx)
	m.clearStatusNotice()
	return m, m.saveStoreCmd("recents.removed_named", m.channelShortLabel(ch))
}

// settleRecentsExpanded desfaz a expansão quando os recentes que sobraram já
// cabem sem a linha "mais…": o recente que entrar depois volta a ficar
// escondido, em vez de abrir a lista com um "menos…" que ninguém pediu. Com
// filtro de texto a expansão não aparece, então fica como está.
func (m *Model) settleRecentsExpanded() {
	if !m.list.recentsExpanded || strings.TrimSpace(m.list.filter) != "" {
		return
	}
	if !slices.ContainsFunc(m.VisibleItems(), func(it ListItem) bool { return it.Type == ItemTypeFewerRecents }) {
		m.list.recentsExpanded = false
	}
}

// collapseRecents volta à seção Recentes com os primeiros e a linha "mais…",
// que recebe o destaque: a janela da lista se centra nela, e a seção de baixo
// fica logo abaixo, sem rolar a lista inteira de recentes.
func (m Model) collapseRecents() Model {
	m.list.recentsExpanded = false
	items := m.VisibleItems()
	if idx := slices.IndexFunc(items, func(it ListItem) bool { return it.Type == ItemTypeMoreRecents }); idx >= 0 {
		m.setHighlightToItem(items, idx)
		return m
	}
	m.reconcileHighlight()
	return m
}

// listRecents são os recentes que a lista ativa mostra, os pendentes
// inclusive: os da plataforma dela e, na lista inicial, os de plataforma sem
// catálogo. Cada plataforma tem a própria tela inicial com os próprios
// recentes, então limpar não toca os de outra.
func (m Model) listRecents() []catalog.Channel {
	var out []catalog.Channel
	for _, ch := range slices.Concat(m.list.recents, m.list.pendingRecents) {
		if m.savedOnList(ch) && !slices.ContainsFunc(out, func(o catalog.Channel) bool { return channelMatches(o, ch) }) {
			out = append(out, ch)
		}
	}
	return out
}

// hasSavedOfType diz se a lista ativa tem algum favorito (ItemTypeFavorite) ou
// algum recente (ItemTypeRecent) para mostrar na tela inicial, pendentes
// inclusive, sem contar os filtros de canal. Um recente que também é favorito
// aparece só entre os favoritos e não conta como recente.
func (m Model) hasSavedOfType(kind ListItemType) bool {
	named := func(ch catalog.Channel) bool { return ch.ID != "" || ch.Login != "" }
	isFavorite := func(ch catalog.Channel) bool {
		return slices.ContainsFunc(m.list.favorites, func(f catalog.Channel) bool {
			return named(f) && m.savedOnList(f) && channelMatches(f, ch)
		})
	}
	if kind == ItemTypeFavorite {
		return slices.ContainsFunc(m.list.favorites, func(ch catalog.Channel) bool { return named(ch) && m.savedOnList(ch) })
	}
	// A tela inicial troca os recentes pelos pendentes ao abrir
	// (applyPendingRecents): conta o que ela vai mostrar, e não a união dos dois.
	recents := m.list.recents
	if m.list.pendingRecents != nil {
		recents = m.list.pendingRecents
	}
	return slices.ContainsFunc(recents, func(ch catalog.Channel) bool { return named(ch) && m.savedOnList(ch) && !isFavorite(ch) })
}

// askClearRecents põe na barra a pergunta de limpar os recentes da lista. Sem
// recente nenhum, a barra só diz isso.
func (m Model) askClearRecents() (tea.Model, tea.Cmd) {
	if len(m.listRecents()) == 0 {
		m.warnStatus(m.t("recents.clear_none"))
		return m, nil
	}
	m.list.confirmClear = true
	return m, nil
}

// updateConfirmKey responde à pergunta da barra: y limpa, Esc ou n a desfazem
// sem mudar nada, e o resto das teclas espera a resposta.
func (m Model) updateConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.keys.actionFor(modeConfirm, msg) {
	case actConfirm:
		m.list.confirmClear = false
		return m.clearRecents()
	case actCancelConfirm:
		m.list.confirmClear = false
	}
	return m, nil
}

// clearRecents tira da lista os recentes dela e grava. Cada um vira uma
// remoção no diário, como o x: outra instância que ainda os tem na memória não
// os traz de volta, e o canal que ela abrir depois entra. O destaque que estava
// num recente ou no "mais…" vai ao topo da tela inicial, nas categorias
// fixadas, nos favoritos ou no catálogo. O destaque na linha "menos…" conta
// como num recente.
func (m Model) clearRecents() (tea.Model, tea.Cmd) {
	cleared := m.listRecents()
	if len(cleared) == 0 {
		return m, nil
	}
	onRecent := false
	if it, ok := m.HighlightedItem(); ok {
		onRecent = it.Type == ItemTypeRecent || it.Type == ItemTypeMoreRecents || it.Type == ItemTypeFewerRecents
	}
	keep := func(recents []catalog.Channel) []catalog.Channel {
		return slices.DeleteFunc(slices.Clone(recents), m.savedOnList)
	}
	m.list.recents = keep(m.list.recents)
	if m.list.pendingRecents != nil {
		m.list.pendingRecents = keep(m.list.pendingRecents)
	}
	for _, ch := range cleared {
		m.list.recentLog.Forgot(store.FromChannel(ch))
	}
	// Uma abertura ainda não gravada cujo canal o limite de 50 já tirou da
	// lista em memória iria ao disco na próxima gravação: sai também, se for
	// desta lista.
	for _, ch := range m.list.recentLog.OpenedChannels() {
		if m.savedOnList(ch.ToChannel()) {
			m.list.recentLog.Forgot(ch)
		}
	}
	m.list.recentsExpanded = false
	if onRecent {
		m.setHighlightToItem(m.VisibleItems(), 0)
	} else {
		m.reconcileHighlight()
	}
	m.clearStatusNotice()
	return m, m.saveStoreCmd("recents.cleared")
}

func (m Model) selectHighlighted() (tea.Model, tea.Cmd) {
	it, ok := m.HighlightedItem()
	if !ok {
		return m, nil
	}

	switch it.Type {
	case ItemTypeMoreRecents:
		// O destaque fica na mesma posição, agora no primeiro recente que
		// estava escondido.
		m.list.recentsExpanded = true
		m.reconcileHighlight()
		return m, nil

	case ItemTypeFewerRecents:
		return m.collapseRecents(), nil

	case ItemTypeCategory, ItemTypePinnedCategory:
		if it.Category == nil {
			return m, nil
		}
		selected := *it.Category
		if m.list.selectedCategory == nil || m.list.selectedCategory.ID != selected.ID || m.list.selectedCategory.Name != selected.Name {
			m.list.prefs.seenLanguages = nil
		}
		if m.browser == nil {
			m.list.selectedCategory = &selected
			return m, func() tea.Msg {
				return CategorySelectedMsg{Category: selected}
			}
		}
		m.list.tracker.cancelActive()
		m.list.generation++
		if m.Mode() == ModeSearch {
			m.list.search.categoryOpened = true
			m.list.search.savedChannels = m.list.channels
			m.list.search.savedNextCursor = m.list.nextCursor
			m.list.search.savedHasMore = m.list.hasMore
			m.list.search.savedHighlightedID = it.ID()
		} else {
			m.list.search = searchState{}
		}
		m.list.selectedCategory = &selected
		m.list.mode = ModeChannels
		m.list.channels = nil
		m.list.filter = ""
		m.list.filtering = false
		m.list.search.active = false
		m.clearHighlight()
		m.list.focusResults = true
		m.list.nextCursor = ""
		m.list.hasMore = false
		m.clearStaleStatusErrors()
		m.list.loading = true
		return m, m.fetchChannelsCmd(m.list.generation, selected, "", false)

	default: // ItemTypeChannel, ItemTypeExactChannel, ItemTypeFavorite, ItemTypeRecent, ItemTypeYouTubeOffer
		if it.Channel == nil {
			return m, nil
		}
		selected := *it.Channel
		// Stamp the open category onto a category-listing row so the status bar
		// shows the channel's game. Favorites, recents and search hits keep
		// whatever CategoryName the Source already set; unknown stays empty and
		// the bar omits it (never the last list visited).
		if it.Type == ItemTypeChannel && m.Mode() == ModeChannels {
			stampChannelCategory(&selected, m.list.selectedCategory)
		}
		m.list.selectedChannel = &selected
		// Opening a channel drops the local filter so favorites and the rest of
		// the list are visible again; the user did not ask to stay filtered.
		m.list.filter = ""
		m.list.filtering = false
		m.list.enters++
		enter := m.list.enters
		// Recents are queued for the store in ChannelSelectedMsg; the visible
		// order stays frozen so Enter does not land on a shifted row.
		return m, func() tea.Msg {
			return ChannelSelectedMsg{Channel: selected, Enter: enter}
		}
	}
}

// stampChannelCategory fills CategoryID/CategoryName from the open category
// when the channel itself does not already carry them (category listing rows).
func stampChannelCategory(ch *catalog.Channel, cat *catalog.Category) {
	if ch == nil || cat == nil {
		return
	}
	if (ch.CategoryName == nil || strings.TrimSpace(*ch.CategoryName) == "") && strings.TrimSpace(cat.Name) != "" {
		name := cat.Name
		ch.CategoryName = &name
	}
	if (ch.CategoryID == nil || strings.TrimSpace(*ch.CategoryID) == "") && strings.TrimSpace(cat.ID) != "" {
		id := cat.ID
		ch.CategoryID = &id
	}
}

func (m *Model) moveHighlight(delta int) {
	items := m.VisibleItems()
	if len(items) == 0 {
		// Sem linha nenhuma, a seta não escolhe nada: a carga em andamento
		// ainda destaca o primeiro resultado.
		m.clearHighlight()
		return
	}
	// A manual move is the user's choice; a pending load must not override it.
	m.list.focusResults = false
	idx := m.list.indexOfHighlighted(items)
	if idx < 0 {
		m.setHighlightToItem(items, 0)
		return
	}
	next := idx + delta
	if next < 0 {
		next = 0
	}
	if next >= len(items) {
		next = len(items) - 1
	}
	m.setHighlightToItem(items, next)
}

// clearHighlight drops the highlight identity and its cached position.
func (m *Model) clearHighlight() {
	m.list.highlightedID = ""
	m.list.highlightedLogin = ""
	m.list.highlightedPlatform = ""
	m.list.highlightIndex = 0
}

// setHighlightToItem points the highlight at items[idx] and refreshes the
// cached index and channel login used after a later list reload.
func (m *Model) setHighlightToItem(items []ListItem, idx int) {
	if len(items) == 0 {
		m.clearHighlight()
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(items) {
		idx = len(items) - 1
	}
	it := items[idx]
	m.list.highlightedID = it.ID()
	m.list.highlightIndex = idx
	m.list.highlightedLogin = ""
	m.list.highlightedPlatform = ""
	if it.Channel != nil {
		m.list.highlightedLogin = it.Channel.Login
		m.list.highlightedPlatform = it.Channel.CanonicalPlatform()
	}
}

// indexOfHighlighted finds the highlighted row by stable ID, then by channel
// login. Returns -1 when neither identity is present in items.
func (l listState) indexOfHighlighted(items []ListItem) int {
	if l.highlightedID != "" {
		for i, it := range items {
			if it.ID() == l.highlightedID {
				return i
			}
		}
	}
	if l.highlightedLogin != "" {
		for i, it := range items {
			if it.Channel != nil &&
				it.Channel.CanonicalPlatform() == platform.Normalize(l.highlightedPlatform) &&
				(it.Channel.Login == l.highlightedLogin ||
					(it.Channel.CanonicalPlatform() != platform.YouTube && strings.EqualFold(it.Channel.Login, l.highlightedLogin))) {
				return i
			}
		}
	}
	return -1
}

// reconcileHighlight keeps the highlight on the same identity after the
// visible list changes. When that identity is gone (refresh dropped a channel,
// filter hid a row), the highlight lands on the nearest remaining row at the
// previous index — never forced back to the top.
func (m *Model) reconcileHighlight() {
	items := m.VisibleItems()
	if len(items) == 0 {
		if m.totalItemCount() == 0 {
			m.clearHighlight()
		}
		return
	}
	if idx := m.list.indexOfHighlighted(items); idx >= 0 {
		m.setHighlightToItem(items, idx)
		return
	}
	m.setHighlightToItem(items, m.list.highlightIndex)
}

// settleHighlightAfterLoad places the highlight after a category, channel or
// search page arrives. Right after a category or search is opened, the
// highlight goes to the first result of that screen, so Enter opens what the
// user just asked for; after the jump to the live categories, to the first of
// them.
// Search results are preferred
// by catalog.PreferSearchChannels before this runs (exact login, then exact
// display name), and firstResultID puts that hit ahead of the categories. Otherwise (refresh, next page) the
// highlighted item keeps its place by identity, or the nearest neighbor when
// that identity left the list.
func (m *Model) settleHighlightAfterLoad() {
	if !m.list.focusResults {
		m.reconcileHighlight()
		return
	}
	m.list.focusResults = false
	if id, ok := m.firstResultID(); ok {
		items := m.VisibleItems()
		for i, it := range items {
			if it.ID() == id {
				m.setHighlightToItem(items, i)
				return
			}
		}
		m.list.highlightedID = id
		m.list.highlightedLogin = ""
		m.list.highlightedPlatform = ""
		m.list.highlightIndex = 0
		return
	}
	m.reconcileHighlight()
}

// firstResultID returns the ID of the first visible row of the loaded listing.
// For search, a channel named exactly by the query wins, and PreferSearchChannels
// already put it at channels[0]. Without one, categories come first
// (PreferSearchCategories), then channels[0]. Um favorito entre os resultados
// fica no lugar dele, com ★, e recebe o destaque como os outros. An exact hit
// hidden by the preference filters has no row, so the categories take over.
func (m Model) firstResultID() (string, bool) {
	items := m.VisibleItems()
	if m.Mode() == ModeCategories {
		if i := firstLiveCategory(items); i >= 0 {
			return items[i].ID(), true
		}
		return "", false
	}
	if m.Mode() == ModeSearch {
		for _, ch := range m.list.channels {
			if !catalog.ExactChannelMatch(platformSearchQuery(m.list.search.query), ch) {
				continue
			}
			for _, it := range items {
				if it.Channel != nil && channelMatches(*it.Channel, ch) {
					return it.ID(), true
				}
			}
		}
	}
	if m.Mode() == ModeSearch && len(m.list.search.categories) > 0 {
		targetID := m.list.search.categories[0].ID
		for _, it := range items {
			if it.Type == ItemTypeCategory && it.Category != nil && it.Category.ID == targetID {
				return it.ID(), true
			}
		}
		if targetID != "" {
			return targetID, true
		}
	}
	if m.Mode() == ModeSearch && len(m.list.channels) > 0 {
		target := m.list.channels[0]
		for _, it := range items {
			if it.Channel != nil && channelMatches(*it.Channel, target) {
				return it.ID(), true
			}
		}
	}
	for _, it := range items {
		if it.Type == ItemTypeCategory && m.Mode() == ModeSearch {
			return it.ID(), true
		}
		if it.Type == ItemTypeChannel {
			return it.ID(), true
		}
	}
	for _, ch := range m.list.channels {
		for _, it := range items {
			if it.Channel != nil && channelMatches(*it.Channel, ch) {
				return it.ID(), true
			}
		}
	}
	return "", false
}

// firstLiveCategory é o índice da primeira linha do catálogo ao vivo em items,
// ou -1. Na tela inicial, as fixadas ficam na seção delas, fora do catálogo.
func firstLiveCategory(items []ListItem) int {
	return slices.IndexFunc(items, func(it ListItem) bool { return it.Type == ItemTypeCategory })
}

// focusLiveCatalog destaca a primeira categoria ao vivo já carregada e, com uma
// recarga a caminho, pede que ela destaque a primeira da página nova. Uma seta
// antes de a página chegar desfaz o pedido, como nos resultados.
func (m *Model) focusLiveCatalog() {
	if m.Mode() != ModeCategories || m.list.hardErr() {
		return
	}
	m.list.focusResults = m.list.loading
	items := m.VisibleItems()
	if i := firstLiveCategory(items); i >= 0 {
		m.setHighlightToItem(items, i)
	}
}

func (m Model) visibleItemIDs() []string {
	items := m.VisibleItems()
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID()
	}
	return ids
}

func (m Model) totalItemCount() int {
	return len(m.VisibleItems())
}

func (m Model) shouldLoadNextPage() bool {
	if m.browser == nil || m.list.loading || !m.list.hasMore || m.list.nextCursor == "" {
		return false
	}
	if m.Mode() == ModeSearch {
		return false
	}
	if m.list.softErr() {
		// The site refused the last page. Scrolling must not ask it again on
		// every key (a held key would hammer the wall that blocked the app);
		// "r" is the way to try again, as the notice says.
		return false
	}
	ids := m.visibleItemIDs()
	if len(ids) == 0 {
		return m.Mode() == ModeChannels
	}
	return ids[len(ids)-1] == m.list.highlightedID
}

func (m Model) fetchCategoriesCmd(gen uint64, cursor string, appendPage bool) tea.Cmd {
	browser := m.browser
	if browser == nil {
		return nil
	}
	tracker := m.list.tracker
	limit := m.list.pageSize
	if limit <= 0 {
		limit = defaultCategoryPageSize
	}
	return func() tea.Msg {
		ctx := context.Background()
		var cancel context.CancelFunc
		if tracker != nil {
			ctx, cancel = tracker.newContext()
			defer cancel()
		}
		page, err := browser.Categories(ctx, catalog.PageRequest{
			Cursor: cursor,
			Limit:  limit,
		})
		return CategoriesLoadedMsg{
			Generation: gen,
			Page:       page,
			Append:     appendPage,
			Err:        err,
		}
	}
}

// maxFilteredPages limita as consultas de um fetchChannelsCmd quando os filtros escondem todos os canais recebidos.
const maxFilteredPages = 3

func (m Model) fetchChannelsCmd(gen uint64, cat catalog.Category, cursor string, appendPage bool) tea.Cmd {
	browser := m.browser
	if browser == nil {
		return nil
	}
	tracker := m.list.tracker
	limit := m.list.pageSize
	if limit <= 0 {
		limit = defaultCategoryPageSize
	}
	catID := cat.ID
	if catID == "" {
		catID = cat.Name
	}
	prefs := m.list.prefs
	visibility := itemPass{prefs: prefs, query: filterQuery(m.list.filter)}
	languages := m.FilterLanguages()
	return func() tea.Msg {
		ctx := context.Background()
		var cancel context.CancelFunc
		if tracker != nil {
			ctx, cancel = tracker.newContext()
			defer cancel()
		}
		var page catalog.Page[catalog.Channel]
		var err error
		next := cursor
		for attempt := range maxFilteredPages {
			var part catalog.Page[catalog.Channel]
			part, err = browser.Channels(ctx, catID, catalog.PageRequest{
				Cursor: next, Limit: limit, Languages: languages,
			})
			if err != nil {
				if attempt > 0 {
					err = nil
				}
				break
			}
			page.Items = append(page.Items, part.Items...)
			page.Cursor, page.HasMore = part.Cursor, part.HasMore
			found := false
			for _, ch := range part.Items {
				if visibility.passes(ch) {
					found = true
					break
				}
			}
			if found || !prefs.active() || !part.HasMore || part.Cursor == "" {
				break
			}
			if part.Cursor == next {
				page.HasMore = false
				break
			}
			next = part.Cursor
		}
		return ChannelsLoadedMsg{
			Generation: gen,
			Category:   cat,
			Page:       page,
			Append:     appendPage,
			Err:        err,
		}
	}
}

// withHydrate batches cmd with a favorites/recents availability lookup when
// there is anything to hydrate. Hydration uses its own generation and does not
// share the request tracker, so it never cancels catalog fetches.
func (m Model) withHydrate(cmd tea.Cmd) tea.Cmd {
	hydrate := m.fetchHydrateCmd(m.list.hydrateGen)
	switch {
	case cmd == nil:
		return hydrate
	case hydrate == nil:
		return cmd
	default:
		return tea.Batch(cmd, hydrate)
	}
}

// savedIDs returns the unique stable identifiers of the favorites and recents,
// grouped by canonical platform. An identifier only means something on its own
// platform: "xqc" is one channel on Twitch and another on Kick.
func (l listState) savedIDs() map[string][]string {
	type key struct{ plat, id string }
	seen := make(map[key]struct{}, len(l.favorites)+len(l.recents)+len(l.pendingRecents))
	out := make(map[string][]string)
	add := func(ch catalog.Channel) {
		id := strings.TrimSpace(ch.StableID())
		if id == "" {
			return
		}
		plat := ch.CanonicalPlatform()
		k := key{plat: plat, id: id}
		if plat != platform.YouTube {
			// Identifiers fold case everywhere but on YouTube.
			k.id = strings.ToLower(id)
		}
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		out[plat] = append(out[plat], id)
	}
	for _, ch := range l.favorites {
		add(ch)
	}
	for _, ch := range l.recents {
		add(ch)
	}
	for _, ch := range l.pendingRecents {
		add(ch)
	}
	return out
}

// fetchHydrateCmd looks up Availability for favorites and recents, each
// platform's channels with that platform's resolver. Saved channels of a
// platform with no resolver stay unverified. With nothing to ask it returns nil
// so no request is issued.
func (m Model) fetchHydrateCmd(gen uint64) tea.Cmd {
	return resolveCmd(gen, m.resolvers, m.list.savedIDs())
}

// fetchChannelStateCmd looks up the Availability of ch alone, for a channel
// opened with no evidence of its state (a pasted URL).
func (m Model) fetchChannelStateCmd(ch catalog.Channel) tea.Cmd {
	id := strings.TrimSpace(ch.StableID())
	if id == "" {
		return nil
	}
	lookup := resolveCmd(0, m.resolvers, map[string][]string{ch.CanonicalPlatform(): {id}})
	if lookup == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := lookup().(SavedAvailabilityMsg)
		if !ok {
			return nil
		}
		msg.ChannelLookup = true
		return msg
	}
}

// resolveCmd asks each platform in ids its resolver, all at once, and delivers
// what the ones that answered know. A platform that fails does not take the
// others with it; Err is set only when none answered.
func resolveCmd(gen uint64, resolvers map[string]catalog.Resolver, ids map[string][]string) tea.Cmd {
	type lookup struct {
		plat     string
		resolver catalog.Resolver
		ids      []string
	}
	var lookups []lookup
	for plat, platIDs := range ids {
		if r := resolvers[plat]; r != nil && len(platIDs) > 0 {
			lookups = append(lookups, lookup{plat: plat, resolver: r, ids: platIDs})
		}
	}
	if len(lookups) == 0 {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), hydrationTimeout)
		defer cancel()

		results := make([][]catalog.Channel, len(lookups))
		errs := make([]error, len(lookups))
		var wg sync.WaitGroup
		for i, l := range lookups {
			wg.Add(1)
			go func() {
				defer wg.Done()
				channels, err := l.resolver.ChannelsByIDs(ctx, l.ids)
				if err != nil {
					errs[i] = err
					return
				}
				// A resolver answers for its platform; say so where it did not.
				for j := range channels {
					if channels[j].Platform == "" {
						channels[j].Platform = l.plat
					}
				}
				results[i] = channels
			}()
		}
		wg.Wait()
		msg := SavedAvailabilityMsg{Generation: gen}
		failed := 0
		for i := range lookups {
			if errs[i] != nil {
				failed++
				if msg.Err == nil {
					msg.Err = errs[i]
				}
				continue
			}
			msg.Channels = append(msg.Channels, results[i]...)
		}
		if failed < len(lookups) {
			msg.Err = nil
		}
		return msg
	}
}
