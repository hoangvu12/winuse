package helper

import (
	"encoding/json"
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/apps"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/uia"
	"github.com/hoangvu12/winuse/internal/win"
	"github.com/hoangvu12/winuse/internal/wstate"
)

type gapDesk struct {
	services Services
	steps    func() []string
	prepare  func(h *sessionHelper)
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
	probing := false
	probe := func() {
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
	h := &sessionHelper{Server: New("0.1.0", time.Hour, 5*time.Second, CommandsWith(svc), discardLogger())}
	if d.prepare != nil {
		d.prepare(h)
	}
	prepared := countWrites()
	session := ""
	if inSession {
		session = h.startSession(t)
	}
	probing = true
	r.resp = h.send(session, cmd, raw)
	probing = false
	r.writes = countWrites() - prepared
	if pressAt > 0 {
		r.writesBefore -= prepared
	}
	r.next = h.send("", cmd, raw)
	return r
}

func TestEscAnywhereBeforeTheActStopsIt(t *testing.T) {
	cases := []struct {
		name   string
		cmd    string
		args   any
		writes []string
		desk   func(t *testing.T) gapDesk
	}{
		{"headed click", "click", headedArgs(clickArgs("101", 2, 1, "left")), []string{"activate", "click"}, func(t *testing.T) gapDesk {
			spy := &actionSpy{point: uia.Point{X: 100, Y: 200}}
			return gapDesk{services: spy.services(), steps: spy.recorded}
		}},
		{"headless click", "click", clickArgs("101", 2, 1, "left"), []string{"headless-click"}, func(t *testing.T) gapDesk {
			spy := newHeadlessSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"click tried again after a brief wait", "click", clickArgs("101", 2, 1, "left"), []string{"headless-click"}, func(t *testing.T) gapDesk {
			spy := newBriefSpy(uia.ErrDisabled)
			spy.enabledAt = 1
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"click that first closes the menu left open", "click", clickArgs("202", 1, 1, "left"), []string{"cancel-menu", "headless-click"}, func(t *testing.T) gapDesk {
			spy := newContextMenuSpy([]win.WindowInfo{editMenu, notepadMain, otherApp})
			return gapDesk{services: spy.svc, steps: spy.recorded, prepare: func(h *sessionHelper) {
				raw, _ := json.Marshal(contextMenuArgs("101", 3))
				h.send("", "perform-secondary-action", raw)
			}}
		}},
		{"wait for text", "wait", protocol.WaitArgs{Window: "101", For: "text", Value: "Next"}, []string{"read the tree"}, func(t *testing.T) gapDesk {
			desk := newWaitDesk()
			var steps []string
			desk.trees = func(int) *wstate.Tree {
				steps = append(steps, "read the tree")
				return &wstate.Tree{FocusedIndex: -1, Elements: []wstate.Element{{Role: "button", Name: "Next"}}}
			}
			return gapDesk{services: desk.services(), steps: func() []string { return steps }}
		}},
		{"clipboard", "clipboard-set", protocol.ClipboardSetArgs{Text: strPtr("hello")}, []string{"set"}, func(t *testing.T) gapDesk {
			clipboard := &fakeClipboard{}
			svc := (&actionSpy{}).services()
			svc.Clipboard = clipboard
			return gapDesk{services: svc, steps: func() []string { return slices.Repeat([]string{"set"}, len(clipboard.set)) }}
		}},
		{"navigate", "navigate", protocol.NavigateArgs{Window: "301", URL: "https://news.test/"}, []string{"navigate"}, func(t *testing.T) gapDesk {
			rig := newWinRig(t)
			return gapDesk{services: rig.svc, steps: func() []string { return slices.Repeat([]string{"navigate"}, len(rig.sent("Page.navigate"))) }}
		}},
		{"open a shell surface", "open-shell", protocol.OpenShellArgs{Surface: "notifications", Headed: true}, []string{"Win+n"}, func(t *testing.T) gapDesk {
			desk := openShellDesk(t)
			return gapDesk{services: desk.svc, steps: desk.pressedKeys}
		}},
		{"shortcut", "press-key", pressArgs("Control_L+s"), []string{"accelerator"}, func(t *testing.T) gapDesk {
			spy := newAccelSpy(uia.AccelResult{Invoked: true, Name: "Save", Enabled: 1}, nil)
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"posted key", "press-key", protocol.PressKeyArgs{Window: "101", Key: "Return", Post: true}, []string{"post-keys"}, func(t *testing.T) gapDesk {
			spy := newKeyRouteSpy(editTarget(plainEdit))
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"posted click", "click", protocol.ClickArgs{Window: "101", Point: pt(40, 50), Post: true}, []string{"post-click"}, func(t *testing.T) gapDesk {
			spy := newPostSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"text to a Chromium Window", "type-text", protocol.TypeTextArgs{Window: "401", Text: "hello"}, []string{"chromium-text"}, func(t *testing.T) gapDesk {
			spy := newChromeSpy(false)
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"text to a Page", "type-text", protocol.TypeTextArgs{Window: "301", Text: "hello"}, []string{"insertText"}, func(t *testing.T) gapDesk {
			rig := newPageRig(t)
			return gapDesk{services: rig.svc, steps: rig.sent}
		}},
		{"scroll in a Page", "scroll", protocol.ScrollArgs{Window: "301", ElementIndex: idx(7), Direction: "down"}, []string{"dispatchMouseEvent"}, func(t *testing.T) gapDesk {
			rig := newPageRig(t)
			return gapDesk{services: rig.svc, steps: rig.sent}
		}},
		{"tab switch", "tab-switch", protocol.TabArgs{Window: "301", Tab: "e1000000"}, []string{"activated"}, func(t *testing.T) gapDesk {
			ext, conn := extensionBrowser(t)
			return gapDesk{services: newTabRig(t, conn, nil, nil, nil).svc, steps: func() []string { return slices.Repeat([]string{"activated"}, len(ext.Activated())) }}
		}},
		{"notification button", "notification-action", protocol.NotificationActionArgs{ID: 1, Button: "beta"}, []string{"headless-click"}, func(t *testing.T) gapDesk {
			desk := newToastDesk(t)
			return gapDesk{services: desk.svc, steps: desk.recorded, prepare: func(h *sessionHelper) { h.send("", "list-notifications", nil) }}
		}},
		{"Batch", "batch", protocol.BatchArgs{Window: "101", Steps: []protocol.Step{
			{Kind: "click", Args: json.RawMessage(`{"element_index":2,"headed":true}`)},
			{Kind: "type-text", Args: json.RawMessage(`{"text":"hi","headed":true}`)},
		}}, []string{"activate", "click", "type-text"}, func(t *testing.T) gapDesk {
			spy := newBatchSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"minimize", "minimize-window", windowRef{Window: "101"}, []string{"minimize"}, func(t *testing.T) gapDesk {
			spy := newWindowSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"close an App", "close-app", protocol.CloseAppArgs{App: "Fixture"}, []string{"close 101", "close 102", "close 201"}, func(t *testing.T) gapDesk {
			spy := newCloseAppSpy()
			return gapDesk{services: spy.svc, steps: spy.recorded}
		}},
		{"launch", "launch-app", protocol.LaunchArgs{App: fakeAppPath}, []string{"start"}, func(t *testing.T) gapDesk {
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
