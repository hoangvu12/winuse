package helper

import (
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/agent"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/uia"
)

func hoverThenDone(t *testing.T, between func(d *politeDesk), who string) (string, *politeDesk) {
	t.Helper()
	s := newPointerSpy(t)
	s.points = map[int]uia.Point{2: {X: 50, Y: 60}}
	s.svc.Actions = s
	d := newPoliteDesk()
	d.wire(&s.svc)
	s.svc.Hover = func(target uint64, x, y int32) error { d.cx, d.cy = x, y; return nil }
	cmds := CommandsWith(s.svc)
	if out, e := runAs(t, cmds, "a", "hover", protocol.HoverArgs{Window: "101", ElementIndex: idx(2), Headed: true}); e != nil {
		t.Fatalf("hover: %q, %+v", out, e)
	}
	between(d)
	out, e := runAs(t, cmds, who, DoneCommand, nil)
	if e != nil {
		t.Fatalf("done: %+v", e)
	}
	return out, d
}

func TestDonePutsThePointerBackAfterAHover(t *testing.T) {
	out, d := hoverThenDone(t, func(*politeDesk) {}, "a")
	if out != "done: put the pointer back at 5,5\n" || d.cx != 5 || d.cy != 5 {
		t.Fatalf("done: %q, cursor (%d, %d); want it back at (5, 5)", out, d.cx, d.cy)
	}
}

func TestDoneLeavesAPointerTheUserMoved(t *testing.T) {
	out, d := hoverThenDone(t, func(d *politeDesk) { d.cx, d.cy = 300, 300 }, "a")
	if out != "done: left the pointer where the user moved it\n" || d.cx != 300 || d.cy != 300 {
		t.Fatalf("done: %q, cursor (%d, %d); want it left at (300, 300)", out, d.cx, d.cy)
	}
}

func TestDoneOnlyUndoesItsOwnAgentsHover(t *testing.T) {
	out, d := hoverThenDone(t, func(*politeDesk) {}, "b")
	if out != "done: nothing to clean up\n" || d.cx != 50 || d.cy != 60 {
		t.Fatalf("agent b's done: %q, cursor (%d, %d); want agent a's hover left alone", out, d.cx, d.cy)
	}
}

func TestDoneReleasesHeldKeys(t *testing.T) {
	spy, d := politeSpy()
	spy.svc.ReleaseHeld = func() (int, error) { d.releases++; return 2, nil }
	out, e := runAs(t, CommandsWith(spy.svc), "a", DoneCommand, nil)
	if e != nil || out != "done: released 2 held keys and buttons\n" {
		t.Fatalf("done: %q, %+v", out, e)
	}
}

func TestIdleAgentIsCleanedUpLikeDone(t *testing.T) {
	s := newPointerSpy(t)
	s.points = map[int]uia.Point{2: {X: 50, Y: 60}}
	s.svc.Actions = s
	s.svc.Shots.Idle = 20 * time.Millisecond
	d := newPoliteDesk()
	d.wire(&s.svc)
	s.svc.Hover = func(target uint64, x, y int32) error { d.cx, d.cy = x, y; return nil }
	put := make(chan [2]int32, 1)
	s.svc.PutCursor = func(x, y int32) error { put <- [2]int32{x, y}; return nil }
	if _, e := runAs(t, CommandsWith(s.svc), "a", "hover", protocol.HoverArgs{Window: "101", ElementIndex: idx(2), Headed: true}); e != nil {
		t.Fatalf("hover: %+v", e)
	}
	select {
	case p := <-put:
		if p != [2]int32{5, 5} {
			t.Fatalf("the idle cleanup put the pointer at %v, want (5, 5)", p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the idle Agent's pointer was never put back")
	}
}

func TestDoneClosesOnlyItsOwnAgentsCursor(t *testing.T) {
	spy, _ := politeSpy()
	f := newFakeCursorSet(time.Minute)
	spy.svc.Cursor = f.cursorSet
	f.cursorFor(agent.Identity{ID: "a", Label: "a"}, 1)
	f.cursorFor(agent.Identity{ID: "b", Label: "b"}, 1)
	if _, e := runAs(t, CommandsWith(spy.svc), "a", DoneCommand, nil); e != nil {
		t.Fatalf("done: %+v", e)
	}
	if !f.made[0].closed || f.made[1].closed {
		t.Fatalf("after a's done: a closed %v, b closed %v; want only a's cursor closed", f.made[0].closed, f.made[1].closed)
	}
}
