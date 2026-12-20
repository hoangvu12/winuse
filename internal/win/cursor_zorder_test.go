package win

import (
	"testing"
	"time"
)

// zorder is a faked z-order, top first, with the windows' kinds.
type zorder struct {
	order   []uintptr
	cursors map[uintptr]bool
	topmost map[uintptr]bool
}

func (z zorder) prev(h uintptr) uintptr {
	for i, w := range z.order {
		if w == h && i > 0 {
			return z.order[i-1]
		}
	}
	return 0
}

func (z zorder) insertAfter(anchor uintptr) uintptr {
	return cursorInsertAfter(anchor, z.prev, func(h uintptr) bool { return z.cursors[h] }, func(h uintptr) bool { return z.topmost[h] })
}

func TestCursorInsertAfterPutsTheCursorJustAboveItsWindow(t *testing.T) {
	// Top to bottom: the taskbar (topmost), the user's Window 10, another
	// Agent's cursor window 90 above the target 20, then 30.
	z := zorder{
		order:   []uintptr{1, 10, 90, 20, 30},
		cursors: map[uintptr]bool{90: true},
		topmost: map[uintptr]bool{1: true},
	}
	// Above 20: inserted after the user's 10, passing over the other
	// cursor, so the user's Window still covers it.
	if got := z.insertAfter(20); got != 10 {
		t.Errorf("above window 20: insert after %d, want 10 (the user's Window above it)", got)
	}
	if got := z.insertAfter(30); got != 20 {
		t.Errorf("above window 30: insert after %d, want 20", got)
	}
	// The top non-topmost Window: above it is the topmost taskbar, so the
	// cursor goes to the top of the non-topmost band, never topmost.
	if got := z.insertAfter(10); got != hwndTop {
		t.Errorf("above window 10: insert after %d, want HWND_TOP", got)
	}
	// The very top, and no target at all.
	only := zorder{order: []uintptr{5}}
	if got := only.insertAfter(5); got != hwndTop {
		t.Errorf("above the top window: insert after %d, want HWND_TOP", got)
	}
	if got := z.insertAfter(0); got != hwndTop {
		t.Errorf("no anchor: insert after %d, want HWND_TOP", got)
	}
	// Only cursor windows above: HWND_TOP.
	cursorsOnly := zorder{order: []uintptr{91, 92, 20}, cursors: map[uintptr]bool{91: true, 92: true}}
	if got := cursorsOnly.insertAfter(20); got != hwndTop {
		t.Errorf("only cursors above: insert after %d, want HWND_TOP", got)
	}
}

func TestTravelAboveAndClickAbovePassTheAnchor(t *testing.T) {
	view := &fakeCursorView{}
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()
	go c.TravelAbove(4242, Rect{Right: 100, Bottom: 100}, Rect{Left: 10, Top: 10, Right: 20, Bottom: 20}, "click")
	waitFor(t, "the travel's raise", func() bool {
		var n int
		view.with(func(s *fakeViewState) { n = len(s.anchors) })
		return n >= 1
	})
	c.ClickAbove(777, Rect{Left: 10, Top: 10, Right: 20, Bottom: 20})
	waitFor(t, "the click's raise", func() bool {
		var n int
		view.with(func(s *fakeViewState) { n = len(s.anchors) })
		return n >= 2
	})
	view.with(func(s *fakeViewState) {
		if s.anchors[0] != 4242 || s.anchors[1] != 777 {
			t.Errorf("anchors = %v, want [4242 777]", s.anchors)
		}
	})
}

func TestParseCursorColor(t *testing.T) {
	cases := map[string]bool{"#FF8A3D": true, "ff8a3d": true, " #00aaFF ": true, "": false, "#fff": false, "red": false, "#GG0000": false, "#11223344": false}
	for in, ok := range cases {
		c, got := ParseCursorColor(in)
		if got != ok {
			t.Errorf("ParseCursorColor(%q) ok = %v, want %v", in, got, ok)
		}
		if ok && c.A != 0xFF {
			t.Errorf("ParseCursorColor(%q) = %v, want opaque", in, c)
		}
	}
	if c, _ := ParseCursorColor("#112233"); c.R != 0x11 || c.G != 0x22 || c.B != 0x33 {
		t.Errorf("ParseCursorColor(#112233) = %v", c)
	}
	for _, p := range CursorPalette {
		if p == DefaultCursorColor() {
			t.Errorf("the palette repeats the default Agent's colour %v", p)
		}
	}
}

// TestTheCursorMovesWithItsWindow: the cursor is placed just above the
// Window it acts in, once per Action, and when that Window moves, mid-travel
// or at rest, the cursor moves with it and lands on the moved target.
func TestTheCursorMovesWithItsWindow(t *testing.T) {
	view := &fakeCursorView{}
	view.s.window = Rect{Left: 300, Top: 200, Right: 1300, Bottom: 900}
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()
	tickAt := func(at time.Time) {
		clock.set(at)
		c.postWait(func() { c.ui.tick() }, time.Second)
	}
	move := func(dx, dy int32) {
		view.with(func(s *fakeViewState) {
			s.window.Left, s.window.Right = s.window.Left+dx, s.window.Right+dx
			s.window.Top, s.window.Bottom = s.window.Top+dy, s.window.Bottom+dy
		})
	}
	origin := Rect{Left: 300, Top: 200, Right: 1300, Bottom: 900}
	target := Rect{Left: 1100, Top: 300, Right: 1140, Bottom: 320}
	c.postWait(func() { c.ui.glide(4242, origin, target, "", GlideFull, make(chan struct{})) }, time.Second)
	var dur time.Duration
	c.postWait(func() { dur = c.ui.model.path.dur }, time.Second)

	tickAt(t0.Add(dur / 3))
	move(150, 80)
	tickAt(t0.Add(dur))
	want := fpoint{X: rectCentre(target).X + 150, Y: rectCentre(target).Y + 80}
	if st := view.state(); st.tip != want {
		t.Errorf("the Window moved mid-travel: the cursor landed at %+v, want the moved target %+v", st.tip, want)
	}
	move(-400, 10)
	tickAt(t0.Add(dur + 2*time.Second))
	want = fpoint{X: want.X - 400, Y: want.Y + 10}
	if st := view.state(); !st.cursor || st.tip != want {
		t.Errorf("the Window moved under the resting cursor: it is at %+v, want %+v", st.tip, want)
	}
	c.postWait(func() { c.ui.click(4242, Rect{Left: 850, Top: 390, Right: 890, Bottom: 410}) }, time.Second)
	tickAt(t0.Add(dur + 2*time.Second + 100*time.Millisecond))
	if st := view.state(); st.tip != want || st.round != 1 {
		t.Errorf("the click lands as the dot where the cursor rests on the moved Window: %+v", st)
	}
	if s := view.state(); len(s.anchors) != 2 || s.anchors[0] != 4242 || s.anchors[1] != 4242 {
		t.Errorf("raises = %v, want one just above window 4242 per Action", s.anchors)
	}
}

// TestNothingIsDrawnForAWindowOffTheDesktop: a Window that is minimized,
// hidden or cloaked has nothing on the screen to point at: a travel into
// it returns at once with no cursor, a click shows nothing, and a cursor
// resting on a Window that goes away hides.
func TestNothingIsDrawnForAWindowOffTheDesktop(t *testing.T) {
	view := &fakeCursorView{}
	view.s.window = Rect{Left: 300, Top: 200, Right: 1300, Bottom: 900}
	view.s.away = true
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()
	origin := Rect{Left: 300, Top: 200, Right: 1300, Bottom: 900}
	target := Rect{Left: 1100, Top: 300, Right: 1140, Bottom: 320}

	start := time.Now()
	c.TravelAbove(4242, origin, target, "click")
	if el := time.Since(start); el > 100*time.Millisecond {
		t.Errorf("a travel into a minimized Window waited %v", el)
	}
	c.postWait(func() { c.ui.click(4242, target) }, time.Second)
	if s := view.state(); s.cursor || s.effects || len(s.anchors) != 0 {
		t.Errorf("a minimized Window's Actions drew %+v", s)
	}

	view.with(func(s *fakeViewState) { s.away = false })
	c.postWait(func() { c.ui.glide(4242, origin, target, "", GlideFull, make(chan struct{})) }, time.Second)
	clock.set(t0.Add(testPace.most + time.Second))
	c.postWait(func() { c.ui.tick() }, time.Second)
	if !view.state().cursor {
		t.Fatal("the cursor rests on its Window")
	}
	view.with(func(s *fakeViewState) { s.away = true })
	clock.set(t0.Add(testPace.most + 2*time.Second))
	c.postWait(func() { c.ui.tick() }, time.Second)
	if s := view.state(); s.cursor || s.effects {
		t.Errorf("the Window was minimized under the cursor: it still shows %+v", s)
	}
}
