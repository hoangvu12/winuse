package helper

// The presence overlay's helper side: the Services overlay seam, the
// Headed bracket every Headed Action and Batch runs inside, the Headless
// Actions' presence, the Esc that takes it down, the Agent Cursor that
// stands in for the hidden real pointer during Headed input, and the
// capture bracket. The window itself lives in internal/win.

import (
	"context"
	"image/color"
	"log"
	"sync"
	"time"

	"github.com/hoangvu12/winuse/internal/agent"
	"github.com/hoangvu12/winuse/internal/shot"
	"github.com/hoangvu12/winuse/internal/win"
)

// Overlay is the on-screen sign that winuse is in control: click-through,
// never focused, and kept out of winuse's own screenshots. The real
// implementation is *win.Overlay, wired by the helper's Main; tests fake
// it to assert the brackets.
type Overlay interface {
	// Show opens a Headed bracket near r, the target Window's bounds.
	Show(r win.Rect) error
	// Hide closes it; the real overlay lingers after it.
	Hide() error
	// HideWhile runs f with the overlay hidden from captures.
	HideWhile(f func())
}

// presence is the overlay's side for Headless work and for Esc:
// *win.Overlay.
type presence interface {
	Touch(label string, accent color.RGBA, near win.Rect)
	Dismiss()
	SetAgentAccent(label string, accent color.RGBA) error
}

var _ presence = (*win.Overlay)(nil)

// followPointerEvery is how often the Agent Cursor looks for the real
// pointer while a Headed bracket keeps it hidden.
const followPointerEvery = 15 * time.Millisecond

// bracketOverlay nests Show/Hide brackets (finding 12): a Batch shows the
// overlay once for its whole run, and every step's own bracket rides inside
// it. The outermost bracket also runs the pointer follower, and every
// presence keeps an Esc watch that takes the overlay down at once.
type bracketOverlay struct {
	inner Overlay
	pos   func() (x, y int32, ok bool)

	mu       sync.Mutex
	shown    int
	who      agent.Identity
	unfollow func()
	escUntil time.Time
	escOn    bool
}

func newBracketOverlay(inner Overlay) *bracketOverlay {
	return &bracketOverlay{inner: inner, pos: win.CursorPos}
}

// Show implements Overlay: the first bracket opens the real one.
func (o *bracketOverlay) Show(r win.Rect) error { return o.open(r, nil) }

func (o *bracketOverlay) open(r win.Rect, follow func() func()) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.shown == 0 {
		if err := o.inner.Show(r); err != nil {
			return err
		}
		if follow != nil {
			o.unfollow = follow()
		}
	}
	o.shown++
	return nil
}

// Hide implements Overlay: the last open bracket closes the real one.
func (o *bracketOverlay) Hide() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.shown == 0 {
		return nil
	}
	o.shown--
	if o.shown > 0 {
		return nil
	}
	if o.unfollow != nil {
		o.unfollow()
		o.unfollow = nil
	}
	o.escUntil = time.Now().Add(win.PresenceLinger())
	return o.inner.Hide()
}

// HideWhile implements Overlay.
func (o *bracketOverlay) HideWhile(f func()) { o.inner.HideWhile(f) }

// SetAgent forwards to the wrapped overlay when it names agents.
func (o *bracketOverlay) SetAgent(label string) error {
	if b, ok := o.inner.(agentBanner); ok {
		return b.SetAgent(label)
	}
	return nil
}

func (o *bracketOverlay) holder() agent.Identity {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.who
}

// watchEsc keeps an Esc watch running while the overlay shows: a press of
// the physical Esc key in any scope, or while the overlay lingers, takes
// it down at once.
func (o *bracketOverlay) watchEsc(esc EscWatch) {
	w, ok := esc.(WaitingEscWatch)
	p, isPresence := o.inner.(presence)
	if !ok || !isPresence {
		return
	}
	o.mu.Lock()
	o.escUntil = time.Now().Add(win.PresenceLinger())
	if o.escOn {
		o.mu.Unlock()
		return
	}
	o.escOn = true
	o.mu.Unlock()
	go func() {
		gen := w.BeginWait()
		defer w.EndWait()
		t := time.NewTicker(escWaitPoll)
		defer t.Stop()
		for range t.C {
			if w.StoppedSince(gen) {
				p.Dismiss()
				o.mu.Lock()
				o.escOn = false
				o.mu.Unlock()
				return
			}
			o.mu.Lock()
			if o.shown == 0 && time.Now().After(o.escUntil) {
				o.escOn = false
				o.mu.Unlock()
				return
			}
			o.mu.Unlock()
		}
	}()
}

// showOverlay opens the Headed bracket over the Window an Action is about
// to control, with the Agent Cursor following the real pointer the
// bracket hides. Best effort: an Action never fails because the overlay
// could not be shown.
func (s Services) showOverlay(w win.WindowInfo) {
	if s.Overlay == nil {
		return
	}
	b, ok := s.Overlay.(*bracketOverlay)
	if !ok {
		if err := s.Overlay.Show(w.Bounds); err != nil {
			log.Printf("showing the in-control overlay over window %d: %v", w.ID, err)
		}
		return
	}
	who := b.holder()
	var follower Cursor
	if set, ok := s.Cursor.(*cursorSet); ok {
		follower = set.cursorFor(who, w.ID)
	}
	if p, ok := b.inner.(presence); ok {
		_ = p.SetAgentAccent(presenceLabel(who), s.accentOf(who))
	}
	if err := b.open(w.Bounds, func() func() { return followPointer(follower, w.Bounds, b.pos) }); err != nil {
		log.Printf("showing the in-control overlay over window %d: %v", w.ID, err)
	}
	b.watchEsc(s.Esc)
}

// hideOverlay closes the Headed bracket at the end of an Action. Best
// effort, like showOverlay.
func (s Services) hideOverlay() {
	if s.Overlay == nil {
		return
	}
	if err := s.Overlay.Hide(); err != nil {
		log.Printf("hiding the in-control overlay: %v", err)
	}
}

// touchPresence shows the overlay for the requesting Agent's Headless
// Action on w.
func (s Services) touchPresence(ctx context.Context, w win.WindowInfo) {
	b, ok := s.Overlay.(*bracketOverlay)
	if !ok {
		return
	}
	p, ok := b.inner.(presence)
	if !ok {
		return
	}
	who := AgentOf(ctx)
	p.Touch(presenceLabel(who), s.accentOf(who), w.Bounds)
	b.watchEsc(s.Esc)
}

// presenceLabel is the name the overlay shows for who: its cursor's name,
// "" for the default Agent.
func presenceLabel(who agent.Identity) string {
	if who.ID == agent.DefaultID {
		return ""
	}
	return cursorName(who)
}

// accentOf is who's colour on the overlay: its cursor's.
func (s Services) accentOf(who agent.Identity) color.RGBA {
	if set, ok := s.Cursor.(*cursorSet); ok {
		if c, ok := set.colorOf(who); ok {
			return c
		}
	}
	if c, ok := win.ParseCursorColor(who.Color); ok {
		return c
	}
	return win.DefaultCursorColor()
}

// followPointer glides c to the real pointer each time Headed input moves
// it, so the user sees where the input lands while the pointer is hidden.
// It returns the stop.
func followPointer(c Cursor, window win.Rect, pos func() (int32, int32, bool)) func() {
	if c == nil || pos == nil {
		return func() {}
	}
	x0, y0, ok := pos()
	if !ok {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(followPointerEvery)
		defer t.Stop()
		lx, ly := x0, y0
		from := win.Rect{Left: x0, Top: y0, Right: x0 + 1, Bottom: y0 + 1}
		for {
			select {
			case <-done:
				return
			case <-t.C:
			}
			x, y, ok := pos()
			if !ok || (x == lx && y == ly) {
				continue
			}
			lx, ly = x, y
			to := win.Rect{Left: x, Top: y, Right: x + 1, Bottom: y + 1}
			cursorBestEffort("following the pointer", func() {
				if g, ok := c.(glidingCursor); ok {
					g.Glide(from, to, "", win.GlideBatch)
				} else {
					c.Travel(from, to, "")
				}
			})
			from = to
		}
	}()
	return func() { close(done) }
}

// hiddenDuringCapture wraps one capture method so it runs inside the
// overlay's and the cursors' HideWhile.
type hiddenDuringCapture struct {
	overlay Overlay
	cursor  Cursor
	method  shot.Method
}

// Name implements shot.Method.
func (m hiddenDuringCapture) Name() string { return m.method.Name() }

// CaptureWindow implements shot.Method.
func (m hiddenDuringCapture) CaptureWindow(hwnd uint64) (shot.Frame, error) {
	var frame shot.Frame
	var err error
	capture := func() { frame, err = m.method.CaptureWindow(hwnd) }
	if m.cursor != nil {
		inner := capture
		capture = func() { m.cursor.HideWhile(inner) }
	}
	if m.overlay != nil {
		inner := capture
		capture = func() { m.overlay.HideWhile(inner) }
	}
	capture()
	return frame, err
}

// captureMethods builds the capture chain's method list: first (the
// Windows.Graphics.Capture method in production, ticket 09), then the GDI
// fallbacks.
func captureMethods(o Overlay, first ...shot.Method) []shot.Method {
	return captureMethodsHiding(o, nil, first...)
}

// captureMethodsHiding is the full chain --headed captures through. Only
// the screen region method copies other windows' pixels, so only it runs
// inside the overlay's and the cursors' HideWhile; a per-window capture
// and PrintWindow see the Window alone.
func captureMethodsHiding(o Overlay, c Cursor, first ...shot.Method) []shot.Method {
	var region shot.Method = win.RegionMethod{}
	if o != nil || c != nil {
		region = hiddenDuringCapture{overlay: o, cursor: c, method: region}
	}
	return append(append([]shot.Method{}, first...), region, win.PrintWindowMethod{})
}

// headlessCaptureMethods is the headless chain (ADR 0011): first, then
// PrintWindow, both of which see the Window alone, so neither hides the
// overlay or the cursors. The screen region method is left out: it copies
// whatever is on top, so it needs the Window in the foreground.
func headlessCaptureMethods(_ Overlay, _ Cursor, first ...shot.Method) []shot.Method {
	return append(append([]shot.Method{}, first...), win.PrintWindowMethod{})
}

// agentBanner is the overlay's optional side that names the agent it is in
// control for (multi-agent 06): *win.Overlay.
type agentBanner interface {
	SetAgent(label string) error
}

// setOverlayAgent makes the overlay name the agent that holds the desktop
// lane; the default agent is not named. Best effort, like showOverlay.
func (s Services) setOverlayAgent(who agent.Identity) {
	if b, ok := s.Overlay.(*bracketOverlay); ok {
		b.mu.Lock()
		b.who = who
		b.mu.Unlock()
	}
	banner, ok := s.Overlay.(agentBanner)
	if !ok {
		return
	}
	if err := banner.SetAgent(presenceLabel(who)); err != nil {
		log.Printf("naming the agent on the in-control overlay: %v", err)
	}
}
