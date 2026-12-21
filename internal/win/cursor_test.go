package win

import (
	"errors"
	"image/color"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- Motion ---

func TestMinimumJerkEndpointsAndMonotonic(t *testing.T) {
	if minimumJerk(0) != 0 || minimumJerk(1) != 1 {
		t.Fatalf("minimumJerk endpoints = %v, %v; want exactly 0, 1", minimumJerk(0), minimumJerk(1))
	}
	if minimumJerk(-1) != 0 || minimumJerk(2) != 1 {
		t.Error("minimumJerk must clamp outside [0, 1]")
	}
	if got := minimumJerk(0.5); math.Abs(got-0.5) > 1e-12 {
		t.Errorf("minimumJerk(0.5) = %v, want 0.5 (symmetric ease-in-out)", got)
	}
	prev := 0.0
	for i := 1; i <= 1000; i++ {
		v := minimumJerk(float64(i) / 1000)
		if v < prev {
			t.Fatalf("minimumJerk decreases at t=%v", float64(i)/1000)
		}
		prev = v
	}
	// Ease in and out: slow at both ends compared with the middle.
	if minimumJerk(0.1) > 0.05 || 1-minimumJerk(0.9) > 0.05 {
		t.Error("minimumJerk should start and end slowly")
	}
}

const deg = math.Pi / 180

var testPace = cursorPaces[cursorPaceDefault]

func shownAt(r Rect) cursorModel {
	m := cursorModel{idle: time.Hour}
	m.startClick(t0.Add(-time.Second), r, 1, true)
	m.appear = t0.Add(-time.Hour)
	return m
}

func TestCursorPathEndpointsAreExact(t *testing.T) {
	for _, tc := range []struct {
		from, to fpoint
		reduced  bool
		drag     bool
	}{
		{fpoint{X: 113.5, Y: 907.25}, fpoint{X: 1801, Y: 64}, false, false},
		{fpoint{X: 113.5, Y: 907.25}, fpoint{X: 1801, Y: 64}, true, false},
		{fpoint{X: 113.5, Y: 907.25}, fpoint{X: 1801, Y: 64}, false, true},
		{fpoint{X: 500, Y: 500}, fpoint{X: 560, Y: 540}, false, false},
	} {
		p := newCursorPath(tc.from, tc.to, 1, tc.reduced, tc.drag, GlideFull, testPace)
		for _, at := range []struct {
			t    float64
			want fpoint
		}{{0, tc.from}, {-0.5, tc.from}, {1, tc.to}, {1.5, tc.to}} {
			if got := p.at(at.t); got != at.want {
				t.Errorf("%+v→%+v: at(%v) = %+v, want exactly %+v", tc.from, tc.to, at.t, got, at.want)
			}
		}
		if p.progress(0) != 0 || p.progress(p.dur) != 1 || p.progress(2*p.dur) != 1 || p.progress(-time.Second) != 0 {
			t.Error("progress must map [0, dur] onto [0, 1] and clamp outside")
		}
		if p.arrive > p.dur || p.at(p.progress(p.arrive)).dist(tc.to) > cursorArrivalSlack {
			t.Errorf("%+v→%+v: the arrival %v (of %v) is not within a pixel of the target", tc.from, tc.to, p.arrive, p.dur)
		}
	}
}

func TestTheHopRunsStraightWithoutOvershoot(t *testing.T) {
	from, to := fpoint{X: 200, Y: 800}, fpoint{X: 1400, Y: 200}
	p := newCursorPath(from, to, 1, false, false, GlideFull, testPace)
	d := from.dist(to)
	along := func(pt fpoint) float64 {
		return ((pt.X-from.X)*(to.X-from.X) + (pt.Y-from.Y)*(to.Y-from.Y)) / d
	}
	prev := 0.0
	for el := time.Duration(0); el <= p.dur; el += time.Millisecond / 4 {
		pt := p.at(p.progress(el))
		if off := math.Abs((pt.X-from.X)*(to.Y-from.Y)-(pt.Y-from.Y)*(to.X-from.X)) / d; off > 1e-6 {
			t.Fatalf("at %v the tip is %.3f px off the straight line", el, off)
		}
		a := along(pt)
		if a < prev-1e-9 || a > d+1e-9 {
			t.Fatalf("at %v the tip is %.2f px along, after %.2f: it must only go forward and stop at %.0f", el, a, prev, d)
		}
		prev = a
	}
	third := func(i int) float64 {
		return along(p.at(float64(i+1)/3)) - along(p.at(float64(i)/3))
	}
	if third(1) < 0.6*d || math.Abs(third(0)-third(2)) > 1e-6 {
		t.Errorf("the thirds cover %.0f / %.0f / %.0f px of %.0f, want even ends and most in the middle", third(0), third(1), third(2), d)
	}
}

func TestTravelTimeFollowsThePace(t *testing.T) {
	fixed, fastest, slow := cursorPaces["default"], cursorPaces["fastest"], cursorPaces["deliberate"]
	for d := 2.0; d < 1e5; d *= 1.3 {
		if got := travelTime(d, 1, fixed); got != fixed.at600 {
			t.Fatalf("default: %v px takes %v, want %v", d, got, fixed.at600)
		}
		if got := travelTime(d, 1, fastest); got != fastest.at600 || got >= fixed.at600 {
			t.Fatalf("fastest: %v px takes %v, want %v, under the default", d, got, fastest.at600)
		}
	}
	prev := time.Duration(0)
	for d := 2.0; d < 1e5; d *= 1.3 {
		got := travelTime(d, 1, slow)
		if got < prev || got < slow.least || got > slow.most || got <= fixed.at600 {
			t.Fatalf("deliberate: %v px takes %v: must grow within [%v, %v], slower than the default", d, got, slow.least, slow.most)
		}
		prev = got
	}
	if got := travelTime(600, 1, slow); got != slow.at600 {
		t.Errorf("deliberate: 600 px takes %v, want %v", got, slow.at600)
	}
	if a, b := travelTime(300, 1, slow), travelTime(600, 1, slow); float64(b) >= 1.6*float64(a) {
		t.Errorf("deliberate: twice as far takes %v against %v, want relatively quicker", b, a)
	}
	if got := travelTime(450, 1, slow); float64(got) < 0.8*float64(slow.at600) {
		t.Errorf("deliberate: three quarters of 600 px takes %v, want over four fifths of %v as the log of the distance gives", got, slow.at600)
	}
	if travelTime(1200, 2, slow) != travelTime(600, 1, slow) {
		t.Error("deliberate: 1200 px at 200 % and 600 px at 100 % take different times")
	}
	if travelTime(1, 1, testPace) != 0 {
		t.Error("a hop under two pixels has nothing to animate")
	}
	r := newCursorPath(fpoint{}, fpoint{X: 1000, Y: 500}, 1, true, false, GlideFull, testPace)
	if r.dur != cursorReducedTravel {
		t.Errorf("with animations off a hop takes %v, want %v", r.dur, cursorReducedTravel)
	}
	for i := 0; i <= 100; i++ {
		pt := r.at(float64(i) / 100)
		if s := minimumJerk(float64(i) / 100); math.Abs(pt.X-1000*s) > 1e-9 || math.Abs(pt.Y-500*s) > 1e-9 {
			t.Fatalf("a reduced hop is plain: %+v at %d %%", pt, i)
		}
	}
}

func TestABatchGlideIsTheFullOneInHalfTheTime(t *testing.T) {
	slow := cursorPaces["deliberate"]
	for d := 2.0; d < 1e5; d *= 1.3 {
		full := travelTime(d, 1, slow)
		if got := glideTime(full, GlideFull); got != full {
			t.Fatalf("GlideFull at %v px takes %v, want the full %v", d, got, full)
		}
		if got, want := glideTime(full, GlideBatch), max(full/2, min(cursorBatchGlideFloor, full)); got != want {
			t.Fatalf("GlideBatch at %v px takes %v, want %v", d, got, want)
		}
	}
	if got := glideTime(0, GlideBatch); got != 0 {
		t.Errorf("nothing to glide takes %v in a Batch", got)
	}
	from, to := fpoint{X: 200, Y: 700}, fpoint{X: 1400, Y: 300}
	full := newCursorPath(from, to, 1, false, false, GlideFull, slow)
	fast := newCursorPath(from, to, 1, false, false, GlideBatch, slow)
	if fast.dur != glideTime(full.dur, GlideBatch) || fast.dur >= full.dur {
		t.Fatalf("the Batch glide takes %v, the full one %v", fast.dur, full.dur)
	}
	for i := 0; i <= 100; i++ {
		if a, b := full.at(float64(i)/100), fast.at(float64(i)/100); a.dist(b) > 1e-9 {
			t.Fatalf("at %d %% the full glide is at %+v, the Batch glide at %+v", i, a, b)
		}
	}
}

// TestGlideAsReleasesAtTheShorterArrival: the controller plays a
// GlideBatch with its own duration, releases the waiter at its arrival, and
// bounds the wait by twice the Batch glide.
func TestGlideAsReleasesAtTheShorterArrival(t *testing.T) {
	defer func(p cursorPace) { presence.pace = p }(presence.pace)
	presence.pace = cursorPaces["deliberate"]
	view := &fakeCursorView{}
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()
	origin := Rect{Right: 1920, Bottom: 1040}
	target := Rect{Left: 1700, Top: 50, Right: 1800, Bottom: 90}
	full, fast := c.travelBound(origin, target, GlideFull), c.travelBound(origin, target, GlideBatch)
	if fast >= full || fast <= 0 {
		t.Errorf("the Batch glide's bound is %v, the full one's %v", fast, full)
	}
	done := make(chan struct{})
	c.postWait(func() { c.ui.glide(0, origin, target, "", GlideBatch, done) }, time.Second)
	var p cursorPath
	c.postWait(func() { p = c.ui.model.path }, time.Second)
	if want := newCursorPath(rectCentre(origin), rectCentre(target), 1, false, false, GlideBatch, presence.pace).dur; p.dur != want {
		t.Fatalf("the controller glides %v, want the Batch glide's %v", p.dur, want)
	}
	clock.set(t0.Add(p.arrive - time.Millisecond))
	c.postWait(func() { c.ui.tick() }, time.Second)
	select {
	case <-done:
		t.Fatal("released before the arrival")
	default:
	}
	clock.set(t0.Add(p.arrive))
	c.postWait(func() { c.ui.tick() }, time.Second)
	select {
	case <-done:
	default:
		t.Errorf("not released at the Batch glide's arrival %v", p.arrive)
	}
}

func TestAHopStretchesIntoANeedleAndLandsAsADot(t *testing.T) {
	for _, scale := range []float64{1, 2} {
		from, to := fpoint{X: 100 * scale, Y: 900 * scale}, fpoint{X: 700 * scale, Y: 100 * scale}
		m := shownAt(Rect{Left: int32(from.X), Top: int32(from.Y), Right: int32(from.X), Bottom: int32(from.Y)})
		m.startGlide(t0, Rect{}, Rect{Left: int32(to.X), Top: int32(to.Y), Right: int32(to.X), Bottom: int32(to.Y)}, scale, false, GlideFull)
		dur := m.path.dur
		if f := m.advance(t0.Add(time.Millisecond)); f.Needle > 0.1 || f.Round > 0 || f.Size >= 1 {
			t.Errorf("scale %v: 1 ms in it is the arrow, a little smaller: %+v", scale, f)
		}
		mid := m.advance(t0.Add(dur / 2))
		heading := fpoint{X: 0.6, Y: -0.8}
		if mid.Needle != 1 || mid.Heading.dist(heading) > 1e-9 {
			t.Errorf("scale %v: mid-hop it is the needle along the hop: %+v", scale, mid)
		}
		if l := mid.NeedleLen / scale; l > cursorNeedleMax || l < min(6.5*cursorNeedleRest, cursorNeedleMax) {
			t.Errorf("scale %v: the needle is %.1f px long, want 6.5–8 times the arrow within %v", scale, l, cursorNeedleMax)
		}
		if w := mid.NeedleWidth / scale / cursorNeedleRest; w < 0.4 || w > 0.55 {
			t.Errorf("scale %v: the needle is %.2f of the arrow wide, want about half", scale, w)
		}
		for el := time.Duration(0); el < dur; el += time.Millisecond {
			f := m.advance(t0.Add(el))
			if come := f.Tip.dist(from) + cursorNeedleRest/2*scale; f.NeedleLen > come+1e-9 {
				t.Fatalf("scale %v, %v in: the needle is %.1f px long, behind the start (%.1f come)", scale, el, f.NeedleLen, come)
			}
		}
		if f := m.advance(t0.Add(dur)); f.Needle != 0 || f.Round != 1 || f.Tip != to {
			t.Errorf("scale %v: it comes down as the dot on the target: %+v", scale, f)
		}
		if f := m.advance(t0.Add(dur + 100*time.Millisecond)); f.Round != 1 {
			t.Errorf("scale %v: the dot holds at least 100 ms: %+v", scale, f)
		}
		most := 0.0
		for el := dur + 100*time.Millisecond; el < dur+900*time.Millisecond; el += time.Millisecond {
			most = math.Max(most, m.advance(t0.Add(el)).Size)
		}
		if most < 1.08 || most > 1.16 {
			t.Errorf("scale %v: the arrow springs back to %.3f of its size, want about 12 %% past it", scale, most)
		}
		end := t0.Add(dur + 900*time.Millisecond)
		if f := m.advance(end); f.Size != 1 || f.Round != 0 || m.animating(end) {
			t.Errorf("scale %v: after the landing the arrow rests whole: %+v", scale, f)
		}
	}
	short := shownAt(Rect{Left: 500, Top: 500, Right: 500, Bottom: 500})
	short.startGlide(t0, Rect{}, Rect{Left: 530, Top: 520, Right: 530, Bottom: 520}, 1, false, GlideFull)
	for el := time.Duration(0); el < short.path.dur; el += time.Millisecond {
		if f := short.advance(t0.Add(el)); f.NeedleLen > f.Tip.dist(fpoint{X: 500, Y: 500})+cursorNeedleRest/2+1e-9 {
			t.Fatalf("a short hop's needle is %.1f px long at %v", f.NeedleLen, el)
		}
	}
	plain := shownAt(Rect{Left: 100, Top: 900, Right: 100, Bottom: 900})
	plain.startGlide(t0, Rect{}, Rect{Left: 1590, Top: 190, Right: 1610, Bottom: 210}, 1, true, GlideFull)
	for el := time.Duration(0); el <= plain.path.dur+time.Second; el += time.Millisecond {
		if f := plain.advance(t0.Add(el)); f.Needle != 0 || f.Round != 0 || f.Size != 1 {
			t.Fatalf("with animations off, at %v the cursor changes shape: %+v", el, f)
		}
	}
}

func TestADragIsTheDotTheWholeWay(t *testing.T) {
	m := shownAt(Rect{Left: 100, Top: 500, Right: 100, Bottom: 500})
	m.startDrag(t0, Rect{Left: 900, Top: 500, Right: 900, Bottom: 500}, 1, false)
	dur := m.path.dur
	if f := m.advance(t0.Add(time.Millisecond)); f.Round != 1 {
		t.Errorf("the drag starts as the dot: %+v", f)
	}
	if f := m.advance(t0.Add(dur / 2)); f.Round != 1 || f.Needle != 1 || f.Heading != (fpoint{X: 1}) {
		t.Errorf("mid-drag the dot is a needle along the drag: %+v", f)
	}
	if f := m.advance(t0.Add(dur + cursorLandHold/2)); f.Round != 1 || f.Needle != 0 || f.Tip != (fpoint{X: 900, Y: 500}) {
		t.Errorf("at the drop the dot holds on the target: %+v", f)
	}
	if f := m.advance(t0.Add(dur + cursorLandHold + cursorRegrow)); f.Round != 0 || f.Size != 1 {
		t.Errorf("after the drop the arrow is back: %+v", f)
	}
	r := shownAt(Rect{Left: 100, Top: 500, Right: 100, Bottom: 500})
	r.startDrag(t0, Rect{Left: 1500, Top: 500, Right: 1500, Bottom: 500}, 1, true)
	if f := r.advance(t0.Add(r.path.dur / 2)); f.Needle != 0 || f.Round != 0 {
		t.Errorf("with animations off a drag is a plain move: %+v", f)
	}
}

func TestAClickSendsARingOut(t *testing.T) {
	at := Rect{Left: 400, Top: 300, Right: 440, Bottom: 320}
	for _, scale := range []float64{1, 1.5} {
		m := shownAt(at)
		m.scale = scale
		m.startClick(t0, at, scale, false)
		if f := m.advance(t0.Add(time.Millisecond)); f.Round != 1 {
			t.Errorf("scale %v: the click is the dot: %+v", scale, f)
		}
		prevR, prevOp := 0.0, 2.0
		for el := time.Millisecond; el < cursorRingSpan; el += 10 * time.Millisecond {
			f := m.advance(t0.Add(el))
			if !f.Ring || f.RingAt != rectCentre(at) || f.RingRadius <= prevR || f.RingOp >= prevOp {
				t.Fatalf("scale %v, %v in: the ring %+v must grow and fade at the click", scale, el, f)
			}
			prevR, prevOp = f.RingRadius, f.RingOp
		}
		if prevR > cursorRingTo*scale || prevR < 0.9*cursorRingTo*scale {
			t.Errorf("scale %v: the ring ends at %.1f px, want about %v", scale, prevR, cursorRingTo*scale)
		}
		if f := m.advance(t0.Add(cursorRingSpan)); f.Ring {
			t.Errorf("scale %v: the ring is gone after %v", scale, cursorRingSpan)
		}
	}
	r := shownAt(at)
	r.startClick(t0, at, 1, true)
	first := r.advance(t0.Add(8 * time.Millisecond))
	later := r.advance(t0.Add(cursorRingStillSpan - 8*time.Millisecond))
	if !first.Ring || first.RingRadius != later.RingRadius || first.RingOp != later.RingOp || first.Burst || first.Press != 0 || first.Size != 1 || first.Round != 0 {
		t.Errorf("with animations off a click shows a still ring around the arrow and nothing moves: %+v then %+v", first, later)
	}
	if f := r.advance(t0.Add(cursorRingStillSpan)); f.Ring {
		t.Errorf("with animations off the still ring is gone after %v: %+v", cursorRingStillSpan, f)
	}
}

func TestAClickPressesTheDotAndFlicksABurstOut(t *testing.T) {
	at := Rect{Left: 400, Top: 300, Right: 440, Bottom: 320}
	const scale = 1.5
	m := shownAt(at)
	m.scale = scale
	m.startClick(t0, at, scale, false)
	deepest, prevIn := 0.0, 0.0
	for el := time.Millisecond; el < cursorRingSpan; el += cursorFrameInterval {
		f := m.advance(t0.Add(el))
		deepest = math.Max(deepest, f.Press)
		if f.Press > 0.05 && f.Round != 1 {
			t.Fatalf("%v in: the press shows on the dot, not the arrow: %+v", el, f)
		}
		if f.Burst != (el < cursorBurstSpan) {
			t.Fatalf("%v in: the burst lasts %v: %+v", el, cursorBurstSpan, f)
		}
		if f.Burst {
			if f.BurstIn <= prevIn || f.BurstOut <= f.BurstIn || f.BurstOut > cursorRingTo*scale || f.BurstIn < cursorDotRadius*scale {
				t.Fatalf("%v in: the strokes fly outward from off the dot and never past where the ring ends: %+v", el, f)
			}
			prevIn = f.BurstIn
		}
	}
	if deepest < 0.95 {
		t.Errorf("the dot is pressed to %v of the depth, want all of it", deepest)
	}
	if f := m.advance(t0.Add(cursorPressDown + cursorPressUp)); f.Press != 0 || f.Round != 1 {
		t.Errorf("the dot is back at its size before the arrow regrows: %+v", f)
	}
	side := 2 * int(math.Ceil(cursorDotRadius*scale+6))
	ink := func(press float64) (n int) {
		s := newSurface(int32(side), int32(side))
		s.drawCursorShape(newCursorShape(scale, 1, 1, press), fpoint{X: float64(side) / 2, Y: float64(side) / 2}, scale, 1, agentFill, s.bounds())
		for _, p := range s.pix {
			if p>>24 == 0xFF && colourDist(p, agentFill) < 40 {
				n++
			}
		}
		return n
	}
	if rest, pressed := ink(0), ink(1); float64(pressed) > 0.75*float64(rest) || pressed == 0 {
		t.Errorf("the pressed dot covers %d px of the Agent's colour, the dot at rest %d: want it clearly smaller", pressed, rest)
	}
}

func TestEachPressOfADoubleClickGetsItsOwnRingAndBurst(t *testing.T) {
	at := Rect{Left: 400, Top: 300, Right: 440, Bottom: 320}
	m := shownAt(at)
	m.startClick(t0, at, 1, false)
	m.startClick(t0.Add(time.Millisecond), at, 1, false)
	starts := 0
	prev := math.Inf(1)
	var last time.Duration
	for el := 2 * time.Millisecond; el < 2*cursorPressGap+cursorRingSpan+50*time.Millisecond; el += cursorFrameInterval {
		f := m.advance(t0.Add(el))
		if f.Ring && f.RingRadius < prev {
			starts++
		}
		if f.Ring {
			prev, last = f.RingRadius, el
		}
		if f.Ring && !f.Burst && f.RingRadius < cursorRingFrom+2 {
			t.Fatalf("%v in: a ring starts without its burst: %+v", el, f)
		}
	}
	if starts != 2 {
		t.Errorf("two clicks started %d rings, want one each, the second after the first", starts)
	}
	if want := cursorPressGap + cursorRingSpan; last < want-2*cursorFrameInterval || last > want {
		t.Errorf("the second ring ends %v in, want a full ring after the second press at %v", last, cursorPressGap)
	}
}

func TestTheTagDipsTowardTheTipWithThePress(t *testing.T) {
	pill := Rect{Left: 13, Top: 16, Right: 73, Bottom: 38}
	held := tagPoseFor(cursorFrame{Size: cursorLandFrom, Round: 1}, pill, 1)
	pressed := tagPoseFor(cursorFrame{Size: cursorLandFrom, Round: 1, Press: 1}, pill, 1)
	if pressed.Grow >= held.Grow || pressed.Grow < held.Grow-0.2 || pressed.Stretch != 1 || pressed.Thin != 1 {
		t.Errorf("at the bottom of the press the tag is a little smaller than while the dot holds: %+v against %+v", pressed, held)
	}
}

func TestTheViewShowsTheEffects(t *testing.T) {
	view := &fakeCursorView{}
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()
	tickAt := func(d time.Duration) fakeViewState {
		clock.set(t0.Add(d))
		c.postWait(func() { c.ui.tick() }, time.Second)
		return view.state()
	}
	target := Rect{Left: 300, Top: 300, Right: 340, Bottom: 320}
	c.postWait(func() { c.ui.click(0, target) }, time.Second)
	if s := tickAt(50 * time.Millisecond); !s.effects || !s.ring || s.needle != 0 || s.tagOnly {
		t.Errorf("50 ms after a click the ring shows beside the dot: %+v", s)
	}
	if s := tickAt(time.Second); s.effects {
		t.Errorf("a second after the click no effect shows: %+v", s)
	}
	c.postWait(func() { c.ui.drag(0, Rect{Left: 1500, Top: 310, Right: 1500, Bottom: 310}) }, time.Second)
	var dur time.Duration
	c.postWait(func() { dur = c.ui.model.path.dur }, time.Second)
	if s := tickAt(time.Second + dur/2); s.needle != 1 || !s.tagOnly || s.round != 1 {
		t.Errorf("mid-drag the effects window draws the needle and the arrow window its tag alone: %+v", s)
	}
	if s := tickAt(3 * time.Second); s.effects || s.tagOnly || s.round != 0 {
		t.Errorf("after the drop the arrow shows alone: %+v", s)
	}
}

// --- Layout ---

func TestPlacePillBesideTheTipAndFlipsAtWorkAreaEdges(t *testing.T) {
	work := Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}
	const w, h = 200, 24
	ox, oy := scaled(cursorPillOffsetX, 1), scaled(cursorPillOffsetY, 1)
	if ox != 13 || oy != 16 {
		t.Fatalf("tag offsets = %d, %d; want 13 (12.5 rounded), 16: clear of the arrow at any lean", ox, oy)
	}

	got := placePill(fpoint{500, 400}, w, h, work, 1)
	if want := (Rect{Left: 500 + ox, Top: 400 + oy, Right: 500 + ox + w, Bottom: 400 + oy + h}); got != want {
		t.Errorf("default placement = %+v, want below-right %+v", got, want)
	}

	right := placePill(fpoint{1850, 400}, w, h, work, 1)
	if right.Right != 1850-ox || right.Top != 400+oy {
		t.Errorf("near the right edge = %+v, want flipped left of the tip, still below", right)
	}

	bottom := placePill(fpoint{500, 1030}, w, h, work, 1)
	if bottom.Bottom != 1030-oy || bottom.Left != 500+ox {
		t.Errorf("near the bottom = %+v, want flipped above the tip, still right", bottom)
	}

	corner := placePill(fpoint{1900, 1035}, w, h, work, 1)
	if corner.Right != 1900-ox || corner.Bottom != 1035-oy {
		t.Errorf("in the corner = %+v, want flipped left and up", corner)
	}

	// Every placement stays inside the work area, on any monitor (a
	// secondary monitor at negative coordinates included).
	second := Rect{Left: -1280, Top: -200, Right: 0, Bottom: 824}
	for _, tip := range []fpoint{{-1280, -200}, {-1, 823}, {-640, 300}, {-5, -199}} {
		r := placePill(tip, w, h, second, 1)
		if !rectWithin(second, r) || r.Width() != w || r.Height() != h {
			t.Errorf("tip %+v: pill %+v leaves the work area %+v", tip, r, second)
		}
	}
	// A work area narrower than the pill keeps the pill's left edge on it.
	narrow := placePill(fpoint{50, 50}, w, h, Rect{Right: 120, Bottom: 600}, 1)
	if narrow.Left != 0 {
		t.Errorf("narrow work area: pill = %+v, want its left edge on the area's", narrow)
	}
}

func TestPlacePillScalesWithDPI(t *testing.T) {
	work := Rect{Right: 3840, Bottom: 2100}
	one := placePill(fpoint{1000, 800}, 100, 24, work, 1)
	two := placePill(fpoint{1000, 800}, 100, 24, work, 2)
	// Each offset is rounded on its own (12.5 → 13 at 96 DPI, 25 at 192).
	if d := two.Left - 1000 - 2*(one.Left-1000); d < -1 || d > 1 || two.Top-800 != 2*(one.Top-800) {
		t.Errorf("at 192 DPI the offsets must double: %+v vs %+v", two, one)
	}
	if cursorScale(96) != 1 || cursorScale(144) != 1.5 || cursorScale(0) != 1 {
		t.Error("cursorScale must be dpi/96 (96 when unknown)")
	}
}

func TestPillSizeCapsAndScales(t *testing.T) {
	w1, h1 := pillSize(100, 1)
	w2, h2 := pillSize(200, 2)
	if w1 != 100+2*8 || h1 != 22 {
		t.Errorf("tag at scale 1 = %dx%d, want text plus 8 each end × 22", w1, h1)
	}
	if w2 != 2*w1 || h2 != 2*h1 {
		t.Errorf("pill at scale 2 = %dx%d, want double %dx%d", w2, h2, w1, h1)
	}
	if w, _ := pillSize(100000, 1); w != 360 {
		t.Errorf("a huge name's tag is %d wide, want the 360 cap", w)
	}
	b1, b2 := arrowBounds(1), arrowBounds(2)
	if b2.Height() < 2*b1.Height()-6 || b2.Height() > 2*b1.Height()+2 {
		t.Errorf("the arrow should scale with the DPI: %+v at 1, %+v at 2", b1, b2)
	}
}

func TestArrowShapeAndBounds(t *testing.T) {
	a, b := cursorArrowWingTop, cursorArrowWingBottom
	for _, scale := range []float64{1, 1.5, 2} {
		pts := arrowPoints(scale)
		minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, p := range pts {
			minX, minY = math.Min(minX, p.X), math.Min(minY, p.Y)
			maxX, maxY = math.Max(maxX, p.X), math.Max(maxY, p.Y)
		}
		if minX < 0 || minY < 0 || minX > 0.8*scale || minY > 0.8*scale {
			t.Errorf("scale %v: the outline starts at (%.2f, %.2f), want just inside the tip", scale, minX, minY)
		}
		if w, h := maxX/scale, maxY/scale; w > a.X || w < a.X-2 || h > b.Y || h < b.Y-2 {
			t.Errorf("scale %v: the arrow spans %.1f×%.1f logical px, want just inside its wings", scale, w, h)
		}
		mid := fpoint{X: (a.X + b.X) / 2 * scale, Y: (a.Y + b.Y) / 2 * scale}
		if d := polygonSD(pts, mid.X, mid.Y) / scale; d < cursorArrowNotch || d > cursorArrowNotch+1.5 {
			t.Errorf("scale %v: the back's middle is %.2f px in, want about %v", scale, d, cursorArrowNotch)
		}
		r := float64(arrowReach(scale))
		bd := arrowBounds(scale)
		if float64(-bd.Left) != r || float64(bd.Right) != r+1 || bd.Width() != bd.Height() {
			t.Errorf("scale %v: bounds %+v, want a square of reach %v about the tip", scale, bd, r)
		}
		for el := time.Duration(0); el <= time.Second; el += time.Millisecond {
			size, _, _ := landing(el)
			for _, p := range pts {
				if math.Hypot(p.X, p.Y)*size+arrowOutset(scale) > r {
					t.Fatalf("scale %v: %+v grown to %.3f with its rim and shadow leaves the reach %v", scale, p, size, r)
				}
			}
		}
	}
}

func TestEllipsizeFitsTheWidth(t *testing.T) {
	measure := func(s string) int32 { return int32(7 * len([]rune(s))) } // 7 px per rune
	if got := ellipsize(`click "Save"`, 200, measure); got != `click "Save"` {
		t.Errorf("a label that fits changed: %q", got)
	}
	long := `set-value "A very long field name that will not fit in the card"`
	got := ellipsize(long, 140, measure) // 20 runes fit, the ellipsis included
	if want := `set-value "A very l…`; got != want {
		t.Errorf("ellipsize = %q, want the longest fitting prefix %q", got, want)
	}
	if measure(got) > 140 {
		t.Errorf("ellipsize = %q measures %d px, over the 140 px limit", got, measure(got))
	}
	// No trailing space before the ellipsis.
	if got := ellipsize("ab cdefgh", 7*4, measure); got != "ab…" {
		t.Errorf("ellipsize trims trailing spaces: got %q, want %q", got, "ab…")
	}
	if got := ellipsize("abc", 3, measure); got != "" {
		t.Errorf("when not even … fits the result is empty, got %q", got)
	}
}

func TestSanitizeLabelMakesOneLine(t *testing.T) {
	if got := sanitizeLabel("  click\n\t\"Save\r\nAs\"  "); got != `click "Save As"` {
		t.Errorf("sanitizeLabel = %q", got)
	}
	if got := sanitizeLabel("a\x00b"); got != "a b" {
		t.Errorf("control characters become spaces: %q", got)
	}
	if got := sanitizeLabel(strings.Repeat("x", 1000)); len([]rune(got)) != cursorLabelMaxRunes {
		t.Errorf("a huge label is cut to %d runes, got %d", cursorLabelMaxRunes, len([]rune(got)))
	}
}

// TestTagShowsTheNameOnly (cursor-look 11): a named Agent's tag shows its
// name alone, one line, cut to 24 characters; an Agent with no name has
// no tag, only the arrow.
func TestTagShowsTheNameOnly(t *testing.T) {
	u := &cursorUI{view: &fakeCursorView{}}
	work := Rect{Right: 1920, Bottom: 1040}
	tip := fpoint{X: 500, Y: 400}
	for _, scale := range []float64{1, 1.5, 2} {
		if l := u.lookFor(tip, "", work, scale); l.Name != "" || l.Pill != (Rect{}) {
			t.Errorf("scale %v: an Agent with no name = %+v, want no tag", scale, l)
		}
		l := u.lookFor(tip, "reviewer", work, scale)
		w, h := pillSize(u.view.measureLabel("reviewer", cursorPillFontPx, scale)+1, scale)
		if l.Name != "reviewer" || l.Pill.Width() != w || l.Pill.Height() != h {
			t.Errorf("scale %v: a named Agent's look = %+v, want its name in a %dx%d tag", scale, l, w, h)
		}
		if l.Pill.Left != scaled(cursorPillOffsetX, scale) || l.Pill.Top != scaled(cursorPillOffsetY, scale) {
			t.Errorf("scale %v: the tag sits at %+v off the tip", scale, l.Pill)
		}
	}
	// Names are capped at 24 characters, the last an ellipsis, before they
	// are measured, and made one line.
	l := u.lookFor(tip, "release-notes-writer-for-the-quarterly-report", work, 1)
	if r := []rune(l.Name); len(r) != cursorNameMaxRunes || r[len(r)-1] != '…' {
		t.Errorf("a long name = %q, want 24 characters ending in …", l.Name)
	}
	if l := u.lookFor(tip, " two\nlines ", work, 1); l.Name != "two lines" {
		t.Errorf("a name is one line: %q", l.Name)
	}
	if capName("reviewer") != "reviewer" || capName(strings.Repeat("a", 24)) != strings.Repeat("a", 24) {
		t.Error("a name of 24 characters or fewer is kept whole")
	}
}

// TestPillTextColorHasTheBetterContrast (cursor-look 10, 11): the text on
// the flat tag is white or near-black, whichever contrasts more with the
// Agent's colour, at least 4.5:1 (WCAG AA) on the default and every
// palette colour; white on all but the yellow.
func TestPillTextColorHasTheBetterContrast(t *testing.T) {
	for _, c := range append([]color.RGBA{cursorAccent}, CursorPalette...) {
		ink := pillTextColor(c)
		other := cursorTextColor
		if ink == cursorTextColor {
			other = cursorInkColor
		}
		if contrast(ink, c) < contrast(other, c) {
			t.Errorf("%v: text %v has the lower contrast", c, ink)
		}
		if contrast(ink, c) < 4.5 {
			t.Errorf("%v: text %v at %.1f:1, under 4.5:1", c, ink, contrast(ink, c))
		}
		yellow := c == CursorPalette[len(CursorPalette)-1]
		if yellow != (ink == cursorInkColor) {
			t.Errorf("%v takes %v: white on all but the yellow", c, ink)
		}
	}
	if pillTextColor(color.RGBA{R: 0x1A, G: 0x40, B: 0x9A, A: 0xFF}) != cursorTextColor {
		t.Error("a dark blue takes white text")
	}
	if c := contrast(cursorTextColor, color.RGBA{A: 0xFF}); math.Abs(c-21) > 0.01 {
		t.Errorf("white on black is %v:1, want 21:1", c)
	}
}

func TestLayoutCursorWindowHoldsDartAndPill(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2} {
		w, h := pillSize(150, scale)
		pill := placePill(fpoint{800, 500}, w, h, Rect{Right: 1920, Bottom: 1080}, scale)
		look := cursorLook{Scale: scale, Name: "claude", Pill: Rect{
			Left: pill.Left - 800, Top: pill.Top - 500, Right: pill.Right - 800, Bottom: pill.Bottom - 500,
		}}
		l := layoutCursorWindow(look)
		win := Rect{Right: l.W, Bottom: l.H}
		// The window holds the arrow around the tip, the pill and its shadow.
		ab := arrowBounds(scale)
		dart := Rect{
			Left: int32(l.Tip.X) + ab.Left, Top: int32(l.Tip.Y) + ab.Top,
			Right: int32(l.Tip.X) + ab.Right, Bottom: int32(l.Tip.Y) + ab.Bottom,
		}
		if !rectWithin(win, dart) || !rectWithin(win, pillShadowBounds(l.Pill, scale)) {
			t.Errorf("scale %v: window %+v must hold the dart %+v and the pill %+v with its shadow", scale, win, dart, l.Pill)
		}
		if l.Pill.Width() != w || l.Pill.Height() != h {
			t.Errorf("scale %v: pill %+v, want %dx%d", scale, l.Pill, w, h)
		}
		// Window origin + window-relative tip = the tip.
		if float64(-l.OriginX) != l.Tip.X || float64(-l.OriginY) != l.Tip.Y {
			t.Errorf("scale %v: origin (%d,%d) and tip %+v disagree", scale, l.OriginX, l.OriginY, l.Tip)
		}
		// The name is padded inside the tag at its ends, centred upright.
		pad := scaled(cursorPillPadX, scale)
		if want := (Rect{Left: l.Pill.Left + pad, Top: l.Pill.Top, Right: l.Pill.Right - pad, Bottom: l.Pill.Bottom}); l.Text != want {
			t.Errorf("scale %v: text %+v, want %+v inside pill %+v", scale, l.Text, want, l.Pill)
		}
	}
	// No name: the window is just the arrow.
	bare := layoutCursorWindow(cursorLook{Scale: 1})
	if ab := arrowBounds(1); bare.W != ab.Width() || bare.H != ab.Height() || bare.Pill != (Rect{}) {
		t.Errorf("a cursor without a name = %+v, want only the arrow %+v", bare, ab)
	}
}

// --- Pixels ---

func TestPremultiply(t *testing.T) {
	c := color.RGBA{R: 0x10, G: 0xA3, B: 0x7F, A: 0xFF}
	if got := premultiply(c, 1); got != 0xFF10A37F {
		t.Errorf("opaque = %#08x, want 0xFF10A37F (BGRA as 0xAARRGGBB)", got)
	}
	if got := premultiply(c, 0); got != 0 {
		t.Errorf("transparent = %#08x, want 0", got)
	}
	half := premultiply(color.RGBA{R: 200, G: 100, B: 50, A: 255}, 0.5)
	if a, r, g, b := half>>24, half>>16&0xFF, half>>8&0xFF, half&0xFF; a != 128 || r != 100 || g != 50 || b != 25 {
		t.Errorf("half = a%d r%d g%d b%d, want 128/100/50/25", a, r, g, b)
	}
	// The colour's own alpha multiplies in.
	if got := premultiply(color.RGBA{R: 255, A: 128}, 1); got>>24 != 128 || got>>16&0xFF != 128 {
		t.Errorf("premultiply honours c.A: %#08x", got)
	}
}

func TestOverComposite(t *testing.T) {
	dst := uint32(0xFF0000FF) // opaque blue
	if over(dst, 0xFF00FF00) != 0xFF00FF00 {
		t.Error("an opaque source replaces")
	}
	if over(dst, 0) != dst {
		t.Error("a transparent source keeps the destination")
	}
	got := over(dst, premultiply(color.RGBA{R: 255, A: 255}, 0.5))
	if a, r, b := got>>24, got>>16&0xFF, got&0xFF; a != 255 || r < 126 || r > 129 || b < 126 || b > 129 {
		t.Errorf("half red over blue = %#08x, want opaque, half red, half blue", got)
	}
	if over(0, 0x80400000) != 0x80400000 {
		t.Error("over transparent keeps the source")
	}
}

func TestDimPixelAndShadowStrength(t *testing.T) {
	p := premultiply(color.RGBA{R: 200, G: 100, B: 50, A: 255}, 1)
	if dimPixel(p, 1) != p || dimPixel(p, 0) != 0 {
		t.Error("dimming by 1 keeps the pixel, by 0 clears it")
	}
	half := dimPixel(p, 0.5)
	if a, r, g, b := half>>24, half>>16&0xFF, half>>8&0xFF, half&0xFF; a != 128 || r != 100 || g != 50 || b != 25 {
		t.Errorf("half = a%d r%d g%d b%d, want 128/100/50/25 (premultiplied, all channels)", a, r, g, b)
	}
	if !validPremultiplied(dimPixel(premultiply(cursorAccent, 0.7), 0.33)) {
		t.Error("a dimmed pixel stays premultiplied")
	}
	// The shadow is full a blur inside, half at the edge, gone a blur out.
	if shadowStrength(-2.5, 2.5) != 1 || shadowStrength(0, 2.5) != 0.5 || shadowStrength(2.5, 2.5) != 0 {
		t.Errorf("shadowStrength = %v, %v, %v; want 1, 0.5, 0",
			shadowStrength(-2.5, 2.5), shadowStrength(0, 2.5), shadowStrength(2.5, 2.5))
	}
	prev := 2.0
	for d := -5.0; d <= 5; d += 0.1 {
		v := shadowStrength(d, 2.5)
		if v > prev || v < 0 || v > 1 {
			t.Fatalf("shadowStrength(%v) = %v: must fall monotonically within [0, 1]", d, v)
		}
		prev = v
	}
}

func TestDrawPillBodyAndShadow(t *testing.T) {
	const w, h = 140, 50
	s := &surface{w: w, h: h, pix: make([]uint32, w*h)}
	pill := Rect{Left: 10, Top: 10, Right: 130, Bottom: 32} // 22 tall, like scale 1
	s.drawPill(pill, 1, cursorAccent)
	at := func(x, y int) uint32 { return s.pix[y*w+x] }
	// The body is flat and opaque in the Agent's colour, edge to edge.
	for _, xy := range [][2]int{{10, 21}, {70, 10}, {70, 21}, {70, 31}, {129, 21}} {
		if p := at(xy[0], xy[1]); p != premultiply(cursorAccent, 1) {
			t.Errorf("the tag at %v = %#08x, want the flat accent", xy, p)
		}
	}
	// A white rim a pixel wide wraps it (cursor-look 11).
	for _, xy := range [][2]int{{9, 21}, {70, 9}, {130, 21}} {
		if p := at(xy[0], xy[1]); p != 0xFFFFFFFF {
			t.Errorf("the rim at %v = %#08x, want white", xy, p)
		}
	}
	// Below the rim a soft black shadow falls, above it almost none.
	below, above := at(70, 34), at(70, 7)
	if below>>24 == 0 || below&0x00FFFFFF != 0 || above>>24 >= below>>24 {
		t.Errorf("the shadow is black and offset down: above %#08x, below %#08x", above, below)
	}
	if float64(below>>24) > cursorPillShadowOpacity*255+1 {
		t.Errorf("below the tag = %#08x, stronger than its shadow", below)
	}
	// The corners are rounded by 5.5 px: the corner pixel is cut off, but
	// four pixels down the edge is already the body.
	if p := at(10, 10); p == premultiply(cursorAccent, 1) {
		t.Errorf("the tag's corner = %#08x, want rounded off", p)
	}
	if p := at(10, 16); p != premultiply(cursorAccent, 1) {
		t.Errorf("six pixels down the edge = %#08x, want the body: the radius is small", p)
	}
	if r := pillRadius(pill, 1); r != cursorPillRadius {
		t.Errorf("the corner radius is %v, want %v", r, cursorPillRadius)
	}
	if !rectWithin(Rect{Right: w, Bottom: h}, pillShadowBounds(pill, 1)) {
		t.Fatal("test surface too small")
	}
	for i, p := range s.pix {
		if !validPremultiplied(p) {
			t.Fatalf("pixel %d = %#08x is not premultiplied", i, p)
		}
		if x, y := i%w, i/w; p != 0 && !rectWithin(pillShadowBounds(pill, 1), Rect{Left: int32(x), Top: int32(y), Right: int32(x) + 1, Bottom: int32(y) + 1}) {
			t.Fatalf("pixel (%d,%d) = %#08x lies outside the tag's bounds", x, y, p)
		}
	}
}

func TestTextIsBlendedOverThePill(t *testing.T) {
	const w, h = 60, 30
	s := &surface{w: w, h: h, pix: make([]uint32, w*h)}
	pill := Rect{Left: 0, Top: 3, Right: 60, Bottom: 27}
	s.drawPill(pill, 1, cursorAccent)
	before := append([]uint32(nil), s.pix...)
	// A text rectangle reaching into the rounded ends, as the padding (10)
	// is less than the radius (12).
	text := Rect{Left: 2, Top: 5, Right: 58, Bottom: 25}
	saved := s.takeText(text)
	for y := text.Top; y < text.Bottom; y++ {
		for x := text.Left; x < text.Right; x++ {
			if p := s.pix[int(y)*w+int(x)]; p != 0 {
				t.Fatalf("takeText left %#08x at (%d,%d), want black for GDI", p, x, y)
			}
		}
	}
	// GDI draws white text onto black: a full glyph pixel, a ClearType
	// fringe (a subpixel colour) and nothing at all; alpha stays zero.
	full, fringe, none := 12*w+20, 12*w+21, 12*w+30
	s.pix[full] = 0x00FFFFFF
	s.pix[fringe] = 0x00FF6000
	s.putText(text, saved, cursorTextColor)
	if p := s.pix[full]; p != 0xFFFFFFFF {
		t.Errorf("a fully covered pixel = %#08x, want opaque white", p)
	}
	cov := textCoverage(0x00FF6000) // (255 + 96 + 0) / 765
	if math.Abs(cov-351.0/765) > 1e-12 {
		t.Errorf("textCoverage = %v, want %v", cov, 351.0/765)
	}
	want := over(before[fringe], premultiply(cursorTextColor, cov))
	if p := s.pix[fringe]; p != want {
		t.Errorf("a ClearType fringe = %#08x, want %#08x: white at its coverage over the pill", p, want)
	}
	if s.pix[none] != before[none] {
		t.Errorf("a pixel GDI left alone = %#08x, want the pill's %#08x back", s.pix[none], before[none])
	}
	// No pixel loses the pill's alpha — the rounded ends included; text
	// over the nearly opaque body only adds to it.
	for i := range s.pix {
		if s.pix[i]>>24 < before[i]>>24 || !validPremultiplied(s.pix[i]) {
			t.Fatalf("pixel %d = %#08x: alpha below the pill's %d", i, s.pix[i], before[i]>>24)
		}
	}
	// Clipped to the surface: no panic.
	s.putText(Rect{Left: -10, Top: -10, Right: 100, Bottom: 100}, s.takeText(Rect{Left: -10, Top: -10, Right: 100, Bottom: 100}), cursorTextColor)
}

// validPremultiplied reports whether no colour channel exceeds alpha.
func validPremultiplied(p uint32) bool {
	a := p >> 24
	return p>>16&0xFF <= a && p>>8&0xFF <= a && p&0xFF <= a
}

var agentFill = CursorPalette[1]

func TestArrowPixels(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2} {
		r := arrowReach(scale)
		n := int(2*r) + 1
		c := float64(r)
		draw := func(size, round float64) *surface {
			s := &surface{w: n, h: n, pix: make([]uint32, n*n)}
			s.drawCursorShape(newCursorShape(scale, size, round, 0), fpoint{X: c, Y: c}, scale, 1, agentFill, Rect{Right: int32(n), Bottom: int32(n)})
			return s
		}
		s := draw(1, 0)
		pts := arrowPoints(scale)
		for i := range pts {
			pts[i].X += c
			pts[i].Y += c
		}
		rim := cursorArrowRim * scale
		var fills, rims int
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				p := s.pix[y*n+x]
				if !validPremultiplied(p) {
					t.Fatalf("scale %v: pixel (%d,%d) = %#08x is not premultiplied", scale, x, y, p)
				}
				sd := polygonSD(pts, float64(x)+0.5, float64(y)+0.5)
				switch {
				case sd < -1:
					fills++
					if d := colourDist(p, agentFill); p>>24 != 0xFF || d > 3 {
						t.Fatalf("scale %v: fill pixel (%d,%d) = %#08x, want the Agent's colour %v", scale, x, y, p, agentFill)
					}
				case sd > 0.75 && sd < rim-0.75:
					rims++
					if p>>24 != 0xFF || p&0xFF < 0xE8 || p>>8&0xFF < 0xE8 || p>>16&0xFF < 0xE8 {
						t.Fatalf("scale %v: rim pixel (%d,%d) = %#08x, want white", scale, x, y, p)
					}
				case sd > rim+1 && float64(p>>24) > cursorArrowShadowOp*255+1:
					t.Fatalf("scale %v: pixel (%d,%d) outside the rim = %#08x, stronger than the shadow", scale, x, y, p)
				}
			}
		}
		if fills == 0 || (scale >= 2 && rims == 0) {
			t.Errorf("scale %v: %d fill and %d rim pixels; want some of each", scale, fills, rims)
		}
		if p := s.pix[0]; p != 0 {
			t.Errorf("scale %v: the box's corner = %#08x, want transparent", scale, p)
		}
		var below, mirror float64
		for y := 0; y < n; y++ {
			for x := 0; x < y; x++ {
				if polygonSD(pts, float64(x)+0.5, float64(y)+0.5) <= rim+0.5 {
					continue
				}
				below += darkness(s.pix[y*n+x])
				mirror += darkness(s.pix[x*n+y])
			}
		}
		if below <= mirror {
			t.Errorf("scale %v: the shadow weighs %v below the diagonal, %v above it", scale, below, mirror)
		}
		weight := func(s *surface) (w float64) {
			for _, p := range s.pix {
				w += float64(p >> 24)
			}
			return w
		}
		if weight(draw(0.93, 0)) >= weight(s) {
			t.Errorf("scale %v: sized to 93 %% the arrow shrinks toward its tip", scale)
		}
		dot := newCursorShape(scale, 1, 1, 0)
		d := draw(1, 1)
		at := func(p fpoint) uint32 { return d.pix[int(c+p.Y)*n+int(c+p.X)] }
		if p := at(fpoint{X: 0.5, Y: 0.5}); p>>24 != 0xFF || colourDist(p, agentFill) > 3 {
			t.Errorf("scale %v: the dot on the tip = %#08x, want the Agent's colour", scale, p)
		}
		if p := at(fpoint{X: 8 * scale, Y: 8 * scale}); p>>24 > 0x60 {
			t.Errorf("scale %v: the rounded cursor still shows in the arrow's body: %#08x", scale, p)
		}
		ink := 0.0
		for _, p := range d.pix {
			if p>>24 == 0xFF && colourDist(p, agentFill) < 40 {
				ink++
			}
		}
		if want := math.Pi * dot.r * dot.r; math.Abs(ink-want) > 0.25*want {
			t.Errorf("scale %v: the dot's ink covers %.0f px, want about %.0f", scale, ink, want)
		}
	}
}

func TestDrawRingAndNeedle(t *testing.T) {
	const w, h = 120, 120
	s := &surface{w: w, h: h, pix: make([]uint32, w*h)}
	s.drawRing(fpoint{X: 60, Y: 60}, 30.5, 1.5, 0.8, 0.8, cursorAccent)
	if p := s.pix[60*w+90]; p>>24 < 178 || colourDist(p, cursorAccent) > 3 {
		t.Errorf("on the ring = %#08x, want the colour at about 0.8", p)
	}
	if s.pix[60*w+60] != 0 || s.pix[60*w+70] != 0 || s.pix[60*w+95] != 0 {
		t.Error("inside and outside the ring stay clear")
	}

	const tw, th = 260, 60
	tail := &surface{w: tw, h: th, pix: make([]uint32, tw*th)}
	needle := cursorFrame{Opacity: 1, Size: 0.8, Needle: 1, NeedleLen: 180, NeedleWidth: 10, Heading: fpoint{X: 1}}
	tail.drawFlight(needle, fpoint{X: 230, Y: 30}, 1, agentFill, Rect{Right: tw, Bottom: th})
	ink := func(x, y int) bool {
		p := tail.pix[y*tw+x]
		return p>>24 == 0xFF && colourDist(p, agentFill) < 40
	}
	if !ink(225, 30) || !ink(225, 33) || !ink(100, 30) || ink(100, 33) {
		t.Error("the needle is the Agent's colour along its middle, thick at the head and thin toward its tail")
	}
	if p := tail.pix[30*tw+30]; p>>24 == 0xFF {
		t.Errorf("past the tail's end = %#08x, want it gone", p)
	}
	if p := tail.pix[25*tw+188]; p>>24 != 0xFF || p&0xFF < 0xE0 {
		t.Errorf("the needle's edge = %#08x, want the white rim", p)
	}
}

func colourDist(p uint32, c color.RGBA) float64 {
	a := float64(p >> 24)
	if a == 0 {
		return 255
	}
	ch := func(v uint32, want uint8) float64 { return math.Abs(float64(v)/a*255 - float64(want)) }
	return max(ch(p>>16&0xFF, c.R), ch(p>>8&0xFF, c.G), ch(p&0xFF, c.B))
}

// --- Timeline ---

var t0 = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func TestAClickLandsAsTheDotAtTheTarget(t *testing.T) {
	var m cursorModel
	window := Rect{Right: 1000, Bottom: 800}
	target := Rect{Left: 100, Top: 100, Right: 200, Bottom: 140}
	m.startGlide(t0, window, target, 1, false, GlideFull)
	end := t0.Add(m.path.dur)
	m.advance(end)
	m.startClick(end, target, 1, false)
	if f := m.advance(end.Add(100 * time.Millisecond)); f.Round != 1 || f.Tip != rectCentre(target) {
		t.Fatalf("100 ms after the click the dot holds at the target: %+v", f)
	}
	if f := m.advance(end.Add(cursorLandHold + cursorRegrow)); f.Size != 1 || f.Round != 0 || !f.Cursor || f.Opacity != 1 || f.Tip != rectCentre(target) {
		t.Errorf("after the landing the arrow stays on the target at full size: %+v", f)
	}
}

func TestChooseLabelFaceTakesTheFirstInstalled(t *testing.T) {
	installed := map[string]bool{"Segoe UI": true}
	resolve := func(face string) string {
		if installed[face] {
			return face
		}
		return "Arial" // GDI substitutes silently
	}
	if got := chooseLabelFace(cursorLabelFaces, resolve); got != "Segoe UI" {
		t.Errorf("when Figtree failed to load the face is %q, want Segoe UI", got)
	}
	installed["Figtree"] = true
	if got := chooseLabelFace(cursorLabelFaces, resolve); got != "Figtree" {
		t.Errorf("with the embedded font loaded the face is %q, want Figtree", got)
	}
	if got := chooseLabelFace(cursorLabelFaces, func(string) string { return "" }); got != "Segoe UI" {
		t.Errorf("when nothing resolves the face is %q, want the last fallback", got)
	}
}

func TestClickWithoutTravelAppearsAtTarget(t *testing.T) {
	var m cursorModel
	target := Rect{Left: 10, Top: 10, Right: 30, Bottom: 50}
	m.startClick(t0, target, 1, false)
	f := m.advance(t0.Add(time.Millisecond))
	if !f.Cursor || f.Tip != rectCentre(target) || f.Round != 1 {
		t.Errorf("a click on a hidden cursor shows it at the target as the dot: %+v", f)
	}
}

func TestTravelStartsAtOriginWhenHiddenElseFromTheCursor(t *testing.T) {
	const idle = 6 * time.Second
	m := cursorModel{idle: idle}
	window := Rect{Left: 0, Top: 0, Right: 1000, Bottom: 800}
	a := Rect{Left: 100, Top: 100, Right: 120, Bottom: 120}
	b := Rect{Left: 700, Top: 600, Right: 720, Bottom: 620}

	m.startGlide(t0, window, a, 1, false, GlideFull)
	if f := m.advance(t0); f.Tip != rectCentre(window) || !f.Travelling {
		t.Fatalf("a hidden cursor starts at the Window's centre: %+v", f)
	}
	mid := t0.Add(m.path.dur / 2)
	midTip := m.advance(mid).Tip

	m.startGlide(mid, window, b, 1, false, GlideFull)
	if f := m.advance(mid); f.Tip != midTip {
		t.Errorf("a visible cursor sets off from its spot %+v, got %+v", midTip, f.Tip)
	}
	end := mid.Add(m.path.dur)
	if f := m.advance(end); f.Tip != rectCentre(b) || f.Travelling {
		t.Errorf("the travel ends exactly at the target's centre: %+v", f)
	}

	m.advance(end.Add(idle + cursorFadeDuration + time.Millisecond))
	later := end.Add(time.Minute)
	m.startGlide(later, window, a, 1, false, GlideFull)
	if f := m.advance(later); f.Tip != rectCentre(window) {
		t.Errorf("after fading out the cursor starts at the origin's centre again: %+v", f)
	}
}

func TestIdleFadeDecision(t *testing.T) {
	const idle = 6 * time.Second
	m := cursorModel{idle: idle}
	window := Rect{Right: 1000, Bottom: 800}
	target := Rect{Left: 100, Top: 100, Right: 120, Bottom: 120}
	m.startGlide(t0, window, target, 1, false, GlideFull)
	m.advance(t0.Add(m.path.dur))
	settled := t0.Add(m.path.dur + cursorLandHold + cursorRegrow)
	m.advance(settled)
	if m.animating(settled) {
		t.Fatal("the travel and its landing have finished")
	}
	if d, ok := m.nextWake(settled); !ok || d != t0.Add(idle).Sub(settled) {
		t.Errorf("resting, nextWake = %v, %v; want the idle fade's deadline %v", d, ok, t0.Add(idle).Sub(settled))
	}
	if f := m.advance(t0.Add(idle - time.Millisecond)); !f.Cursor || f.Opacity != 1 {
		t.Errorf("just before %v idle the cursor is fully shown: %+v", idle, f)
	}
	if m.idleDue(t0.Add(idle - time.Millisecond)) {
		t.Errorf("idle is not due before %v", idle)
	}
	fadeAt := t0.Add(idle)
	if !m.idleDue(fadeAt) {
		t.Fatalf("idle is due after %v without Travel or Click", idle)
	}
	if f := m.advance(fadeAt.Add(cursorFadeDuration / 2)); !f.Cursor || math.Abs(f.Opacity-0.5) > 1e-9 {
		t.Errorf("halfway through the fade the cursor is half transparent: %+v", f)
	}
	if d, ok := m.nextWake(fadeAt.Add(cursorFadeDuration / 2)); !ok || d != cursorFrameInterval {
		t.Error("the fade animates at the frame rate")
	}
	if f := m.advance(fadeAt.Add(cursorFadeDuration)); f.Cursor {
		t.Errorf("after the fade the cursor is hidden: %+v", f)
	}
	if _, ok := m.nextWake(fadeAt.Add(time.Second)); ok {
		t.Error("a hidden cursor needs no timer")
	}

	n := cursorModel{idle: idle}
	n.startGlide(t0, window, target, 1, false, GlideFull)
	n.advance(t0.Add(time.Second))
	n.startClick(t0.Add(5*time.Second), target, 1, false)
	n.advance(t0.Add(5*time.Second + cursorLandHold + cursorRegrow))
	if n.idleDue(t0.Add(5*time.Second + idle - time.Second)) {
		t.Error("a Click restarts the idle wait")
	}
	if !n.idleDue(t0.Add(5*time.Second + idle)) {
		t.Errorf("%v after the Click the idle fade is due", idle)
	}
}

// --- Controller ---

// fakeCursorView records what the controller shows.
type fakeCursorView struct {
	mu sync.Mutex
	s  fakeViewState
}

// fakeViewState is a snapshot of the fake view.
type fakeViewState struct {
	cursor       bool
	tip          fpoint
	opacity      float64
	look         cursorLook
	size         float64
	round        float64
	tagOnly      bool
	effects      bool
	ring         bool
	needle       float64
	reduced      bool
	caret        bool
	caretBar     Rect
	caretOp      float64
	composes     int
	armed        bool
	period       time.Duration
	destroyed    bool
	raisedAbove  []uint64
	anchorWindow Rect
	offDesktop   bool
}

func (v *fakeCursorView) with(f func(s *fakeViewState)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f(&v.s)
}

func (v *fakeCursorView) monitorAt(fpoint) (Rect, uint32) {
	return Rect{Right: 1920, Bottom: 1040}, 96
}
func (v *fakeCursorView) measureLabel(s string, px, scale float64) int32 {
	return int32(7 * px / cursorPillFontPx * scale * float64(len([]rune(s))))
}
func (v *fakeCursorView) showCursor(f cursorFrame, look cursorLook) {
	v.with(func(s *fakeViewState) {
		s.cursor, s.tip, s.opacity, s.look = true, f.Tip, f.Opacity, look
		s.size, s.round, s.tagOnly = f.Size, f.Round, f.Needle > 0
	})
}
func (v *fakeCursorView) hideCursor() { v.with(func(s *fakeViewState) { s.cursor = false }) }
func (v *fakeCursorView) showEffects(f cursorFrame, _ float64) {
	v.with(func(s *fakeViewState) { s.effects, s.ring, s.needle = true, f.Ring, f.Needle })
}
func (v *fakeCursorView) hideEffects() {
	v.with(func(s *fakeViewState) { s.effects, s.ring, s.needle = false, false, 0 })
}
func (v *fakeCursorView) reducedMotion() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.s.reduced
}
func (v *fakeCursorView) showCaret(bar Rect, opacity float64) {
	v.with(func(s *fakeViewState) { s.caret, s.caretBar, s.caretOp = true, bar, opacity })
}
func (v *fakeCursorView) hideCaret() { v.with(func(s *fakeViewState) { s.caret = false }) }
func (v *fakeCursorView) composed()  { v.with(func(s *fakeViewState) { s.composes++ }) }

// darkness is a premultiplied pixel's alpha less its mean colour.
func darkness(p uint32) float64 {
	return float64(p>>24) - float64(p>>16&0xFF+p>>8&0xFF+p&0xFF)/3
}

func (v *fakeCursorView) raise(anchor uint64) {
	v.with(func(s *fakeViewState) { s.raisedAbove = append(s.raisedAbove, anchor) })
}
func (v *fakeCursorView) anchorRect(anchor uint64) (Rect, bool) {
	if anchor == 0 {
		return Rect{}, true
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.s.anchorWindow, !v.s.offDesktop
}
func (v *fakeCursorView) schedule(d time.Duration) {
	v.with(func(s *fakeViewState) { s.armed, s.period = true, d })
}
func (v *fakeCursorView) cancel()  { v.with(func(s *fakeViewState) { s.armed = false }) }
func (v *fakeCursorView) destroy() { v.with(func(s *fakeViewState) { s.destroyed = true }) }

func (v *fakeCursorView) state() fakeViewState {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.s
}

// fakeClock is a settable clock.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

// inlineDo runs every job at once, on the dispatcher: a UI thread that
// always answers.
func inlineDo(job func()) error { job(); return nil }

// waitFor polls cond for up to a second.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestTravelReturnsWhenTheTravelCompletes(t *testing.T) {
	view := &fakeCursorView{}
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()

	origin := Rect{Right: 1920, Bottom: 1040}
	target := Rect{Left: 1700, Top: 50, Right: 1800, Bottom: 90}
	bound := c.travelBound(origin, target, GlideFull)
	start := time.Now()
	returned := make(chan struct{})
	go func() { c.Travel(origin, target, `click "Save"`); close(returned) }()

	waitFor(t, "the travel to start", func() bool { return view.state().cursor })
	select {
	case <-returned:
		t.Fatal("Travel returned before the travel completed")
	default:
	}
	st := view.state()
	if st.tip != rectCentre(origin) || st.look.Name != "" || st.look.Pill != (Rect{}) || st.opacity >= 1 {
		t.Errorf("the default Agent's travel fades in at the Window's centre, no tag: %+v", st)
	}
	if !st.armed || st.period != cursorFrameInterval {
		t.Errorf("a travel animates at the frame rate: armed %v period %v", st.armed, st.period)
	}
	// The UI thread's timer fires after the travel's end.
	clock.set(t0.Add(testPace.most))
	c.post(func() { c.ui.tick() })
	select {
	case <-returned:
	case <-time.After(bound):
		t.Fatal("Travel did not return when the travel completed")
	}
	if el := time.Since(start); el >= bound {
		t.Errorf("Travel took %v, the bound %v: it should have returned on completion", el, bound)
	}
	if st := view.state(); st.tip != rectCentre(target) {
		t.Errorf("the cursor rests at the target's centre, got %+v", st.tip)
	}
	// A named Agent's tag shows from the travel's first frame, with the
	// cursor, whatever the Action (cursor-look 11).
	other := Rect{Left: 100, Top: 600, Right: 200, Bottom: 640}
	c.postWait(func() { c.ui.glide(0, origin, other, "claude", GlideFull, make(chan struct{})) }, time.Second)
	if st := view.state(); !st.cursor || st.look.Name != "claude" || st.look.Pill.Width() == 0 {
		t.Errorf("a named Agent's travel shows its tag at once: %+v", st.look)
	}
}

func TestTravelReturnsAtTheArrival(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		view := &fakeCursorView{}
		view.s.reduced = reduced
		clock := &fakeClock{t: t0}
		c := newAgentCursor(inlineDo, view, clock.now)
		origin := Rect{Right: 1920, Bottom: 1040}
		target := Rect{Left: 1700, Top: 50, Right: 1800, Bottom: 90}
		done := make(chan struct{})
		c.postWait(func() { c.ui.glide(0, origin, target, "", GlideFull, done) }, time.Second)
		var p cursorPath
		c.postWait(func() { p = c.ui.model.path }, time.Second)
		if reduced != (p.dur == cursorReducedTravel) {
			t.Errorf("reduced %v: the travel takes %v", reduced, p.dur)
		}
		clock.set(t0.Add(p.arrive - time.Millisecond))
		c.postWait(func() { c.ui.tick() }, time.Second)
		select {
		case <-done:
			t.Errorf("reduced %v: released before the arrival", reduced)
		default:
		}
		clock.set(t0.Add(p.arrive))
		c.postWait(func() { c.ui.tick() }, time.Second)
		select {
		case <-done:
		default:
			t.Errorf("reduced %v: not released at the arrival %v", reduced, p.arrive)
		}
		st := view.state()
		if st.tip.dist(rectCentre(target)) > cursorArrivalSlack || reduced != (st.round == 0) {
			t.Errorf("reduced %v: at the arrival the tip is on the target as the dot (the arrow with animations off): %+v", reduced, st)
		}
		if !reduced && (!st.armed || st.period != cursorFrameInterval) {
			t.Error("the landing keeps animating after the arrival")
		}
		c.postWait(func() {
			c.ui.glide(0, origin, Rect{Left: 10, Top: 500, Right: 30, Bottom: 520}, "", GlideFull, make(chan struct{}))
		}, time.Second)
		clock.set(t0.Add(p.arrive + 45*time.Millisecond))
		c.postWait(func() { c.ui.tick() }, time.Second)
		if st := view.state(); reduced != (st.needle == 0) {
			t.Errorf("reduced %v: mid-flight the cursor is %v of the way into the needle", reduced, st.needle)
		}
		c.Close()
	}
}

func TestTravelIsBoundedWhenTheUIThreadNeverRuns(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	never := func(func()) error { <-block; return nil } // a wedged UI thread
	c := newAgentCursor(never, &fakeCursorView{}, time.Now)

	origin := Rect{Right: 1920, Bottom: 1040}
	target := Rect{Left: 10, Top: 10, Right: 20, Bottom: 20}
	bound := c.travelBound(origin, target, GlideFull)
	if want := 2*travelTime(2*rectCentre(origin).dist(rectCentre(target)), 1, testPace) + cursorTravelSlack; bound != want {
		t.Fatalf("bound = %v, want about twice the travel time (%v)", bound, want)
	}
	for i := 0; i < 2; i++ { // the second call queues behind the first
		start := time.Now()
		c.Travel(origin, target, "click")
		if el := time.Since(start); el < bound-5*time.Millisecond || el > bound+250*time.Millisecond {
			t.Errorf("call %d: Travel returned after %v, want the bound %v", i, el, bound)
		}
	}
	// Click never blocks either.
	start := time.Now()
	c.Click(target)
	if el := time.Since(start); el > 50*time.Millisecond {
		t.Errorf("Click blocked for %v", el)
	}
}

func TestTravelReturnsAtOnceWhenTheUIThreadRefuses(t *testing.T) {
	refuse := func(func()) error { return errUIThreadClosed }
	c := newAgentCursor(refuse, &fakeCursorView{}, time.Now)
	defer c.Close()
	start := time.Now()
	c.Travel(Rect{Right: 1920, Bottom: 1040}, Rect{Left: 10, Top: 10, Right: 20, Bottom: 20}, "x")
	if el := time.Since(start); el > 100*time.Millisecond {
		t.Errorf("Travel waited %v on a UI thread that refused the job", el)
	}
}

func TestTravelSupersededReleasesTheEarlierWait(t *testing.T) {
	view := &fakeCursorView{}
	c := newAgentCursor(inlineDo, view, (&fakeClock{t: t0}).now)
	defer c.Close()
	first := make(chan struct{})
	c.post(func() {
		c.ui.glide(0, Rect{Right: 1000, Bottom: 800}, Rect{Left: 10, Top: 10, Right: 20, Bottom: 20}, "", GlideFull, first)
	})
	second := make(chan struct{})
	c.post(func() {
		c.ui.glide(0, Rect{Right: 1000, Bottom: 800}, Rect{Left: 900, Top: 700, Right: 920, Bottom: 720}, "", GlideFull, second)
	})
	select {
	case <-first:
	case <-time.After(time.Second):
		t.Fatal("a superseded travel must release its waiter")
	}
	select {
	case <-second:
		t.Error("the new travel is still in flight")
	default:
	}
}

func TestHideWhileHidesFirstAndRestoresAfterPanic(t *testing.T) {
	view := &fakeCursorView{}
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()

	target := Rect{Left: 100, Top: 100, Right: 140, Bottom: 120}
	c.Click(target)
	waitFor(t, "the click to show", func() bool { return view.state().cursor })

	func() {
		defer func() { _ = recover() }()
		c.HideWhile(func() {
			s := view.state()
			if s.cursor || s.effects {
				t.Errorf("f ran before the cursor was hidden: %+v", s)
			}
			if s.composes != 1 {
				t.Errorf("the hide must be composed off the screen before f runs (composes = %d)", s.composes)
			}
			panic("capture failed")
		})
	}()
	waitFor(t, "the cursor to be restored after a panicking f", func() bool { return view.state().cursor })

	// Nested: the inner restore does not show it while the outer runs.
	c.HideWhile(func() {
		c.HideWhile(func() {})
		time.Sleep(20 * time.Millisecond) // let the inner restore run
		if view.state().cursor {
			t.Error("an inner HideWhile's restore showed the cursor inside the outer one")
		}
	})
	waitFor(t, "the outer restore", func() bool { return view.state().cursor })

	// Frames while hidden are not shown.
	c.HideWhile(func() {
		clock.set(t0.Add(50 * time.Millisecond))
		c.post(func() { c.ui.tick() })
		time.Sleep(20 * time.Millisecond)
		if view.state().cursor {
			t.Error("a frame during HideWhile showed the cursor")
		}
	})
}

func TestNilAgentCursorIsSafe(t *testing.T) {
	var c *AgentCursor
	c.Travel(Rect{}, Rect{Right: 10, Bottom: 10}, "x")
	c.Click(Rect{Right: 10, Bottom: 10})
	ran := false
	c.HideWhile(func() { ran = true })
	if !ran {
		t.Error("a nil cursor's HideWhile must still run f")
	}
	c.Close()
}

func TestCloseIsIdempotentAndStopsTheCursor(t *testing.T) {
	view := &fakeCursorView{}
	c := newAgentCursor(inlineDo, view, (&fakeClock{t: t0}).now)
	c.Close()
	c.Close()
	if !view.state().destroyed {
		t.Error("Close destroys the windows")
	}
	start := time.Now()
	c.Travel(Rect{Right: 1920, Bottom: 1040}, Rect{Left: 1, Top: 1, Right: 2, Bottom: 2}, "x")
	c.Click(Rect{Right: 1, Bottom: 1})
	ran := false
	c.HideWhile(func() { ran = true })
	if !ran || time.Since(start) > 100*time.Millisecond {
		t.Error("calls after Close return at once (HideWhile still runs f)")
	}
}

func TestNewAgentCursorIsRefusedOffline(t *testing.T) {
	if LiveDesktopGuard() == nil {
		t.Skip("the user's e2e opt-in allows windows; this checks the offline refusal")
	}
	ran := false
	_, err := NewAgentCursor(func(job func()) error { ran = true; job(); return nil })
	if !errors.Is(err, ErrLiveDesktopInTest) {
		t.Errorf("NewAgentCursor in a test binary = %v, want ErrLiveDesktopInTest", err)
	}
	if ran {
		t.Error("no window job may run in an offline test")
	}
	if _, err := NewAgentCursor(nil); err == nil {
		t.Error("a nil UI thread is an error")
	}
}

func hopFrames(reduced bool) (frames []cursorFrame, landed time.Duration) {
	m := cursorModel{idle: time.Hour}
	start := Rect{Left: 200, Top: 120, Right: 240, Bottom: 140}
	target := Rect{Left: 1380, Top: 380, Right: 1460, Bottom: 412}
	m.startClick(t0.Add(-time.Second), start, 1, true)
	m.appear = t0.Add(-time.Hour)
	m.startGlide(t0, start, target, 1, reduced, GlideFull)
	landed = m.path.dur
	for el := time.Duration(0); el <= landed+cursorLandHold+cursorRegrow+40*time.Millisecond; el += cursorFrameInterval {
		frames = append(frames, m.advance(t0.Add(el)))
	}
	return frames, landed
}

func TestTheTagSmearsInFlightSquashesOnLandingAndRestsWhole(t *testing.T) {
	pill := Rect{Left: 13, Top: 16, Right: 73, Bottom: 38}
	frames, landed := hopFrames(false)
	at := func(el time.Duration) tagPose { return tagPoseFor(frames[el/cursorFrameInterval], pill, 1) }
	if p := at(0); p != tagAtRest {
		t.Errorf("before the hop the tag is at rest: %+v", p)
	}
	mid := frames[landed/2/cursorFrameInterval]
	if p := at(landed / 2); p.Stretch <= 1.2 || p.Thin >= 1 || p.Heading != mid.Heading || mid.Needle != 1 {
		t.Errorf("mid-hop the tag stretches along the needle's heading and thins across it: %+v for %+v", p, mid)
	}
	if p := at(landed + cursorLandHold/2); p.Grow >= 0.9 || p.Stretch != 1 || p.Thin != 1 {
		t.Errorf("while the dot holds the tag is squashed and no longer smeared: %+v", p)
	}
	over := 0.0
	for el := landed + cursorLandHold; el < landed+cursorLandHold+cursorRegrow; el += cursorFrameInterval {
		over = math.Max(over, at(el).Grow)
	}
	if over <= 1 {
		t.Errorf("the tag springs back past its size with the arrow, at most %v", over)
	}
	if p := tagPoseFor(frames[len(frames)-1], pill, 1); p != tagAtRest {
		t.Errorf("after the spring the tag is at rest: %+v", p)
	}
	still, _ := hopFrames(true)
	for i, f := range still {
		if p := tagPoseFor(f, pill, 1); p != tagAtRest {
			t.Fatalf("with animations off the tag only moves, frame %d: %+v", i, p)
		}
	}
}

func TestTheSmearedTagTrailsBehindItsLeadingEndInsideTheWindow(t *testing.T) {
	for _, scale := range []float64{1, 2} {
		look := cursorLook{Scale: scale, Name: "claude", Pill: Rect{
			Left: scaled(cursorPillOffsetX, scale), Top: scaled(cursorPillOffsetY, scale),
			Right: scaled(cursorPillOffsetX+60, scale), Bottom: scaled(cursorPillOffsetY+cursorPillHeight, scale),
		}}
		l := layoutCursorWindow(look)
		base := newSurface(l.W, l.H)
		base.drawPill(l.Pill, scale, agentFill)
		inked := func(s *surface) Rect {
			r := Rect{Left: l.W, Top: l.H}
			for y := range s.h {
				for x := range s.w {
					if p := s.pix[y*s.w+x]; p>>24 == 0xFF && colourDist(p, agentFill) < 8 {
						r = Rect{Left: min(r.Left, int32(x)), Top: min(r.Top, int32(y)), Right: max(r.Right, int32(x)+1), Bottom: max(r.Bottom, int32(y)+1)}
					}
				}
			}
			return r
		}
		rest := inked(&base)
		for _, h := range []fpoint{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
			f := cursorFrame{Size: arrowGrowMax(), Needle: 1, NeedleLen: cursorNeedleMax * scale, NeedleWidth: cursorNeedleRest * (1 - cursorNeedleThin) * scale, Heading: h}
			pose := tagPoseFor(f, look.Pill, scale)
			out := newSurface(l.W, l.H)
			out.drawTag(base.pix, pillShadowBounds(l.Pill, scale), l.Pill, l.Tip, pose)
			got := inked(&out)
			along := func(r Rect) (lead, trail float64) {
				switch h {
				case fpoint{X: 1}:
					return float64(r.Right), float64(r.Width())
				case fpoint{X: -1}:
					return float64(-r.Left), float64(r.Width())
				case fpoint{Y: 1}:
					return float64(r.Bottom), float64(r.Height())
				}
				return float64(-r.Top), float64(r.Height())
			}
			leadRest, lenRest := along(rest)
			lead, length := along(got)
			still := tagPose{Grow: pose.Grow, Stretch: 1, Thin: 1}
			plain := newSurface(l.W, l.H)
			plain.drawTag(base.pix, pillShadowBounds(l.Pill, scale), l.Pill, l.Tip, still)
			leadStill, _ := along(inked(&plain))
			if math.Abs(lead-leadStill) > 2 || length < lenRest+0.3*cursorNeedleMax*scale*cursorTagSmear {
				t.Errorf("scale %v heading %+v: the tag's leading end sits at %v (unsmeared %v, at rest %v) and it is %v long (at rest %v): want the end held and a trail", scale, h, lead, leadStill, leadRest, length, lenRest)
			}
			edge := 0
			for x := range out.w {
				edge += int(out.pix[x]>>24) + int(out.pix[(out.h-1)*out.w+x]>>24)
			}
			for y := range out.h {
				edge += int(out.pix[y*out.w]>>24) + int(out.pix[y*out.w+out.w-1]>>24)
			}
			if edge != 0 {
				t.Errorf("scale %v heading %+v: the smeared tag reaches the window's edge, where it would be cut", scale, h)
			}
		}
	}
}
