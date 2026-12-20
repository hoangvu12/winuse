package win

// The Agent Cursor's motion and timeline: pure functions of time and
// screen points, so the path, the easing, the morph and the idle decision
// are unit-tested offline. The window side (cursor_view.go) only renders
// the frames this model produces; the controller (cursor.go) feeds it the
// clock. Every tunable value is in presence_look.go.
//
// A long move is a hook: the arrow sets off the way its tip points, bows
// out to one side and comes into the target tip first again, two cubic
// segments joined at the bow's apex. The tip turns along the path and the
// arrow stretches along its heading and narrows across it with speed,
// then squashes once on landing. A short hop goes straight, the arrow
// upright with a small tilt.

import (
	"math"
	"time"
)

const (
	cursorReducedTravel   = 120 * time.Millisecond
	cursorBatchGlideScale = 0.5
	cursorBatchGlideFloor = 160 * time.Millisecond

	cursorFrameInterval = 8 * time.Millisecond

	cursorArrivalSlack  = 1.0
	cursorArcSteps      = 128
	cursorSpeedStep     = 8 * time.Millisecond
	cursorTrailBehind   = 16.0
	cursorTrailSegments = 20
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

// springEase is a critically damped spring's way from 0 to 1 over t ∈
// [0, 1], normalised to reach 1 exactly at t = 1: it leaves at rest,
// peaks early and spends its last part closing in.
func springEase(t float64) float64 {
	t = clamp01(t)
	k := cursorSpringSharpness
	f := func(x float64) float64 { return 1 - (1+k*x)*math.Exp(-k*x) }
	return f(t) / f(1)
}

func cubicBezier(x1, y1, x2, y2, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	at := func(p1, p2, u float64) float64 {
		v := 1 - u
		return 3*v*v*u*p1 + 3*v*u*u*p2 + u*u*u
	}
	lo, hi := 0.0, 1.0
	for range 40 {
		mid := (lo + hi) / 2
		if at(x1, x2, mid) < x {
			lo = mid
		} else {
			hi = mid
		}
	}
	return at(y1, y2, (lo+hi)/2)
}

func wrapAngle(a float64) float64 {
	a = math.Mod(a+math.Pi, 2*math.Pi)
	if a < 0 {
		a += 2 * math.Pi
	}
	return a - math.Pi
}

// cursorTipAxis is the upright arrow's heading: from the centre of its
// body to its tip.
var cursorTipAxis = func() float64 {
	c := arrowCentroid()
	return math.Atan2(-c.Y, -c.X)
}()

func tipHeading() fpoint { return fpoint{X: math.Cos(cursorTipAxis), Y: math.Sin(cursorTipAxis)} }

func arrowCentroid() fpoint {
	pts := arrowPoints(1)
	var a, cx, cy float64
	for i := range pts {
		p, q := pts[i], pts[(i+1)%len(pts)]
		cr := p.X*q.Y - q.X*p.Y
		a += cr
		cx += (p.X + q.X) * cr
		cy += (p.Y + q.Y) * cr
	}
	return fpoint{X: cx / (3 * a), Y: cy / (3 * a)}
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

// travelTime is how long a move along a path length long (physical
// pixels) at scale takes.
func travelTime(length, scale float64) time.Duration {
	ms := float64(cursorTravelBase/time.Millisecond) + cursorTravelPerPx*length/scale
	return min(max(time.Duration(ms*float64(time.Millisecond)), cursorTravelMin), cursorTravelMax)
}

func glideTime(d time.Duration, glide Glide) time.Duration {
	if glide != GlideBatch || d <= 0 {
		return d
	}
	return max(time.Duration(float64(d)*cursorBatchGlideScale), min(cursorBatchGlideFloor, d))
}

type pathKind int

const (
	hookPath pathKind = iota
	scootPath
	straightPath
)

// cursorPath is one travel from → to over dur. pts are the hook's two
// cubic segments, P0–P3 and P3–P6.
type cursorPath struct {
	from, to fpoint
	dur      time.Duration
	arrive   time.Duration
	kind     pathKind
	pts      [7]fpoint
	arc      []float64
	length   float64
	tilt     float64
	scale    float64
}

// newCursorGlide plans a travel from → to at scale inside bounds (the
// monitor's work area, physical pixels).
func newCursorGlide(from, to fpoint, bounds Rect, scale float64, reduced bool, glide Glide) cursorPath {
	if scale <= 0 || math.IsNaN(scale) {
		scale = 1
	}
	p := cursorPath{from: from, to: to, scale: scale}
	d := from.dist(to)
	if d < 2 || math.IsNaN(d) {
		return p
	}
	switch {
	case reduced:
		p.kind, p.length, p.dur = straightPath, d, cursorReducedTravel
	case d/scale < cursorScootReach:
		p.kind, p.length = scootPath, d
		u := fpoint{X: (to.X - from.X) / d, Y: (to.Y - from.Y) / d}
		h := tipHeading()
		p.tilt = -(u.X*h.Y - u.Y*h.X) * cursorScootTilt
		p.dur = glideTime(travelTime(d, scale), glide)
	default:
		p.kind = hookPath
		p.pts = hookPoints(from, to, bounds, scale)
		p.arc = make([]float64, cursorArcSteps+1)
		prev := from
		for i := 1; i <= cursorArcSteps; i++ {
			pt := p.bezier(float64(i) / cursorArcSteps)
			p.arc[i] = p.arc[i-1] + prev.dist(pt)
			prev = pt
		}
		p.length = p.arc[cursorArcSteps]
		p.dur = glideTime(travelTime(p.length, scale), glide)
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

// hookPoints are the hook's control points: it leaves along the arrow's
// heading, bows out at the apex and arrives along the heading again. The
// more the move runs against the heading, the wider the bow.
func hookPoints(from, to fpoint, bounds Rect, scale float64) [7]fpoint {
	d := from.dist(to)
	u := fpoint{X: (to.X - from.X) / d, Y: (to.Y - from.Y) / d}
	h := tipHeading()
	against := clamp01((-(u.X*h.X + u.Y*h.Y) + cursorHookAgainstBias) / (1 + cursorHookAgainstBias))
	n := fpoint{X: -u.Y, Y: u.X}
	if n.X*h.X+n.Y*h.Y < 0 {
		n = n.scaled(-1)
	}
	lim := func(v, lo, hi float64) float64 { return min(max(v, lo*scale), hi*scale) }
	lead := lim(d*(cursorHookLead+cursorHookLeadAgainst*against), cursorHookHandleMin, cursorHookLeadMax)
	land := lim(d*(cursorHookLand+cursorHookLandAgainst*against), cursorHookHandleMin, cursorHookLandMax)
	bow := d * (cursorHookBow + cursorHookBowAgainst*against)
	flow := d * cursorHookFlow
	mid := fpoint{X: (from.X + to.X) / 2, Y: (from.Y + to.Y) / 2}
	apex := mid.add(n.scaled(bow)).add(h.scaled(lead * cursorHookApexLead))
	inset := cursorHookInset * scale
	box := fbox{
		left: float64(bounds.Left) + inset, top: float64(bounds.Top) + inset,
		right: float64(bounds.Right) - inset, bottom: float64(bounds.Bottom) - inset,
	}
	if box.right <= box.left || box.bottom <= box.top {
		box = fbox{left: math.Inf(-1), top: math.Inf(-1), right: math.Inf(1), bottom: math.Inf(1)}
	}
	box = box.with(from).with(to)
	apex = apex.add(box.nudge(apex.add(u.scaled(-flow)), apex, apex.add(u.scaled(flow))))
	return [7]fpoint{
		from,
		from.add(h.scaled(box.reach(from, h, lead))),
		apex.add(u.scaled(-flow)),
		apex,
		apex.add(u.scaled(flow)),
		to.add(h.scaled(-box.reach(to, h.scaled(-1), land))),
		to,
	}
}

// fbox is a rectangle in screen pixels the hook's control points stay in.
type fbox struct{ left, top, right, bottom float64 }

func (b fbox) with(p fpoint) fbox {
	return fbox{left: min(b.left, p.X), top: min(b.top, p.Y), right: max(b.right, p.X), bottom: max(b.bottom, p.Y)}
}

// reach is how far, up to want, a handle from p (inside b) along the unit
// direction dir stays in b: the handle keeps its direction, so the arrow
// still leaves and arrives tip first by an edge.
func (b fbox) reach(p, dir fpoint, want float64) float64 {
	k := want
	if dir.X < 0 {
		k = min(k, (p.X-b.left)/-dir.X)
	} else if dir.X > 0 {
		k = min(k, (b.right-p.X)/dir.X)
	}
	if dir.Y < 0 {
		k = min(k, (p.Y-b.top)/-dir.Y)
	} else if dir.Y > 0 {
		k = min(k, (b.bottom-p.Y)/dir.Y)
	}
	return max(k, 0)
}

// nudge is the shift that brings pts into b together, so the apex's
// handles stay in line and the turn through it stays smooth.
func (b fbox) nudge(pts ...fpoint) fpoint {
	lo, hi := pts[0], pts[0]
	for _, p := range pts[1:] {
		lo = fpoint{X: min(lo.X, p.X), Y: min(lo.Y, p.Y)}
		hi = fpoint{X: max(hi.X, p.X), Y: max(hi.Y, p.Y)}
	}
	axis := func(lo, hi, first, last float64) float64 {
		switch {
		case lo < first:
			return first - lo
		case hi > last:
			return last - hi
		}
		return 0
	}
	return fpoint{X: axis(lo.X, hi.X, b.left, b.right), Y: axis(lo.Y, hi.Y, b.top, b.bottom)}
}

func cubicAt(a, b, c, d fpoint, s float64) fpoint {
	v := 1 - s
	k0, k1, k2, k3 := v*v*v, 3*v*v*s, 3*v*s*s, s*s*s
	return fpoint{X: k0*a.X + k1*b.X + k2*c.X + k3*d.X, Y: k0*a.Y + k1*b.Y + k2*c.Y + k3*d.Y}
}

func cubicSlope(a, b, c, d fpoint, s float64) fpoint {
	v := 1 - s
	k0, k1, k2 := 3*v*v, 6*v*s, 3*s*s
	return fpoint{X: k0*(b.X-a.X) + k1*(c.X-b.X) + k2*(d.X-c.X), Y: k0*(b.Y-a.Y) + k1*(c.Y-b.Y) + k2*(d.Y-c.Y)}
}

func (p cursorPath) segment(s float64) (seg int, local float64) {
	if s < 0.5 {
		return 0, s * 2
	}
	return 3, min(s*2-1, 1)
}

func (p cursorPath) bezier(s float64) fpoint {
	i, t := p.segment(s)
	return cubicAt(p.pts[i], p.pts[i+1], p.pts[i+2], p.pts[i+3], t)
}

func (p cursorPath) tangent(s float64) fpoint {
	i, t := p.segment(s)
	return cubicSlope(p.pts[i], p.pts[i+1], p.pts[i+2], p.pts[i+3], t)
}

func (p cursorPath) param(u float64) float64 {
	s := u * p.length
	i := max(min(sortSearch(p.arc, s), cursorArcSteps), 1)
	seg := p.arc[i] - p.arc[i-1]
	f := 0.0
	if seg > 0 {
		f = clamp01((s - p.arc[i-1]) / seg)
	}
	return (float64(i-1) + f) / cursorArcSteps
}

func sortSearch(a []float64, v float64) int {
	lo, hi := 0, len(a)
	for lo < hi {
		mid := (lo + hi) / 2
		if a[mid] < v {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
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

func (p cursorPath) along(t float64) float64 {
	if p.kind == straightPath {
		return minimumJerk(t)
	}
	return springEase(t)
}

func (p cursorPath) at(t float64) fpoint {
	if t <= 0 {
		return p.from
	}
	if t >= 1 {
		return p.to
	}
	u := p.along(t)
	if p.kind != hookPath {
		return fpoint{X: p.from.X + (p.to.X-p.from.X)*u, Y: p.from.Y + (p.to.Y-p.from.Y)*u}
	}
	return p.bezier(p.param(u))
}

func (p *cursorPath) shift(d fpoint) {
	p.from, p.to = p.from.add(d), p.to.add(d)
	for i := range p.pts {
		p.pts[i] = p.pts[i].add(d)
	}
}

// tipAngle is the arrow's turn from upright, radians clockwise, at elapsed
// into the travel: along the hook's tangent (upright at both ends, where
// the hook runs along the heading), the scoot's tilt rising and falling.
func (p cursorPath) tipAngle(elapsed time.Duration) float64 {
	t := p.progress(elapsed)
	if t <= 0 || t >= 1 {
		return 0
	}
	switch p.kind {
	case scootPath:
		return p.tilt * math.Sin(math.Pi*p.along(t))
	case hookPath:
		v := p.tangent(p.param(p.along(t)))
		if math.Hypot(v.X, v.Y) < 1e-9 {
			return 0
		}
		return wrapAngle(math.Atan2(v.Y, v.X) - cursorTipAxis)
	}
	return 0
}

// speed is the tip's speed at elapsed, logical pixels per second.
func (p cursorPath) speed(elapsed time.Duration) float64 {
	a := p.at(p.progress(elapsed - cursorSpeedStep))
	b := p.at(p.progress(elapsed + cursorSpeedStep))
	return a.dist(b) / (2 * cursorSpeedStep.Seconds()) / p.scale
}

// morphAt is the arrow's morph at elapsed into the travel: 0 upright, 1
// fully stretched along its heading and narrowed across it. A hook's morph
// follows its speed; a scoot does not morph.
func (p cursorPath) morphAt(elapsed time.Duration) float64 {
	if p.kind != hookPath || elapsed <= 0 || elapsed >= p.dur {
		return 0
	}
	return clamp01(p.speed(elapsed) / cursorMorphSpeed)
}

// landing is the squash after a travel, elapsed after its end: negative
// morph that rings out.
func landing(elapsed time.Duration) float64 {
	if elapsed <= 0 || elapsed >= cursorLandSpan {
		return 0
	}
	t := elapsed.Seconds()
	return -cursorLandDepth * math.Exp(-t/cursorLandDecay.Seconds()) * math.Sin(2*math.Pi*t/cursorLandPeriod.Seconds())
}

// thinking is the arrow's sway after it lands, radians.
func thinking(elapsed time.Duration) float64 {
	if elapsed <= 0 || elapsed >= cursorThinkSpan {
		return 0
	}
	t := elapsed.Seconds()
	return cursorThinkSway * math.Sin(2*math.Pi*t/cursorThinkPeriod.Seconds()) * math.Sin(math.Pi*t/cursorThinkSpan.Seconds())
}

func pressScale(elapsed time.Duration) float64 {
	if elapsed <= 0 || elapsed >= cursorPressDuration {
		return 1
	}
	t := float64(elapsed) / float64(cursorPressDuration)
	for i := 1; i < len(cursorPressTimes); i++ {
		if t <= cursorPressTimes[i] {
			f := (t - cursorPressTimes[i-1]) / (cursorPressTimes[i] - cursorPressTimes[i-1])
			return cursorPressValues[i-1] + (cursorPressValues[i]-cursorPressValues[i-1])*cubicBezier(0.2, 0.75, 0.25, 1, f)
		}
	}
	return 1
}

// appearing is the arrow's scale and opacity elapsed after it appears.
func appearing(elapsed time.Duration) (scale, opacity float64) {
	if elapsed >= cursorAppearDuration {
		return 1, 1
	}
	t := clamp01(float64(elapsed) / float64(cursorAppearDuration))
	return cursorAppearFrom + (1-cursorAppearFrom)*springEase(t), smoothstep(t * 2)
}

func trailPoints(p cursorPath, elapsed time.Duration, scale float64) []fpoint {
	if p.kind != hookPath {
		return nil
	}
	pts := make([]fpoint, 0, cursorTrailSegments+1)
	for k := 0; k <= cursorTrailSegments; k++ {
		at := elapsed - cursorTrailSpan*time.Duration(cursorTrailSegments-k)/cursorTrailSegments
		pts = append(pts, p.at(p.progress(max(at, 0))))
	}
	cut := cursorTrailBehind * scale
	for len(pts) >= 2 && cut > 0 {
		n := len(pts)
		seg := pts[n-2].dist(pts[n-1])
		if seg > cut {
			f := cut / seg
			pts[n-1] = fpoint{X: pts[n-1].X + (pts[n-2].X-pts[n-1].X)*f, Y: pts[n-1].Y + (pts[n-2].Y-pts[n-1].Y)*f}
			break
		}
		cut -= seg
		pts = pts[:n-1]
	}
	if len(pts) < 2 || pts[0].dist(pts[len(pts)-1]) < cursorTrailMinLength*scale {
		return nil
	}
	return pts
}

func fadeOpacity(elapsed time.Duration) float64 {
	return 1 - clamp01(float64(elapsed)/float64(cursorFadeDuration))
}

// cursorFrame is what one frame shows; every opacity is in [0, 1].
type cursorFrame struct {
	Cursor     bool
	Tip        fpoint
	Opacity    float64
	Angle      float64
	Press      float64
	Morph      float64
	Travelling bool
	Trail      []fpoint
	Caret      bool
	CaretBar   Rect
	CaretOp    float64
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
	landed  time.Time
	appear  time.Time
	reduced bool
	trail   bool

	press      bool
	pressStart time.Time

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

// startGlide begins a travel to target's centre inside bounds. A hidden
// or fading cursor appears at origin's centre; a visible one sets off from
// where it is. It returns the travel's duration.
func (m *cursorModel) startGlide(now time.Time, origin, target, bounds Rect, scale float64, reduced bool, glide Glide) time.Duration {
	from := m.tipAt(now)
	if !m.shown || m.fading {
		from = rectCentre(origin)
		m.appear = now
	}
	m.shown, m.fading = true, false
	m.scale = scale
	m.reduced = reduced
	m.tip = from
	m.path = newCursorGlide(from, rectCentre(target), bounds, scale, reduced, glide)
	m.start = now
	m.travel = m.path.dur > 0
	m.arrived = !m.travel
	if !m.travel {
		m.tip = m.path.to
	}
	m.landed = time.Time{}
	m.lastActive = now
	return m.path.dur
}

// startClick presses the arrow at target. A hidden cursor appears at
// target's centre first.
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
		m.press, m.pressStart = true, now
	}
	m.lastActive = now
}

// hide takes the cursor off the screen at once.
func (m *cursorModel) hide() {
	m.shown, m.fading, m.travel, m.arrived, m.press, m.caret = false, false, false, true, false, false
	m.landed = time.Time{}
}

// shift moves the cursor and its travel by d: its Window moved.
func (m *cursorModel) shift(d fpoint) {
	m.tip = m.tip.add(d)
	m.path.shift(d)
}

func (m *cursorModel) tipAt(now time.Time) fpoint {
	if m.travel {
		return m.path.at(m.path.progress(now.Sub(m.start)))
	}
	return m.tip
}

func (m *cursorModel) settling(now time.Time) bool {
	return !m.landed.IsZero() && !m.reduced && now.Sub(m.landed) < max(cursorLandSpan, cursorThinkSpan)
}

// advance moves the model to now and returns the frame to show.
func (m *cursorModel) advance(now time.Time) cursorFrame {
	f := cursorFrame{Press: 1}
	if m.travel {
		el := now.Sub(m.start)
		t := m.path.progress(el)
		m.tip = m.path.at(t)
		if el >= m.path.arrive {
			m.arrived = true
		}
		if !m.reduced {
			f.Angle = m.path.tipAngle(el)
			f.Morph = m.path.morphAt(el)
			if m.trail {
				f.Trail = trailPoints(m.path, el, m.scale)
			}
		}
		if t >= 1 {
			m.travel, m.arrived = false, true
			if m.path.kind == hookPath {
				m.landed = m.start.Add(m.path.dur)
			}
		}
	}
	if m.settling(now) {
		since := now.Sub(m.landed)
		f.Morph += landing(since)
		f.Angle += thinking(since)
	}
	if m.press {
		el := now.Sub(m.pressStart)
		if el >= cursorPressDuration {
			m.press = false
		} else {
			f.Press = pressScale(el)
		}
	}
	if m.caret {
		el := now.Sub(m.caretStart)
		if el >= cursorCaretDuration {
			m.caret = false
		} else {
			f.Caret, f.CaretBar, f.CaretOp = true, m.caretBar, caretOpacity(el)
		}
	}
	if m.idleDue(now) {
		m.fading = true
		m.fadeStart = m.lastActive.Add(m.idleDelay())
	}
	op := 1.0
	if m.fading {
		el := now.Sub(m.fadeStart)
		if el >= cursorFadeDuration {
			m.shown, m.fading = false, false
		}
		op = fadeOpacity(el)
	}
	if m.shown {
		grow, in := 1.0, 1.0
		if !m.reduced {
			grow, in = appearing(now.Sub(m.appear))
		}
		f.Cursor, f.Tip, f.Opacity, f.Press = true, m.tipAt(now), op*in, f.Press*grow
	}
	f.Travelling = m.travel && !m.arrived
	return f
}

func (m *cursorModel) idleDue(now time.Time) bool {
	return m.shown && !m.fading && !m.animating(now) && now.Sub(m.lastActive) >= m.idleDelay()
}

func (m *cursorModel) animating(now time.Time) bool {
	return m.travel || m.press || m.caret || m.fading || m.settling(now) ||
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
