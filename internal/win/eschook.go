package win

// The Esc stop (ticket 12): a low-level keyboard hook (WH_KEYBOARD_LL)
// that sees the physical Escape key while winuse is acting, so the user
// can take back control at any moment. The hook lives on the helper's UI
// thread — the overlay's when there is one, its own pumping thread as the
// fallback — because LL hooks are called on the installing thread while
// it pumps messages (win32.md §8). The callback stays a few comparisons
// plus atomic stores: Windows silently removes a hook whose callback
// outlives the LowLevelHooksTimeout, and this thread also pumps the
// overlay's messages.
//
// Injected keystrokes are ignored (LLKHF_INJECTED): winuse's own
// press-key Escape — and any other injector's — passes through untouched,
// so only a physical press stops winuse.
//
// While armed (an Action, a Batch or a launch wait is in progress), the
// physical Esc key is swallowed, the way Codex swallows it (codex-surface
// §4: "the key is swallowed, so the app doesn't receive it"): the user's
// Esc means "stop winuse", not "Escape into the controlled app". While
// not armed, every key — physical Esc included — passes through
// untouched, so the hook never eats the user's own typing between
// commands. The swallow pairs a key-down with its key-up (swallowing an
// up without its down would leave an app believing Esc is held), and a
// press is latched only for the duration of the armed scope: the next
// command starts clean.
//
// Headless scopes (ADR 0010, the headless spec's "Esc in Headless
// scopes") arm passively: winuse is not in control of the user's keyboard
// or foreground, so the user's Esc may well be meant for the app they are
// typing in. A physical Esc press in a passive scope still latches the
// stop (exit 130) but passes through to the app. Any swallowing scope
// armed at the same time wins — a Batch with a Headed step swallows for
// its whole run, Headless steps included.
//
// Esc stops every agent (multi-agent ticket 05, ADR 0014 Decision 5): every
// recorded press also advances a stop generation. A request that waits its
// turn behind another Action snapshots the generation when it arrives and
// is stopped, with nothing sent, when it moved while it waited. Waiting
// requests open a waiting scope: a press is then recorded (and passes
// through) even when the Action that holds the turn armed nothing, but the
// waiting scope never holds the running scope's latch, so a request that
// arrives after the press starts clean: Esc stops what is in flight, it is
// not a lock.
//
// Yield to the user (multi-agent ticket 08): while armed, that is while a
// Headed Action uses the real keyboard and pointer, any other real
// (non-injected) key press or mouse button or wheel stops it too, like
// Esc: the user reached for their keyboard or mouse, and winuse yields.
// The input passes through untouched (it is the user's), and the latch
// records that it was a yield, not Esc (Yielded), so the agent is told
// the user took over. A WH_MOUSE_LL hook on the same thread sees the
// mouse; moves are not counted (unmeasured whether SetCursorPos reads as
// injected there). Waiting requests are not stopped by a yield.

import (
	"errors"
	"fmt"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Keyboard-hook constants (win32.md §8; LowLevelKeyboardProc docs).
const (
	whKeyboardLL = 13

	wmKeyDown    = 0x100
	wmKeyUp      = 0x101
	wmSysKeyDown = 0x104
	wmSysKeyUp   = 0x105

	vkEscape = 0x1B

	llkhfInjected = 0x10

	whMouseLL     = 14
	llmhfInjected = 0x01
	wmXButtonDown = 0x020B
)

// msllHookStruct is the Win32 MSLLHOOKSTRUCT: the point, the mouse data,
// the flags, the time and the extra info.
type msllHookStruct struct {
	X, Y      int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

var (
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
)

// kbdllHookStruct is the Win32 KBDLLHOOKSTRUCT (24 bytes on amd64 and
// arm64: four uint32s, alignment pad, one pointer).
type kbdllHookStruct struct {
	VkCode, ScanCode, Flags, Time uint32
	ExtraInfo                     uintptr
}

var _ [24]byte = [unsafe.Sizeof(kbdllHookStruct{})]byte{}

// escLatch is the hook's state: the armed-scope nesting count, the latched
// press, and the down/up swallow pairing. It is the whole of the callback's
// logic, split from the syscall shim so the decision table is
// offline-testable.
type escLatch struct {
	// armed counts nested armed scopes (a Batch arms, each step's Action
	// arms again); the hook records and swallows only while it is > 0.
	armed atomic.Int32
	// passive counts nested passive scopes (Headless Actions and
	// all-Headless Batches, ADR 0010): while it is > 0 and armed is 0 the
	// hook records a press but lets the key through.
	passive atomic.Int32
	// pressed latches one press for the duration of the outermost scope of
	// either kind: several checks inside the scope all see it; leaving the
	// last scope (both counts back at 0) clears it, so a press never leaks
	// into the next command.
	pressed atomic.Bool
	// swallowUp is set when a key-down was swallowed, and cleared by its
	// key-up: an app must never see half an Esc press.
	swallowUp atomic.Bool
	// waiting counts requests waiting for their turn (multi-agent 05):
	// while it is > 0 a press advances gen even with no scope open.
	waiting atomic.Int32
	// gen counts the presses recorded in any scope or wait: the stop
	// generation waiting requests compare.
	gen atomic.Uint64
	// yielded marks the latched stop as the user's other input during an
	// armed scope (a key or a mouse button), not Esc; it clears with the
	// latch.
	yielded atomic.Bool
	// flushes counts the flush sentinels the hook swallowed (FlushInput).
	flushes       atomic.Uint64
	physicalDowns atomic.Uint64
}

// The flush sentinel (FlushInput): an unassigned virtual key injected with
// its own extra-info tag. The hook swallows it, so no App ever sees it.
const (
	flushVK  = 0xE8
	flushTag = 0x57494E46
)

// beginWait enters a waiting scope and returns the stop generation now.
func (l *escLatch) beginWait() uint64 {
	l.waiting.Add(1)
	return l.gen.Load()
}

// endWait leaves a waiting scope (never below zero).
func (l *escLatch) endWait() {
	for {
		cur := l.waiting.Load()
		if cur <= 0 || l.waiting.CompareAndSwap(cur, cur-1) {
			return
		}
	}
}

// stoppedSince reports whether a press was recorded since generation g.
func (l *escLatch) stoppedSince(g uint64) bool { return l.gen.Load() != g }

// arm enters an armed scope. Scopes nest; the outermost Disarm clears the
// latch.
func (l *escLatch) arm() { l.armed.Add(1) }

// disarm leaves an armed scope, clearing the latched press when the
// outermost scope ends. A disarm without an arm is a no-op (deferred
// disarms pair defensively), so the count never goes negative.
func (l *escLatch) disarm() { l.leave(&l.armed, &l.passive) }

// armPassive enters a passive scope (a Headless Action or Batch): presses
// latch but pass through, unless a swallowing scope is armed too. Scopes
// nest with each other and with armed ones.
func (l *escLatch) armPassive() { l.passive.Add(1) }

// disarmPassive leaves a passive scope; like disarm, a stray call is a
// no-op, and the latch clears only when no scope of either kind remains.
func (l *escLatch) disarmPassive() { l.leave(&l.passive, &l.armed) }

// leave decrements one scope count (never below zero) and clears the
// latched press when that was the last scope of its kind and none of the
// other kind is open: a passive step ending inside a swallowing Batch
// must not clear a press the Batch still has to see.
func (l *escLatch) leave(count, other *atomic.Int32) {
	for {
		cur := count.Load()
		if cur <= 0 {
			return
		}
		if count.CompareAndSwap(cur, cur-1) {
			if cur == 1 && other.Load() == 0 {
				l.pressed.Store(false)
				l.yielded.Store(false)
			}
			return
		}
	}
}

// stopped reports whether the user's Esc press was latched in the armed
// scope (a peek: the latch stays until the scope ends).
func (l *escLatch) stopped() bool { return l.pressed.Load() }

// onKey decides one keyboard event: true means the hook swallows it.
// A physical Esc key-down while armed is latched and swallowed; its
// key-up is swallowed to keep the pair together. A physical Esc key-down
// while only passive scopes are open is latched and passed through (its
// key-up then passes too: swallowUp stays false). Everything else — other
// keys, injected events, a press while nothing is armed — passes through.
func (l *escLatch) onKey(msg uint32, vk, flags uint32) bool {
	if flags&llkhfInjected != 0 {
		return false
	}
	if vk != vkEscape {
		if msg == wmKeyDown || msg == wmSysKeyDown {
			l.yield()
		}
		return false
	}
	switch msg {
	case wmKeyDown, wmSysKeyDown:
		l.physicalDowns.Add(1)
		if l.armed.Load() > 0 {
			l.pressed.Store(true)
			l.gen.Add(1)
			l.swallowUp.Store(true)
			return true
		}
		if l.passive.Load() > 0 {
			l.pressed.Store(true)
			l.gen.Add(1)
			return false
		}
		if l.waiting.Load() > 0 {
			l.gen.Add(1) // only waiting requests: they stop, the key passes
		}
		return false
	case wmKeyUp, wmSysKeyUp:
		// Swallow only the release of a press we swallowed (swallowUp is
		// false for a down that reached an app, whatever the arm state is
		// now), so an app never sees an Esc key-up without its key-down.
		return l.swallowUp.Swap(false)
	}
	return false
}

// yield latches the stop for the user's own input during an armed scope
// (see the file comment). Outside armed scopes it does nothing: between
// commands and in Headless scopes the user's input is theirs.
func (l *escLatch) yield() {
	if l.armed.Load() > 0 && !l.pressed.Load() {
		l.yielded.Store(true)
		l.pressed.Store(true)
	}
}

// onMouse decides one mouse event: a real button press or wheel turn
// during an armed scope yields. Mouse events always pass through.
func (l *escLatch) onMouse(msg, flags uint32) {
	if flags&llmhfInjected != 0 {
		return
	}
	switch msg {
	case wmLButtonDown, wmRButtonDown, wmMButtonDown, wmXButtonDown, wmMouseWheel, wmMouseHWheel:
		l.yield()
	}
}

// escHookResult is one keyboard event's verdict.
type escHookResult int

const (
	escPass    escHookResult = iota // pass the event on (CallNextHookEx)
	escSwallow                      // swallow the event (return 1, no chaining)
)

// escHookEvent is the whole decision the callback makes for one event,
// split from the syscall shim so it is offline-testable: nCode < 0 must
// always be passed on to the hook chain unread (LowLevelKeyboardProc
// docs); only a real (non-injected) Esc event is otherwise considered.
func escHookEvent(nCode int32, msg uint32, k kbdllHookStruct, l *escLatch) escHookResult {
	if nCode < 0 {
		return escPass
	}
	if k.VkCode == flushVK && k.ExtraInfo == flushTag {
		if msg == wmKeyUp || msg == wmSysKeyUp {
			l.flushes.Add(1)
		}
		return escSwallow
	}
	if l.onKey(msg, k.VkCode, k.Flags) {
		return escSwallow
	}
	return escPass
}

// EscWatcher is the helper's physical-Esc watcher: a WH_KEYBOARD_LL hook
// on a pumping UI thread plus the latch the commands share. Create one
// per helper process — on the overlay's UI thread with NewEscWatcherOnUI
// (the shared thread, ADR 0006), or with NewEscWatcher when there is no
// overlay thread to share — and Close it when the helper exits. Arm and
// Disarm bracket every scope the user can stop; Stopped is polled at the
// abort checkpoints.
type EscWatcher struct {
	latch escLatch

	post     func(func()) error // posts a job to the owning UI thread
	own      *uiThread          // non-nil: it owns a fallback UI thread
	hook     uintptr            // the hook handle; owned by the UI thread
	callback uintptr            // the NewCallback shim (one per watcher)
	mouse    uintptr            // the WH_MOUSE_LL hook (yield to the user); 0 when it did not install
	mouseCB  uintptr            // its NewCallback shim
	hookErr  error              // install's recorded failure
}

// NewEscWatcherOnUI installs the hook on the given pumping UI thread —
// the overlay's Do, the shared thread of ADR 0006. The install job runs
// on that thread (SetWindowsHookExW must be called from the thread that
// pumps the hook), bounded by the thread's job wait.
func NewEscWatcherOnUI(do func(func()) error) (*EscWatcher, error) {
	w := &EscWatcher{post: do}
	if err := do(w.install); err != nil {
		return nil, fmt.Errorf("installing the Esc keyboard hook on the UI thread: %w", err)
	}
	if err := w.installed(); err != nil {
		return nil, err
	}
	return w, nil
}

// NewEscWatcher installs the hook on its own pumping UI thread — the
// fallback when there is no overlay to share a thread with (a helper
// whose indicator could not start must still stop on Esc).
func NewEscWatcher() (*EscWatcher, error) {
	w := &EscWatcher{}
	t, err := startUIThread(func() error {
		w.install()
		return w.installed()
	})
	if err != nil {
		return nil, err
	}
	w.own = t
	w.post = t.do
	return w, nil
}

// install installs the hook. Runs on the UI thread; a failure is recorded
// rather than returned (thread jobs carry no value).
func (w *EscWatcher) install() {
	if err := LiveDesktopGuard(); err != nil {
		w.hookErr = err
		return
	}
	hMod, _, _ := procGetModuleHandleW.Call(0)
	w.callback = syscall.NewCallback(func(nCode, wParam uintptr, lParam unsafe.Pointer) uintptr {
		if escHookEvent(int32(nCode), uint32(wParam),
			*(*kbdllHookStruct)(lParam), &w.latch) == escSwallow {
			return 1
		}
		r, _, _ := procCallNextHookEx.Call(0, nCode, wParam, uintptr(lParam))
		return r
	})
	h, _, callErr := procSetWindowsHookExW.Call(whKeyboardLL, w.callback, hMod, 0)
	if h == 0 {
		w.hookErr = fmt.Errorf("SetWindowsHookExW(WH_KEYBOARD_LL) failed: %w", callErr)
		return
	}
	w.hook = h
	// The mouse half of yielding to the user: best effort, a Headed
	// Action just does not yield to the mouse without it.
	w.mouseCB = syscall.NewCallback(func(nCode, wParam uintptr, lParam unsafe.Pointer) uintptr {
		if int32(nCode) >= 0 {
			w.latch.onMouse(uint32(wParam), (*msllHookStruct)(lParam).Flags)
		}
		r, _, _ := procCallNextHookEx.Call(0, nCode, wParam, uintptr(lParam))
		return r
	})
	if m, _, _ := procSetWindowsHookExW.Call(whMouseLL, w.mouseCB, hMod, 0); m != 0 {
		w.mouse = m
	}
}

// installed reports install's outcome to the constructor.
func (w *EscWatcher) installed() error {
	if w.hookErr != nil {
		return fmt.Errorf("installing the Esc keyboard hook: %w", w.hookErr)
	}
	if w.hook == 0 {
		return errors.New("the Esc keyboard hook did not install")
	}
	return nil
}

// Close uninstalls the hook (on its owning thread, as UnhookWindowsHookEx
// requires) and stops a fallback thread this watcher owns. Best effort and
// idempotent: the system removes the hook when the process exits anyway.
// Safe on a nil watcher.
func (w *EscWatcher) Close() {
	if w == nil {
		return
	}
	if w.own != nil {
		if w.hook != 0 {
			_ = w.own.do(w.unhook)
		}
		w.own.close()
		w.own = nil
		return
	}
	if w.hook != 0 && w.post != nil {
		_ = w.post(w.unhook)
	}
}

// unhook removes the hook. Runs on the UI thread.
func (w *EscWatcher) unhook() {
	if w.hook != 0 {
		procUnhookWindowsHookEx.Call(w.hook)
		w.hook = 0
	}
	if w.mouse != 0 {
		procUnhookWindowsHookEx.Call(w.mouse)
		w.mouse = 0
	}
}

// Arm enters an armed scope: from here until the matching Disarm, a
// physical Esc press is latched (Stopped reports it) and swallowed (the
// controlled app never sees the key). Scopes nest — a Batch arms around
// its steps' Actions. Safe on a nil watcher (the helper's no-Esc
// degradation).
func (w *EscWatcher) Arm() {
	if w != nil {
		w.latch.arm()
	}
}

// Disarm leaves an armed scope. The outermost Disarm clears the latched
// press, so a stop never carries over into the next command. Safe on a
// nil watcher.
func (w *EscWatcher) Disarm() {
	if w != nil {
		w.latch.disarm()
	}
}

// ArmPassive enters a passive scope (a Headless Action or an all-Headless
// Batch, ADR 0010): until the matching DisarmPassive, a physical Esc press
// is latched (Stopped reports it) but reaches the app the user is typing
// in. An Arm scope open at the same time wins and swallows. Safe on a nil
// watcher.
func (w *EscWatcher) ArmPassive() {
	if w != nil {
		w.latch.armPassive()
	}
}

// DisarmPassive leaves a passive scope. The latch clears when no scope of
// either kind remains. Safe on a nil watcher.
func (w *EscWatcher) DisarmPassive() {
	if w != nil {
		w.latch.disarmPassive()
	}
}

// Stopped reports whether the user pressed the physical Esc key during
// the armed (or passive) scope. A nil watcher never stopped.
func (w *EscWatcher) Stopped() bool {
	if w == nil {
		return false
	}
	return w.latch.stopped()
}

// FlushInput waits until every event winuse injected before the call has
// passed the low-level hooks (polite real input, multi-agent 08). The
// system's raw input thread runs the hooks in order and then queues each
// event to the thread that owned the focus at that moment, so once the
// hook has swallowed a sentinel injected after them, the earlier events
// sit in their target's queue: the foreground can move without carrying
// keys typed for the target into another Window. It fails when the hook is
// not installed or the sentinel does not come through within timeout.
func (w *EscWatcher) FlushInput(timeout time.Duration) error {
	if w == nil || w.hook == 0 {
		return errors.New("no keyboard hook to flush the input through")
	}
	before := w.latch.flushes.Load()
	if err := sendInput(flushEvent(false), flushEvent(true)); err != nil {
		return err
	}
	deadline := time.Now().Add(timeout)
	for w.latch.flushes.Load() == before {
		if time.Now().After(deadline) {
			return fmt.Errorf("the injected input did not come through the hooks within %v", timeout)
		}
		time.Sleep(time.Millisecond)
	}
	return nil
}

// flushEvent is one half of the flush sentinel.
func flushEvent(up bool) input {
	var flags uint32
	if up {
		flags = keyEventfKeyUp
	}
	var in input
	in.Type = inputTypeKeyboard
	*(*keybdInput)(unsafe.Pointer(&in.U)) = keybdInput{Vk: flushVK, Flags: flags, ExtraInfo: flushTag}
	return in
}

// Yielded reports whether the latched stop was the user's own key or
// mouse input during a Headed Action rather than Esc. A nil watcher never
// yielded.
func (w *EscWatcher) Yielded() bool {
	if w == nil {
		return false
	}
	return w.latch.yielded.Load()
}

// BeginWait enters a waiting scope for a request about to wait for its
// turn behind another Action (multi-agent 05) and returns the stop
// generation to compare with StoppedSince. Safe on a nil watcher.
func (w *EscWatcher) BeginWait() uint64 {
	if w == nil {
		return 0
	}
	return w.latch.beginWait()
}

// EndWait leaves the waiting scope BeginWait entered. Safe on a nil
// watcher.
func (w *EscWatcher) EndWait() {
	if w != nil {
		w.latch.endWait()
	}
}

// StoppedSince reports whether the user pressed the physical Esc key, in
// any scope or wait, since BeginWait returned g. A nil watcher never
// stopped.
func (w *EscWatcher) StoppedSince(g uint64) bool {
	if w == nil {
		return false
	}
	return w.latch.stoppedSince(g)
}

func (w *EscWatcher) PhysicalEscKeyDowns() uint64 { return w.latch.physicalDowns.Load() }

// ErrEscStopped is returned by input injection aborted mid-way by the
// user's Esc press: the events already injected landed; nothing further
// is sent. The helper maps it to the exit-130 stop.
var ErrEscStopped = errors.New("the user pressed Esc")
