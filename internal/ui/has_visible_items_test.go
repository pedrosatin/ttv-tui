package ui

import "testing"

func TestHasVisibleItemsMatchesVisibleItems(t *testing.T) {
	m := filterBenchModel(t, 50, 5)
	for _, filter := range []string{"", "streamer_4", "gaules", "❤️ Ranked", "zzz"} {
		m = m.SetFilter(filter)
		if got, want := m.hasVisibleItems(), len(m.VisibleItems()) > 0; got != want {
			t.Errorf("filtro %q: hasVisibleItems = %v, quer %v", filter, got, want)
		}
	}
}
