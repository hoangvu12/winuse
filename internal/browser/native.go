package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// native is a browser that ships its own command line for agents. Its
// pages are driven with that CLI, directly, as its playbook (a skill topic)
// says; the winuse extension is only the fallback there.
type native struct {
	cli      string // the CLI's executable, next to the browser's
	command  string // what the agent types
	playbook string // the skill topic
	class    string // its Windows' Win32 class, when not Chromium's own
}

// natives is the whole registration of a playbook: one row here, one
// skills/winuse/references/<playbook>.md, and the browser in browsers.go's
// tables.
var natives = map[string]native{
	"ask": {cli: "ask-agent.exe", command: "ask", playbook: "browser-ask", class: "Window Class"},
}

// nativeChoice is the native browser a command that names none means: the
// pinned one, or with no pin the first installed one. A pin to another
// browser wins, so it is "" then.
func (m *Manager) nativeChoice(name string) string {
	name = normalizeName(name)
	if name == "" {
		name = m.sys.Pin()
	}
	for _, b := range m.sys.detect() {
		if _, ok := natives[b.Name]; ok && (name == "" || name == b.Name) {
			return b.Name
		}
	}
	return ""
}

// nativeStatus is Status for a native browser: the route and its playbook.
// With the CLI out of order it falls back to the extension when that is
// already connected, and otherwise says what to run.
func (m *Manager) nativeStatus(ctx context.Context, name string) (string, error) {
	n := natives[name]
	b, err := m.installed(name, false)
	if err != nil {
		return "", err
	}
	note, down := m.nativeHealth(ctx, b, n)
	if down == "" {
		return fmt.Sprintf("ok %s route: its own CLI, the %s command\nplaybook: winuse skill %s\n%s", name, n.command, n.playbook, note), nil
	}
	if len(m.sys.liveBridges(name)) > 0 {
		if _, out, err := m.status(ctx, name); err == nil {
			return out + fmt.Sprintf("note: this is the fallback; %s's own CLI is not usable (%s)\n", b.Display(), down), nil
		}
	}
	return "", &Problem{Kind: NativeDown, Browser: name, Running: m.sys.running(b), Detail: down}
}

// nativeHealth says why a native browser's CLI cannot be used, or "" when
// it can, with a note line for a lesser problem it reports itself.
func (m *Manager) nativeHealth(ctx context.Context, b Browser, n native) (note, down string) {
	cli := filepath.Join(filepath.Dir(b.Path), n.cli)
	if !m.sys.Exists(cli) {
		return "", cli + " is missing"
	}
	if !m.sys.running(b) {
		return "", b.Display() + " is not running"
	}
	if m.sys.NativeDoctor == nil {
		return "", "this winuse cannot run it"
	}
	out, err := m.sys.NativeDoctor(ctx, cli)
	if err != nil {
		return "", err.Error()
	}
	var d struct {
		Status string `json:"status"`
		App    struct {
			Reachable bool `json:"reachable"`
		} `json:"app"`
		Problems json.RawMessage `json:"problems"`
	}
	if err := json.Unmarshal(out, &d); err != nil {
		return "", n.command + " doctor did not answer in JSON"
	}
	problems := strings.TrimSpace(string(d.Problems))
	if !d.App.Reachable {
		down = n.command + " doctor cannot reach " + b.Display()
		if problems != "" && problems != "[]" && problems != "null" {
			down += ": " + problems
		}
		return "", down
	}
	if d.Status != "ok" {
		note = fmt.Sprintf("note: %s doctor says %s: %s\n", n.command, d.Status, problems)
	}
	return note, ""
}

// NativeRoute reports whether Status(name) answers for a browser with its
// own CLI, so no Browser Connection stands behind the answer.
func (m *Manager) NativeRoute(name string) bool { return m.nativeChoice(name) != "" }

// Playbook is the skill topic of a browser with its own CLI, or "".
func Playbook(name string) string { return natives[name].playbook }

// NativeClass is the Win32 class of a native browser's Windows when it is
// not Chromium's own, or "".
func NativeClass(name string) string { return natives[name].class }

// notNative refuses launch, clone and connect for a browser with its own
// CLI: they are Chromium routes nobody needs there.
func notNative(b Browser) error {
	if _, ok := natives[b.Name]; ok {
		return &Problem{Kind: NativeOnly, Browser: b.Name}
	}
	return nil
}
