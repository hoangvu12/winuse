package bridge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Info is what a running native host publishes about itself in its bridge
// file. There is one file per browser profile that runs the extension,
// since each profile runs its own extension instance and so its own host.
type Info struct {
	PID   int    `json:"pid"` // the native host (a winuse.exe the browser started)
	Exe   string `json:"exe"` // the host's image path, so a reused pid is not taken for it
	Port  int    `json:"port"`
	Token string `json:"token"`

	// The browser that started the host: its process (the host's parent,
	// past the cmd.exe Chromium starts hosts through), so winuse can tell
	// which browser this extension is connected to.
	BrowserPID int    `json:"browser_pid"`
	BrowserExe string `json:"browser_exe"`

	// From the extension's hello.
	Browser  string `json:"browser"` // the extension's own guess, from the user agent brands
	Instance string `json:"instance"`
	Version  string `json:"version"`
	Build    string `json:"build"` // the build stamped in the manifest the browser loaded; "" before the stamp

	// Gone is when the extension went away (Unix seconds), 0 while the host
	// runs. A gone file names no host; it tells winuse that the extension
	// was connected moments ago and its reconnect alarm brings it back.
	Gone int64 `json:"gone,omitempty"`

	Path string `json:"-"` // the bridge file
}

// GoneFor is how long a gone bridge file counts as a brief disconnect: a
// few of the extension's reconnect alarms.
const GoneFor = 2 * time.Minute

// HostProcess is a running native host as the process list shows it.
type HostProcess struct {
	PID        int
	Exe        string
	BrowserPID int
	BrowserExe string
}

// SameHostImage reports whether a live process with image now is the host
// a bridge file recorded with image recorded. The same path is; so is a
// winuse binary under another name: replacing winuse.exe while a host runs
// means renaming the running file aside (winuse update and install.ps1
// name it winuse.exe.old-<suffix>), and Windows then names the running
// process after the new name. A reused pid would have to land on another
// winuse binary to pass.
func SameHostImage(recorded, now string) bool {
	if strings.EqualFold(filepath.Clean(recorded), filepath.Clean(now)) {
		return true
	}
	return isWinuseImage(recorded) && isWinuseImage(now)
}

// isWinuseImage reports whether an executable is a winuse binary by name:
// winuse*.exe, or one an update renamed aside while it ran,
// winuse*.exe.old-<suffix> (install.ps1's suffix is a random file name
// with its own dot, such as ojyi33tp.p0p).
func isWinuseImage(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if !strings.HasPrefix(base, "winuse") {
		return false
	}
	return strings.HasSuffix(base, ".exe") || strings.Contains(base, ".exe.old-")
}

// Addr is the host's loopback address.
func (i Info) Addr() string { return "127.0.0.1:" + strconv.Itoa(i.Port) }

// FileName is the bridge file's name inside the bridges directory.
func (i Info) FileName() string { return i.Browser + "-" + i.Instance + ".json" }

// writeInfo publishes a host's bridge file. The file holds the token; it
// lives in the user's %LOCALAPPDATA%, which only that user can read.
func writeInfo(dir string, info Info) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, info.FileName())
	b, _ := json.Marshal(info)
	return path, os.WriteFile(path, b, 0o600)
}

func markGoneIfOwned(path, token string) {
	info, ok := readInfo(path)
	if !ok || info.Token != token {
		return
	}
	info.Gone, info.Port, info.Token = time.Now().Unix(), 0, ""
	b, _ := json.Marshal(info)
	os.WriteFile(path, b, 0o600)
}

func readInfo(path string) (Info, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Info{}, false
	}
	var info Info
	if json.Unmarshal(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}), &info) != nil {
		return Info{}, false
	}
	info.Path = path
	return info, true
}

func readDir(dir string) []Info {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(paths)
	var out []Info
	for _, p := range paths {
		if info, ok := readInfo(p); ok {
			out = append(out, info)
		}
	}
	return out
}

// List reads the running hosts' bridge files in dir, sorted by file name.
// alive decides whether a host still runs; the file of a host that is not
// (the browser killed it before it cleaned up) is marked gone.
func List(dir string, alive func(Info) bool) []Info {
	var out []Info
	for _, info := range readDir(dir) {
		if info.Gone != 0 || info.Port == 0 || info.Token == "" {
			continue
		}
		if alive != nil && !alive(info) {
			markGoneIfOwned(info.Path, info.Token)
			continue
		}
		out = append(out, info)
	}
	return out
}

// ListGone reads the gone bridge files in dir younger than GoneFor and
// deletes the older ones.
func ListGone(dir string) []Info {
	var out []Info
	for _, info := range readDir(dir) {
		if info.Gone == 0 {
			continue
		}
		if time.Since(time.Unix(info.Gone, 0)) > GoneFor {
			os.Remove(info.Path)
			continue
		}
		out = append(out, info)
	}
	return out
}

// validInstance accepts the extension's instance id: short, lower-case
// letters, digits and dashes, so it is safe in a file name.
func validInstance(s string) bool {
	if s == "" || len(s) > 36 {
		return false
	}
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz0123456789-") == ""
}

// validBrowser accepts the extension's browser name the same way.
func validBrowser(s string) bool {
	return s != "" && len(s) <= 16 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyz") == ""
}
