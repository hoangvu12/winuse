package win

// The Agent Cursor's offline tests (headless ticket 03): the motion
// (easing, path, duration), the layout (pill placement and flips,
// ellipsizing, DPI scaling), the pixels (premultiply, compositing, the
// text blend, shapes), the timeline (ripple, outline, label reveal, idle
// fade) and the
// controller's waits with a fake view and fake UI threads. No window is
// created: NewAgentCursor itself is refused inside the test binary.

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

var testWork = Rect{Right: 1920, Bottom: 1040}

const deg = math.Pi / 180

func TestCursorPathEndpointsAreExact(t *testing.T) {
	for _, tc := range []struct {
		from, to fpoint
		reduced  bool
	}{
		{fpoint{X: 113.5, Y: 907.25}, fpoint{X: 1801, Y: 64}, false},
		{fpoint{X: 113.5, Y: 907.25}, fpoint{X: 1801, Y: 64}, true},
		{fpoint{X: 500, Y: 500}, fpoint{X: 560, Y: 540}, false},
	} {
		p := newCursorGlide(tc.from, tc.to, testWork, 1, tc.reduced, GlideFull)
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

// TestAHookLeavesAndArrivesTipFirst: a long move sets off the way the
// arrow's tip points and comes into the target tip first, turning
// smoothly on the way, and never leaves the monitor's work area.
func TestAHookLeavesAndArrivesTipFirst(t *testing.T) {
	for _, tc := range []struct{ from, to fpoint }{
		{fpoint{200, 900}, fpoint{1600, 200}},
		{fpoint{1700, 100}, fpoint{150, 950}},
		{fpoint{100, 500}, fpoint{1800, 500}},
		{fpoint{960, 30}, fpoint{960, 1000}},
	} {
		p := newCursorGlide(tc.from, tc.to, testWork, 1, false, GlideFull)
		if a := p.tipAngle(time.Millisecond); math.Abs(a) > 8*deg {
			t.Errorf("%+v→%+v: it sets off turned %.1f°, want tip first", tc.from, tc.to, a/deg)
		}
		if a := p.tipAngle(p.dur - time.Millisecond); math.Abs(a) > 8*deg {
			t.Errorf("%+v→%+v: it arrives turned %.1f°, want tip first", tc.from, tc.to, a/deg)
		}
		peak := 0.0
		for el := time.Duration(0); el <= p.dur; el += cursorFrameInterval {
			pt := p.at(p.progress(el))
			if pt.X < float64(testWork.Left) || pt.X > float64(testWork.Right) || pt.Y < float64(testWork.Top) || pt.Y > float64(testWork.Bottom) {
				t.Fatalf("%+v→%+v: at %v the tip %+v leaves the work area", tc.from, tc.to, el, pt)
			}
			peak = math.Max(peak, math.Abs(p.tipAngle(el)))
		}
		if peak < 10*deg {
			t.Errorf("%+v→%+v: the arrow turns at most %.1f° on the way, want it to follow the path", tc.from, tc.to, peak/deg)
		}
	}
	if wrapAngle(3*math.Pi/2) != -math.Pi/2 || wrapAngle(-3*math.Pi/2) != math.Pi/2 || wrapAngle(0.5) != 0.5 {
		t.Error("wrapAngle wraps into (−π, π]")
	}
}

// TestAHookSwingsWiderAgainstTheHeading: a move against the arrow's
// heading (down and right) bows out far wider than one along it, to turn
// round.
func TestAHookSwingsWiderAgainstTheHeading(t *testing.T) {
	bow := func(from, to fpoint) float64 {
		p := newCursorGlide(from, to, testWork, 1, false, GlideFull)
		d := from.dist(to)
		dx, dy := to.X-from.X, to.Y-from.Y
		far := 0.0
		for i := 0; i <= 1000; i++ {
			pt := p.at(float64(i) / 1000)
			far = math.Max(far, math.Abs((pt.X-from.X)*dy-(pt.Y-from.Y)*dx)/d)
		}
		return far / d
	}
	along, against := bow(fpoint{1500, 900}, fpoint{500, 200}), bow(fpoint{500, 200}, fpoint{1500, 900})
	if against < 1.5*along {
		t.Errorf("against the heading the path bows %.1f %% of the distance, along it %.1f %%", 100*against, 100*along)
	}
}

// TestAShortHopScootsStraight: a hop shorter than cursorScootReach
// logical pixels goes straight, tilting a little on the way and upright
// at both ends, without stretching or a trail.
func TestAShortHopScootsStraight(t *testing.T) {
	from, to := fpoint{400, 400}, fpoint{520, 400}
	p := newCursorGlide(from, to, testWork, 1, false, GlideFull)
	peak := 0.0
	for el := time.Duration(0); el <= p.dur; el += time.Millisecond {
		if pt := p.at(p.progress(el)); math.Abs(pt.Y-400) > 1e-9 || pt.X < from.X || pt.X > to.X {
			t.Fatalf("at %v the hop is at %+v, off the straight line", el, pt)
		}
		if p.morphAt(el) != 0 || trailPoints(p, el, 1) != nil {
			t.Fatalf("at %v the hop stretches or trails", el)
		}
		peak = math.Max(peak, math.Abs(p.tipAngle(el)))
	}
	if p.tipAngle(0) != 0 || p.tipAngle(p.dur) != 0 {
		t.Error("the hop is upright at both ends")
	}
	if peak < 10*deg || peak > cursorScootTilt+1e-9 {
		t.Errorf("the hop tilts at most %.1f°, want a visible tilt up to %.1f°", peak/deg, cursorScootTilt/deg)
	}
	if hi := newCursorGlide(fpoint{}, fpoint{X: 250}, testWork, 2, false, GlideFull); hi.kind != scootPath {
		t.Error("the reach is logical: 250 physical px at 200 % is a short hop")
	}
	if lo := newCursorGlide(fpoint{}, fpoint{X: 250}, testWork, 1, false, GlideFull); lo.kind != hookPath {
		t.Error("250 px at 100 % is a long move")
	}
}

// TestTravelTimeGrowsWithDistance: a travel takes longer the farther it
// goes, within its bounds, counted in logical pixels; with Windows'
// animations off it is a short straight move that neither turns nor
// stretches.
func TestTravelTimeGrowsWithDistance(t *testing.T) {
	prev := time.Duration(0)
	for d := 1.0; d < 1e5; d *= 1.3 {
		got := travelTime(d, 1)
		if got < prev || got < cursorTravelMin || got > cursorTravelMax {
			t.Fatalf("%v px takes %v: must grow within [%v, %v]", d, got, cursorTravelMin, cursorTravelMax)
		}
		prev = got
	}
	if travelTime(800, 1) <= travelTime(200, 1) {
		t.Error("800 px takes no longer than 200 px")
	}
	if travelTime(1800, 2) != travelTime(900, 1) {
		t.Errorf("1800 px at 200 %% takes %v, 900 px at 100 %% %v: want the same", travelTime(1800, 2), travelTime(900, 1))
	}
	r := newCursorGlide(fpoint{}, fpoint{X: 1000, Y: 500}, testWork, 1, true, GlideFull)
	if r.dur != cursorReducedTravel {
		t.Errorf("with animations off a travel takes %v, want %v", r.dur, cursorReducedTravel)
	}
	for i := 0; i <= 100; i++ {
		pt := r.at(float64(i) / 100)
		if s := minimumJerk(float64(i) / 100); math.Abs(pt.X-1000*s) > 1e-9 || math.Abs(pt.Y-500*s) > 1e-9 {
			t.Fatalf("a reduced travel is straight and minimum-jerk: %+v at %d %%", pt, i)
		}
	}
	if tiny := newCursorGlide(fpoint{X: 5, Y: 5}, fpoint{X: 6, Y: 5}, testWork, 1, false, GlideFull); tiny.dur != 0 {
		t.Errorf("a hop under two pixels takes %v, want nothing to animate", tiny.dur)
	}
}

func TestABatchGlideIsTheFullOneInHalfTheTime(t *testing.T) {
	for d := 1.0; d < 1e5; d *= 1.3 {
		full := travelTime(d, 1)
		if got := glideTime(full, GlideFull); got != full {
			t.Fatalf("GlideFull at %v px takes %v, want the full %v", d, got, full)
		}
		if got, want := glideTime(full, GlideBatch), max(full/2, cursorBatchGlideFloor); got != want {
			t.Fatalf("GlideBatch at %v px takes %v, want %v", d, got, want)
		}
	}
	if got := glideTime(0, GlideBatch); got != 0 {
		t.Errorf("nothing to glide takes %v in a Batch", got)
	}
	if r := newCursorGlide(fpoint{}, fpoint{X: 2000}, testWork, 1, true, GlideBatch); r.dur != cursorReducedTravel {
		t.Errorf("with animations off a Batch glide takes %v, want %v", r.dur, cursorReducedTravel)
	}
}

// TestABatchGlideKeepsThePath: a GlideBatch is the same path played
// faster: the tip is at the same place at the same fraction of the travel,
// arrives at the same fraction and turns along the way.
func TestABatchGlideKeepsThePath(t *testing.T) {
	from, to := fpoint{200, 700}, fpoint{1400, 300}
	full := newCursorGlide(from, to, testWork, 1, false, GlideFull)
	fast := newCursorGlide(from, to, testWork, 1, false, GlideBatch)
	if fast.dur != glideTime(full.dur, GlideBatch) || fast.dur >= full.dur {
		t.Fatalf("the Batch glide takes %v, the full one %v", fast.dur, full.dur)
	}
	for i := 0; i <= 100; i++ {
		u := float64(i) / 100
		if a, b := full.at(u), fast.at(u); a.dist(b) > 1e-9 {
			t.Fatalf("at %d %% the full glide is at %+v, the Batch glide at %+v", i, a, b)
		}
	}
	ff, fb := full.progress(full.arrive), fast.progress(fast.arrive)
	if math.Abs(ff-fb) > 2*float64(time.Millisecond)/float64(fast.dur) {
		t.Errorf("arrivals at %.3f and %.3f of the travel, want the same", ff, fb)
	}
	turned := 0.0
	for el := time.Duration(0); el < fast.dur; el += time.Millisecond {
		turned = math.Max(turned, math.Abs(fast.tipAngle(el)))
	}
	if turned < 10*deg {
		t.Errorf("the Batch glide turns at most %.1f°, want it to follow the path", turned/deg)
	}
}

// TestGlideAsReleasesAtTheShorterArrival: the controller plays a
// GlideBatch with its own duration, releases the waiter at its arrival, and
// bounds the wait by twice the Batch glide.
func TestGlideAsReleasesAtTheShorterArrival(t *testing.T) {
	view := &fakeCursorView{}
	clock := &fakeClock{t: t0}
	c := newAgentCursor(inlineDo, view, clock.now)
	defer c.Close()
	origin := Rect{Right: 1920, Bottom: 1040}
	target := Rect{Left: 1700, Top: 50, Right: 1800, Bottom: 90}
	full, fast := c.travelBound(origin, target, GlideFull), c.travelBound(origin, target, GlideBatch)
	if fast >= full || fast < 2*cursorBatchGlideFloor {
		t.Errorf("the Batch glide's bound is %v, the full one's %v", fast, full)
	}
	done := make(chan struct{})
	c.postWait(func() { c.ui.glide(0, origin, target, "", GlideBatch, done) }, time.Second)
	var p cursorPath
	c.postWait(func() { p = c.ui.model.path }, time.Second)
	if want := newCursorGlide(rectCentre(origin), rectCentre(target), testWork, 1, false, GlideBatch).dur; p.dur != want {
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

// TestTheArrowStretchesWithSpeedAndSquashesOnLanding: on a long move the
// arrow stretches along its heading as it speeds up and relaxes as it
// slows, squashes once as it lands, then rests still; with Windows'
// animations off it neither stretches nor turns.
func TestTheArrowStretchesWithSpeedAndSquashesOnLanding(t *testing.T) {
	origin := Rect{Left: 100, Top: 900, Right: 100, Bottom: 900}
	target := Rect{Left: 1590, Top: 190, Right: 1610, Bottom: 210}
	var m cursorModel
	m.startGlide(t0, origin, target, testWork, 1, false, GlideFull)
	dur := m.path.dur
	var morph []float64
	for el := time.Millisecond; el < dur; el += time.Millisecond {
		f := m.advance(t0.Add(el))
		if f.Morph < 0 || f.Morph > 1 {
			t.Fatalf("at %v the morph is %v, want within [0, 1]", el, f.Morph)
		}
		morph = append(morph, f.Morph)
	}
	peak, peakAt := 0.0, 0
	for i, v := range morph {
		if v > peak {
			peak, peakAt = v, i
		}
	}
	if morph[0] > 0.2 || morph[len(morph)-1] > 0.2 {
		t.Errorf("the arrow stretches %.2f setting off and %.2f arriving, want little: it starts and ends slow", morph[0], morph[len(morph)-1])
	}
	if peak < 0.5 || peakAt == 0 || peakAt >= len(morph)-1 {
		t.Errorf("the stretch peaks at %.2f, %v in, want a clear stretch mid-travel", peak, time.Duration(peakAt+1)*time.Millisecond)
	}
	end := t0.Add(dur)
	if f := m.advance(end); f.Tip != rectCentre(target) {
		t.Errorf("the travel lands exactly on the target: %+v", f.Tip)
	}
	if f := m.advance(end.Add(30 * time.Millisecond)); f.Morph >= 0 {
		t.Errorf("30 ms after landing the morph is %v, want a squash", f.Morph)
	}
	rest := end.Add(max(cursorLandSpan, cursorThinkSpan))
	if f := m.advance(rest); f.Morph != 0 || f.Angle != 0 || f.Tip != rectCentre(target) {
		t.Errorf("after settling the arrow rests upright on the target: %+v", f)
	}

	var r cursorModel
	r.startGlide(t0, origin, target, testWork, 1, true, GlideFull)
	for el := time.Duration(0); el <= r.path.dur+time.Second; el += time.Millisecond {
		if f := r.advance(t0.Add(el)); f.Morph != 0 || f.Angle != 0 {
			t.Fatalf("with animations off, at %v the arrow is morphed %v and turned %v", el, f.Morph, f.Angle)
		}
	}
}

// TestPressSqueezesAndSettles: 1 → 0.93 → 1.03 → 1 over 667 ms, at 35 %
// and 60 % of it.
func TestPressSqueezesAndSettles(t *testing.T) {
	at := func(f float64) float64 {
		return pressScale(time.Duration(f * float64(cursorPressDuration)))
	}
	if pressScale(0) != 1 || pressScale(cursorPressDuration) != 1 || pressScale(-time.Second) != 1 {
		t.Error("the press starts and ends at 1")
	}
	if math.Abs(at(0.35)-0.93) > 1e-6 || math.Abs(at(0.6)-1.03) > 1e-6 {
		t.Errorf("the press is %v at 35 %% and %v at 60 %%, want 0.93 and 1.03", at(0.35), at(0.6))
	}
	lo, hi := 2.0, 0.0
	for el := time.Duration(0); el <= cursorPressDuration; el += time.Millisecond {
		v := pressScale(el)
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	if math.Abs(lo-0.93) > 1e-6 || math.Abs(hi-1.03) > 1e-6 {
		t.Errorf("the press ranges %v–%v, want 0.93–1.03", lo, hi)
	}
}

// TestTrailFollowsBehindTheTip: the last cursorTrailSpan of path, cut
// cursorTrailBehind px short of the tip.
func TestTrailFollowsBehindTheTip(t *testing.T) {
	p := newCursorGlide(fpoint{0, 500}, fpoint{1200, 500}, testWork, 1, false, GlideFull)
	el := p.dur / 2
	pts := trailPoints(p, el, 1)
	if len(pts) < 2 {
		t.Fatal("mid-travel the trail has points")
	}
	tip := p.at(p.progress(el))
	if d := pts[len(pts)-1].dist(tip); math.Abs(d-cursorTrailBehind) > 0.5 {
		t.Errorf("the trail's head is %.2f px from the tip, want %v", d, cursorTrailBehind)
	}
	if tail := p.at(p.progress(el - cursorTrailSpan)); pts[0] != tail {
		t.Errorf("the trail's tail = %+v, want the tip of %v ago %+v", pts[0], cursorTrailSpan, tail)
	}
	if trailPoints(p, 0, 1) != nil || trailPoints(p, p.dur+time.Second, 1) != nil {
		t.Error("a still cursor has no trail")
	}
}

// TestTheTrailShowsOnALongMove: the controller shows the trail behind a
// long move by default, and never with Windows' animations off.
func TestTheTrailShowsOnALongMove(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		view := &fakeCursorView{}
		view.s.reduced = reduced
		clock := &fakeClock{t: t0}
		c := newAgentCursor(inlineDo, view, clock.now)
		origin := Rect{Left: 100, Top: 900, Right: 100, Bottom: 900}
		target := Rect{Left: 1700, Top: 50, Right: 1800, Bottom: 90}
		c.postWait(func() { c.ui.glide(0, origin, target, "", GlideFull, make(chan struct{})) }, time.Second)
		clock.set(t0.Add(60 * time.Millisecond))
		c.postWait(func() { c.ui.tick() }, time.Second)
		if got := view.state().trail; got == reduced {
			t.Errorf("reduced %v: mid-travel the trail shows %v", reduced, got)
		}
		c.Close()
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

// TestArrowShapeAndBounds: the tip at the hotspot, the wings at
// cursorArrowWingTop and cursorArrowWingBottom, the back curving in toward
// the tip by about cursorArrowNotch, its corners rounded; the bounds hold
// it turned any way, pressed and morphed, with its rim, shadow and fog.
func TestArrowShapeAndBounds(t *testing.T) {
	a, b := cursorArrowWingTop, cursorArrowWingBottom
	for _, scale := range []float64{1, 1.5, 2} {
		pts := arrowPoints(scale)
		minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, p := range pts {
			minX, minY = math.Min(minX, p.X), math.Min(minY, p.Y)
			maxX, maxY = math.Max(maxX, p.X), math.Max(maxY, p.Y)
		}
		if minX < 0 || minY < 0 || minX > 0.5*scale || minY > 0.5*scale {
			t.Errorf("scale %v: the outline starts at (%.2f, %.2f), want just inside the tip", scale, minX, minY)
		}
		if w, h := maxX/scale, maxY/scale; w > a.X || w < a.X-1.5 || h > b.Y || h < b.Y-1.5 {
			t.Errorf("scale %v: the arrow spans %.1f×%.1f logical px, want just inside its wings", scale, w, h)
		}
		mid := fpoint{X: (a.X + b.X) / 2 * scale, Y: (a.Y + b.Y) / 2 * scale}
		if d := polygonSD(pts, mid.X, mid.Y) / scale; d < cursorArrowNotch || d > cursorArrowNotch+1 {
			t.Errorf("scale %v: the back's middle is %.2f px in, want about %v", scale, d, cursorArrowNotch)
		}
		r := float64(arrowReach(scale))
		bd := arrowBounds(scale)
		if float64(-bd.Left) != r || float64(bd.Right) != r+1 || bd.Width() != bd.Height() {
			t.Errorf("scale %v: bounds %+v, want a square of reach %v about the tip", scale, bd, r)
		}
		for _, p := range pts {
			if (math.Hypot(p.X, p.Y)+arrowOutset(scale))*arrowGrowMax() > r {
				t.Fatalf("scale %v: %+v with its rim, shadow and fog leaves the reach %v", scale, p, r)
			}
		}
	}
	if a := cursorTipAxis / deg; a < -137 || a > -134 {
		t.Errorf("the arrow's axis is %.1f°, want about −135° (the diagonal back to the tip)", a)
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

func TestArrowPixels(t *testing.T) {
	for _, scale := range []float64{1, 1.5, 2} {
		m := newArrowMaster(scale, cursorAccent)
		r := arrowReach(scale)
		n := int(2*r) + 1
		draw := func(angle, press, morph float64) *surface {
			s := &surface{w: n, h: n, pix: make([]uint32, n*n)}
			s.drawArrowSprite(&m, fpoint{X: float64(r), Y: float64(r)}, angle, press, morph, Rect{Right: int32(n), Bottom: int32(n)})
			return s
		}
		s := draw(0, 1, 0)
		pts := arrowPoints(scale)
		c := float64(r)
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
					if d := colourDist(p, cursorArrowFill); p>>24 != 0xFF || d > 3 {
						t.Fatalf("scale %v: fill pixel (%d,%d) = %#08x, want the ink %v", scale, x, y, p, cursorArrowFill)
					}
				case sd > 0.75 && sd < rim-0.75:
					rims++
					if p>>24 != 0xFF || p&0xFF < 0xE8 || p>>8&0xFF < 0xE8 || p>>16&0xFF < 0xE8 {
						t.Fatalf("scale %v: rim pixel (%d,%d) = %#08x, want white", scale, x, y, p)
					}
				}
			}
		}
		if fills == 0 || (scale >= 2 && rims == 0) {
			t.Errorf("scale %v: %d fill and %d rim pixels; want some of each", scale, fills, rims)
		}
		// Outside the rim the fog is the accent lifted toward white, fading
		// with the distance.
		fog := mixColor(cursorAccent, cursorRimColor, cursorFogLift)
		above := func(k float64) uint32 { return s.pix[int(c-rim-k*scale)*n+int(c+3*scale)] }
		if p := above(2); colourDist(p, fog) > 16 {
			t.Errorf("scale %v: the fog above the tip = %#08x, want %v", scale, p, fog)
		}
		if a2, a8, a16 := above(2)>>24, above(8)>>24, above(16)>>24; a2 <= a8 || a8 <= a16 || a16 == 0 {
			t.Errorf("scale %v: the fog's alpha 2, 8 and 16 px out = %d, %d, %d; want fading", scale, a2, a8, a16)
		}
		if p := s.pix[0]; p != 0 {
			t.Errorf("scale %v: the box's corner = %#08x, want transparent", scale, p)
		}
		// The arrow is symmetric about its diagonal; the shadow falls down,
		// so below the diagonal is darker than its mirror above it.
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
		// Turned a quarter clockwise about the tip, each pixel is the
		// upright one at (x, y) moved to (−y, x).
		turned := draw(math.Pi/2, 1, 0)
		body := func(s *surface, x, y int) uint32 { return s.pix[(int(r)+y)*n+int(r)+x] >> 24 }
		var off, all float64
		for y := -int(r) + 1; y < int(r); y++ {
			for x := -int(r) + 1; x < int(r); x++ {
				a, b := float64(body(s, x, y)), float64(body(turned, -y-1, x))
				off += math.Abs(a - b)
				all += a
			}
		}
		if off > 0.03*all {
			t.Errorf("scale %v: turned a quarter, %.1f %% of the arrow's weight moved elsewhere", scale, 100*off/all)
		}
		d := int(5 * scale)
		if body(s, d, d) != 0xFF || body(turned, -d-1, d) != 0xFF {
			t.Errorf("scale %v: turned 90° clockwise the body below-right of the tip swings below-left", scale)
		}
		weight := func(s *surface) (w float64) {
			for _, p := range s.pix {
				w += float64(p >> 24)
			}
			return w
		}
		if weight(draw(0, 0.93, 0)) >= weight(s) {
			t.Errorf("scale %v: pressed to 93 %% the arrow shrinks toward its tip", scale)
		}
		// Morphed, the ink stretches along the arrow's diagonal and narrows
		// across it; a negative morph squashes it.
		spread := func(s *surface) float64 {
			var sa, sc float64
			for y := 0; y < n; y++ {
				for x := 0; x < n; x++ {
					if p := s.pix[y*n+x]; p>>24 == 0xFF && colourDist(p, cursorArrowFill) < 40 {
						dx, dy := float64(x)-c, float64(y)-c
						sa += (dx + dy) * (dx + dy)
						sc += (dx - dy) * (dx - dy)
					}
				}
			}
			return sa / sc
		}
		if st, up, sq := spread(draw(0, 1, 1)), spread(s), spread(draw(0, 1, -cursorLandDepth)); st <= up*1.2 || sq >= up {
			t.Errorf("scale %v: the ink's length across its width is %.2f stretched, %.2f upright, %.2f squashed", scale, st, up, sq)
		}
	}
}

// colourDist is how far premultiplied p, unpremultiplied, is from c, per
// channel at most.
func colourDist(p uint32, c color.RGBA) float64 {
	a := float64(p >> 24)
	if a == 0 {
		return 255
	}
	ch := func(v uint32, want uint8) float64 { return math.Abs(float64(v)/a*255 - float64(want)) }
	return max(ch(p>>16&0xFF, c.R), ch(p>>8&0xFF, c.G), ch(p&0xFF, c.B))
}

func TestDrawTrailWidensAndFadesToItsTail(t *testing.T) {
	var pts []fpoint
	for i := 0; i <= cursorTrailSegments; i++ {
		pts = append(pts, fpoint{X: 20 + 10*float64(i), Y: 30})
	}
	last := int(pts[len(pts)-1].X)
	half := int(math.Ceil(cursorTrailWidthMax / 2))
	r := trailWindowRect(pts, 1)
	if r.Left > int32(20-half) || r.Right < int32(last+half) || r.Top > int32(30-half) || r.Bottom < int32(30+half) {
		t.Errorf("the trail's window %+v must hold its widest stroke", r)
	}
	const w, h = 300, 60
	s := &surface{w: w, h: h, pix: make([]uint32, w*h)}
	s.drawTrail(pts, 1, cursorAccent, nil)
	at := func(x, y int) uint32 { return s.pix[y*w+x] >> 24 }
	head := last - 10
	if at(head, 30) <= at(60, 30) || at(head, 30) > uint32(math.Ceil(cursorTrailAlpha*255)) {
		t.Errorf("the head (%d) is stronger than the tail (%d), at most %v", at(head, 30), at(60, 30), cursorTrailAlpha)
	}
	if at(head, 32) == 0 || at(60, 32) != 0 {
		t.Error("the head is wide, the tail thin")
	}
	// No beads: along the centre line the strength never dips and rises.
	prev := uint32(0)
	for x := 30; x < head; x++ {
		if a := at(x, 30); a+1 < prev {
			t.Fatalf("the trail dims at x=%d (%d after %d)", x, a, prev)
		} else {
			prev = a
		}
	}
	if c := mixColor(cursorAccent, cursorRimColor, cursorTrailLift); colourDist(s.pix[30*w+head], c) > 3 {
		t.Errorf("the trail = %#08x, want the accent lifted toward white %v", s.pix[30*w+head], c)
	}
	if trailWindowRect(nil, 1) != (Rect{}) {
		t.Error("no trail, no window")
	}
}

// --- Timeline ---

var t0 = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func TestClickPressesTheArrowAtTheTarget(t *testing.T) {
	var m cursorModel
	window := Rect{Right: 1000, Bottom: 800}
	target := Rect{Left: 100, Top: 100, Right: 200, Bottom: 140}
	m.startGlide(t0, window, target, window, 1, false, GlideFull)
	end := t0.Add(m.path.dur)
	m.advance(end)
	m.startClick(end, target, 1, false)
	if f := m.advance(end.Add(100 * time.Millisecond)); f.Press != pressScale(100*time.Millisecond) || f.Press >= 1 || f.Tip != rectCentre(target) {
		t.Fatalf("100 ms after the click the arrow is squeezing at the target: %+v", f)
	}
	if f := m.advance(end.Add(cursorPressDuration)); f.Press != 1 || !f.Cursor || f.Opacity != 1 || f.Tip != rectCentre(target) {
		t.Errorf("after the press the arrow stays on the target at full size: %+v", f)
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
	if !f.Cursor || f.Tip != rectCentre(target) || f.Press >= 1 {
		t.Errorf("a click on a hidden cursor shows it at the target, pressing: %+v", f)
	}
}

func TestTravelStartsAtOriginWhenHiddenElseFromTheCursor(t *testing.T) {
	const idle = 6 * time.Second
	m := cursorModel{idle: idle}
	window := Rect{Left: 0, Top: 0, Right: 1000, Bottom: 800}
	a := Rect{Left: 100, Top: 100, Right: 120, Bottom: 120}
	b := Rect{Left: 700, Top: 600, Right: 720, Bottom: 620}

	m.startGlide(t0, window, a, window, 1, false, GlideFull)
	if f := m.advance(t0); f.Tip != rectCentre(window) || !f.Travelling {
		t.Fatalf("a hidden cursor starts at the Window's centre: %+v", f)
	}
	mid := t0.Add(m.path.dur / 2)
	midTip := m.advance(mid).Tip

	m.startGlide(mid, window, b, window, 1, false, GlideFull)
	if f := m.advance(mid); f.Tip != midTip {
		t.Errorf("a visible cursor sets off from its spot %+v, got %+v", midTip, f.Tip)
	}
	end := mid.Add(m.path.dur)
	if f := m.advance(end); f.Tip != rectCentre(b) || f.Travelling {
		t.Errorf("the travel ends exactly at the target's centre: %+v", f)
	}

	m.advance(end.Add(idle + cursorFadeDuration + time.Millisecond))
	later := end.Add(time.Minute)
	m.startGlide(later, window, a, window, 1, false, GlideFull)
	if f := m.advance(later); f.Tip != rectCentre(window) {
		t.Errorf("after fading out the cursor starts at the origin's centre again: %+v", f)
	}
}

func TestIdleFadeDecision(t *testing.T) {
	const idle = 6 * time.Second
	m := cursorModel{idle: idle}
	window := Rect{Right: 1000, Bottom: 800}
	target := Rect{Left: 100, Top: 100, Right: 120, Bottom: 120}
	m.startGlide(t0, window, target, window, 1, false, GlideFull)
	m.advance(t0.Add(m.path.dur))
	settled := t0.Add(m.path.dur + max(cursorLandSpan, cursorThinkSpan))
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
	n.startGlide(t0, window, target, window, 1, false, GlideFull)
	n.advance(t0.Add(time.Second))
	n.startClick(t0.Add(5*time.Second), target, 1, false)
	n.advance(t0.Add(5*time.Second + cursorPressDuration))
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
	cursor    bool
	tip       fpoint
	opacity   float64
	look      cursorLook
	angle     float64
	press     float64
	morph     float64
	trail     bool
	reduced   bool // what reducedMotion answers
	caret     bool
	caretBar  Rect
	caretOp   float64
	composes  int
	armed     bool
	period    time.Duration
	destroyed bool
	anchors   []uint64 // every raise's anchor, in order
	window    Rect     // what anchorRect answers for a Window
	away      bool     // the Window is minimized, hidden or cloaked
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
func (v *fakeCursorView) showCursor(tip fpoint, op, angle, press, morph float64, look cursorLook) {
	v.with(func(s *fakeViewState) {
		s.cursor, s.tip, s.opacity, s.look = true, tip, op, look
		s.angle, s.press, s.morph = angle, press, morph
	})
}
func (v *fakeCursorView) hideCursor() { v.with(func(s *fakeViewState) { s.cursor = false }) }
func (v *fakeCursorView) showTrail([]fpoint, float64, float64) {
	v.with(func(s *fakeViewState) { s.trail = true })
}
func (v *fakeCursorView) hideTrail() { v.with(func(s *fakeViewState) { s.trail = false }) }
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
	v.with(func(s *fakeViewState) { s.anchors = append(s.anchors, anchor) })
}
func (v *fakeCursorView) anchorRect(anchor uint64) (Rect, bool) {
	if anchor == 0 {
		return Rect{}, true
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.s.window, !v.s.away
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
	clock.set(t0.Add(cursorTravelMax))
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

// TestTravelReturnsAtTheArrival (cursor-look 01): Travel's waiter is
// released when the tip is within a pixel of the target — the Action is
// delivered then — while the follow-through still settles on screen; and
// with Windows' animations off the move is the short straight one.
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
		if st.tip.dist(rectCentre(target)) > cursorArrivalSlack || math.Abs(st.angle) > 8*deg {
			t.Errorf("reduced %v: at the arrival the tip is on the target and upright: %+v", reduced, st)
		}
		if !reduced && (!st.armed || st.period != cursorFrameInterval) {
			t.Error("the follow-through keeps animating after the arrival")
		}
		// Mid-travel a long move turns its tip (unless animations are off).
		c.postWait(func() {
			c.ui.glide(0, origin, Rect{Left: 10, Top: 500, Right: 30, Bottom: 520}, "", GlideFull, make(chan struct{}))
		}, time.Second)
		clock.set(t0.Add(p.arrive + 250*time.Millisecond))
		c.postWait(func() { c.ui.tick() }, time.Second)
		if st := view.state(); reduced != (st.angle == 0) {
			t.Errorf("reduced %v: mid-travel the arrow is turned %v", reduced, st.angle)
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
	if want := 2*travelTime(2*rectCentre(origin).dist(rectCentre(target)), 1) + cursorTravelSlack; bound != want {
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
			if s.cursor || s.trail {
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
