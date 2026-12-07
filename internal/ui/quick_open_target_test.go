package ui

import "github.com/pedrosatin/ttv-tui/internal/catalog"

// actionOf devolve a ação da linha, ou "" quando ela não é uma ação.
func actionOf(it quickOpenItem) actionID {
	a, _ := it.Target.(quickAction)
	return a.id
}

func channelOf(it quickOpenItem) *catalog.Channel {
	if t, ok := it.Target.(quickChannel); ok {
		return &t.channel
	}
	return nil
}

func categoryOf(it quickOpenItem) *catalog.Category {
	if t, ok := it.Target.(quickCategory); ok {
		return &t.category
	}
	return nil
}

func isLangRow(item channelFilterMenuItem) bool {
	_, ok := item.(filterMenuLang)
	return ok
}
