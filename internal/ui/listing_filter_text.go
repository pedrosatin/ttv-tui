package ui

import (
	"strings"
	"sync"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
)

// listingFilterText holds ToLower(filterText(...)) for the three channel fields
// VisibleItems compares. src* are the exact strings that produced the prepared
// values: a row may use the prepared text only while they still match.
type listingFilterText struct {
	name, login, title          string
	srcName, srcLogin, srcTitle string
}

// listingCategoryFilterText is the same idea for a category name.
type listingCategoryFilterText struct {
	name    string
	srcName string
}

// listingFilterCache holds prepared filter fields for the loaded listing.
// It lives behind a pointer on listState so Model value copies share it the
// same way they share requestTracker and saveSlot.
type listingFilterCache struct {
	mu           sync.Mutex
	channels     []catalog.Channel
	channelText  []listingFilterText
	categories   []catalog.Category
	categoryText []listingCategoryFilterText
	searchCats   []catalog.Category
	searchText   []listingCategoryFilterText
}

func channelTitleText(ch catalog.Channel) string {
	if ch.Title == nil {
		return ""
	}
	return *ch.Title
}

func prepareChannelFilterText(ch catalog.Channel) listingFilterText {
	title := channelTitleText(ch)
	return listingFilterText{
		name:     strings.ToLower(filterText(ch.DisplayName)),
		login:    strings.ToLower(filterText(ch.Login)),
		title:    strings.ToLower(filterText(title)),
		srcName:  ch.DisplayName,
		srcLogin: ch.Login,
		srcTitle: title,
	}
}

func prepareCategoryFilterText(name string) listingCategoryFilterText {
	return listingCategoryFilterText{
		name:    strings.ToLower(filterText(name)),
		srcName: name,
	}
}

func sameChannelListing(src, current []catalog.Channel) bool {
	if len(src) != len(current) {
		return false
	}
	if len(current) == 0 {
		return true
	}
	return &src[0] == &current[0]
}

func sameCategoryListing(src, current []catalog.Category) bool {
	if len(src) != len(current) {
		return false
	}
	if len(current) == 0 {
		return true
	}
	return &src[0] == &current[0]
}

func (l *listState) listingFilters() *listingFilterCache {
	if l.filterCache == nil {
		l.filterCache = &listingFilterCache{}
	}
	return l.filterCache
}

// syncFilterCacheToListings drops prepared fields whose listing is empty so
// retained memory stays proportional to what the list still holds.
func (l *listState) syncFilterCacheToListings() {
	c := l.filterCache
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(l.channels) == 0 || !sameChannelListing(c.channels, l.channels) {
		c.channelText = nil
		c.channels = nil
	}
	if len(l.categories) == 0 || !sameCategoryListing(c.categories, l.categories) {
		c.categoryText = nil
		c.categories = nil
	}
	if len(l.search.categories) == 0 || !sameCategoryListing(c.searchCats, l.search.categories) {
		c.searchText = nil
		c.searchCats = nil
	}
}

// ensureChannelFilterText rebuilds the prepared channel fields when the listing
// slice changed. Memory stays proportional to the channels still held.
func (l *listState) ensureChannelFilterText() []listingFilterText {
	cache := l.listingFilters()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if len(l.channels) == 0 {
		cache.channelText = nil
		cache.channels = nil
		return nil
	}
	if sameChannelListing(cache.channels, l.channels) && len(cache.channelText) == len(l.channels) {
		return cache.channelText
	}
	out := make([]listingFilterText, len(l.channels))
	for i, ch := range l.channels {
		out[i] = prepareChannelFilterText(ch)
	}
	cache.channelText = out
	cache.channels = l.channels
	return out
}

func (l *listState) ensureCategoryFilterText() []listingCategoryFilterText {
	cache := l.listingFilters()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return ensureCategoryFilterFields(&cache.categoryText, &cache.categories, l.categories)
}

func (l *listState) ensureSearchCategoryFilterText() []listingCategoryFilterText {
	cache := l.listingFilters()
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return ensureCategoryFilterFields(&cache.searchText, &cache.searchCats, l.search.categories)
}

func ensureCategoryFilterFields(
	dst *[]listingCategoryFilterText,
	src *[]catalog.Category,
	current []catalog.Category,
) []listingCategoryFilterText {
	if len(current) == 0 {
		*dst = nil
		*src = nil
		return nil
	}
	if sameCategoryListing(*src, current) && len(*dst) == len(current) {
		return *dst
	}
	out := make([]listingCategoryFilterText, len(current))
	for i, cat := range current {
		out[i] = prepareCategoryFilterText(cat.Name)
	}
	*dst = out
	*src = current
	return out
}

// preparedFor reports the prepared fields when they still describe ch.
func (f listingFilterText) preparedFor(ch catalog.Channel) (listingFilterText, bool) {
	if f.srcName != ch.DisplayName || f.srcLogin != ch.Login || f.srcTitle != channelTitleText(ch) {
		return listingFilterText{}, false
	}
	return f, true
}

func (f listingCategoryFilterText) preparedFor(name string) (string, bool) {
	if f.srcName != name {
		return "", false
	}
	return f.name, true
}

func (f listingFilterText) contains(query string) bool {
	return strings.Contains(f.name, query) ||
		strings.Contains(f.login, query) ||
		(f.title != "" && strings.Contains(f.title, query))
}
