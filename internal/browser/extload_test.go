package browser

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hoangvu12/winuse/internal/bridge"
	"github.com/hoangvu12/winuse/internal/bridge/bridgetest"
	"github.com/hoangvu12/winuse/internal/win"
	"github.com/hoangvu12/winuse/internal/wstate"
)

type pageShape int

const (
	chromiumPage pageShape = iota
	bravePage
	idLikePage
)

type fakeBrowser struct {
	f       *extFake
	name    string
	shape   pageShape
	omnibox bool

	devLocked    bool
	declines     bool
	noLoadButton bool
	noPicker     bool
	ignoreReturn bool

	mu                sync.Mutex
	pid               uint32
	windows           []win.WindowInfo
	devMode           bool
	address           map[uint64]string
	focused           map[uint64]bool
	typed             map[uint64]string
	page              map[uint64]string
	keys              map[uint64][]string
	picked            string
	asked             []string
	loaded            *bridgetest.Extension
	visited           []string
	closed            []uint64
	nextID            uint64
	actedOnUserWindow bool
}

const (
	userWindowID = 1
	firstOpened  = 101
)

func newFakeBrowser(f *extFake, name string, shape pageShape, omnibox bool) *fakeBrowser {
	fb := &fakeBrowser{f: f, name: name, shape: shape, omnibox: omnibox, pid: 777, nextID: firstOpened - 1,
		address: map[uint64]string{}, focused: map[uint64]bool{}, typed: map[uint64]string{}, page: map[uint64]string{}, keys: map[uint64][]string{}}
	path := f.install(name)
	fb.windows = []win.WindowInfo{{ID: userWindowID, Title: "The user's tab - " + DisplayName(name), Class: "Chrome_WidgetWin_1", PID: fb.pid, ExePath: path, Visible: true}}
	f.onStart = func(call startCall) int {
		if call.path == path {
			fb.open("New Tab - " + DisplayName(name))
			f.mu.Lock()
			f.running[exeNames[name]] = true
			f.mu.Unlock()
		}
		return int(fb.pid)
	}
	return fb
}

func (fb *fakeBrowser) open(title string) uint64 {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	fb.nextID++
	fb.windows = append(fb.windows, win.WindowInfo{ID: fb.nextID, Title: title, Class: "Chrome_WidgetWin_1", PID: fb.pid, ExePath: fb.f.sys.Env.CandidatePaths()[fb.name][0], Visible: true})
	return fb.nextID
}

func (fb *fakeBrowser) Ask(_ context.Context, question string) (bool, error) {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	fb.asked = append(fb.asked, question)
	return !fb.declines, nil
}

func (fb *fakeBrowser) Windows() ([]win.WindowInfo, error) {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	return slices.Clone(fb.windows), nil
}

func (fb *fakeBrowser) Read(_ context.Context, w win.WindowInfo) ([]wstate.Element, error) {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	if w.ID == userWindowID {
		fb.actedOnUserWindow = true
	}
	var els []wstate.Element
	var keys []string
	add := func(key string, e wstate.Element) {
		els = append(els, e)
		keys = append(keys, key)
	}
	add("", wstate.Element{Role: "window", Name: w.Title})
	if w.Class == pickerClass {
		add("", wstate.Element{Depth: 1, Role: "list item", Name: "Downloads", AutomationId: "1"})
		add("path", wstate.Element{Depth: 1, Role: "edit", Name: "Folder:", AutomationId: "1152"})
		add("ok", wstate.Element{Depth: 1, Role: "button", Name: "Chọn thư mục", AutomationId: "1"})
		add("", wstate.Element{Depth: 1, Role: "button", Name: "Hủy", AutomationId: "2"})
		fb.keys[w.ID] = keys
		return els, nil
	}
	if fb.omnibox {
		add("omnibox", wstate.Element{Depth: 1, Role: "edit", Name: "Thanh địa chỉ", AutomationId: omniboxID, Value: fb.address[w.ID]})
	}
	add("", wstate.Element{Depth: 1, Role: "document", AutomationId: "RootWebArea"})
	if fb.page[w.ID] == ExtensionsURL(fb.name) {
		toggle := "off"
		if fb.devMode {
			toggle = "on"
		}
		dev := wstate.Element{Depth: 2, Role: "button", Name: "Chế độ dành cho nhà phát triển", Toggle: toggle, Disabled: fb.devLocked}
		load := wstate.Element{Depth: 2, Role: "button", Name: "Tải tiện ích đã giải nén"}
		showLoad := fb.devMode && !fb.noLoadButton
		switch fb.shape {
		case chromiumPage:
			dev.AutomationId, load.AutomationId = devModeID, loadUnpackedID
			add("dev", dev)
			if showLoad {
				add("load", load)
			}
		case bravePage:
			add("", wstate.Element{Depth: 2, Role: "group", AutomationId: devModeID})
			dev.Depth = 3
			add("dev", dev)
			if showLoad {
				add("", wstate.Element{Depth: 2, Role: "group", AutomationId: loadUnpackedID})
				load.Depth = 3
				add("load", load)
			}
		case idLikePage:
			dev.Role, dev.AutomationId = "check box", "developer-mode-toggle"
			load.AutomationId = "load-unpacked-button"
			add("dev", dev)
			if showLoad {
				add("load", load)
			}
		}
	}
	fb.keys[w.ID] = keys
	return els, nil
}

func (fb *fakeBrowser) key(window uint64, index int) (string, error) {
	if window == userWindowID {
		fb.actedOnUserWindow = true
	}
	ks := fb.keys[window]
	if index < 0 || index >= len(ks) || ks[index] == "" {
		return "", errors.New("no such control")
	}
	return ks[index], nil
}

func (fb *fakeBrowser) Click(_ context.Context, window uint64, index int) error {
	fb.mu.Lock()
	k, err := fb.key(window, index)
	fb.mu.Unlock()
	if err != nil {
		return err
	}
	switch k {
	case "load":
		if !fb.noPicker {
			fb.mu.Lock()
			fb.nextID++
			fb.windows = append(fb.windows, win.WindowInfo{ID: fb.nextID, Title: "Select the extension directory.", Class: pickerClass, PID: fb.pid + 1, ExePath: fb.f.sys.Env.CandidatePaths()[fb.name][0], Visible: true})
			fb.mu.Unlock()
		}
	case "ok":
		fb.mu.Lock()
		fb.windows = slices.DeleteFunc(fb.windows, func(w win.WindowInfo) bool { return w.ID == window })
		picked := fb.picked
		fb.mu.Unlock()
		if picked == fb.f.sys.ExtensionDir() {
			fb.loaded = fb.f.connect(fb.name, "ab12cd34", nil)
		}
	default:
		return errors.New("not clickable")
	}
	return nil
}

func (fb *fakeBrowser) Toggle(_ context.Context, window uint64, index int) error {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	k, err := fb.key(window, index)
	if err != nil || k != "dev" {
		return errors.New("not a toggle")
	}
	fb.devMode = !fb.devMode
	return nil
}

func (fb *fakeBrowser) SetValue(_ context.Context, window uint64, index int, value string) error {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	k, err := fb.key(window, index)
	if err != nil {
		return err
	}
	switch k {
	case "omnibox":
		fb.address[window] = value
	case "path":
		fb.picked = value
	default:
		return errors.New("not settable")
	}
	return nil
}

func (fb *fakeBrowser) PressKeyHeaded(_ context.Context, window uint64, chord string) error {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	if window == userWindowID {
		fb.actedOnUserWindow = true
	}
	switch chord {
	case "Control_L+l":
		fb.typed[window] = ""
		fb.focused[window] = true
	case "Return":
		if !fb.focused[window] {
			return nil
		}
		url := fb.address[window]
		if !fb.omnibox {
			url = fb.typed[window]
		}
		fb.visited = append(fb.visited, url)
		if !fb.ignoreReturn {
			fb.page[window] = url
		}
	}
	return nil
}

func (fb *fakeBrowser) TypeTextHeaded(_ context.Context, window uint64, text string) error {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	fb.typed[window] += text
	return nil
}

func (fb *fakeBrowser) Close(_ context.Context, window uint64) error {
	fb.mu.Lock()
	defer fb.mu.Unlock()
	fb.closed = append(fb.closed, window)
	fb.windows = slices.DeleteFunc(fb.windows, func(w win.WindowInfo) bool { return w.ID == window })
	return nil
}

func TestExtensionsURLPerBrowser(t *testing.T) {
	want := map[string]string{
		"chrome": "chrome://extensions", "brave": "brave://extensions", "edge": "edge://extensions",
		"chromium": "chrome://extensions", "vivaldi": "vivaldi://extensions", "opera": "opera://extensions",
	}
	for _, name := range Order {
		if got := ExtensionsURL(name); got != want[name] {
			t.Errorf("%s: %q, want %q", name, got, want[name])
		}
	}
}

func TestExtLoadLoadsTheExtensionInAWindowOfItsOwn(t *testing.T) {
	cases := []struct {
		name    string
		shape   pageShape
		omnibox bool
	}{
		{"chrome", chromiumPage, true},
		{"brave", bravePage, true},
		{"edge", idLikePage, true},
		{"vivaldi", chromiumPage, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newExtFake(t)
			fb := newFakeBrowser(f, tc.name, tc.shape, tc.omnibox)
			f.process(tc.name, fb.pid)
			out, err := NewManager(f.sys).ExtLoad(context.Background(), tc.name, fb)
			if err != nil {
				t.Fatal(err)
			}
			dir := f.sys.ExtensionDir()
			for _, line := range []string{
				"ok native host com.hoangvu12.winuse registered for " + tc.name,
				"ok loaded the winuse extension in " + DisplayName(tc.name) + " from " + dir + " (in a " + DisplayName(tc.name) + " Window winuse opened and closed)\n",
				"ok " + tc.name + " connected through the winuse extension",
			} {
				if !strings.Contains(out, line) {
					t.Errorf("output lacks %q:\n%s", line, out)
				}
			}
			if strings.Contains(out, "only the user") {
				t.Errorf("output still hands the load to the user:\n%s", out)
			}
			if calls := f.startCalls(); len(calls) != 1 || !slices.Equal(calls[0].args, []string{"--new-window"}) {
				t.Errorf("starts = %+v, want one --new-window", calls)
			}
			if !slices.Equal(fb.visited, []string{ExtensionsURL(tc.name)}) {
				t.Errorf("visited %q", fb.visited)
			}
			if fb.picked != dir {
				t.Errorf("picked %q, want %q", fb.picked, dir)
			}
			if !slices.Equal(fb.closed, []uint64{firstOpened}) || fb.actedOnUserWindow {
				t.Errorf("closed %v, touched the user's Window: %v; want only winuse's Window 101 closed", fb.closed, fb.actedOnUserWindow)
			}
		})
	}
}

func TestExtLoadAsksTheUserOnceBeforeLoading(t *testing.T) {
	f := newExtFake(t)
	fb := newFakeBrowser(f, "chrome", chromiumPage, true)
	f.process("chrome", fb.pid)
	fb.declines = true
	_, err := NewManager(f.sys).ExtLoad(context.Background(), "chrome", fb)
	var p *Problem
	if !errors.As(err, &p) || p.Kind != ExtDeclined {
		t.Fatalf("err = %v, want ExtDeclined", err)
	}
	if len(fb.visited) != 0 || len(f.startCalls()) != 0 {
		t.Errorf("a declined load still acted: visited %q, starts %+v", fb.visited, f.startCalls())
	}
	if len(fb.asked) != 1 || !strings.Contains(fb.asked[0], f.sys.ExtensionDir()) {
		t.Errorf("asked %q, want one question naming the folder", fb.asked)
	}

	fb.declines = false
	if _, err := NewManager(f.sys).ExtLoad(context.Background(), "chrome", fb); err != nil {
		t.Fatal(err)
	}
	if len(fb.asked) != 2 || len(fb.visited) != 1 {
		t.Fatalf("after a yes: asked %d times, visited %q", len(fb.asked), fb.visited)
	}

	fb.loaded.Close()
	if _, err := NewManager(f.sys).ExtLoad(context.Background(), "chrome", fb); err != nil {
		t.Fatal(err)
	}
	if len(fb.asked) != 2 || len(fb.visited) != 2 {
		t.Errorf("a load after the user's yes: asked %d times, visited %q; want no new question and a second load", len(fb.asked), fb.visited)
	}
}

func TestExtLoadStartsABrowserThatIsNotRunning(t *testing.T) {
	f := newExtFake(t)
	fb := newFakeBrowser(f, "chrome", chromiumPage, true)
	fb.windows = nil
	out, err := NewManager(f.sys).ExtLoad(context.Background(), "chrome", fb)
	if err != nil {
		t.Fatal(err)
	}
	calls := f.startCalls()
	if len(calls) != 2 || calls[0].args != nil || !slices.Equal(calls[1].args, []string{"--new-window"}) {
		t.Errorf("starts = %+v, want the browser, then a --new-window", calls)
	}
	if !strings.Contains(out, "ok started Chrome\nok loaded the winuse extension in Chrome") {
		t.Errorf("output =\n%s", out)
	}
	if !slices.Equal(fb.closed, []uint64{firstOpened + 1}) {
		t.Errorf("closed %v, want only the --new-window Window 102", fb.closed)
	}
}

func TestExtLoadLeavesALoadedExtensionAlone(t *testing.T) {
	already := "ok the winuse extension is already loaded in Chrome; nothing was done in Chrome\n"
	cases := []struct {
		name   string
		setup  func(f *extFake, fb *fakeBrowser)
		starts [][]string
		want   string
		kind   Kind
	}{
		{"connected", func(f *extFake, fb *fakeBrowser) {
			f.process("chrome", fb.pid)
			f.connect("chrome", "ab12cd34", nil)
		}, nil, already + "ok chrome connected through the winuse extension (version " + bridge.Version() + ", instance ab12cd34)\n", 0},
		{"connected with an older build", func(f *extFake, fb *fakeBrowser) {
			f.process("chrome", fb.pid)
			var old *bridgetest.Extension
			old = f.connect("chrome", "ab12cd34", &bridgetest.Extension{Build: "0ldb0ldb0ldb", OnReload: func() {
				old.Close()
				f.connect("chrome", "ab12cd34", nil)
			}})
		}, nil, already + "ok chrome connected through the winuse extension (version " + bridge.Version() + ", instance ab12cd34)\nnote: updated the winuse extension in Chrome to build " + bridge.Build() + "\n", 0},
		{"loaded in a browser that is not running", func(f *extFake, fb *fakeBrowser) {
			f.installedFor("chrome", true, true)
			fb.windows = nil
			f.onStart = func(startCall) int {
				f.connect("chrome", "ab12cd34", nil)
				return 777
			}
		}, [][]string{nil}, "ok started Chrome\n" + already + "ok chrome connected through the winuse extension (version " + bridge.Version() + ", instance ab12cd34)\n", 0},
		{"switched off by the user", func(f *extFake, fb *fakeBrowser) {
			f.process("chrome", fb.pid)
			f.installedFor("chrome", true, false)
		}, nil, "", ExtDisabled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newExtFake(t)
			fb := newFakeBrowser(f, "chrome", chromiumPage, true)
			tc.setup(f, fb)
			out, err := NewManager(f.sys).ExtLoad(context.Background(), "chrome", fb)
			if tc.kind != 0 {
				problemOf(t, err, tc.kind)
			} else if err != nil || !strings.HasSuffix(out, tc.want) {
				t.Errorf("output = %q, %v\nwant it to end %q", out, err, tc.want)
			}
			var starts [][]string
			for _, c := range f.startCalls() {
				starts = append(starts, c.args)
			}
			if !slices.EqualFunc(starts, tc.starts, slices.Equal) {
				t.Errorf("starts = %q, want %q", starts, tc.starts)
			}
			if len(fb.visited) > 0 || len(fb.closed) > 0 {
				t.Errorf("acted in the browser: visited %q, closed %v", fb.visited, fb.closed)
			}
		})
	}
}

func TestExtLoadRefusesWhatAPolicyBlocks(t *testing.T) {
	one, two := uint32(1), uint32(2)
	zero := uint32(0)
	cases := []struct {
		name   string
		policy ExtPolicy
		why    string
	}{
		{"developer mode off", ExtPolicy{DevModeSettings: &one}, "ExtensionDeveloperModeSettings is 1, which keeps Developer mode off"},
		{"developer tools off", ExtPolicy{DevTools: &two}, "DeveloperToolsAvailability is 2, which keeps Developer mode off"},
		{"every extension blocked", ExtPolicy{Blocklist: []string{"*"}}, "ExtensionInstallBlocklist blocks it"},
		{"winuse blocked", ExtPolicy{Blocklist: []string{bridge.ExtensionID}}, "ExtensionInstallBlocklist blocks it"},
		{"only apps", ExtPolicy{AllowedTypes: []string{"hosted_app"}}, "ExtensionAllowedTypes does not allow extensions"},
		{"developer tools off, developer mode allowed", ExtPolicy{DevTools: &two, DevModeSettings: &zero}, ""},
		{"every extension blocked but winuse", ExtPolicy{Blocklist: []string{"*"}, Allowlist: []string{bridge.ExtensionID}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newExtFake(t)
			fb := newFakeBrowser(f, "edge", idLikePage, true)
			f.process("edge", fb.pid)
			f.sys.ExtPolicy = func(name string) ExtPolicy {
				if name != "edge" {
					t.Errorf("policy read for %q", name)
				}
				return tc.policy
			}
			_, err := NewManager(f.sys).ExtLoad(context.Background(), "edge", fb)
			if tc.why == "" {
				if err != nil {
					t.Fatalf("allowed by policy, got %v", err)
				}
				return
			}
			if p := problemOf(t, err, ExtPolicyBlocked); p.Detail != tc.why {
				t.Errorf("detail = %q, want %q", p.Detail, tc.why)
			}
			if len(f.startCalls()) != 0 {
				t.Errorf("started %+v under a blocking policy", f.startCalls())
			}
		})
	}
}

func TestExtLoadSeesAPolicyOnThePage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(fb *fakeBrowser)
		want  string
	}{
		{"locked switch", func(fb *fakeBrowser) { fb.devLocked = true }, "the Developer mode switch on chrome://extensions is locked"},
		{"no Load unpacked", func(fb *fakeBrowser) { fb.noLoadButton = true }, "Developer mode is on but chrome://extensions shows no Load unpacked button"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newExtFake(t)
			fb := newFakeBrowser(f, "chrome", chromiumPage, true)
			f.process("chrome", fb.pid)
			tc.setup(fb)
			_, err := NewManager(f.sys).ExtLoad(context.Background(), "chrome", fb)
			if p := problemOf(t, err, ExtPolicyBlocked); p.Detail != tc.want {
				t.Errorf("detail = %q, want %q", p.Detail, tc.want)
			}
			if !slices.Equal(fb.closed, []uint64{firstOpened}) {
				t.Errorf("closed %v, want winuse's Window 101", fb.closed)
			}
		})
	}
}

func TestExtLoadNamesTheStepThatFailed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(fb *fakeBrowser)
		want  string
	}{
		{"the page never opens", func(fb *fakeBrowser) { fb.ignoreReturn = true },
			`could not load the winuse extension in Chrome: open the extensions page: no Developer mode control (automation ID devMode) showed after 3 tries; on screen: Window "New Tab - Chrome" with edit "Thanh địa chỉ" ID view_1012`},
		{"no folder picker", func(fb *fakeBrowser) { fb.noPicker = true },
			`could not load the winuse extension in Chrome: choose the extension folder: no folder picker opened within 10s; on screen: Window "New Tab - Chrome" with edit "Thanh địa chỉ" ID view_1012, button "Chế độ dành cho nhà phát triển" ID devMode on, button "Tải tiện ích đã giải nén" ID loadUnpacked`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newExtFake(t)
			fb := newFakeBrowser(f, "chrome", chromiumPage, true)
			f.process("chrome", fb.pid)
			tc.setup(fb)
			_, err := NewManager(f.sys).ExtLoad(context.Background(), "chrome", fb)
			var le *LoadError
			if !errors.As(err, &le) {
				t.Fatalf("err = %v, want a LoadError", err)
			}
			if le.Error() != tc.want {
				t.Errorf("error =\n%s\nwant\n%s", le.Error(), tc.want)
			}
			if next := le.Next(); !strings.HasPrefix(next, "run winuse browser ext install chrome --load once more") || !strings.Contains(next, LoadSteps("chrome", f.sys.ExtensionDir())) {
				t.Errorf("next = %q, want the steps by hand", le.Next())
			}
			if !slices.Equal(fb.closed, []uint64{firstOpened}) {
				t.Errorf("closed %v, want winuse's Window 101", fb.closed)
			}
		})
	}
}
