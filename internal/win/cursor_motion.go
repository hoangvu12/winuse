package win

// The Agent Cursor's motion and timeline: pure functions of time and
// screen points, so the path, the easing, the shape and the idle decision
// are unit-tested offline. The window side (cursor_view.go) only renders
// the frames this model produces; the controller (cursor.go) feeds it the
// clock. Every tunable value is in presence_look.go.
//
// A hop runs straight to its target, easing in and out, in a fixed time
// at the default pace. Fast enough, the arrow stretches into a needle
// along the way it goes and comes down as a dot; the dot holds a moment,
// then the arrow springs back out of the tip. A drag keeps the dot the
// whole way, and a click is a landing on the spot with a thin ring going
// out from the point.

import (
	"math"
	"time"
)

const (
	cursorReducedTravel   = 120 * time.Millisecond
	cursorBatchGlideScale = 0.5
	cursorBatchGlideFloor = 160 * time.Millisecond

	cursorFrameInterval = 8 * time.Millisecond

	cursorArrivalSlack = 1.0
	cursorSpeedStep    = 8 * time.Millisecond
)

type fpoint struct{ X, Y float64 }

func rectCentre(r Rect) fpoint {
	return fpoint{X: float64(r.Left+r.Right) / 2, Y: float64(r.Top+r.Bottom) / 2}
}

func (p fpoint) dist(q fpoint) float64 { return math.Hypot(q.X-p.X, q.Y-p.Y) }

func (p fpoint) add(q fpoint) fpoint { return fpoint{X: p.X + q.X, Y: p.Y + q.Y} }

func (p fpoint) scaled(k float64) fpoint { return fpoint{X: p.X * k, Y: p.Y * k} }

func minimumJerk(t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	return t * t * t * (10 + t*(-15+6*t))
}

func clamp01(v float64) float64 {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func smoothstep(t float64) float64 {
	t = clamp01(t)
	return t * t * (3 - 2*t)
}

// spring is an underdamped spring's way from 0 to 1 over t ∈ [0, 1],
// damping z and frequency w in units of the whole span: it leaves fast,
// passes the end and settles, nudged to rest at 1 exactly at t = 1.
func spring(t, z, w float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	wd := w * math.Sqrt(1-z*z)
	x := func(t float64) float64 {
		return 1 - math.Exp(-z*w*t)*(math.Cos(wd*t)+z/math.Sqrt(1-z*z)*math.Sin(wd*t))
	}
	return x(t) + (1-x(1))*smoothstep(t)
}

func easeInOutCubic(t float64) float64 {
	t = clamp01(t)
	if t < 0.5 {
		return 4 * t * t * t
	}
	u := 2 - 2*t
	return 1 - u*u*u/2
}

// Glide is how long a travel takes.
type Glide int

const (
	// GlideFull is a single Action's travel, and a Batch's first.
	GlideFull Glide = iota
	// GlideBatch is a Batch's later travels: the same path in
	// cursorBatchGlideScale of the time.
	GlideBatch
)

// travelTime is how long a move of length physical pixels at scale takes
// at pace: growing with the log of the distance.
func travelTime(length, scale float64, pace cursorPace) time.Duration {
	if pace.at600 <= 0 || length < 2 {
		return 0
	}
	d := length / scale
	f := math.Log1p(d/cursorPaceKnee) / math.Log1p(600/cursorPaceKnee)
	return min(max(time.Duration(float64(pace.at600)*f), pace.least), pace.most)
}

func glideTime(d time.Duration, glide Glide) time.Duration {
	if glide != GlideBatch || d <= 0 {
		return d
	}
	return max(time.Duration(float64(d)*cursorBatchGlideScale), min(cursorBatchGlideFloor, d))
}

// cursorPath is one hop from → to over dur, straight; arrive is when the
// tip first comes within a pixel of to. A drag is the dot the whole way.
type cursorPath struct {
	from, to fpoint
	dur      time.Duration
	arrive   time.Duration
	reduced  bool
	drag     bool
	scale    float64
}

// newCursorPath plans a hop from → to at scale and pace. With Windows'
// animations off it is a short plain move.
func newCursorPath(from, to fpoint, scale float64, reduced, drag bool, glide Glide, pace cursorPace) cursorPath {
	if scale <= 0 || math.IsNaN(scale) {
		scale = 1
	}
	p := cursorPath{from: from, to: to, scale: scale, reduced: reduced, drag: drag}
	d := from.dist(to)
	switch {
	case d < 2 || math.IsNaN(d):
	case reduced:
		p.dur = cursorReducedTravel
	default:
		p.dur = glideTime(travelTime(d, scale, pace), glide)
	}
	p.arrive = p.dur
	slack := cursorArrivalSlack * scale
	for el := time.Duration(0); el < p.dur; el += time.Millisecond {
		if p.at(p.progress(el)).dist(to) <= slack {
			p.arrive = el
			break
		}
	}
	return p
}

func (p cursorPath) progress(elapsed time.Duration) float64 {
	if p.dur <= 0 || elapsed >= p.dur {
		return 1
	}
	if elapsed <= 0 {
		return 0
	}
	return float64(elapsed) / float64(p.dur)
}

func (p cursorPath) at(t float64) fpoint {
	if t <= 0 {
		return p.from
	}
	if t >= 1 {
		return p.to
	}
	u := easeInOutCubic(t)
	if p.reduced {
		u = minimumJerk(t)
	}
	return fpoint{X: p.from.X + (p.to.X-p.from.X)*u, Y: p.from.Y + (p.to.Y-p.from.Y)*u}
}

func (p *cursorPath) shift(d fpoint) {
	p.from, p.to = p.from.add(d), p.to.add(d)
}

// speed is the tip's speed at elapsed, logical pixels per second.
func (p cursorPath) speed(elapsed time.Duration) float64 {
	a := p.at(p.progress(elapsed - cursorSpeedStep))
	b := p.at(p.progress(elapsed + cursorSpeedStep))
	return a.dist(b) / (2 * cursorSpeedStep.Seconds()) / p.scale
}

// heading is the move's direction, a unit vector; zero for no move.
func (p cursorPath) heading() fpoint {
	d := p.from.dist(p.to)
	if d == 0 {
		return fpoint{}
	}
	return fpoint{X: (p.to.X - p.from.X) / d, Y: (p.to.Y - p.from.Y) / d}
}

// cursorShapeAt is the cursor's shape at one moment, logical pixels: the
// arrow sized by size about its tip and rounded round of the way into the
// dot, blended needle of the way into a needle len long and width wide
// pointing along heading.
type cursorShapeAt struct {
	size, round, needle float64
	len, width          float64
	heading             fpoint
}

// shapeAt is the hop's shape at elapsed: the arrow shrinks a little as it
// leaves, stretches into the needle with the speed, no longer than the way
// already come, and comes down as the dot.
func (p cursorPath) shapeAt(elapsed time.Duration) cursorShapeAt {
	sh := cursorShapeAt{size: 1}
	if p.reduced || p.dur <= 0 {
		return sh
	}
	sh.size = 1 - (1-cursorFlightShrink)*clamp01(float64(elapsed)/float64(cursorFlightShrinkTime))
	sh.round = smoothstep((p.progress(elapsed) - cursorFlightRoundFrom) / (cursorFlightRoundTo - cursorFlightRoundFrom))
	if p.drag {
		sh.round = 1
	}
	s := clamp01(p.speed(elapsed) / cursorNeedleSpeedFull)
	sh.needle = smoothstep((s - cursorNeedleFrom) / (cursorNeedleTo - cursorNeedleFrom))
	come := p.from.dist(p.at(p.progress(elapsed))) / p.scale
	sh.len = min(cursorNeedleRest*(1+cursorNeedleStretch*s), cursorNeedleMax, come+cursorNeedleRest/2)
	sh.width = cursorNeedleRest * (1 - cursorNeedleThin*s)
	sh.heading = p.heading()
	return sh
}

// landing is the cursor elapsed after it comes down: the dot held for
// cursorLandHold, then the arrow springing back from cursorLandFrom of its
// size out of the tip; done once it is at rest.
func landing(elapsed time.Duration) (size, round float64, done bool) {
	if elapsed < cursorLandHold {
		return cursorLandFrom, 1, false
	}
	el := elapsed - cursorLandHold
	if el >= cursorRegrow {
		return 1, 0, true
	}
	g := spring(float64(el)/float64(cursorRegrow), cursorRegrowDamping, cursorRegrowFreq)
	return cursorLandFrom + (1-cursorLandFrom)*g, 1 - smoothstep(float64(el)/float64(cursorRegrowUnround)), false
}

// ringAt is a click's ring elapsed after the click: its radius in logical
// pixels, growing and slowing, and its opacity, fading out.
func ringAt(elapsed time.Duration) (radius, opacity float64) {
	t := clamp01(float64(elapsed) / float64(cursorRingSpan))
	grow := 1 - (1-t)*(1-t)*(1-t)
	return cursorRingFrom + (cursorRingTo-cursorRingFrom)*grow, cursorRingOpacity * (1 - t) * (1 - t)
}

// appearing is the arrow's scale and opacity elapsed after it appears.
func appearing(elapsed time.Duration) (scale, opacity float64) {
	if elapsed >= cursorAppearDuration {
		return 1, 1
	}
	t := clamp01(float64(elapsed) / float64(cursorAppearDuration))
	return cursorAppearFrom + (1-cursorAppearFrom)*spring(t, cursorRegrowDamping, cursorRegrowFreq), smoothstep(t * 2)
}

func fadeOpacity(elapsed time.Duration) float64 {
	return 1 - clamp01(float64(elapsed)/float64(cursorFadeDuration))
}

// cursorFrame is what one frame shows; every opacity is in [0, 1], every
// length in physical pixels.
type cursorFrame struct {
	Cursor     bool
	Tip        fpoint
	Opacity    float64
	Size       float64
	Round      float64
	Travelling bool

	Needle      float64
	NeedleLen   float64
	NeedleWidth float64
	Heading     fpoint

	Ring       bool
	RingAt     fpoint
	RingRadius float64
	RingOp     float64

	Caret    bool
	CaretBar Rect
	CaretOp  float64
}

// cursorModel is the Agent Cursor's state, advanced by the clock. It is
// pure: the controller owns one on the UI thread and calls it with
// time.Now.
type cursorModel struct {
	shown   bool
	tip     fpoint
	scale   float64
	travel  bool
	arrived bool
	path    cursorPath
	start   time.Time
	appear  time.Time
	reduced bool
	pace    *cursorPace // presence.pace when nil

	land      bool
	landStart time.Time

	ring      bool
	ringAt    fpoint
	ringStart time.Time

	caret      bool
	caretBar   Rect
	caretStart time.Time

	fading    bool
	fadeStart time.Time
	idle      time.Duration

	lastActive time.Time
}

func (m *cursorModel) idleDelay() time.Duration {
	if m.idle > 0 {
		return m.idle
	}
	return PresenceLinger()
}

// startGlide begins a move to target's centre. A hidden or fading cursor
// appears at origin's centre; a visible one sets off from where it is.
// It returns the hop's duration.
func (m *cursorModel) startGlide(now time.Time, origin, target Rect, scale float64, reduced bool, glide Glide) time.Duration {
	return m.begin(now, origin, rectCentre(target), scale, reduced, false, glide)
}

// startDrag begins a drag from where the cursor is to target's centre:
// the dot the whole way, the arrow again after the drop.
func (m *cursorModel) startDrag(now time.Time, target Rect, scale float64, reduced bool) time.Duration {
	return m.begin(now, target, rectCentre(target), scale, reduced, true, GlideFull)
}

func (m *cursorModel) begin(now time.Time, origin Rect, to fpoint, scale float64, reduced, drag bool, glide Glide) time.Duration {
	from := m.tipAt(now)
	if !m.shown || m.fading {
		from = rectCentre(origin)
		m.appear = now
	}
	m.land = false
	m.shown, m.fading = true, false
	m.scale = scale
	m.reduced = reduced
	m.tip = from
	pace := presence.pace
	if m.pace != nil {
		pace = *m.pace
	}
	m.path = newCursorPath(from, to, scale, reduced, drag, glide, pace)
	m.start = now
	m.travel = m.path.dur > 0
	m.arrived = !m.travel
	if !m.travel {
		m.tip = m.path.to
	}
	m.lastActive = now
	return m.path.dur
}

// startClick comes down as the dot where the cursor points and sends a
// ring out from there. A hidden cursor appears at target's centre first.
func (m *cursorModel) startClick(now time.Time, target Rect, scale float64, reduced bool) {
	if !m.shown || m.fading {
		m.shown, m.fading = true, false
		m.tip = rectCentre(target)
		m.travel, m.arrived = false, true
		m.scale = scale
		m.appear = now
	}
	m.reduced = reduced
	if !reduced {
		m.land, m.landStart = true, now
		m.ring, m.ringAt, m.ringStart = true, m.tipAt(now), now
	}
	m.lastActive = now
}

// hide takes the cursor off the screen at once.
func (m *cursorModel) hide() {
	m.shown, m.fading, m.travel, m.arrived, m.land, m.caret = false, false, false, true, false, false
	m.ring = false
}

// shift moves the cursor, its hop and its ring by d: its Window moved.
func (m *cursorModel) shift(d fpoint) {
	m.tip = m.tip.add(d)
	m.path.shift(d)
	m.ringAt = m.ringAt.add(d)
}

func (m *cursorModel) tipAt(now time.Time) fpoint {
	if m.travel {
		return m.path.at(m.path.progress(now.Sub(m.start)))
	}
	return m.tip
}

// advance moves the model to now and returns the frame to show.
func (m *cursorModel) advance(now time.Time) cursorFrame {
	f := cursorFrame{Size: 1}
	el := now.Sub(m.start)
	if m.travel {
		t := m.path.progress(el)
		m.tip = m.path.at(t)
		if el >= m.path.arrive {
			m.arrived = true
		}
		if t >= 1 {
			m.travel, m.arrived = false, true
			if end := m.start.Add(m.path.dur); !m.reduced && (!m.land || m.landStart.Before(end)) {
				m.land, m.landStart = true, end
			}
		}
	}
	if m.travel {
		sh := m.path.shapeAt(el)
		f.Size, f.Round, f.Needle, f.Heading = sh.size, sh.round, sh.needle, sh.heading
		f.NeedleLen, f.NeedleWidth = sh.len*m.scale, sh.width*m.scale
	} else if m.land {
		size, round, done := landing(now.Sub(m.landStart))
		m.land = !done
		f.Size, f.Round = size, round
	}
	if m.ring {
		rel := now.Sub(m.ringStart)
		if rel >= cursorRingSpan {
			m.ring = false
		} else {
			r, op := ringAt(rel)
			f.Ring, f.RingAt, f.RingRadius, f.RingOp = true, m.ringAt, r*m.scale, op
		}
	}
	if m.caret {
		cel := now.Sub(m.caretStart)
		if cel >= cursorCaretDuration {
			m.caret = false
		} else {
			f.Caret, f.CaretBar, f.CaretOp = true, m.caretBar, caretOpacity(cel)
		}
	}
	if m.idleDue(now) {
		m.fading = true
		m.fadeStart = m.lastActive.Add(m.idleDelay())
	}
	op := 1.0
	if m.fading {
		fel := now.Sub(m.fadeStart)
		if fel >= cursorFadeDuration {
			m.shown, m.fading = false, false
		}
		op = fadeOpacity(fel)
	}
	if m.shown {
		grow, in := 1.0, 1.0
		if !m.reduced {
			grow, in = appearing(now.Sub(m.appear))
		}
		f.Cursor, f.Tip, f.Opacity, f.Size = true, m.tipAt(now), op*in, f.Size*grow
	} else {
		f.Round, f.Needle = 0, 0
	}
	f.Travelling = m.travel && !m.arrived
	return f
}

func (m *cursorModel) idleDue(now time.Time) bool {
	return m.shown && !m.fading && !m.animating(now) && now.Sub(m.lastActive) >= m.idleDelay()
}

func (m *cursorModel) animating(now time.Time) bool {
	return m.travel || m.land || m.ring || m.caret || m.fading ||
		(m.shown && !m.reduced && now.Sub(m.appear) < cursorAppearDuration)
}

// nextWake is when the controller's timer should fire next: a frame
// interval while anything animates, else the idle deadline; never (false)
// once the cursor is hidden.
func (m *cursorModel) nextWake(now time.Time) (time.Duration, bool) {
	if m.animating(now) {
		return cursorFrameInterval, true
	}
	if !m.shown {
		return 0, false
	}
	return max(m.lastActive.Add(m.idleDelay()).Sub(now), cursorFrameInterval), true
}

func (m *cursorModel) visibleForTravel() bool { return m.shown && !m.fading }
