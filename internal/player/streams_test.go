package player

import (
	"slices"
	"testing"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
)

func TestParseAvailableStreams(t *testing.T) {
	for _, tc := range []struct {
		name string
		line string
		want []string
		ok   bool
	}{
		{"twitch", "[cli][info] Available streams: audio_only, 160p (worst), 360p, 480p, 720p60, 1080p60 (best)",
			[]string{"audio_only", "160p", "360p", "480p", "720p60", "1080p60"}, true},
		{"kick", "[cli][info] Available streams: 160p30 (worst), 360p30, 480p30, 720p60, 1080p60 (best)",
			[]string{"160p30", "360p30", "480p30", "720p60", "1080p60"}, true},
		{"one stream", "[cli][info] Available streams: live (worst, best)", []string{"live"}, true},
		{"drops what cannot be asked for", "[cli][info] Available streams: 720p, --player=x, a b, 720p",
			[]string{"720p", "a"}, true},
		{"other line", "[cli][info] Opening stream: 720p60 (hls)", nil, false},
		{"error line", "error: No playable streams found on this URL", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseAvailableStreams(tc.line)
			if ok != tc.ok || !slices.Equal(got, tc.want) {
				t.Fatalf("parseAvailableStreams = %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestParseOpeningStream(t *testing.T) {
	for _, tc := range []struct {
		line string
		want string
		ok   bool
	}{
		{"[cli][info] Opening stream: 720p60 (hls)", "720p60", true},
		{"[cli][info] Opening stream: audio_only (hls)", "audio_only", true},
		{"[cli][info] Opening stream: --x (hls)", "", false},
		{"[cli][info] Opening stream: Filtering out segments and pausing stream output (hls)", "", false},
		{"[cli][info] Opening stream: Resuming stream output (hls)", "", false},
		{"[cli][info] Opening stream: 720p60", "", false},
		{"[cli][info] Opening stream:", "", false},
		{"[cli][info] Starting player: mpv", "", false},
	} {
		got, ok := parseOpeningStream(tc.line)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("parseOpeningStream(%q) = %q, %v; want %q, %v", tc.line, got, ok, tc.want, tc.ok)
		}
	}
}

// The session reports what streamlink offered and opened on every later event,
// so the app can show the quality menu without running streamlink again.
func TestSessionEventCarriesStreams(t *testing.T) {
	var events []Event
	s := &Session{cfg: sessionConfig{
		Generation: 1,
		Target:     testTarget("gaules"),
		Emit:       func(ev Event) { events = append(events, ev) },
	}}
	s.handleLine("[cli][info] Available streams: audio_only, 160p (worst), 720p60, 1080p60 (best)")
	s.handleLine("[cli][info] Opening stream: 720p60 (hls)")
	s.handleLine("[cli][info] Starting player: mpv")
	s.handleLine("[cli][info] Opening stream: Filtering out segments and pausing stream output (hls)")
	s.emitStatus()

	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	ev := events[0]
	if want := []string{"audio_only", "160p", "720p60", "1080p60"}; !slices.Equal(ev.Streams, want) {
		t.Fatalf("Streams = %q, want %q", ev.Streams, want)
	}
	if ev.Stream != "720p60" {
		t.Fatalf("Stream = %q, want 720p60", ev.Stream)
	}
	if s.failClass != catalog.PlayerFailureNone {
		t.Fatalf("info lines classified as %q", s.failClass)
	}
	// The event holds its own copy: the session's list never changes under it.
	ev.Streams[0] = "x"
	if s.streams[0] != "audio_only" {
		t.Fatal("Event.Streams shares the session's slice")
	}
}

func TestDefaultCommandQuality(t *testing.T) {
	for _, tc := range []struct {
		name    string
		quality string
		want    string
	}{
		{"empty is best", "", "best"},
		{"one stream", "720p60", "720p60"},
		{"fallback list", "720p60, 720p ,best", "720p60,720p,best"},
		{"never an option", "--player-args=x", "best"},
		{"never two arguments", "720p best", "best"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := testTarget("gaules")
			target.Quality = tc.quality
			args := testCommand(target, "/run/i", "/run/mpv-input.conf").Args
			at := slices.Index(args, target.URL)
			if at < 0 || at+1 >= len(args) {
				t.Fatalf("URL missing from %q", args)
			}
			if got := args[at+1]; got != tc.want {
				t.Fatalf("stream argument = %q, want %q (args %q)", got, tc.want, args)
			}
		})
	}
}

// The preview always opens the lowest quality, whatever the target asks.
func TestPreviewCommandIgnoresQuality(t *testing.T) {
	target := testTarget("gaules")
	target.Quality = "1080p60"
	args := testInvocation.previewCommand(target, sessionLayout{Endpoint: "/run/i"}).Args
	at := slices.Index(args, target.URL)
	if at < 0 || args[at+1] != PreviewQuality {
		t.Fatalf("preview args %q, want %q after the URL", args, PreviewQuality)
	}
}
