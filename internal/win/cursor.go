package win

// The Agent Cursor (headless spec, ADR 0010, ticket 03): a
// presentation-only second cursor that hops to the Element a Headless
// Action targets, its Agent's name in a tag beside it when several Agents
// run, and lands as a dot on the click — so headless work is never invisible, without taking the user's
// pointer, keyboard or foreground.
//
// The API takes screen rectangles (physical pixels) and text only,
// never UI Automation types, so any driver (the CDP browser tool winuse
// will merge with) can show the same cursor. Everything is best effort:
// no method returns an error, none panics, and none blocks its caller
// beyond a bound when the UI thread is stuck.
//
// Threads. The windows, the timer and all state live on the shared UI
// thread (ADR 0006), reached through the do function the helper passes
// (Overlay.Do). Calls are funnelled through one dispatcher goroutine so
// they reach the UI thread in call order without the caller ever waiting
// on do itself: Travel waits for its own completion signal (bounded),
// HideWhile for its hide (bounded), Click and the restore not at all.
//
// The pieces: cursor_motion.go (path, easing, timeline, idle — pure),
// cursor_layout.go (shape and placement — pure), cursor_raster.go
// (pixels — pure), cursor_view.go (the Win32 windows); this file holds
// the API and the UI-thread controller that runs the model against the
// clock and hands frames to the view.

import (
	"errors"
	"fmt"
	"image/color"
	"log"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// AgentCursorClassName is the class of the Agent Cursor's layered windows
// (the arrow with its name tag, its effects, the caret). The
// e2e tests find the cursor on the desktop by it.
const AgentCursorClassName = "winuse.cursor"

// cursorTravelSlack is added to Travel's bound (twice the estimated
// travel time) for the job's trip to the UI thread.
const cursorTravelSlack = 50 * time.Millisecond

// cursorQueueSize bounds the calls waiting for the UI thread. When it is
// full (a UI thread stuck for a long time) further calls are dropped:
// the cursor is cosmetic.
const cursorQueueSize = 256

// cursorLiveGuard refuses to create the cursor's windows inside an
// offline test binary (LiveDesktopGuard); the opt-in visual demo test
// replaces it.
var cursorLiveGuard = LiveDesktopGuard

// cursorExcludeFromCapture sets WDA_EXCLUDEFROMCAPTURE on the cursor's
// windows. Only the opt-in visual demo turns it off, to screenshot the
// cursor it draws.
var cursorExcludeFromCapture = true

// CursorCaptureEnv is the helper's opt-in to screen recordings of the
// Agent Cursors (ADR 0006 note): "1" in the environment of the command
// that starts the helper leaves WDA_EXCLUDEFROMCAPTURE off their windows,
// so OBS, ffmpeg and the Snipping Tool see them, for recording a demo.
// winuse's own screenshots still hide them (HideWhile). It is read once,
// when the helper process starts.
const CursorCaptureEnv = "WINUSE_CURSOR_CAPTURE"

// cursorRecordable is the opt-in as this process started with it.
var cursorRecordable = cursorCaptureOn(os.Getenv(CursorCaptureEnv))

// cursorCaptureOn reads a WINUSE_CURSOR_CAPTURE value: only "1" opts in.
func cursorCaptureOn(v string) bool { return v == "1" }

// CursorRecordable reports whether this process's Agent Cursors show in
// other software's screen captures (WINUSE_CURSOR_CAPTURE=1 at start).
func CursorRecordable() bool { return cursorRecordable }

// cursorExcluded reports whether a new cursor window is kept out of other
// software's captures: by default, unless the process opted in.
func cursorExcluded() bool { return cursorExcludeFromCapture && !cursorRecordable }

// cursorFrameTraceOn reads WINUSE_CURSOR_TRACE (the helper's cursor
// trace, browser-ux 03): "1" also logs each animation's frame count, rate
// and the UI thread's time spent drawing it.
func cursorFrameTraceOn() bool { return os.Getenv("WINUSE_CURSOR_TRACE") == "1" }

// AgentCursor is one Agent Cursor. The helper creates one per Agent
// (multi-agent ticket 04) on the overlay's UI thread with
// NewAgentCursorIn, each in its own colour, and Closes it when the Agent
// is gone or the helper exits. All methods are safe on a nil cursor (no
// cursor).
type AgentCursor struct {
	do                  func(func()) error
	ui                  *cursorUI // touched only from jobs run through do
	queue               chan func()
	quit                chan struct{}
	once                sync.Once
	snap                cursorSnapshot
	excludedFromCapture bool
}

// cursorSnapshot is the controller's last published position, read by
// Travel's caller to size its bound without a round trip.
type cursorSnapshot struct {
	mu      sync.Mutex
	visible bool
	tip     fpoint
}

func (s *cursorSnapshot) store(visible bool, tip fpoint) {
	s.mu.Lock()
	s.visible, s.tip = visible, tip
	s.mu.Unlock()
}

func (s *cursorSnapshot) load() (bool, fpoint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.visible, s.tip
}

// NewAgentCursor creates a cursor in the default accent (the default
// Agent's): see NewAgentCursorIn.
func NewAgentCursor(do func(func()) error) (*AgentCursor, error) {
	return NewAgentCursorIn(do, cursorAccent)
}

// NewAgentCursorIn creates the cursor's hidden windows, drawn in accent,
// on the UI thread do runs jobs on (the helper passes Overlay.Do, like
// NewEscWatcherOnUI). An error means no cursor; Headless Actions then run
// without one.
func NewAgentCursorIn(do func(func()) error, accent color.RGBA) (*AgentCursor, error) {
	if do == nil {
		return nil, errors.New("the Agent Cursor needs a UI thread")
	}
	if err := cursorLiveGuard(); err != nil {
		return nil, err
	}
	var (
		view      *cursorWin
		createErr error
		abandoned atomic.Bool
	)
	if err := do(func() {
		if abandoned.Load() {
			createErr = errors.New("abandoned")
			return
		}
		view, createErr = newCursorWin(accent)
	}); err != nil {
		abandoned.Store(true) // a late job must not create orphan windows
		return nil, fmt.Errorf("creating the Agent Cursor on the UI thread: %w", err)
	}
	if createErr != nil {
		return nil, fmt.Errorf("creating the Agent Cursor: %w", createErr)
	}
	c := newAgentCursor(do, view, time.Now)
	c.excludedFromCapture = view.excludedFromCapture()
	view.setTick(c.ui.tick)
	return c, nil
}

// newAgentCursor wires a cursor around a view (the Win32 windows, or a
// test fake) and starts its dispatcher.
func newAgentCursor(do func(func()) error, view cursorView, now func() time.Time) *AgentCursor {
	c := &AgentCursor{
		do:    do,
		queue: make(chan func(), cursorQueueSize),
		quit:  make(chan struct{}),
	}
	c.ui = &cursorUI{view: view, now: now, snap: &c.snap, trace: cursorFrameTraceOn()}
	go c.dispatch()
	return c
}

// dispatch runs queued calls in order until Close.
func (c *AgentCursor) dispatch() {
	for {
		select {
		case <-c.quit:
			return
		case call := <-c.queue:
			call()
		}
	}
}

// enqueue queues a call for the dispatcher without blocking; false when
// the cursor is closed or the queue is full.
func (c *AgentCursor) enqueue(call func()) bool {
	select {
	case <-c.quit:
		return false
	default:
	}
	select {
	case c.queue <- call:
		return true
	default:
		return false
	}
}

// post runs job on the UI thread, in call order, without waiting.
func (c *AgentCursor) post(job func()) {
	c.enqueue(func() { _ = c.do(job) })
}

// postWait runs job on the UI thread, in call order, and waits until it
// ran, the UI thread refused it, or bound passed.
func (c *AgentCursor) postWait(job func(), bound time.Duration) {
	ran := make(chan struct{})
	failed := make(chan struct{})
	if !c.enqueue(func() {
		if err := c.do(func() { defer close(ran); job() }); err != nil {
			close(failed)
		}
	}) {
		return
	}
	t := time.NewTimer(bound)
	defer t.Stop()
	select {
	case <-ran:
	case <-failed:
	case <-t.C:
	case <-c.quit:
	}
}

// Travel is TravelAbove with no anchor: the cursor sits at the top of the
// non-topmost band.
func (c *AgentCursor) Travel(origin, target Rect, label string) {
	c.TravelAbove(0, origin, target, label)
}

// Glide is Travel timed for glide (GlideAs).
func (c *AgentCursor) Glide(origin, target Rect, label string, glide Glide) {
	c.GlideAs(0, origin, target, "", label, glide)
}

// TravelAbove is TravelAs with no Agent name: the default Agent's arrow,
// with no tag.
func (c *AgentCursor) TravelAbove(anchor uint64, origin, target Rect, label string) {
	c.TravelAs(anchor, origin, target, "", label)
}

// TravelAs shows the cursor, at origin's centre when it is hidden or
// fading, else where it is, and glides it to target's centre with the
// Agent's name in the tag beside it (none when name is ""), its windows
// placed just above the Window anchor in the z-order (cursor_zorder.go).
// label says what the Action does; since cursor-look issue 11 the tag
// shows only the name, as Mural's and Figma's do, so it is not drawn.
// It returns when the
// travel arrived (the tip within a pixel of the target, its
// follow-through still settling while the Action runs), or after a bound
// of about twice the travel time: a stuck UI thread never holds the
// Action back longer than that. It is the full glide (GlideAs).
func (c *AgentCursor) TravelAs(anchor uint64, origin, target Rect, name, label string) {
	c.GlideAs(anchor, origin, target, name, label, GlideFull)
}

// GlideAs is TravelAs timed for glide: GlideBatch for a Batch's steps
// after its first glide (ADR 0018, learn-from 09).
func (c *AgentCursor) GlideAs(anchor uint64, origin, target Rect, name, label string, glide Glide) {
	if c == nil {
		return
	}
	bound := c.travelBound(origin, target, glide)
	done := make(chan struct{})
	failed := make(chan struct{})
	if !c.enqueue(func() {
		if err := c.do(func() { c.ui.glide(anchor, origin, target, name, glide, done) }); err != nil {
			close(failed)
		}
	}) {
		return
	}
	t := time.NewTimer(bound)
	defer t.Stop()
	select {
	case <-done:
	case <-failed:
	case <-t.C:
	case <-c.quit:
	}
}

// travelBound is Travel's longest wait: twice the travel time estimated
// from the last published position, plus the trip to the UI thread. The
// estimate takes twice the straight distance at scale 1, an upper bound
// on a monitor at 96 DPI or more.
func (c *AgentCursor) travelBound(origin, target Rect, glide Glide) time.Duration {
	visible, tip := c.snap.load()
	from := rectCentre(origin)
	if visible {
		from = tip
	}
	return 2*glideTime(travelTime(2*from.dist(rectCentre(target)), 1, presence.pace), glide) + cursorTravelSlack
}

// Click is ClickAbove with no anchor.
func (c *AgentCursor) Click(target Rect) {
	c.ClickAbove(0, target)
}

// ClickAbove lands the cursor as the dot and sends a ring out from where
// it points,
// the windows just above anchor. Non-blocking.
func (c *AgentCursor) ClickAbove(anchor uint64, target Rect) {
	if c == nil {
		return
	}
	c.post(func() { c.ui.click(anchor, target) })
}

// DragAbove drags the cursor from where it is to target's centre, the
// windows just above anchor: the dot the whole way, the arrow again after
// the drop. Non-blocking.
func (c *AgentCursor) DragAbove(anchor uint64, target Rect) {
	if c == nil {
		return
	}
	c.post(func() { c.ui.drag(anchor, target) })
}

// HideWhile runs f with the cursor hidden — the hide is applied (and
// composed off the screen) before f runs, within the UI thread's bound —
// and restores it afterwards, even when f panics. When Windows confirmed
// WDA_EXCLUDEFROMCAPTURE on every window no capture can see the cursor, so
// it stays on screen.
func (c *AgentCursor) HideWhile(f func()) {
	if c == nil || c.excludedFromCapture {
		f()
		return
	}
	c.postWait(func() { c.ui.pause() }, uiThreadTimeout)
	defer c.post(func() { c.ui.resume() })
	f()
}

// Close destroys the cursor's windows and stops its dispatcher.
// Idempotent and safe on a nil cursor.
func (c *AgentCursor) Close() {
	if c == nil {
		return
	}
	c.once.Do(func() {
		c.postWait(func() { c.ui.close() }, uiThreadTimeout)
		close(c.quit)
	})
}

// cursorView is the controller's window side, called on the UI thread:
// the Win32 windows (cursor_view.go) or a test fake.
type cursorView interface {
	// monitorAt returns the work area and DPI of the monitor at p.
	monitorAt(p fpoint) (work Rect, dpi uint32)
	// measureLabel is text's width in pixels in the tag's face at px
	// logical pixels at scale.
	measureLabel(text string, px, scale float64) int32
	// showCursor shows the arrow at tip, sized by size about its tip and
	// rounded round of the way into the dot, with the look's name tag, the
	// whole at opacity; bare shows the tag alone.
	showCursor(tip fpoint, opacity, size, round float64, bare bool, look cursorLook)
	hideCursor()
	// showEffects shows f's ring and its cursor in flight at scale.
	showEffects(f cursorFrame, scale float64)
	hideEffects()
	// reducedMotion reports whether Windows' animation effects are off.
	reducedMotion() bool
	// showCaret shows the insertion caret's bar (screen pixels) at
	// opacity; hideCaret hides it.
	showCaret(bar Rect, opacity float64)
	hideCaret()
	// composed waits until hidden windows are off the screen (DwmFlush).
	composed()
	// raise puts the windows just above the Window anchor.
	raise(anchor uint64)
	// anchorRect is the Window's live rectangle; false when it is not on
	// this desktop (minimized, hidden or cloaked).
	anchorRect(anchor uint64) (Rect, bool)
	// schedule (re)arms the controller's tick after d; cancel disarms it.
	schedule(d time.Duration)
	cancel()
	destroy()
}

// cursorUI is the controller, owned by the UI thread: it runs the model
// against the clock, renders its frames into the view, completes
// Travel's waits and drives the timer.
type cursorUI struct {
	view   cursorView
	now    func() time.Time
	snap   *cursorSnapshot
	model  cursorModel
	look   cursorLook
	paused int           // HideWhile depth
	done   chan struct{} // the in-flight travel's arrival; nil when none
	closed bool

	// The Window the cursor acts in and where it was last seen: the
	// cursor moves with it.
	anchor   uint64
	anchorAt Rect

	// The frame trace (WINUSE_CURSOR_TRACE=1): frames and drawing time of
	// the animation running since animStart.
	trace     bool
	animStart time.Time
	frames    int
	drawing   time.Duration
}

// glide starts a travel (see AgentCursor.GlideAs); done is closed when
// it arrives, is superseded, or cannot run. A Window that is not on this
// desktop has nothing on the screen to point at: the cursor hides.
func (u *cursorUI) glide(anchor uint64, origin, target Rect, name string, glide Glide, done chan struct{}) {
	if u.closed {
		close(done)
		return
	}
	now := u.now()
	u.finishTravel()
	if !u.attach(anchor) {
		close(done)
		u.render(now)
		return
	}
	to := rectCentre(target)
	work, dpi := u.view.monitorAt(to)
	scale := cursorScale(dpi)
	u.look = u.lookFor(to, name, work, scale)
	u.done = done
	u.model.startGlide(now, origin, target, scale, u.view.reducedMotion(), glide)
	u.view.raise(anchor)
	u.render(now)
}

// attach makes anchor the Window the cursor moves with, first following
// the one it had to where it is now. It reports whether the Window is on
// this desktop; when it is not, the cursor hides.
func (u *cursorUI) attach(anchor uint64) bool {
	if anchor == u.anchor && u.follow() {
		return true
	}
	r, ok := u.view.anchorRect(anchor)
	u.anchor, u.anchorAt = anchor, r
	if !ok {
		u.model.hide()
	}
	return ok
}

// follow moves the cursor by as much as its Window moved since it was
// last seen. It reports whether the Window is still on this desktop;
// when it is not, the cursor hides.
func (u *cursorUI) follow() bool {
	r, ok := u.view.anchorRect(u.anchor)
	if !ok {
		u.model.hide()
		return false
	}
	if d := (fpoint{X: float64(r.Left - u.anchorAt.Left), Y: float64(r.Top - u.anchorAt.Top)}); d != (fpoint{}) && u.anchor != 0 {
		u.model.shift(d)
	}
	u.anchorAt = r
	return true
}

// lookFor computes the cursor window's look for a travel to tip: the
// Agent's name sanitized, capped and ellipsized to the tag's width (and
// the work area's), and the tag placed beside the tip. No name, no tag.
func (u *cursorUI) lookFor(tip fpoint, name string, work Rect, scale float64) cursorLook {
	look := cursorLook{Scale: scale}
	measure := func(s string) int32 { return u.view.measureLabel(s, cursorPillFontPx, scale) }
	maxW := pillTextMax(scale)
	if wa := work.Width() - 2*scaled(cursorPillPadX, scale); wa > 0 {
		maxW = min(maxW, wa)
	}
	name = ellipsize(capName(sanitizeLabel(name)), maxW, measure)
	if name == "" {
		return look
	}
	w, h := pillSize(measure(name)+1, scale)
	pill := placePill(tip, w, h, work, scale)
	tx, ty := roundPoint(tip)
	look.Name = name
	look.Pill = Rect{Left: pill.Left - tx, Top: pill.Top - ty, Right: pill.Right - tx, Bottom: pill.Bottom - ty}
	return look
}

// click starts a Click's landing and ring (see AgentCursor.ClickAbove).
func (u *cursorUI) click(anchor uint64, target Rect) {
	if u.closed {
		return
	}
	now := u.now()
	if !u.attach(anchor) {
		u.render(now)
		return
	}
	_, dpi := u.view.monitorAt(rectCentre(target))
	scale := cursorScale(dpi)
	if !u.model.visibleForTravel() {
		u.look = cursorLook{Scale: scale}
	}
	u.model.startClick(now, target, scale, u.view.reducedMotion())
	u.view.raise(anchor)
	u.render(now)
}

// drag starts a drag (see AgentCursor.DragAbove).
func (u *cursorUI) drag(anchor uint64, target Rect) {
	if u.closed {
		return
	}
	now := u.now()
	u.finishTravel()
	if !u.attach(anchor) {
		u.render(now)
		return
	}
	_, dpi := u.view.monitorAt(rectCentre(target))
	u.model.startDrag(now, target, cursorScale(dpi), u.view.reducedMotion())
	u.view.raise(anchor)
	u.render(now)
}

// tick is the timer's frame (or idle) callback.
func (u *cursorUI) tick() {
	if !u.closed {
		u.render(u.now())
	}
}

// render advances the model to now, shows its frame (unless paused),
// releases an arrived travel's waiter and re-arms the timer.
func (u *cursorUI) render(now time.Time) {
	if u.model.shown {
		u.follow()
	}
	animating := u.model.animating(now)
	f := u.model.advance(now)
	u.snap.store(u.model.visibleForTravel(), u.model.tip)
	if !f.Travelling {
		u.finishTravel()
	}
	if u.paused == 0 {
		var began time.Time
		if u.trace {
			began = time.Now()
		}
		u.show(f)
		if u.trace {
			u.traceFrame(now, began, animating)
		}
	}
	d, ok := u.model.nextWake(now)
	if ok {
		u.view.schedule(d)
	} else {
		u.view.cancel()
	}
}

// traceFrame counts one frame of an animation and, when the animation
// ends, logs its frame rate and the UI thread's time spent drawing it.
func (u *cursorUI) traceFrame(now, began time.Time, animating bool) {
	if u.frames == 0 {
		u.animStart = now
	}
	u.frames++
	u.drawing += time.Since(began)
	if u.model.animating(now) {
		return
	}
	if el := now.Sub(u.animStart); animating && u.frames > 1 && el > 0 {
		log.Printf("cursor trace: %d frames in %dms (%.0f per second), drawing %.2fms per frame",
			u.frames, el.Milliseconds(), float64(u.frames-1)/el.Seconds(),
			float64(u.drawing.Microseconds())/1000/float64(u.frames))
	}
	u.frames, u.drawing = 0, 0
}

// show hands one frame to the view.
func (u *cursorUI) show(f cursorFrame) {
	if f.Cursor {
		u.view.showCursor(f.Tip, f.Opacity, f.Size, f.Round, f.Needle > 0, u.look)
	} else {
		u.view.hideCursor()
	}
	if f.Cursor && (f.Ring || f.Needle > 0) {
		u.view.showEffects(f, u.look.Scale)
	} else {
		u.view.hideEffects()
	}
	if f.Caret {
		u.view.showCaret(f.CaretBar, f.CaretOp)
	} else {
		u.view.hideCaret()
	}
}

// finishTravel releases the waiting Travel, if any.
func (u *cursorUI) finishTravel() {
	if u.done != nil {
		close(u.done)
		u.done = nil
	}
}

// pause hides everything for a capture (HideWhile); nested pauses count.
func (u *cursorUI) pause() {
	u.paused++
	if u.paused == 1 && !u.closed {
		u.view.hideCursor()
		u.view.hideEffects()
		u.view.hideCaret()
		u.view.composed()
	}
}

// resume ends a pause; the outermost one shows the current frame again.
func (u *cursorUI) resume() {
	if u.paused == 0 {
		return
	}
	u.paused--
	if u.paused == 0 && !u.closed {
		u.render(u.now())
	}
}

// close destroys the view and releases a waiting Travel.
func (u *cursorUI) close() {
	if u.closed {
		return
	}
	u.closed = true
	u.finishTravel()
	u.view.cancel()
	u.view.destroy()
}

// roundPoint rounds p to whole pixels.
func roundPoint(p fpoint) (int32, int32) {
	return int32(math.Round(p.X)), int32(math.Round(p.Y))
}
