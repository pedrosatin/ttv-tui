package ui

import (
	"strings"
	"testing"
)

// Printable ASCII has no escape, control, joiner or wide character, so the
// screen sanitizers must return it untouched and hasWideRune must be false.
func TestPrintableASCIIPassesThroughScreenSanitizers(t *testing.T) {
	var all strings.Builder
	for c := byte(0x20); c < 0x7f; c++ {
		all.WriteByte(c)
		for _, s := range []string{string(c), "a" + string(c) + "b"} {
			if got := sanitizeChatText(s); got != s {
				t.Errorf("sanitizeChatText(%q) = %q", s, got)
			}
			if got := normalizeScreenText(s); got != s {
				t.Errorf("normalizeScreenText(%q) = %q", s, got)
			}
			if hasWideRune(s) {
				t.Errorf("hasWideRune(%q) = true", s)
			}
		}
	}
	s := all.String()
	if sanitizeScreenText(s) != s || hasWideRune(s) {
		t.Errorf("a linha com todo o ASCII imprimível mudou")
	}
}
