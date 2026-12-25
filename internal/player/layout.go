package player

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// sessionLayout is where one playback lives. The two fields are different
// things and must not be derived from each other:
//
//   - Dir is a private directory on disk. It holds the input.conf and is removed
//     as a whole with the session.
//   - Endpoint is what mpv receives in --input-ipc-server and what the TUI dials.
//     On Unix it is a socket file, which this layout puts inside Dir. On Windows
//     it is the bare name of a named pipe, which is not a file in any directory.
//
// PluginDir, inside Dir, holds the streamlink plugins of the target. It is
// empty when the target has none or they could not be written.
type sessionLayout struct {
	Dir       string
	Endpoint  string
	PluginDir string
}

// sun_path sizes, in bytes and counting the terminating NUL, per OS.
const (
	sunPathSizeLinux  = 108
	sunPathSizeDarwin = 104
	// The other Unix systems this builds for (the BSDs) follow Darwin.
	sunPathSizeOtherUnix = 104
)

// maxSocketPathLenFor bounds a Unix socket path on goos: sun_path less its NUL.
// Zero means no limit: Windows IPC is a named pipe, not a path.
func maxSocketPathLenFor(goos string) int {
	switch goos {
	case "windows":
		return 0
	case "linux":
		return sunPathSizeLinux - 1
	case "darwin":
		return sunPathSizeDarwin - 1
	default:
		return sunPathSizeOtherUnix - 1
	}
}

// maxSocketPathLen is the bound for the running OS. Only the Unix endpoint
// compares against it.
var maxSocketPathLen = maxSocketPathLenFor(runtime.GOOS)

// pipeName is the named-pipe endpoint for a session directory. It is only the
// name, with no separators: streamlink splits --player-args with shlex and mpv
// prefixes `\\.\pipe\` itself, so a name containing slashes would be taken as a
// path. The directory's base name is unique per session but visible to anyone
// who lists the temp directory; callers add a random suffix it cannot promise.
func isPreviewSessionDir(dir string) bool {
	clean := filepath.Clean(dir)
	return filepath.Base(filepath.Dir(clean)) == previewSubdir ||
		strings.HasPrefix(filepath.Base(clean), "ttv-tui-preview-")
}

func pipeName(dir string, pid int) string {
	prefix := "ttv-tui-"
	if isPreviewSessionDir(dir) {
		prefix = "ttv-tui-preview-"
	}
	return prefix + strconv.Itoa(pid) + "-" + filepath.Base(filepath.Clean(dir))
}

// shortFallbackBaseDir is the last place a session can go. It only comes into
// play when the OS temp directory is too long for a Unix socket path; a named
// pipe has no such limit, so Windows never reaches it.
const shortFallbackBaseDir = "/tmp"

var (
	fallbackMu sync.RWMutex
	// fallbackBaseDir replaces the OS temp directory in tests; empty in production.
	fallbackBaseDir string
)

// getFallbackBaseDir is the OS temp directory, read on each use so that a
// $TMPDIR set after startup counts.
func getFallbackBaseDir() string {
	fallbackMu.RLock()
	defer fallbackMu.RUnlock()
	if fallbackBaseDir != "" {
		return fallbackBaseDir
	}
	return os.TempDir()
}

func setFallbackBaseDirForTest(dir string) func() {
	fallbackMu.Lock()
	orig := fallbackBaseDir
	fallbackBaseDir = dir
	fallbackMu.Unlock()
	return func() {
		fallbackMu.Lock()
		fallbackBaseDir = orig
		fallbackMu.Unlock()
	}
}

func checkDirWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

// prepareSession creates the session's private directory and works out its IPC
// endpoint. It prefers a directory under runtimeDir and falls back to a fresh
// <OS temp dir>/ttv-tui-<gen>-<random> when that one is unusable (too long an
// endpoint, not writable, not private). The directory is the same on every OS;
// the endpoint comes from endpointInDir, which is per OS.
func prepareSession(runtimeDir string, gen uint64) (sessionLayout, error) {
	return prepareSessionForRole(runtimeDir, gen, false)
}

func prepareSessionForRole(runtimeDir string, gen uint64, preview bool) (sessionLayout, error) {
	var primaryErr error
	if runtimeDir != "" {
		l, err := prepareIn(runtimeDir, gen, preview)
		if err == nil {
			return l, nil
		}
		primaryErr = err
	}

	l, err := prepareFallbackFor(gen, preview)
	if err != nil {
		if primaryErr != nil {
			return sessionLayout{}, fmt.Errorf("player: fallback %w (primary %q: %v)", err, runtimeDir, primaryErr)
		}
		return sessionLayout{}, fmt.Errorf("player: fallback %w", err)
	}
	return l, nil
}

// fallbackPrefix é o começo do nome do diretório de fallback. O os.MkdirTemp
// completa com um sufixo aleatório: um nome fixo em /tmp deixava outro usuário
// local criá-lo antes e impedir a reprodução.
func fallbackPrefixFor(gen uint64, preview bool) string {
	if preview {
		return fmt.Sprintf("ttv-tui-preview-%d-", gen)
	}
	return fmt.Sprintf("ttv-tui-%d-", gen)
}

// mkdirTempSuffixMax é o maior sufixo que o os.MkdirTemp acrescenta: um uint32
// em decimal.
const mkdirTempSuffixMax = "4294967295"

// fallbackBase escolhe onde criar o diretório de fallback: o diretório temporário
// do sistema ou, quando um $TMPDIR longo não comporta o socket, o
// shortFallbackBaseDir. A conta usa o maior sufixo possível, então qualquer nome
// que o MkdirTemp sortear cabe no sun_path. A base sai absoluta: um $TMPDIR
// relativo apontaria para onde o app foi aberto, e o streamlink roda na sessão.
// Não toca no disco.
func fallbackBase(gen uint64) (string, error) {
	return fallbackBaseFor(gen, false)
}

func fallbackBaseFor(gen uint64, preview bool) (string, error) {
	worst := fallbackPrefixFor(gen, preview) + mkdirTempSuffixMax
	base, err := filepath.Abs(getFallbackBaseDir())
	if err != nil {
		return "", fmt.Errorf("fallback base directory: %w", err)
	}
	_, err = endpointInDir(filepath.Join(base, worst))
	if err == nil {
		return base, nil
	}
	if _, shortErr := endpointInDir(filepath.Join(shortFallbackBaseDir, worst)); shortErr == nil {
		return shortFallbackBaseDir, nil
	}
	return "", err
}

// prepareFallback cria um diretório novo, privado e de nome aleatório para a
// sessão. Nunca reaproveita um diretório que já existe: o MkdirTemp tenta outro
// nome quando o sorteado está ocupado.
func prepareFallbackFor(gen uint64, preview bool) (sessionLayout, error) {
	base, err := fallbackBaseFor(gen, preview)
	if err != nil {
		return sessionLayout{}, err
	}
	dir, err := os.MkdirTemp(base, fallbackPrefixFor(gen, preview))
	if err != nil {
		return sessionLayout{}, fmt.Errorf("create fallback directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return sessionLayout{}, fmt.Errorf("fallback directory %q: %w", dir, err)
	}
	endpoint, err := endpointInDir(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return sessionLayout{}, err
	}
	if err := checkDirWritable(dir); err != nil {
		_ = os.RemoveAll(dir)
		return sessionLayout{}, fmt.Errorf("fallback directory %q not writable: %w", dir, err)
	}
	return sessionLayout{Dir: dir, Endpoint: endpoint}, nil
}

// prepareIn builds the preferred layout under runtimeDir. Any error means "use
// the fallback"; nothing is left on disk when it fails. runtimeDir is made
// absolute first: the session directory, the endpoint, input.conf and the plugin
// directory are handed to streamlink, which runs inside the session and would
// read a relative one from there.
func prepareIn(runtimeDir string, gen uint64, preview bool) (sessionLayout, error) {
	runtimeDir, err := filepath.Abs(runtimeDir)
	if err != nil {
		return sessionLayout{}, err
	}
	if err := checkRuntimeDirFits(runtimeDir, gen); err != nil {
		return sessionLayout{}, err
	}
	var parentInfo, baseInfo os.FileInfo
	parent := filepath.Dir(runtimeDir)
	if preview {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return sessionLayout{}, err
		}
		if runtime.GOOS != "windows" {
			parentInfo, err = checkPrivateDirInfo(parent)
			if err != nil {
				return sessionLayout{}, err
			}
			root, err := os.OpenRoot(parent)
			if err != nil {
				return sessionLayout{}, err
			}
			defer func() { _ = root.Close() }()
			rootInfo, err := root.Stat(".")
			if err != nil || !os.SameFile(parentInfo, rootInfo) {
				return sessionLayout{}, fmt.Errorf("player: session directory %q changed during check", parent)
			}
			sub := filepath.Base(runtimeDir)
			if err := root.Mkdir(sub, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				return sessionLayout{}, err
			}
			baseInfo, err = root.Lstat(sub)
			if err != nil {
				return sessionLayout{}, err
			}
			if !baseInfo.IsDir() {
				return sessionLayout{}, fmt.Errorf("player: session directory %q is not a directory", runtimeDir)
			}
			if err := checkDirPrivacy(runtimeDir, baseInfo); err != nil {
				return sessionLayout{}, err
			}
		} else {
			if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
				return sessionLayout{}, err
			}
		}
	} else {
		if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
			return sessionLayout{}, err
		}
		if runtime.GOOS != "windows" {
			baseInfo, err = checkPrivateDirInfo(runtimeDir)
			if err != nil {
				return sessionLayout{}, err
			}
		}
	}
	dir, err := os.MkdirTemp(runtimeDir, fmt.Sprintf("%d-", gen))
	if err != nil {
		return sessionLayout{}, err
	}
	if runtime.GOOS != "windows" {
		afterBase, err := checkPrivateDirInfo(runtimeDir)
		if err != nil || !os.SameFile(baseInfo, afterBase) {
			return sessionLayout{}, fmt.Errorf("player: session directory %q changed during setup", runtimeDir)
		}
		if preview {
			afterParent, err := checkPrivateDirInfo(parent)
			if err != nil || !os.SameFile(parentInfo, afterParent) {
				return sessionLayout{}, fmt.Errorf("player: session directory %q changed during setup", parent)
			}
		}
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return sessionLayout{}, err
	}
	if runtime.GOOS != "windows" {
		if err := checkPrivateDir(dir); err != nil {
			_ = os.RemoveAll(dir)
			return sessionLayout{}, err
		}
	}
	endpoint, err := endpointInDir(dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return sessionLayout{}, err
	}
	if err := checkDirWritable(dir); err != nil {
		_ = os.RemoveAll(dir)
		return sessionLayout{}, fmt.Errorf("directory %q not writable: %w", dir, err)
	}
	return sessionLayout{Dir: dir, Endpoint: endpoint}, nil
}
