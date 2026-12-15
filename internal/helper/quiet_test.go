package helper

import (
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/win"
)

func TestPromptReadWaitsOnlyOnceForItsAgentsWindow(t *testing.T) {
	spy := newHeadlessSpy()
	before, after := observeFixture(t)
	trees := &observeTrees{next: before}
	spy.svc.Trees = trees
	now := time.Unix(1, 0)
	spy.svc.Now = func() time.Time { return now }
	spy.svc.Sleep = func(d time.Duration) { now = now.Add(d); trees.next = after }
	changed := quietApp
	changed.Changed = now.Add(200 * time.Millisecond)
	spy.svc.WatchApp = func(win.WindowInfo) (AppWatch, error) {
		return &fakeWatch{samples: []win.AppSample{quietApp, changed}}, nil
	}
	cmds := CommandsWith(spy.svc)
	if _, e := runAs(t, cmds, "a", "click", clickArgs("101", 2, 1, "left")); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		agent, window string
		want          time.Duration
	}{{"b", "101", 0}, {"a", "202", 0}, {"a", "101", 500 * time.Millisecond}, {"a", "101", 0}} {
		start := now
		out, e := runAs(t, cmds, tc.agent, "get-window-state", protocol.GetWindowArgs{Window: tc.window})
		if e != nil || now.Sub(start) != tc.want || tc.want > 0 && (!strings.Contains(out, "Notify me on") || !strings.Contains(out, "Window quiet after 0.5 s")) {
			t.Fatalf("%+v after %v: %s %v", tc, now.Sub(start), out, e)
		}
	}
}

func TestObserveReportsQuietCapAndActionTiming(t *testing.T) {
	spy := newHeadlessSpy()
	spy.svc.Trees = &observeTrees{next: cannedTree()}
	now := time.Unix(1, 0)
	spy.svc.Now = func() time.Time { return now }
	spy.svc.Sleep = func(d time.Duration) { now = now.Add(d) }
	spy.svc.WatchApp = func(win.WindowInfo) (AppWatch, error) { return &fakeWatch{samples: []win.AppSample{{OK: true}}}, nil }
	srv := New("v1", time.Minute, protocol.RequestTimeout, CommandsWith(spy.svc), nil)
	req := &protocol.Request{V: protocol.Version, Ver: "v1", Cmd: "click", Args: mustJSON(t, clickArgs("101", 2, 1, "left"))}
	if got := srv.handle(req); !got.OK || got.Settle == nil || !strings.Contains(got.Out, "next read checks for quiet") {
		t.Fatalf("%+v", got)
	}
	req.Observe = &protocol.Observe{Mode: "full"}
	got := srv.handle(req)
	if !got.OK || got.Settle == nil || got.Settle.AfterMS != 1500 || got.Settle.Status != "still changing" || !strings.Contains(got.Out, "Window still changing after 1.5 s") {
		t.Fatalf("%+v", got)
	}
}
