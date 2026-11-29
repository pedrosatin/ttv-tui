package player

import (
	"strings"

	"github.com/pedrosatin/ttv-tui/internal/config"
)

// streamlink prints, at log level info, every stream the channel offers and
// the one it opens:
//
//	[cli][info] Available streams: audio_only, 160p (worst), 720p60, 1080p60 (best)
//	[cli][info] Opening stream: 720p60 (hls)
//
// The session reads both so the app can offer the other qualities without a
// second streamlink run.
const (
	availableStreamsMarker = "[cli][info] Available streams:"
	openingStreamMarker    = "[cli][info] Opening stream:"
)

// parseAvailableStreams returns the stream names of an "Available streams"
// line, in streamlink's order (lowest first), without the (worst)/(best)
// marks. ok is false for any other line. A name outside the grammar of
// config.NormalizeQuality is dropped: it could never be asked for.
func parseAvailableStreams(line string) (streams []string, ok bool) {
	_, rest, found := strings.Cut(line, availableStreamsMarker)
	if !found {
		return nil, false
	}
	seen := map[string]bool{}
	for _, part := range strings.Split(rest, ",") {
		name := streamName(part)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		streams = append(streams, name)
	}
	return streams, true
}

// parseOpeningStream returns the stream name of an "Opening stream" line. Only
// the exact form "<name> (<protocol>)" counts: the same marker also comes
// before free text, as in "Opening stream: Filtering out segments and pausing
// stream output (hls)", whose first word is no stream.
func parseOpeningStream(line string) (string, bool) {
	_, rest, found := strings.Cut(line, openingStreamMarker)
	if !found {
		return "", false
	}
	fields := strings.Fields(rest)
	if len(fields) != 2 || !strings.HasPrefix(fields[1], "(") || !strings.HasSuffix(fields[1], ")") {
		return "", false
	}
	name := streamName(fields[0])
	return name, name != ""
}

// streamName is the first word of s when it is a valid stream name, else "".
func streamName(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	name := config.NormalizeQuality(fields[0])
	if strings.Contains(name, ",") {
		return ""
	}
	return name
}
