package uia

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"github.com/hoangvu12/winuse/internal/win"
)

const (
	propRuntimeId = 30000
	propProcessId = 30002

	vtArrayI4 = 0x2003
)

// ElementChangedError is an Element Index whose Element is no longer the
// one the agent's read recorded. errors.Is matches ErrStale.
type ElementChangedError struct {
	Index int
	What  string
}

func (e *ElementChangedError) Error() string {
	return fmt.Sprintf("element %d changed since the last read (%s)", e.Index, e.What)
}

func (e *ElementChangedError) Unwrap() error { return ErrStale }

type elementMark struct {
	runtimeID string
	pid       int32
	box       rect
}

func (m elementMark) recorded() bool { return m.runtimeID != "" || m.pid != 0 }

// markOf reads what el's cache holds: the read's view of it, or a fresh
// BuildUpdatedCache's.
func markOf(el comPtr) elementMark {
	m := elementMark{runtimeID: cachedRuntimeID(el), pid: propState(el, propProcessId)}
	if m.pid < 0 {
		m.pid = 0
	}
	m.box, _ = elementRect(el, elCachedBoundingRect)
	return m
}

func cachedRuntimeID(el comPtr) string {
	v := cachedProp(el, propRuntimeId)
	defer clearVariant(&v)
	if v.vt != vtArrayI4 || v.u[0] == 0 {
		return ""
	}
	return safeArrayKey(v.u[0])
}

var markProperties = []uint32{propRuntimeId, propProcessId, 30001}

// freshMark reads el's identity and bounds from its provider now.
func (th *thread) freshMark(el comPtr) (elementMark, error) {
	src := comSource{th: th}
	defer src.dispose()
	req, err := src.newRequest(markProperties, treeScopeElement, automationElementModeFull)
	src.req = req
	if err != nil {
		return elementMark{}, err
	}
	var fresh comPtr
	if hr := call(el, elBuildUpdatedCache, uintptr(req), uintptr(unsafe.Pointer(&fresh))); hr.Failed() || fresh == nil {
		if hrStale(hr) {
			return elementMark{}, staleErr(hr)
		}
		return elementMark{}, fmt.Errorf("re-reading the Element failed (HRESULT %s)", hr)
	}
	defer release(fresh)
	return markOf(fresh), nil
}

// changed compares an Element's recorded mark with its fresh one and says
// how it differs, "" when it is the same Element. Bounds are compared
// relative to the Window's root, so a Window that moved changes nothing;
// boundsToo is false once an Action ran on the Window State, which may
// have moved Elements itself, and for a minimized Window.
func changed(was, now elementMark, rootWas, rootNow rect, boundsToo bool) string {
	switch {
	case was.runtimeID != "" && now.runtimeID != "" && was.runtimeID != now.runtimeID:
		return "its UI Automation runtime ID differs"
	case was.pid != 0 && now.pid != 0 && was.pid != now.pid:
		return "it belongs to another process"
	}
	if !boundsToo || was.box.empty() || now.box.empty() {
		return ""
	}
	dx, dy := int32(0), int32(0)
	if !rootWas.empty() && !rootNow.empty() {
		dx, dy = rootNow.Left-rootWas.Left, rootNow.Top-rootWas.Top
	}
	moved := rect{was.box.Left + dx, was.box.Top + dy, was.box.Right + dx, was.box.Bottom + dy}
	if !nearBox(moved, now.box) {
		return "it moved or resized"
	}
	return ""
}

func (r rect) empty() bool { return r.Right <= r.Left || r.Bottom <= r.Top }

// nearBox reports whether two boxes match within a slack of a quarter of
// the box's side, at least 16 px.
func nearBox(a, b rect) bool {
	sx := max(16, (a.Right-a.Left)/4)
	sy := max(16, (a.Bottom-a.Top)/4)
	return within(a.Left, b.Left, sx) && within(a.Right, b.Right, sx) &&
		within(a.Top, b.Top, sy) && within(a.Bottom, b.Bottom, sy)
}

func within(a, b, slack int32) bool { return a-b <= slack && b-a <= slack }

// lookupToAct is lookup for an Action: the Element must still be the one
// the agent's read recorded, or the Action is refused with nothing sent.
func (c *Client) lookupToAct(ctx context.Context, th *thread, hwnd uint64, index int) (comPtr, error) {
	el, err := c.lookup(ctx, hwnd, index)
	if err != nil || th == nil {
		return el, err
	}
	if err := c.sameAsRead(ctx, th, hwnd, index, el); err != nil {
		c.store.release(el)
		return nil, err
	}
	c.store.markActed(storeAgent(ctx), hwnd)
	return el, nil
}

// sameAsRead checks that el, behind index, is still the Element the
// Agent's read recorded: an *ElementChangedError when it is not, ErrStale
// when it is gone.
func (c *Client) sameAsRead(ctx context.Context, th *thread, hwnd uint64, index int, el comPtr) error {
	was := markOf(el)
	if !was.recorded() {
		return nil
	}
	now, err := th.freshMark(el)
	if err != nil {
		return staleOnly(err)
	}
	who := storeAgent(ctx)
	boundsToo := !c.store.acted(who, hwnd) && !win.IsMinimized(hwnd)
	var rootWas, rootNow rect
	if boundsToo && index != 0 {
		if root, ok := c.store.element(who, hwnd, 0); ok && root != nil {
			rootWas, _ = elementRect(root, elCachedBoundingRect)
			rootNow, _ = elementRect(root, elCurrentBoundingRect)
			c.store.release(root)
		}
	}
	if what := changed(was, now, rootWas, rootNow, boundsToo); what != "" {
		return &ElementChangedError{Index: index, What: what}
	}
	return nil
}

// staleOnly keeps a failed re-read that says the Element is gone; any
// other failure leaves the verdict to the Action's own call.
func staleOnly(err error) error {
	if errors.Is(err, ErrStale) {
		return err
	}
	return nil
}
