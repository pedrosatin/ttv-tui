package player

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pedrosatin/ttv-tui/internal/catalog"
)

func TestClassifyLine(t *testing.T) {
	cases := []struct {
		line string
		want catalog.PlayerFailure
	}{
		{"error: No playable streams found on this URL: https://www.twitch.tv/xqc", catalog.PlayerFailureOffline},
		{"error: Unable to open URL: https://gql.twitch.tv/gql (HTTPSConnectionPool(host='gql.twitch.tv', port=443): Max retries exceeded with url: /gql (Caused by NameResolutionError(\"Failed to resolve 'gql.twitch.tv' ([Errno -2] Name or service not known)\")))", catalog.PlayerFailureNetwork},
		{"error: Unable to open URL: https://gql.twitch.tv/gql (HTTPSConnectionPool(host='gql.twitch.tv', port=443): Max retries exceeded with url: /gql (Caused by ProxyError('Unable to connect to proxy', NewConnectionError(\"Failed to establish a new connection: [Errno 111] Connection refused\"))))", catalog.PlayerFailureNetwork},
		{"error: Unable to open URL: https://gql.twitch.tv/gql (HTTPSConnectionPool(host='gql.twitch.tv', port=443): Max retries exceeded with url: /gql (Caused by ConnectTimeoutError(<HTTPSConnection(host='gql.twitch.tv', port=443) at 0x7f>, 'Connection to gql.twitch.tv timed out. (connect timeout=0.001)')))", catalog.PlayerFailureTimeout},
		{"error: Failed to start player: mpv (Player executable not found)", catalog.PlayerFailureMPVMissing},
		{"error: No plugin can handle URL: https://example.com/unsupported", catalog.PlayerFailureNoPlugin},
		// Kick: the API still lists the channel as live and the IVS playlist is gone.
		{"error: Unable to open URL: https://fa723fc1b171.us-west-2.playback.live-video.net/api/video/v1/us-west-2.196233775518.channel.DsuAwCgUc9Bh.m3u8?token=REDACTED (404 Client Error: Not Found for url: https://fa723fc1b171.us-west-2.playback.live-video.net/api/video/v1/us-west-2.196233775518.channel.DsuAwCgUc9Bh.m3u8?token=REDACTED)", catalog.PlayerFailureOffline},
		// Kick: no channel has that name (streamlink 8.6.2, real output).
		{"error: Error while querying Kick API: 404 Client Error: Not Found for url: https://kick.com/api/v2/channels/zzzz-nao-existe-9981x/livestream", catalog.PlayerFailureOffline},
		// The site refused the request (streamlink 8.6.2, real output for a playlist without its token).
		{"error: Unable to open URL: https://fa723fc1b171.us-west-2.playback.live-video.net/api/video/v1/us-west-2.196233775518.channel.DsuAwCgUc9Bh.m3u8 (403 Client Error: Forbidden for url: https://fa723fc1b171.us-west-2.playback.live-video.net/api/video/v1/us-west-2.196233775518.channel.DsuAwCgUc9Bh.m3u8)", catalog.PlayerFailureBlocked},
		{"error: Error while querying Kick API: 403 Client Error: Forbidden for url: https://kick.com/api/v2/channels/xqc/livestream", catalog.PlayerFailureBlocked},
		// Kick answered 403 and streamlink 8.6.2 found no browser for the
		// challenge (real output: webbrowser/webbrowser.py, logged by plugins/kick.py).
		{"[plugins.kick][error] Could not find Chromium-based web browser executable: Please set the path to a supported web browser using --webbrowser-executable", catalog.PlayerFailureBrowserMissing},
		// The same with --webbrowser-executable pointing at nothing. The path
		// comes from the config and must not decide the class.
		{"[plugins.kick][error] Invalid web browser executable: /home/u/timeout/no playable streams found/chromium", catalog.PlayerFailureBrowserMissing},
		// The same words outside the whole kick line are third-party text: another
		// logger, another level, text before it, or a player path that contains
		// the phrase.
		{"[outro.logger][error] Invalid web browser executable: /opt/chrome", catalog.PlayerFailureNone},
		{"[plugins.kick][warning] Invalid web browser executable: /opt/chrome", catalog.PlayerFailureNone},
		{"x [plugins.kick][error] Could not find Chromium-based web browser executable: Please set the path to a supported web browser using --webbrowser-executable", catalog.PlayerFailureNone},
		{"[plugins.kick][error] Invalid web browser executable: ", catalog.PlayerFailureNone},
		{"bash: streamlink: command not found", catalog.PlayerFailureStreamlinkMissing},
		{"error: Unable to validate response text: ValidationError(dict): Key 'data' not found in <dict>", catalog.PlayerFailureStreamlinkBroken},
		{"streamlink.exceptions.PluginError: Unable to parse manifest", catalog.PlayerFailureStreamlinkBroken},
		{"ModuleNotFoundError: No module named 'streamlink.compat'", catalog.PlayerFailureStreamlinkBroken},
		{"AppRun: error while loading shared libraries: libpython3.so: cannot open shared object file", catalog.PlayerFailureStreamlinkBroken},
		// A plugin failure that names a network or offline cause keeps that cause.
		{"error: Unable to validate response text: Max retries exceeded with url: /gql", catalog.PlayerFailureNetwork},
		{"error: PluginError: No playable streams found on this URL", catalog.PlayerFailureOffline},
		{"[plugins.youtube][error] Could not get video info - LOGIN_REQUIRED: Sign in to confirm you're not a bot", catalog.PlayerFailureBotCheck},
		{"[plugins.youtube][error] Could not get video info - LOGIN_REQUIRED: Sign in to confirm your age", catalog.PlayerFailureLoginRequired},
		{"[plugins.youtube][error] Could not get video info - LOGIN_REQUIRED", catalog.PlayerFailureLoginRequired},
		{"[plugins.youtube][error] Could not get video info - LIVE_STREAM_OFFLINE: This live stream recording is not available.", catalog.PlayerFailureOffline},
		{"error: This plugin does not support VOD content, try yt-dlp instead", catalog.PlayerFailureVOD},
		{"[cli][info] Found matching plugin twitch for URL https://www.twitch.tv/xqc", catalog.PlayerFailureNone},
		{"", catalog.PlayerFailureNone},
	}
	for _, c := range cases {
		if got := ClassifyLine(c.line); got != c.want {
			t.Errorf("ClassifyLine(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}

// A 404 or 403 on one segment, its map or one playlist reload happens while a
// live plays normally, on Twitch and on Kick alike; streamlink keeps going. The
// lines follow the format streamlink 8.6.2 prints at --loglevel info
// (stream/hls/hls.py). They must not end the session as "offline", nor leave
// "blocked" as the cause of a later failure.
func TestPerSegmentHTTPErrorsAreNotFatal(t *testing.T) {
	lines := []string{
		"[stream.hls][error] Failed to fetch segment 4521: Unable to open URL: https://video-edge-c2a3b4.fra05.abs.hls.ttvnw.net/v1/segment/CuwF.ts (404 Client Error: Not Found for url: https://video-edge-c2a3b4.fra05.abs.hls.ttvnw.net/v1/segment/CuwF.ts)",
		"[stream.hls][warning] Reloading failed: Unable to open URL: https://video-weaver.fra05.hls.ttvnw.net/v1/playlist/Cq8F.m3u8 (404 Client Error: Not Found for url: https://video-weaver.fra05.hls.ttvnw.net/v1/playlist/Cq8F.m3u8)",
		"[stream.hls][error] Failed to fetch segment 812: Unable to open URL: https://fa723fc1b171.us-west-2.playback.live-video.net/api/video/v1/us-west-2.196233775518.channel.DsuAwCgUc9Bh/812.ts (404 Client Error: Not Found for url: https://fa723fc1b171.us-west-2.playback.live-video.net/api/video/v1/us-west-2.196233775518.channel.DsuAwCgUc9Bh/812.ts)",
		"[stream.hls][error] Failed to fetch map for segment 812: Unable to open URL: https://fa723fc1b171.us-west-2.playback.live-video.net/init.mp4 (403 Client Error: Forbidden for url: https://fa723fc1b171.us-west-2.playback.live-video.net/init.mp4)",
		"[stream.hls][error] Download of segment 813 failed: Unable to open URL: https://fa723fc1b171.us-west-2.playback.live-video.net/813.ts (403 Client Error: Forbidden for url: https://fa723fc1b171.us-west-2.playback.live-video.net/813.ts)",
	}
	for _, line := range lines {
		got := ClassifyLine(line)
		if got != catalog.PlayerFailureNetwork {
			t.Errorf("ClassifyLine(%q) = %q, want %q", line, got, catalog.PlayerFailureNetwork)
		}
		if isFatalLine(got) {
			t.Errorf("isFatalLine(ClassifyLine(%q)) = true: one segment ends the session", line)
		}
	}
}

// TestOnlyStreamlinkFailuresBlameTheBuild is what keeps an offline channel, a
// dead network or a URL without a plugin from undoing a streamlink update: of
// every failure class, only the build's own failure counts.
func TestOnlyStreamlinkFailuresBlameTheBuild(t *testing.T) {
	cases := map[catalog.PlayerFailure]bool{
		catalog.PlayerFailureNone:              false,
		catalog.PlayerFailureOffline:           false,
		catalog.PlayerFailureNetwork:           false,
		catalog.PlayerFailureTimeout:           false,
		catalog.PlayerFailureStreamlinkMissing: false,
		catalog.PlayerFailureMPVMissing:        false,
		catalog.PlayerFailureNoPlugin:          false,
		catalog.PlayerFailureBlocked:           false,
		catalog.PlayerFailureBrowserMissing:    false,
		catalog.PlayerFailureVOD:               false,
		catalog.PlayerFailureBotCheck:          false,
		catalog.PlayerFailureLoginRequired:     false,
		catalog.PlayerFailureUnknown:           false,
		catalog.PlayerFailureUnrecognizedExit:  false,
		catalog.PlayerFailureStreamlinkBroken:  true,
	}
	for f, want := range cases {
		if got := f.BlamesStreamlink(); got != want {
			t.Errorf("%q.BlamesStreamlink() = %v, want %v", f, got, want)
		}
	}
}

// TestRealFailuresOfflineAndNetworkDoNotBlameTheBuild runs the same sessions
// the app watches: the output of an offline channel or a broken connection must
// come out as a class that does not blame streamlink, and the build's own
// failures must.
func TestRealFailuresOfflineAndNetworkDoNotBlameTheBuild(t *testing.T) {
	cases := []struct {
		mode  string
		blame bool
	}{
		{"offline-exit0", false},
		{"network-error", false},
		{"error-exit-now", false},
		{"timeout-error", false},
		{"plugin-error", true},
		// A silent non-zero exit is not immediate evidence against the build:
		// the managed trial needs two distinct channels (ADR 0014).
		{"exit-silent", false},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			mgr := newTestManager(t, c.mode, Options{SocketWait: 30 * time.Second})
			gen, err := mgr.Start(testTarget("chan"))
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			ev := waitError(t, mgr, gen, 5*time.Second)
			if got := ev.Failure.BlamesStreamlink(); got != c.blame {
				t.Fatalf("Failure = %q (line %q): BlamesStreamlink = %v, want %v", ev.Failure, ev.LastLine, got, c.blame)
			}
		})
	}
}

func TestFailureOfStartErrors(t *testing.T) {
	if got := FailureOf(&MissingToolError{Tool: "mpv"}); got != catalog.PlayerFailureMPVMissing {
		t.Fatalf("mpv missing = %q", got)
	}
	if got := FailureOf(&MissingToolError{Tool: "mpv.exe"}); got != catalog.PlayerFailureMPVMissing {
		t.Fatalf("mpv.exe missing = %q", got)
	}
	if got := FailureOf(&MissingToolError{Tool: "mpv.com"}); got != catalog.PlayerFailureMPVMissing {
		t.Fatalf("mpv.com missing = %q", got)
	}
	if got := FailureOf(&MissingToolError{Tool: `C:\tools\mpv.exe`}); got != catalog.PlayerFailureMPVMissing {
		t.Fatalf(`C:\tools\mpv.exe missing = %q`, got)
	}
	if got := FailureOf(&MissingToolError{Tool: "/usr/bin/streamlink"}); got != catalog.PlayerFailureStreamlinkMissing {
		t.Fatalf("streamlink missing = %q", got)
	}
	execErr := &exec.Error{Name: "streamlink", Err: exec.ErrNotFound}
	if got := FailureOf(errors.Join(errors.New("player: start"), execErr)); got != catalog.PlayerFailureStreamlinkMissing {
		t.Fatalf("exec not found = %q", got)
	}
	if got := FailureOf(errors.New("player: something odd")); got != catalog.PlayerFailureUnknown {
		t.Fatalf("unknown = %q", got)
	}
	if got := FailureOf(nil); got != catalog.PlayerFailureNone {
		t.Fatalf("nil = %q", got)
	}
}

func waitError(t *testing.T, mgr *Manager, gen uint64, timeout time.Duration) Event {
	t.Helper()
	return waitForState(t, mgr.Events(), gen, catalog.PlayerStateError, timeout)
}

func TestOfflineLineFailsFastAndEndsProcess(t *testing.T) {
	var pid atomic.Int64
	mgr := newTestManager(t, "offline-hang", Options{SocketWait: 30 * time.Second})
	start := time.Now()
	gen, err := mgr.Start(testTarget("xqc"))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	mgr.mu.Lock()
	if mgr.session != nil {
		pid.Store(int64(mgr.session.Pid()))
	}
	mgr.mu.Unlock()
	ev := waitError(t, mgr, gen, 3*time.Second)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("offline took %v; must be reported within the first seconds", elapsed)
	}
	if ev.Failure != catalog.PlayerFailureOffline {
		t.Fatalf("Failure = %q, want offline", ev.Failure)
	}
	if !strings.Contains(ev.LastLine, "No playable streams found") {
		t.Fatalf("LastLine = %q, want the original streamlink line", ev.LastLine)
	}
	// The lingering helper process group must be gone without a Stop.
	p := int(pid.Load())
	if p == 0 {
		t.Fatal("no session pid recorded")
	}
	deadline := time.Now().Add(3 * time.Second)
	for groupExists(p) {
		if time.Now().After(deadline) {
			t.Fatalf("process group %d still alive after offline failure", p)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestOfflineWithExitZeroIsStillError(t *testing.T) {
	mgr := newTestManager(t, "offline-exit0", Options{SocketWait: 30 * time.Second})
	gen, err := mgr.Start(testTarget("xqc"))
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	ev := waitError(t, mgr, gen, 3*time.Second)
	if ev.Failure != catalog.PlayerFailureOffline {
		t.Fatalf("Failure = %q, want offline", ev.Failure)
	}
	if !strings.Contains(ev.LastLine, "No playable streams") {
		t.Fatalf("LastLine = %q: the error line must win over later output", ev.LastLine)
	}
}

func TestProcessFailuresAreClassified(t *testing.T) {
	cases := []struct {
		mode       string
		socketWait time.Duration
		want       catalog.PlayerFailure
	}{
		{"network-error", 30 * time.Second, catalog.PlayerFailureNetwork},
		{"timeout-error", 30 * time.Second, catalog.PlayerFailureTimeout},
		{"mpv-missing", 30 * time.Second, catalog.PlayerFailureMPVMissing},
		{"silent-hang", 300 * time.Millisecond, catalog.PlayerFailureTimeout},
		// An error status before any stream reached the player, with nothing
		// that blames the channel, the network or a known build defect, is an
		// unrecognized exit (two-channel rule during a managed trial).
		{"exit-error", 30 * time.Second, catalog.PlayerFailureUnrecognizedExit},
		{"exit-silent", 30 * time.Second, catalog.PlayerFailureUnrecognizedExit},
		{"plugin-error", 30 * time.Second, catalog.PlayerFailureStreamlinkBroken},
		{"python-traceback", 30 * time.Second, catalog.PlayerFailureStreamlinkBroken},
		// The browser line comes before the 403 that streamlink raises next:
		// the hint about the browser wins over the generic refusal.
		{"kick-no-browser", 30 * time.Second, catalog.PlayerFailureBrowserMissing},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			mgr := newTestManager(t, c.mode, Options{SocketWait: c.socketWait})
			gen, err := mgr.Start(testTarget("chan"))
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			ev := waitError(t, mgr, gen, 5*time.Second)
			if ev.Failure != c.want {
				t.Fatalf("Failure = %q, want %q (line %q)", ev.Failure, c.want, ev.LastLine)
			}
			if ev.LastLine == "" {
				t.Fatal("technical detail (LastLine) must be kept")
			}
		})
	}
}

// TestFastExitKeepsLastErrorLine reproduces the race between the process
// exiting and the reader goroutines consuming its final line: the helper prints
// a recognized error line and exits at once. Many sessions run side by side to
// add scheduling pressure; every one of them must still report the network
// failure instead of falling back to "unknown".
func TestFastExitKeepsLastErrorLine(t *testing.T) {
	const runs = 60
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan string, runs)
	jobs := make(chan int)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				runtimeDir, err := os.MkdirTemp(t.TempDir(), "run-")
				if err != nil {
					errs <- fmt.Sprintf("run %d: runtime directory: %v", i, err)
					continue
				}
				mgr := New(Options{
					Command:    helperCommand("error-exit-now"),
					RuntimeDir: runtimeDir,
					SocketWait: 30 * time.Second,
					StopWait:   500 * time.Millisecond,
				})
				gen, err := mgr.Start(testTarget("chan"))
				if err != nil {
					errs <- fmt.Sprintf("run %d: Start: %v", i, err)
					mgr.Close()
					continue
				}
				ev, ok := nextError(mgr.Events(), gen, 10*time.Second)
				mgr.Close()
				switch {
				case !ok:
					errs <- fmt.Sprintf("run %d: no error event", i)
				case ev.Failure != catalog.PlayerFailureNetwork:
					errs <- fmt.Sprintf("run %d: Failure = %q, want network (line %q)", i, ev.Failure, ev.LastLine)
				case !strings.Contains(ev.LastLine, "Unable to open URL"):
					errs <- fmt.Sprintf("run %d: LastLine = %q, want the error line", i, ev.LastLine)
				}
			}
		}()
	}
	for i := 0; i < runs; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// nextError is waitError without *testing.T, for use from worker goroutines.
func nextError(ch <-chan Event, gen uint64, timeout time.Duration) (Event, bool) {
	deadline := time.After(timeout)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return Event{}, false
			}
			if ev.Generation == gen && ev.State == catalog.PlayerStateError {
				return ev, true
			}
		case <-deadline:
			return Event{}, false
		}
	}
}

func TestMissingToolIsReportedWithoutSpawning(t *testing.T) {
	for _, tool := range []string{"streamlink", "mpv"} {
		t.Run(tool, func(t *testing.T) {
			var spawned atomic.Int32
			mgr := New(Options{
				RuntimeDir: privateRuntimeDir(t),
				Command: func(target Target, socket string) *exec.Cmd {
					spawned.Add(1)
					return exec.Command(os.Args[0])
				},
				RequiredTools: []string{"streamlink", "mpv"},
				LookPath: func(file string) (string, error) {
					if file == tool {
						return "", exec.ErrNotFound
					}
					return "/usr/bin/" + file, nil
				},
			})
			t.Cleanup(mgr.Close)
			gen, err := mgr.Start(testTarget("gaules"))
			if err == nil {
				t.Fatal("Start must fail when a required tool is missing")
			}
			want := catalog.PlayerFailureStreamlinkMissing
			if tool == "mpv" {
				want = catalog.PlayerFailureMPVMissing
			}
			if got := FailureOf(err); got != want {
				t.Fatalf("FailureOf(err) = %q, want %q", got, want)
			}
			ev := waitError(t, mgr, gen, time.Second)
			if ev.Failure != want {
				t.Fatalf("event Failure = %q, want %q", ev.Failure, want)
			}
			if spawned.Load() != 0 {
				t.Fatal("no process may be spawned when a tool is missing")
			}
		})
	}
}

func TestStreamlinkNotOnPathIsClassified(t *testing.T) {
	mgr := New(Options{
		RuntimeDir: privateRuntimeDir(t),
		Command: func(target Target, socket string) *exec.Cmd {
			return exec.Command("ttv-tui-test-streamlink-that-does-not-exist")
		},
	})
	t.Cleanup(mgr.Close)
	gen, err := mgr.Start(testTarget("gaules"))
	if err == nil {
		t.Fatal("Start must fail")
	}
	ev := waitError(t, mgr, gen, time.Second)
	if ev.Failure != catalog.PlayerFailureStreamlinkMissing {
		t.Fatalf("Failure = %q, want streamlink_missing (err %v)", ev.Failure, err)
	}
}

// Um caminho de player com a frase do navegador é falha do player, não da Kick.
func TestBrowserPhraseInsidePlayerPathIsNotBrowserMissing(t *testing.T) {
	line := "error: Failed to start player: /home/u/invalid web browser executable: mpv (Permission denied)"
	if got := classifyLine(line, false); got == catalog.PlayerFailureBrowserMissing {
		t.Fatalf("classifyLine(%q) = %v, want a player failure", line, got)
	}
}

func TestYouTubeTargetNeverEntersBreak(t *testing.T) {
	var emitted []Event
	s := &Session{
		cfg: sessionConfig{
			Generation: 1,
			Target: Target{
				URL:        "https://www.youtube.com/@LofiGirl/live",
				Label:      "youtube:@LofiGirl",
				NoAdSignal: true,
			},
			Emit: func(ev Event) { emitted = append(emitted, ev) },
		},
		state: catalog.PlayerStatePlaying,
	}
	s.handleLine("[stream.hls][info] Filtering out segments and pausing stream output")
	if s.state != catalog.PlayerStatePlaying || s.adHold {
		t.Fatalf("NoAdSignal target entered state=%s adHold=%v, must never enter break", s.state, s.adHold)
	}
	for _, ev := range emitted {
		if ev.State == catalog.PlayerStateBreak {
			t.Fatalf("emitted StateBreak for NoAdSignal target: %+v", ev)
		}
	}

	// Without NoAdSignal, ad-hold lines apply regardless of URL/label.
	s2 := &Session{
		cfg: sessionConfig{
			Generation: 1,
			Target: Target{
				URL:        "https://www.youtube.com/@LofiGirl/live",
				Label:      "youtube:@LofiGirl",
				NoAdSignal: false,
			},
			Emit: func(Event) {},
		},
		state: catalog.PlayerStatePlaying,
	}
	s2.handleLine("[stream.hls][info] Filtering out segments and pausing stream output")
	if !s2.adHold {
		t.Fatal("target with NoAdSignal=false did not enter adHold")
	}
}

func TestSessionLoginRequiredNotOverwrittenByOffline(t *testing.T) {
	s := &Session{
		cfg: sessionConfig{
			Generation: 1,
			Target:     Target{URL: "https://www.youtube.com/watch?v=agegate1234", Label: "youtube:agegate1234"},
			Emit:       func(Event) {},
		},
		state:   catalog.PlayerStateStarting,
		failing: true, // keep test focused on line precedence without spawning failFast goroutine
	}
	s.handleLine("[plugins.youtube][error] Could not get video info - LOGIN_REQUIRED: Sign in to confirm your age")
	s.handleLine("error: No playable streams found on this URL: https://www.youtube.com/watch?v=agegate1234")
	if s.failClass != catalog.PlayerFailureLoginRequired {
		t.Fatalf("failClass = %q, want %q", s.failClass, catalog.PlayerFailureLoginRequired)
	}
}
