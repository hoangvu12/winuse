package helper

import (
	"context"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/apps"
	"github.com/hoangvu12/winuse/internal/browser"
	"github.com/hoangvu12/winuse/internal/cdp/cdptest"
	"github.com/hoangvu12/winuse/internal/page"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/uia"
	"github.com/hoangvu12/winuse/internal/win"
	"github.com/hoangvu12/winuse/internal/wstate"
)

type gapDesk struct {
	services Services
	steps    func() []string
	prepare  func(h *sessionHelper)
	hook     func(probe func())
}

type probedProcess struct {
	AppProcess
	probe func()
}

func (p probedProcess) Terminate() error {
	defer p.probe()
	return p.AppProcess.Terminate()
}

type loadingBrowsers struct {
	*fakeBrowsers
	step func(name string)
}

func (l loadingBrowsers) ExtLoad(ctx context.Context, name string, d browser.Desk) (string, error) {
	l.step("open the extensions page")
	for index := range 2 {
		if err := d.Click(ctx, 101, index); err != nil {
			return "", err
		}
	}
	return okOutput, nil
}

type resolvingActor struct {
	*actorSpy
	probe func()
}

func (r *resolvingActor) ResolveElementRef(context.Context, uint64, string) (int, error) {
	r.probe()
	return 2, nil
}

type clickingTrees struct {
	*fakeTrees
	*headlessSpy
	probe func()
}

func (c *clickingTrees) HeadlessClick(ctx context.Context, hwnd uint64, index int) (string, error) {
	defer c.probe()
	return c.headlessSpy.HeadlessClick(ctx, hwnd, index)
}

type bannerProbe struct {
	*overlaySpy
	probe func()
}

func (b bannerProbe) SetAgent(string, color.RGBA) error { b.probe(); return nil }

type gapRun struct {
	probes       int
	writesBefore int
	writes       int
	resp         protocol.Response
	next         protocol.Response
}

func (d gapDesk) run(t *testing.T, cmd string, args any, writes []string, pressAt int, inSession bool) gapRun {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	countWrites := func() int {
		n := 0
		for _, step := range d.steps() {
			if slices.ContainsFunc(writes, func(write string) bool { return strings.HasPrefix(step, write) }) {
				n++
			}
		}
		return n
	}
	var r gapRun
	esc := &countingEsc{}
	var mu sync.Mutex
	probing := false
	setProbing := func(on bool) { mu.Lock(); probing = on; mu.Unlock() }
	probe := func() {
		mu.Lock()
		defer mu.Unlock()
		if !probing {
			return
		}
		r.probes++
		if r.probes == pressAt {
			r.writesBefore = countWrites()
			esc.physicalPress()
		}
	}
	svc := d.services
	svc.Esc = esc
	windows, locked, integrity, foreground := svc.Windows, svc.Locked, svc.Integrity, svc.Foreground
	svc.Windows = func() ([]win.WindowInfo, error) { probe(); return windows() }
	svc.WindowHung = func(uint64) bool { probe(); return false }
	svc.Overlay = bannerProbe{&overlaySpy{share: func(string) {}}, probe}
	if surfaces := svc.Surfaces; surfaces != nil {
		svc.Surfaces = func() ([]win.WindowInfo, error) { probe(); return surfaces() }
	}
	if locked != nil {
		svc.Locked = func() (bool, string) { probe(); return locked() }
	}
	if integrity != nil {
		svc.Integrity = func(w win.WindowInfo) error { probe(); return integrity(w) }
	}
	if foreground != nil {
		svc.Foreground = func() uint64 { probe(); return foreground() }
	}
	svc.WindowIdentity = func(uint64) (win.WindowOwner, bool) { probe(); return notepadOwner, true }
	if activate := svc.Activate; activate != nil {
		svc.Activate = func(hwnd uint64) error { defer probe(); return activate(hwnd) }
	}
	if closeWindow := svc.CloseWindow; closeWindow != nil {
		svc.CloseWindow = func(hwnd uint64) error { defer probe(); return closeWindow(hwnd) }
	}
	if open := svc.OpenProcess; open != nil {
		svc.OpenProcess = func(pid uint32, terminate bool) (AppProcess, error) {
			p, err := open(pid, terminate)
			return probedProcess{p, probe}, err
		}
	}
	if readMenu := svc.ReadMenu; readMenu != nil {
		svc.ReadMenu = func(menu uint64) ([]win.MenuItem, error) { probe(); return readMenu(menu) }
	}
	if editState := svc.EditState; editState != nil {
		svc.EditState = func(edit uint64) (win.EditState, error) { probe(); return editState(edit) }
	}
	if minimized := svc.Minimized; minimized != nil {
		svc.Minimized = func(hwnd uint64) bool { probe(); return minimized(hwnd) }
	}
	if d.hook != nil {
		d.hook(probe)
	}
	h := &sessionHelper{Server: New("0.1.0", time.Hour, 5*time.Second, CommandsWith(svc), discardLogger())}
	if d.prepare != nil {
		d.prepare(h)
	}
	prepared := countWrites()
	session := ""
	if inSession {
		session = h.startSession(t)
	}
	setProbing(true)
	r.resp = h.send(session, cmd, raw)
	setProbing(false)
	r.writes = countWrites() - prepared
	if pressAt > 0 {
		r.writesBefore -= prepared
	}
	r.next = h.send("", cmd, raw)
	return r
}

func pageGap(rig *winRig, write string) gapDesk {
	return gapDesk{
		services: rig.svc,
		steps:    func() []string { return slices.Repeat([]string{write}, len(rig.sent(write))) },
		hook: func(probe func()) {
			rig.browser.Srv.Stall(func(m cdptest.Message) bool {
				if m.Method != write && len(rig.sent(write)) == 0 {
					probe()
				}
				return false
			})
		},
	}
}

func elementGap(rig *pageRig, write string) gapDesk {
	return gapDesk{
		services: rig.svc,
		steps:    rig.sent,
		hook: func(probe func()) {
			rig.srv.Stall(func(m cdptest.Message) bool {
				if !strings.HasPrefix(m.Method, write) && len(rig.sent()) == 0 {
					probe()
				}
				return false
			})
		},
	}
}

func TestEscAfterAPageScrolledIntoViewSaysItMayHaveTakenEffect(t *testing.T) {
	rig := newPageRig(t)
	esc := &countingEsc{}
	rig.svc.Esc = esc
	rig.srv.Handle("DOM.scrollIntoViewIfNeeded", func(*cdptest.Conn, cdptest.Message) (any, error) {
		esc.physicalPress()
		return nil, nil
	})
	_, e := rig.run(t, "scroll", protocol.ScrollArgs{Window: "301", ElementIndex: idx(7), Direction: "into-view"})
	if e == nil || e.Exit != protocol.ExitEsc || !strings.Contains(e.Hint, "may have partly taken effect") {
		t.Errorf("%+v; want the stop to say it may have partly taken effect", e)
	}
}

func TestEscAnywhereBeforeTheActStopsIt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cv.pdf")
	if err := os.WriteFile(file, []byte("pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		cmd    string
		args   any
		writes []string
		desk   func(t *testing.T) gapDesk

		partialOnceSent bool
	}{
		{name: "headed click", cmd: "click", args: headedArgs(clickArgs("101", 2, 1, "left")), writes: []string{"activate", "click"}, desk: func(t *testing.T) gapDesk {
			spy := &actionSpy{point: uia.Point{X: 100, Y: 200}}
			return gapDesk{services: spy.services(), steps: spy.recorded}
		}},
		{name: "headless click", cmd: "click", args: clickArgs("101", 2, 1, "left"), writes: []string{"headless-click"}, desk: func(t *testing.T) gapDesk {
			spy := newHeadlessSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "click tried again after a brief wait", cmd: "click", args: clickArgs("101", 2, 1, "left"), writes: []string{"headless-click"}, desk: func(t *testing.T) gapDesk {
			spy := newBriefSpy(uia.ErrDisabled)
			spy.enabledAt = 1
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "click that first closes the menu left open", cmd: "click", args: clickArgs("202", 1, 1, "left"), writes: []string{"cancel-menu", "headless-click"}, desk: func(t *testing.T) gapDesk {
			spy := newContextMenuSpy([]win.WindowInfo{editMenu, notepadMain, otherApp})
			return gapDesk{services: spy.svc, steps: spy.recorded, prepare: func(h *sessionHelper) {
				raw, _ := json.Marshal(contextMenuArgs("101", 3))
				h.send("", "perform-secondary-action", raw)
			}}
		}},
		{name: "wait for text", cmd: "wait", args: protocol.WaitArgs{Window: "101", For: "text", Value: "Next"}, writes: []string{"read the tree"}, desk: func(t *testing.T) gapDesk {
			desk := newWaitDesk()
			var steps []string
			desk.trees = func(int) *wstate.Tree {
				steps = append(steps, "read the tree")
				return &wstate.Tree{FocusedIndex: -1, Elements: []wstate.Element{{Role: "button", Name: "Next"}}}
			}
			return gapDesk{services: desk.services(), steps: func() []string { return steps }}
		}},
		{name: "clipboard", cmd: "clipboard-set", args: protocol.ClipboardSetArgs{Text: strPtr("hello")}, writes: []string{"set"}, desk: func(t *testing.T) gapDesk {
			clipboard := &fakeClipboard{}
			svc := (&actionSpy{}).services()
			svc.Clipboard = clipboard
			return gapDesk{services: svc, steps: func() []string { return slices.Repeat([]string{"set"}, len(clipboard.set)) },
				hook: func(probe func()) { clipboard.beforeWrite = probe }}
		}},
		{name: "clear the clipboard", cmd: "clipboard-clear", writes: []string{"clear"}, desk: func(t *testing.T) gapDesk {
			clipboard := &fakeClipboard{}
			svc := (&actionSpy{}).services()
			svc.Clipboard = clipboard
			return gapDesk{services: svc, steps: func() []string { return slices.Repeat([]string{"clear"}, clipboard.clears) },
				hook: func(probe func()) { clipboard.beforeWrite = probe }}
		}},
		{name: "navigate", cmd: "navigate", args: protocol.NavigateArgs{Window: "301", URL: "https://news.test/", Wait: "none"}, writes: []string{"Page.navigate"}, desk: func(t *testing.T) gapDesk {
			return pageGap(newWinRig(t), "Page.navigate")
		}},
		{name: "back", cmd: "back", args: protocol.NavigateArgs{Window: "301", Wait: "none"}, writes: []string{"Page.navigateToHistoryEntry"}, desk: func(t *testing.T) gapDesk {
			rig := newWinRig(t)
			rig.entries, rig.cur = []page.HistoryEntry{{ID: 6, URL: "https://docs.test/old"}, {ID: 7, URL: "https://docs.test/"}}, 1
			return pageGap(rig, "Page.navigateToHistoryEntry")
		}},
		{name: "reload", cmd: "reload", args: protocol.NavigateArgs{Window: "301", Wait: "none"}, writes: []string{"Page.reload"}, desk: func(t *testing.T) gapDesk {
			return pageGap(newWinRig(t), "Page.reload")
		}},
		{name: "open a shell surface", cmd: "open-shell", args: protocol.OpenShellArgs{Surface: "notifications", Headed: true}, writes: []string{"Win+n"}, desk: func(t *testing.T) gapDesk {
			desk := openShellDesk(t)
			return gapDesk{services: desk.svc, steps: desk.pressedKeys}
		}},
		{name: "shortcut", cmd: "press-key", args: pressArgs("Control_L+s"), writes: []string{"accelerator"}, desk: func(t *testing.T) gapDesk {
			spy := newAccelSpy(uia.AccelResult{Invoked: true, Name: "Save", Enabled: 1}, nil)
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "posted key", cmd: "press-key", args: protocol.PressKeyArgs{Window: "101", Key: "Return", Post: true}, writes: []string{"post-keys"}, desk: func(t *testing.T) gapDesk {
			spy := newKeyRouteSpy(editTarget(plainEdit))
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "posted click", cmd: "click", args: protocol.ClickArgs{Window: "101", Point: pt(40, 50), Post: true}, writes: []string{"post-click"}, desk: func(t *testing.T) gapDesk {
			spy := newPostSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "text to a Chromium Window", cmd: "type-text", args: protocol.TypeTextArgs{Window: "401", Text: "hello"}, writes: []string{"chromium-text"}, desk: func(t *testing.T) gapDesk {
			spy := newChromeSpy(false)
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "text to a Page", cmd: "type-text", args: protocol.TypeTextArgs{Window: "301", Text: "hello"}, writes: []string{"insertText"}, desk: func(t *testing.T) gapDesk {
			return elementGap(newPageRig(t), "Input.")
		}},
		{name: "scroll in a Page", cmd: "scroll", args: protocol.ScrollArgs{Window: "301", ElementIndex: idx(7), Direction: "down"}, writes: []string{"dispatchMouseEvent"}, desk: func(t *testing.T) gapDesk {
			return elementGap(newPageRig(t), "Input.")
		}},
		{name: "upload to a Page", cmd: "upload", args: protocol.UploadArgs{Window: "301", ElementIndex: idx(7), Files: []string{file}}, writes: []string{"files"}, desk: func(t *testing.T) gapDesk {
			rig := newPageRig(t)
			rig.pageFunctions(func(fn string, _ []json.RawMessage) (any, bool) {
				return map[string]any{"file": true}, strings.Contains(fn, "winuse:file")
			})
			rig.srv.Handle("DOM.setFileInputFiles", func(*cdptest.Conn, cdptest.Message) (any, error) {
				rig.record("files")
				return nil, nil
			})
			return elementGap(rig, "DOM.setFileInputFiles")
		}},
		{name: "tab switch", cmd: "tab-switch", args: protocol.TabArgs{Window: "301", Tab: "e1000000"}, writes: []string{"activated"}, desk: func(t *testing.T) gapDesk {
			ext, conn := extensionBrowser(t)
			return gapDesk{services: newTabRig(t, conn, nil, nil, nil).svc, steps: func() []string { return slices.Repeat([]string{"activated"}, len(ext.Activated())) }}
		}},
		{name: "notification button", cmd: "notification-action", args: protocol.NotificationActionArgs{ID: 1, Button: "beta"}, writes: []string{"headless-click"}, desk: func(t *testing.T) gapDesk {
			desk := newToastDesk(t)
			return gapDesk{services: desk.svc, steps: desk.recorded, prepare: func(h *sessionHelper) { h.send("", "list-notifications", nil) }}
		}},
		{name: "Batch", cmd: "batch", args: protocol.BatchArgs{Window: "101", Steps: []protocol.Step{
			{Kind: "click", Args: json.RawMessage(`{"element_index":2,"headed":true}`)},
			{Kind: "type-text", Args: json.RawMessage(`{"text":"hi","headed":true}`)},
		}}, writes: []string{"activate", "click", "type-text"}, desk: func(t *testing.T) gapDesk {
			spy := newBatchSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "minimize", cmd: "minimize-window", args: windowRef{Window: "101"}, writes: []string{"minimize"}, desk: func(t *testing.T) gapDesk {
			spy := newWindowSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "close an App", cmd: "close-app", args: protocol.CloseAppArgs{App: "Fixture"}, writes: []string{"close 101", "close 102", "close 201"}, desk: func(t *testing.T) gapDesk {
			spy := newCloseAppSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}, partialOnceSent: true},
		{name: "force an App to end", cmd: "close-app", args: protocol.CloseAppArgs{App: "Fixture", Force: true}, writes: []string{"close ", "terminate "}, desk: func(t *testing.T) gapDesk {
			spy := newCloseAppSpy()
			spy.keepRunning = true
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}, partialOnceSent: true},
		{name: "menu command", cmd: "invoke-menu", args: invokeMenuArgs("101", "File", "Recent", "one.txt"), writes: []string{"init-menu-popup", "menu-command"}, desk: func(t *testing.T) gapDesk {
			spy := newMenuSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "text into a classic edit control", cmd: "type-text", args: protocol.TypeTextArgs{Window: "101", Text: "hello"}, writes: []string{"replace-sel"}, desk: func(t *testing.T) gapDesk {
			spy := newKeyRouteSpy(editTarget(plainEdit))
			spy.states = []win.EditState{{SelKnown: true}, {Length: 5}}
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "context menu", cmd: "perform-secondary-action", args: contextMenuArgs("101", 3), writes: []string{"post-context-menu"}, desk: func(t *testing.T) gapDesk {
			spy := newContextMenuSpy([]win.WindowInfo{editMenu, notepadMain, otherApp})
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "restore", cmd: "restore-window", args: protocol.WindowActionArgs{Window: "101"}, writes: []string{"restore"}, desk: func(t *testing.T) gapDesk {
			spy := newWindowSpy()
			spy.minimized = true
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{name: "headed set value", cmd: "set-value", args: protocol.SetValueArgs{Window: "101", Ref: "name:Email", Value: "hello", Headed: true}, writes: []string{"activate", "set-value"}, desk: func(t *testing.T) gapDesk {
			spy := newActorSpy()
			actor := &resolvingActor{actorSpy: spy}
			spy.svc.Actions = actor
			return gapDesk{services: spy.svc, steps: spy.recorded, hook: func(probe func()) { actor.probe = probe }}
		}, partialOnceSent: true},
		{name: "headed zoom", cmd: "zoom", args: protocol.ZoomArgs{Window: "101", Region: protocol.Region{W: 10, H: 10}, Headed: true}, writes: []string{"activate"}, desk: func(t *testing.T) gapDesk {
			spy := newShotSpy(t)
			spy.frame = syntheticFrame(800, 470, 100, 200)
			return gapDesk{services: spy.svc, steps: func() []string { return spy.steps }, prepare: func(h *sessionHelper) {
				raw, _ := json.Marshal(windowRef{Window: "101", Screenshot: true})
				h.send("", "get-window-state", raw)
			}}
		}},
		{name: "load the extension", cmd: "browser-ext-install", args: map[string]any{"browser": "edge", "load": true}, writes: []string{"open the extensions page", "headless-click"}, desk: func(t *testing.T) gapDesk {
			spy := newHeadlessSpy()
			trees := &clickingTrees{fakeTrees: &fakeTrees{}, headlessSpy: spy}
			svc := spy.svc
			svc.Trees, svc.Browser = trees, loadingBrowsers{&fakeBrowsers{}, spy.step}
			return gapDesk{services: svc, steps: spy.recorded, hook: func(probe func()) { trees.probe = probe }}
		}, partialOnceSent: true},
		{name: "launch", cmd: "launch-app", args: protocol.LaunchArgs{App: fakeAppPath}, writes: []string{"start"}, desk: func(t *testing.T) gapDesk {
			spy := newLaunchSpy()
			var steps []string
			svc := spy.services()
			start := svc.StartApp
			svc.StartApp = func(spec apps.Spec, opts win.LaunchOptions) (uint32, error) {
				steps = append(steps, "start")
				pid, err := start(spec, opts)
				spy.windows[0].ID += uint64(len(steps))
				return pid, err
			}
			return gapDesk{services: svc, steps: func() []string { return steps }}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clean := c.desk(t).run(t, c.cmd, c.args, c.writes, 0, false)
			if !clean.resp.OK || clean.writes == 0 || clean.probes == 0 {
				t.Fatalf("without a press: %+v, %d writes, %d probes", clean.resp, clean.writes, clean.probes)
			}
			for _, inSession := range []bool{false, true} {
				stops := 0
				for at := 1; at <= clean.probes; at++ {
					r := c.desk(t).run(t, c.cmd, c.args, c.writes, at, inSession)
					if r.writesBefore == clean.writes {
						continue
					}
					stops++
					if r.writes != r.writesBefore || r.resp.Exit != protocol.ExitEsc {
						t.Errorf("session %v, a press at probe %d of %d: %+v, %d writes after it; want the stop and none", inSession, at, clean.probes, r.resp, r.writes-r.writesBefore)
					}
					if r.writesBefore == 0 && c.cmd != "batch" && r.resp.Delivery != protocol.DeliveryNotDelivered {
						t.Errorf("session %v, a press at probe %d: delivery %q, want %q", inSession, at, r.resp.Delivery, protocol.DeliveryNotDelivered)
					}
					if r.writesBefore > 0 && c.partialOnceSent && !strings.Contains(r.resp.Hint, "may have partly taken effect") {
						t.Errorf("session %v, a press at probe %d, after %d writes: %+v; want the stop to say it may have partly taken effect", inSession, at, r.writesBefore, r.resp)
					}
					if r.next.Exit == protocol.ExitEsc {
						t.Errorf("session %v, a press at probe %d: the next command outside the session was stopped too: %+v", inSession, at, r.next)
					}
				}
				if stops == 0 {
					t.Error("no press landed before the last write")
				}
			}
		})
	}
}
