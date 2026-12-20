package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hoangvu12/winuse/internal/bridge"
	"github.com/hoangvu12/winuse/internal/win"
	"github.com/hoangvu12/winuse/internal/wstate"
)

// Desk is what `ext install --load` does on the desktop, in a browser
// Window of its own and the folder picker it opens. The helper implements
// it with its own UI Automation client and input; Read installs the
// Elements that Click, Toggle and SetValue name by index. Ask puts a yes
// or no question to the user before anything is loaded.
type Desk interface {
	Ask(ctx context.Context, question string) (bool, error)
	Windows() ([]win.WindowInfo, error)
	Read(ctx context.Context, w win.WindowInfo) ([]wstate.Element, error)
	Click(ctx context.Context, window uint64, index int) error
	Toggle(ctx context.Context, window uint64, index int) error
	SetValue(ctx context.Context, window uint64, index int, value string) error
	PressKeyHeaded(ctx context.Context, window uint64, chord string) error
	TypeTextHeaded(ctx context.Context, window uint64, text string) error
	Close(ctx context.Context, window uint64) error
}

const (
	loadWindowWait  = 20 * time.Second
	loadPageWait    = 12 * time.Second
	pageTries       = 3
	loadDialogWait  = 10 * time.Second
	loadConnectWait = 60 * time.Second
)

// The automation IDs the load acts on. Chromium's extensions page (Chrome,
// Chromium, Brave, Vivaldi) names its controls devMode and loadUnpacked;
// Brave wraps each in a group carrying the ID. Edge and Opera draw pages of
// their own whose IDs are not published, so a control is also found by an
// ID that reads as one (devIDWords, loadIDWords). Names are never matched:
// they are in the browser's UI language.
const (
	omniboxID      = "view_1012" // Chromium's VIEW_ID_OMNIBOX
	devModeID      = "devMode"
	loadUnpackedID = "loadUnpacked"
	pickerPathID   = "1152" // the common file dialog's edt1
	pickerOKID     = "1"    // IDOK: Select Folder, whatever its label
	pickerClass    = "#32770"
)

var (
	devIDWords  = [][]string{{"dev", "mode"}, {"developer"}}
	loadIDWords = [][]string{{"load", "unpack"}}
)

// ExtensionsURL is a browser's extensions page.
func ExtensionsURL(name string) string { return Scheme(name) + "://extensions" }

// LoadError is a failed step of `ext install --load`: the step, why, and
// what was on screen then.
type LoadError struct {
	Browser string
	Dir     string
	Step    string
	Why     string
	Seen    string
}

// Next is the way on: the load once more, then the same steps by hand,
// with winuse or by the user.
func (e *LoadError) Next() string {
	return "run winuse browser ext install " + e.Browser + " --load once more (a step refused while the user types or moves the mouse passes when they stop); if the same step fails again, finish it with winuse in a " + DisplayName(e.Browser) + " Window of your own (open " + ExtensionsURL(e.Browser) +
		", turn on Developer mode, click Load unpacked, pick the folder in the picker's ID 1152 field), or tell the user:\n" + LoadSteps(e.Browser, e.Dir)
}

func (e *LoadError) Error() string {
	s := fmt.Sprintf("could not load the winuse extension in %s: %s: %s", DisplayName(e.Browser), e.Step, e.Why)
	if e.Seen != "" {
		s += "; on screen: " + e.Seen
	}
	return s
}

// ExtLoad answers `winuse browser ext install [browser|all] --load`: the
// install, then, for each browser the extension is not connected to, the
// user's yes (askToLoad), then the load the user would do: winuse opens a browser Window of its own, turns
// on Developer mode, clicks Load unpacked, picks the extension folder,
// waits for the extension to connect and closes that Window. A browser
// that already has the extension is left as it is (started when it is not
// running, brought to this build when it runs an older one); one whose
// user switched the extension off stays off.
func (m *Manager) ExtLoad(ctx context.Context, name string, d Desk) (string, error) {
	targets, err := m.extTargets(name)
	if err != nil {
		return "", err
	}
	out, err := m.installHost(targets)
	if err != nil {
		return "", err
	}
	for _, b := range targets {
		line, err := m.loadOne(ctx, b, d)
		if err != nil {
			return "", err
		}
		out += line
	}
	return out, nil
}

func (m *Manager) loadOne(ctx context.Context, b Browser, d Desk) (string, error) {
	s := m.sys
	if len(s.liveBridges(b.Name)) > 0 {
		line, err := m.diagnoseExt(ctx, b.Name)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("ok the winuse extension is already loaded in %s; nothing was done in %s\n", b.Display(), b.Display()) + line, nil
	}
	if p := s.policyProblem(b.Name); p != nil {
		return "", p
	}
	loaded, enabled := s.extInProfiles(b.Name)
	if len(loaded) > 0 && len(enabled) == 0 {
		return "", &Problem{Kind: ExtDisabled, Browser: b.Name, Detail: strings.Join(loaded, ", ")}
	}
	if len(enabled) > 0 {
		started := ""
		if !s.running(b) {
			if _, err := s.Start(b.Path, nil); err != nil {
				return "", fmt.Errorf("starting %s: %w", b.Display(), err)
			}
			started = fmt.Sprintf("ok started %s\n", b.Display())
		}
		line, err := m.awaitExt(ctx, b.Name)
		if err != nil {
			return "", err
		}
		return started + fmt.Sprintf("ok the winuse extension is already loaded in %s; nothing was done in %s\n", b.Display(), b.Display()) + line, nil
	}
	if err := m.askToLoad(ctx, b, d); err != nil {
		return "", err
	}
	return m.loadInBrowser(ctx, b, d)
}

// askToLoad asks the user before winuse loads its extension in their
// browser, once per browser: a yes is remembered (consentFile), a no is
// not, so the user can say yes another time.
func (m *Manager) askToLoad(ctx context.Context, b Browser, d Desk) error {
	s := m.sys
	given := s.loadConsent()
	if given[b.Name] {
		return nil
	}
	yes, err := d.Ask(ctx, fmt.Sprintf("An agent wants to load the winuse extension into %s, so it can work in your %s tabs with your logins.\n\n"+
		"winuse will open a %s window of its own, turn on Developer mode and load the extension from\n%s\n\n"+
		"While an agent works, %s shows that it is being debugged; Cancel there stops the agent. Load it?",
		b.Display(), b.Display(), b.Display(), s.ExtensionDir(), b.Display()))
	if err != nil {
		return fmt.Errorf("asking the user whether to load the winuse extension: %w", err)
	}
	if !yes {
		return &Problem{Kind: ExtDeclined, Browser: b.Name}
	}
	given[b.Name] = true
	if err := os.MkdirAll(s.StateDir, 0o755); err != nil {
		return err
	}
	data, _ := json.Marshal(given)
	return os.WriteFile(s.consentFile(), data, 0o644)
}

// consentFile records the browsers the user let winuse load its extension
// in.
func (s *System) consentFile() string { return filepath.Join(s.StateDir, "extension-consent.json") }

func (s *System) loadConsent() map[string]bool {
	given := map[string]bool{}
	if b, err := os.ReadFile(s.consentFile()); err == nil {
		json.Unmarshal(b, &given)
	}
	return given
}

func (m *Manager) awaitExt(ctx context.Context, name string) (string, error) {
	m.sys.poll(ctx, loadConnectWait, pollEvery, func() bool { return len(m.sys.liveBridges(name)) > 0 })
	return m.diagnoseExt(ctx, name)
}

func (m *Manager) loadInBrowser(ctx context.Context, b Browser, d Desk) (string, error) {
	s := m.sys
	var out strings.Builder
	if !s.running(b) {
		// Started bare first: a browser that restores the user's last
		// session opens it in this first Window, and winuse's own Window
		// comes from the next start.
		if _, err := s.Start(b.Path, nil); err != nil {
			return "", fmt.Errorf("starting %s: %w", b.Display(), err)
		}
		if _, err := m.newWindow(ctx, d, b, nil); err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "ok started %s\n", b.Display())
	}
	before, err := d.Windows()
	if err != nil {
		return "", err
	}
	if _, err := s.Start(b.Path, []string{"--new-window"}); err != nil {
		return "", fmt.Errorf("starting %s: %w", b.Display(), err)
	}
	w, err := m.newWindow(ctx, d, b, before)
	if err != nil {
		return "", err
	}
	l := &loader{m: m, d: d, b: b, w: w}
	err = l.run(ctx)
	if cerr := d.Close(ctx, w.ID); cerr != nil && err == nil {
		err = fmt.Errorf("closing the %s Window winuse opened (%d): %w", b.Display(), w.ID, cerr)
	}
	if err != nil {
		return "", err
	}
	line, err := m.awaitExt(ctx, b.Name)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&out, "ok loaded the winuse extension in %s from %s (in a %s Window winuse opened and closed)\n", b.Display(), s.ExtensionDir(), b.Display())
	out.WriteString(line)
	return out.String(), nil
}

func (m *Manager) newWindow(ctx context.Context, d Desk, b Browser, before []win.WindowInfo) (win.WindowInfo, error) {
	had := map[uint64]bool{}
	for _, w := range before {
		had[w.ID] = true
	}
	var found win.WindowInfo
	ok := m.sys.poll(ctx, loadWindowWait, pollEvery, func() bool {
		ws, err := d.Windows()
		if err != nil {
			return false
		}
		for _, w := range ws {
			if !had[w.ID] && w.Visible && !w.Cloaked && w.Class != pickerClass && strings.EqualFold(filepath.Base(w.ExePath), b.Exe()) {
				found = w
				return true
			}
		}
		return false
	})
	if !ok {
		return win.WindowInfo{}, &LoadError{Browser: b.Name, Dir: m.sys.ExtensionDir(), Step: "open a " + b.Display() + " Window", Why: fmt.Sprintf("no new %s Window appeared within %s", b.Display(), loadWindowWait)}
	}
	return found, nil
}

type loader struct {
	m *Manager
	d Desk
	b Browser
	w win.WindowInfo
}

func (l *loader) run(ctx context.Context) error {
	els, err := l.openPage(ctx)
	if err != nil {
		return err
	}
	if els, err = l.devModeOn(ctx, els); err != nil {
		return err
	}
	return l.loadUnpacked(ctx, els)
}

func (l *loader) fail(step, why string, els []wstate.Element) error {
	return l.failIn(l.w, step, why, els)
}

func (l *loader) failIn(w win.WindowInfo, step, why string, els []wstate.Element) error {
	return &LoadError{Browser: l.b.Name, Dir: l.m.sys.ExtensionDir(), Step: step, Why: why, Seen: seen(w.Title, els)}
}

// openPage puts the extensions page in the Window. Return reaches the
// address bar only Headed and only while it has the keyboard focus, so
// Ctrl+L gives it the focus first; then its value is set, or typed in a
// browser without Chromium's address bar ID. A Window that just opened can
// take the focus back while its New Tab page loads, so the address goes
// in again, up to pageTries times.
func (l *loader) openPage(ctx context.Context) ([]wstate.Element, error) {
	const step = "open the extensions page"
	url := ExtensionsURL(l.b.Name)
	var els []wstate.Element
	for try := 0; try < pageTries; try++ {
		var err error
		els, err = l.d.Read(ctx, l.w)
		if err != nil {
			return nil, l.fail(step, "reading the Window: "+err.Error(), nil)
		}
		if err = l.d.PressKeyHeaded(ctx, l.w.ID, "Control_L+l"); err == nil {
			if i := byID(els, omniboxID); i >= 0 {
				err = l.d.SetValue(ctx, l.w.ID, i, url)
			} else {
				err = l.d.TypeTextHeaded(ctx, l.w.ID, url)
			}
		}
		if err == nil {
			err = l.d.PressKeyHeaded(ctx, l.w.ID, "Return")
		}
		if err != nil {
			return nil, l.fail(step, err.Error(), els)
		}
		var ok bool
		if els, ok = l.await(ctx, loadPageWait/pageTries, func(els []wstate.Element) bool { return control(els, devModeID, devIDWords) >= 0 }); ok {
			return els, nil
		}
	}
	return nil, l.fail(step, fmt.Sprintf("no Developer mode control (automation ID %s) showed after %d tries", devModeID, pageTries), els)
}

func (l *loader) devModeOn(ctx context.Context, els []wstate.Element) ([]wstate.Element, error) {
	const step = "turn on Developer mode"
	i := control(els, devModeID, devIDWords)
	if els[i].Disabled {
		return nil, &Problem{Kind: ExtPolicyBlocked, Browser: l.b.Name, Detail: "the Developer mode switch on " + ExtensionsURL(l.b.Name) + " is locked"}
	}
	if els[i].Toggle != "on" {
		if err := l.d.Toggle(ctx, l.w.ID, i); err != nil {
			return nil, l.fail(step, err.Error(), els)
		}
	}
	els, ok := l.await(ctx, loadPageWait, func(els []wstate.Element) bool { return control(els, loadUnpackedID, loadIDWords) >= 0 })
	if !ok {
		why := fmt.Sprintf("no Load unpacked button (automation ID %s) showed within %s", loadUnpackedID, loadPageWait)
		if j := control(els, devModeID, devIDWords); j >= 0 && els[j].Toggle == "on" {
			// Chromium hides the button with Developer mode on only when
			// ExtensionInstallBlocklist blocks every extension.
			return nil, &Problem{Kind: ExtPolicyBlocked, Browser: l.b.Name, Detail: "Developer mode is on but " + ExtensionsURL(l.b.Name) + " shows no Load unpacked button"}
		}
		return nil, l.fail(step, why, els)
	}
	return els, nil
}

func (l *loader) loadUnpacked(ctx context.Context, els []wstate.Element) error {
	before, err := l.d.Windows()
	if err != nil {
		return err
	}
	if err := l.d.Click(ctx, l.w.ID, control(els, loadUnpackedID, loadIDWords)); err != nil {
		return l.fail("click Load unpacked", err.Error(), els)
	}
	const step = "choose the extension folder"
	picker, ok := l.picker(ctx, before)
	if !ok {
		els, _ = l.d.Read(ctx, l.w)
		return l.fail(step, fmt.Sprintf("no folder picker opened within %s", loadDialogWait), els)
	}
	if err := l.choose(ctx, picker); err != nil {
		if l.listed(picker.ID) {
			_ = l.d.Close(ctx, picker.ID)
		}
		return err
	}
	connected := l.m.sys.poll(ctx, loadConnectWait, pollEvery, func() bool { return len(l.m.sys.liveBridges(l.b.Name)) > 0 })
	if !connected {
		els, _ = l.d.Read(ctx, l.w)
		return l.fail("wait for the extension to connect", fmt.Sprintf("%s loaded the folder but the extension did not connect within %s", l.b.Display(), loadConnectWait), els)
	}
	return nil
}

func (l *loader) choose(ctx context.Context, picker win.WindowInfo) error {
	const step = "choose the extension folder"
	pels, err := l.d.Read(ctx, picker)
	if err != nil {
		return l.failIn(picker, step, "reading the folder picker: "+err.Error(), nil)
	}
	path, okBtn := byID(pels, pickerPathID), buttonByID(pels, pickerOKID)
	if path < 0 || okBtn < 0 {
		return l.failIn(picker, step, "the folder picker has no folder field (ID 1152) or no Select Folder button (ID 1)", pels)
	}
	dir := l.m.sys.ExtensionDir()
	if err := l.d.SetValue(ctx, picker.ID, path, dir); err != nil {
		return l.failIn(picker, step, err.Error(), pels)
	}
	if err := l.d.Click(ctx, picker.ID, okBtn); err != nil {
		return l.failIn(picker, step, err.Error(), pels)
	}
	closed := l.m.sys.poll(ctx, loadDialogWait, pollEvery, func() bool { return !l.listed(picker.ID) })
	if !closed {
		pels, _ = l.d.Read(ctx, picker)
		return l.failIn(picker, step, "the folder picker stayed open after Select Folder", pels)
	}
	return nil
}

// picker waits for the browser's folder picker. Chrome shows it from
// another of its processes than the Window's.
func (l *loader) picker(ctx context.Context, before []win.WindowInfo) (win.WindowInfo, bool) {
	had := map[uint64]bool{}
	for _, w := range before {
		had[w.ID] = true
	}
	var found win.WindowInfo
	ok := l.m.sys.poll(ctx, loadDialogWait, pollEvery, func() bool {
		ws, err := l.d.Windows()
		if err != nil {
			return false
		}
		for _, w := range ws {
			if !had[w.ID] && w.Class == pickerClass && w.Visible && strings.EqualFold(filepath.Base(w.ExePath), l.b.Exe()) {
				found = w
				return true
			}
		}
		return false
	})
	return found, ok
}

func (l *loader) listed(id uint64) bool {
	ws, err := l.d.Windows()
	if err != nil {
		return true
	}
	for _, w := range ws {
		if w.ID == id && w.Visible {
			return true
		}
	}
	return false
}

func (l *loader) await(ctx context.Context, d time.Duration, cond func([]wstate.Element) bool) ([]wstate.Element, bool) {
	var els []wstate.Element
	ok := l.m.sys.poll(ctx, d, pollEvery, func() bool {
		read, err := l.d.Read(ctx, l.w)
		if err != nil {
			return false
		}
		els = read
		return cond(els)
	})
	return els, ok
}

func byID(els []wstate.Element, id string) int {
	for i, e := range els {
		if e.AutomationId == id {
			return i
		}
	}
	return -1
}

// The folder picker's list items share the IDOK ID.
func buttonByID(els []wstate.Element, id string) int {
	for i, e := range els {
		if e.AutomationId == id && e.Role == "button" {
			return i
		}
	}
	return -1
}

func control(els []wstate.Element, id string, words [][]string) int {
	at := byID(els, id)
	if at < 0 {
		at = idLike(els, words)
	}
	if at < 0 {
		return -1
	}
	if actionable(els[at]) {
		return at
	}
	for j := at + 1; j < len(els) && els[j].Depth > els[at].Depth; j++ {
		if actionable(els[j]) {
			return j
		}
	}
	return at
}

func idLike(els []wstate.Element, words [][]string) int {
	for i, e := range els {
		id := strings.ToLower(e.AutomationId)
		for _, ws := range words {
			all := id != ""
			for _, w := range ws {
				all = all && strings.Contains(id, w)
			}
			if all {
				return i
			}
		}
	}
	return -1
}

func actionable(e wstate.Element) bool {
	switch e.Role {
	case "button", "check box", "split button", "radio button":
		return true
	}
	return e.Toggle != ""
}

func seen(title string, els []wstate.Element) string {
	var parts []string
	for _, e := range els {
		if !actionable(e) && e.Role != "edit" && e.Role != "text" {
			continue
		}
		if e.Name == "" && e.AutomationId == "" {
			continue
		}
		p := e.Role
		if e.Name != "" {
			p += " " + fmt.Sprintf("%q", e.Name)
		}
		if e.AutomationId != "" {
			p += " ID " + e.AutomationId
		}
		if e.Toggle != "" {
			p += " " + e.Toggle
		}
		if e.Disabled {
			p += " (disabled)"
		}
		parts = append(parts, p)
		if len(parts) == 12 {
			parts = append(parts, "...")
			break
		}
	}
	s := fmt.Sprintf("Window %q", title)
	if len(parts) > 0 {
		s += " with " + strings.Join(parts, ", ")
	}
	return s
}

// ExtPolicy is what a browser's enterprise policies say about loading an
// unpacked extension (Software\Policies\<vendor> under HKLM, else HKCU).
// Nil numbers are unset.
type ExtPolicy struct {
	DevModeSettings *uint32  // ExtensionDeveloperModeSettings: 1 keeps Developer mode off
	DevTools        *uint32  // DeveloperToolsAvailability: 2 keeps it off unless the above is set
	Blocklist       []string // ExtensionInstallBlocklist
	Allowlist       []string // ExtensionInstallAllowlist
	AllowedTypes    []string // ExtensionAllowedTypes
}

// PolicyKeys are the policy keys each browser reads, under HKLM and HKCU.
// Vivaldi and Opera publish none; their locked switch on the page tells.
var PolicyKeys = map[string]string{
	"chrome":   `Software\Policies\Google\Chrome`,
	"chromium": `Software\Policies\Chromium`,
	"brave":    `Software\Policies\BraveSoftware\Brave`,
	"edge":     `Software\Policies\Microsoft\Edge`,
}

// blocks names the policy that stops the load, or "" (Chromium's
// extension_developer_mode_policy_handler.cc, developer_tools_policy_handler.cc,
// developer_private_functions.cc, standard_management_policy_provider.cc).
func (p ExtPolicy) blocks(id string) string {
	switch {
	case p.DevModeSettings != nil && *p.DevModeSettings == 1:
		return "ExtensionDeveloperModeSettings is 1, which keeps Developer mode off"
	case p.DevModeSettings == nil && p.DevTools != nil && *p.DevTools == 2:
		return "DeveloperToolsAvailability is 2, which keeps Developer mode off"
	case (slices.Contains(p.Blocklist, "*") || slices.Contains(p.Blocklist, id)) && !slices.Contains(p.Allowlist, id):
		return "ExtensionInstallBlocklist blocks it"
	case len(p.AllowedTypes) > 0 && !slices.Contains(p.AllowedTypes, "extension"):
		return "ExtensionAllowedTypes does not allow extensions"
	}
	return ""
}

func (s *System) policyProblem(name string) *Problem {
	if s.ExtPolicy == nil {
		return nil
	}
	if why := s.ExtPolicy(name).blocks(bridge.ExtensionID); why != "" {
		return &Problem{Kind: ExtPolicyBlocked, Browser: name, Detail: why}
	}
	return nil
}
