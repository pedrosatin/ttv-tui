package config

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// assertPrivateMode checks the 0600 mode. Windows has no such bits: Go reports
// 0666 there whatever the file's ACL says.
func assertPrivateMode(t *testing.T, info os.FileInfo) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	if gotPerm := info.Mode().Perm(); gotPerm != 0o600 {
		t.Fatalf("got file permissions %#o, want 0600", gotPerm)
	}
}

func assertConfigEqual(t *testing.T, got, want Config) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config mismatch:\n got %+v\nwant %+v", got, want)
	}
}

func TestLoadNonExistentReturnsDefaultsWithoutCreatingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom non-existent file returned error: %v", err)
	}
	assertConfigEqual(t, cfg, Default())
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file not to exist on disk, got stat err: %v", err)
	}
}

func TestLoadDoesNotOverwriteExistingConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	raw := "# user comment\nlanguage = \"pt-BR\"\n"
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatalf("write initial config: %v", err)
	}

	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom returned error: %v", err)
	}
	if cfg.Language != "pt-BR" {
		t.Fatalf("got language %q, want %q", cfg.Language, "pt-BR")
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file after load: %v", err)
	}
	if string(after) != raw {
		t.Fatalf("existing config was modified by LoadFrom: got %q, want %q", string(after), raw)
	}
}

func TestSaveToNewWithoutTokenPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if p := os.Getenv("TTV_TEST_CONFIG_PATH"); p != "" {
		path = p
	}

	want := Config{
		Language: "pt-BR",
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo returned error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat saved config: %v", err)
	}
	assertPrivateMode(t, info)
	if out, err := exec.Command("stat", "-c", "%a", path).Output(); err == nil {
		t.Logf("stat -c %%a %s: %s", filepath.Base(path), strings.TrimSpace(string(out)))
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom saved config: %v", err)
	}
	assertConfigEqual(t, got, want)
}

func TestSaveToPreexistingLoosePermissionsTightenedWithoutToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	if err := os.WriteFile(path, []byte("language = \"en\"\n"), 0o644); err != nil {
		t.Fatalf("write loose file: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("chmod 0644: %v", err)
	}
	if before, err := exec.Command("stat", "-c", "%a", path).Output(); err == nil {
		t.Logf("before SaveTo stat -c %%a %s: %s", filepath.Base(path), strings.TrimSpace(string(before)))
	}

	want := Config{
		Language: "pt-BR",
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo returned error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat saved config: %v", err)
	}
	assertPrivateMode(t, info)
	if after, err := exec.Command("stat", "-c", "%a", path).Output(); err == nil {
		t.Logf("after SaveTo stat -c %%a %s: %s", filepath.Base(path), strings.TrimSpace(string(after)))
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom saved config: %v", err)
	}
	assertConfigEqual(t, got, want)
}

func TestSaveToNewWithTokenPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	want := Config{
		Language:    "pt-BR",
		Username:    "streamer",
		AccessToken: "secretaccesstoken",
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo returned error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat saved config: %v", err)
	}
	assertPrivateMode(t, info)

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom saved config: %v", err)
	}
	assertConfigEqual(t, got, want)
}

func TestSaveToAtomicRoundTripAndTokenPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.toml")

	// Pre-create with loose 0644 permissions to verify overwrite tightens to 0600.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte("language = \"en\"\n"), 0o644); err != nil {
		t.Fatalf("write loose file: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("chmod 0644: %v", err)
	}

	want := Config{
		Language:    "pt-BR",
		Username:    "streamer",
		AccessToken: "secretaccesstoken",
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo returned error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat saved config: %v", err)
	}
	assertPrivateMode(t, info)

	// Ensure no leftover temporary files remain in directory.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.toml" {
		t.Fatalf("unexpected directory entries after atomic save: %v", entries)
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom saved config: %v", err)
	}
	assertConfigEqual(t, got, want)
}

func TestChannelFilterRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	want := Config{
		Language:        "en",
		FilterLanguages: []string{"pt", "en"},
		MinViewers:      500,
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, `languages = ["pt", "en"]`) {
		t.Fatalf("missing languages array in %q", text)
	}
	if !strings.Contains(text, "min_viewers = 500") {
		t.Fatalf("missing min_viewers in %q", text)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	assertConfigEqual(t, got, want)

	// Load also accepts uppercase codes and normalizes them.
	if err := os.WriteFile(path, []byte("languages = [\"PT\", \"es\"]\nmin_viewers = 1000\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err = LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom uppercase: %v", err)
	}
	assertConfigEqual(t, got, Config{
		FilterLanguages: []string{"pt", "es"},
		MinViewers:      1000,
	})
}

func TestLegacyWindowControlKeyIgnored(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	for _, raw := range []string{
		`window_control = "hyprland"` + "\n",
		`window_control = "Hypr"` + "\n",
		`window_control = "off"` + "\n",
		"language = \"en\"\nwindow_control = \"hyprland\"\nmin_viewers = 10\n",
	} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		got, err := LoadFrom(path)
		if err != nil {
			t.Fatalf("LoadFrom with legacy window_control must succeed: %v\nraw=%q", err, raw)
		}
		if strings.Contains(raw, "language") {
			assertConfigEqual(t, got, Config{Language: "en", MinViewers: 10})
		} else {
			assertConfigEqual(t, got, Config{})
		}
	}

	if err := SaveTo(path, Config{Language: "pt-BR"}); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved: %v", err)
	}
	if strings.Contains(string(saved), "window_control") {
		t.Fatalf("SaveTo must not write removed window_control key: %q", saved)
	}
}

func TestNormalizeToken(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"oauth:abc123xyz", "abc123xyz"},
		{"OAuth:abc123xyz", "abc123xyz"},
		{"  oauth:  abc123xyz  ", "abc123xyz"},
		{"abc123xyz", "abc123xyz"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeToken(tc.in); got != tc.want {
			t.Errorf("NormalizeToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadTwtFrom(t *testing.T) {
	dir := t.TempDir()

	// Missing file returns os.ErrNotExist.
	missingPath := filepath.Join(dir, "missing.toml")
	if _, err := LoadTwtFrom(missingPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadTwtFrom missing = %v, want os.ErrNotExist", err)
	}

	// File with [twitch] section, oauth: prefix, and non-string frontend keys.
	twtWithPrefix := filepath.Join(dir, "twt_prefix.toml")
	rawWithPrefix := "[twitch]\nusername = \"pedrosatin\"\nchannel = \"gaules\"\ntoken = \"oauth:tok30charswithprefix1234567\"\n\n[frontend]\nshow_datetimes = false\nbadges = true\n"
	if err := os.WriteFile(twtWithPrefix, []byte(rawWithPrefix), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadTwtFrom(twtWithPrefix)
	if err != nil {
		t.Fatalf("LoadTwtFrom with prefix: %v", err)
	}
	if cfg.Username != "pedrosatin" {
		t.Fatalf("username = %q, want pedrosatin", cfg.Username)
	}
	if cfg.AccessToken != "tok30charswithprefix1234567" {
		t.Fatalf("access_token = %q, want normalized token", cfg.AccessToken)
	}

	// File without oauth: prefix.
	twtNoPrefix := filepath.Join(dir, "twt_noprefix.toml")
	rawNoPrefix := "[twitch]\nusername = \"pedrosatin\"\ntoken = \"tok30charsplainvalue1234567\"\n"
	if err := os.WriteFile(twtNoPrefix, []byte(rawNoPrefix), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg2, err := LoadTwtFrom(twtNoPrefix)
	if err != nil {
		t.Fatalf("LoadTwtFrom without prefix: %v", err)
	}
	if cfg2.AccessToken != "tok30charsplainvalue1234567" {
		t.Fatalf("access_token = %q, want tok30charsplainvalue1234567", cfg2.AccessToken)
	}
}

func TestLoadLegacyConfigWithRefreshToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy_config.toml")
	legacyTOML := "language = \"pt-BR\"\nusername = \"pedrosatin\"\naccess_token = \"accesstoken12345\"\nrefresh_token = \"legacy_refresh_token_67890\"\n"
	if err := os.WriteFile(path, []byte(legacyTOML), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}

	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom failed on legacy config with refresh_token: %v", err)
	}
	if cfg.Language != "pt-BR" || cfg.Username != "pedrosatin" || cfg.AccessToken != "accesstoken12345" {
		t.Fatalf("loaded config mismatch: %+v", cfg)
	}

	if err := SaveTo(path, cfg); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved config: %v", err)
	}
	savedStr := string(saved)
	if strings.Contains(savedStr, "refresh_token") {
		t.Fatalf("saved config must not contain refresh_token, got:\n%s", savedStr)
	}
	if !strings.Contains(savedStr, "access_token = \"accesstoken12345\"") {
		t.Fatalf("saved config missing access_token, got:\n%s", savedStr)
	}
}

func TestStreamlinkPathRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	want := Config{StreamlinkPath: "/opt/custom/streamlink"}
	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if got.StreamlinkPath != want.StreamlinkPath {
		t.Fatalf("StreamlinkPath = %q, want %q", got.StreamlinkPath, want.StreamlinkPath)
	}
}

func TestKickPusherKeyRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := SaveTo(path, Config{KickPusherKey: "0123456789abcdef0123"}); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if got.KickPusherKey != "0123456789abcdef0123" {
		t.Fatalf("KickPusherKey = %q after a round trip", got.KickPusherKey)
	}

	// The sectioned form is accepted, and a config without the key means the
	// built-in one.
	for input, want := range map[string]string{
		"[kick]\npusher_key = \" abc \"\n": "abc",
		"language = \"pt-BR\"\n":           "",
	} {
		cfg, err := parseTOML(input)
		if err != nil {
			t.Fatalf("parseTOML(%q): %v", input, err)
		}
		if cfg.KickPusherKey != want {
			t.Errorf("parseTOML(%q).KickPusherKey = %q, want %q", input, cfg.KickPusherKey, want)
		}
	}
	if _, err := parseTOML("kick_pusher_key = sem aspas\n"); err == nil {
		t.Error("unquoted kick_pusher_key: want a parse error")
	}
}

func TestKickBrowserRoundTrip(t *testing.T) {
	for _, browser := range []string{
		"/usr/bin/brave",
		`C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe`,
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := SaveTo(path, Config{KickBrowser: browser}); err != nil {
			t.Fatalf("SaveTo: %v", err)
		}
		got, err := LoadFrom(path)
		if err != nil {
			t.Fatalf("LoadFrom: %v", err)
		}
		if got.KickBrowser != browser {
			t.Errorf("KickBrowser = %q after a round trip, want %q", got.KickBrowser, browser)
		}
	}

	// The sectioned form is accepted, and a config without the key leaves the
	// search to streamlink.
	for input, want := range map[string]string{
		"[kick]\nbrowser = \" /opt/chromium/chrome \"\n": "/opt/chromium/chrome",
		"language = \"pt-BR\"\n":                         "",
	} {
		cfg, err := parseTOML(input)
		if err != nil {
			t.Fatalf("parseTOML(%q): %v", input, err)
		}
		if cfg.KickBrowser != want {
			t.Errorf("parseTOML(%q).KickBrowser = %q, want %q", input, cfg.KickBrowser, want)
		}
	}
	if _, err := parseTOML("kick_browser = sem aspas\n"); err == nil {
		t.Error("unquoted kick_browser: want a parse error")
	}
}

func TestUpdateConcurrentPreservesBothChanges(t *testing.T) {
	for round := 0; round < 15; round++ {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := SaveTo(path, Config{Language: "en"}); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			err := Update(path, func(c *Config) error {
				time.Sleep(5 * time.Millisecond)
				c.AccessToken = "tokennovo123456"
				c.Username = "pedro"
				return nil
			})
			if err != nil {
				t.Errorf("round %d: update token: %v", round, err)
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			err := Update(path, func(c *Config) error {
				time.Sleep(5 * time.Millisecond)
				c.FilterLanguages = []string{"pt", "en"}
				c.MinViewers = 250
				c.ListColumns = 42
				return nil
			})
			if err != nil {
				t.Errorf("round %d: update filtros: %v", round, err)
			}
		}()
		close(start)
		wg.Wait()

		got, err := LoadFrom(path)
		if err != nil {
			t.Fatalf("round %d: LoadFrom: %v", round, err)
		}
		if got.AccessToken != "tokennovo123456" || got.Username != "pedro" {
			t.Fatalf("round %d: perdeu credenciais: %+v", round, got)
		}
		if !slices.Equal(got.FilterLanguages, []string{"pt", "en"}) || got.MinViewers != 250 || got.ListColumns != 42 {
			t.Fatalf("round %d: perdeu ajustes: %+v", round, got)
		}
	}
}

func TestUpdateTwoProcessesPreservesBothChanges(t *testing.T) {
	if role := os.Getenv("TTV_CFG_HELPER"); role != "" {
		var b [1]byte
		if _, err := os.Stdin.Read(b[:]); err != nil {
			t.Fatal(err)
		}
		_ = os.Stdin.Close()
		path := os.Getenv("TTV_CFG_PATH")
		err := Update(path, func(c *Config) error {
			time.Sleep(25 * time.Millisecond)
			switch role {
			case "login":
				c.AccessToken = "tokenprocesso123"
				c.Username = "pedro"
			case "settings":
				c.FilterLanguages = []string{"pt"}
				c.MinViewers = 500
				c.ChatColumns = 55
			}
			return nil
		})
		if err != nil {
			t.Fatalf("Update(%s): %v", role, err)
		}
		return
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := SaveTo(path, Config{Language: "pt-BR"}); err != nil {
		t.Fatal(err)
	}

	type child struct {
		cmd   *exec.Cmd
		start *os.File
	}
	children := make([]child, 0, 2)
	for _, role := range []string{"login", "settings"} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestUpdateTwoProcessesPreservesBothChanges$")
		cmd.Env = append(os.Environ(),
			"XDG_CONFIG_HOME="+t.TempDir(),
			"XDG_STATE_HOME="+t.TempDir(),
			"TTV_CFG_HELPER="+role,
			"TTV_CFG_PATH="+path,
		)
		cmd.Stdin = r
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_ = r.Close()
		children = append(children, child{cmd, w})
	}
	for _, c := range children {
		_, err := c.start.Write([]byte{1})
		_ = c.start.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range children {
		if err := c.cmd.Wait(); err != nil {
			t.Fatalf("processo filho falhou: %v", err)
		}
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if got.Language != "pt-BR" || got.AccessToken != "tokenprocesso123" || got.Username != "pedro" {
		t.Fatalf("perdeu login concorrente: %+v", got)
	}
	if !slices.Equal(got.FilterLanguages, []string{"pt"}) || got.MinViewers != 500 || got.ChatColumns != 55 {
		t.Fatalf("perdeu ajustes concorrentes: %+v", got)
	}
}

func TestNormalizeQuality(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"best", "best"},
		{" 720P60 ", "720p60"},
		{"720p60, 720p,,best", "720p60,720p,best"},
		{"audio_only", "audio_only"},
		{"best-unfiltered", "best-unfiltered"},
		{"720p+", "720p+"},
		{"-x", ""},
		{"720p,--player=sh", ""},
		{"720p best", ""},
		{"720p\x00", ""},
		{"1080p;rm", ""},
	} {
		if got := NormalizeQuality(tc.in); got != tc.want {
			t.Errorf("NormalizeQuality(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestQualityRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := SaveTo(path, Config{Quality: "720p60,720p,best"}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Quality != "720p60,720p,best" {
		t.Fatalf("Quality = %q", got.Quality)
	}
}

func TestQualityParse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	for _, tc := range []struct {
		line    string
		want    string
		wantErr bool
	}{
		{`quality = "480p"`, "480p", false},
		{"[player]\nquality = \"720P60, best\"", "720p60,best", false},
		{`quality = ""`, "", false},
		{`quality = "--player-args=x"`, "", true},
		{`quality = "720p best"`, "", true},
	} {
		if err := os.WriteFile(path, []byte(tc.line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := LoadFrom(path)
		if (err != nil) != tc.wantErr {
			t.Fatalf("Load(%q) err = %v, wantErr %v", tc.line, err, tc.wantErr)
		}
		if err == nil && got.Quality != tc.want {
			t.Fatalf("Load(%q) Quality = %q, want %q", tc.line, got.Quality, tc.want)
		}
	}
}
