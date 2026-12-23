package win

// The Esc-stop hook's offline tests (ticket 12): the latch's decision
// table (which keyboard events are swallowed and latched), the nested
// armed scopes, and the guard that no offline test can install the real
// hook. The syscall callback itself, the thread and the actual
// SetWindowsHookExW call are exercised only by the user-run e2e suite —
// a hook on the live desktop is exactly what offline tests must never
// install.

import (
	"errors"
	"testing"
)

// escEvent is one keyboard event for the decision-table tests.
type escEvent struct {
	nCode int32
	msg   uint32
	vk    uint32
	flags uint32
}

// physicalEscDown is a real Esc press.
var physicalEscDown = escEvent{nCode: 0, msg: wmKeyDown, vk: vkEscape}

// event runs one event against the latch and returns the hook's verdict.
func (e escEvent) event(l *escLatch) escHookResult {
	return escHookEvent(e.nCode, e.msg, kbdllHookStruct{VkCode: e.vk, Flags: e.flags}, l)
}

func TestEscLatchPassesEverythingWhileNotArmed(t *testing.T) {
	// The user's own keyboard is untouched between commands: a physical
	// Esc press (down and up) passes through, and nothing latches.
	l := &escLatch{}
	if r := physicalEscDown.event(l); r != escPass {
		t.Errorf("physical Esc down while not armed: verdict %v, want pass", r)
	}
	if l.stopped() {
		t.Error("a press while not armed must not latch")
	}
	if r := (escEvent{msg: wmKeyUp, vk: vkEscape}).event(l); r != escPass {
		t.Errorf("physical Esc up while not armed: verdict %v, want pass", r)
	}
}

func TestPhysicalEscKeyDownsCountWhetherArmedOrNot(t *testing.T) {
	w := &EscWatcher{}
	if verdict := physicalEscDown.event(&w.latch); verdict != escPass || w.PhysicalEscKeyDowns() != 1 {
		t.Errorf("not armed: verdict %v with %d presses, want the key passed on and 1 press", verdict, w.PhysicalEscKeyDowns())
	}
	w.Arm()
	physicalEscDown.event(&w.latch)
	w.Disarm()
	if w.PhysicalEscKeyDowns() != 2 {
		t.Errorf("after an armed press: %d presses, want 2", w.PhysicalEscKeyDowns())
	}
	for _, other := range []escEvent{
		{msg: wmKeyDown, vk: vkEscape, flags: llkhfInjected},
		{msg: wmKeyUp, vk: vkEscape},
		{msg: wmKeyDown, vk: 'A'},
	} {
		other.event(&w.latch)
	}
	if w.PhysicalEscKeyDowns() != 2 {
		t.Errorf("injected keys, key-ups and other keys count: %d presses, want 2", w.PhysicalEscKeyDowns())
	}
}

func TestEscLatchLatchesAndSwallowsPhysicalEscWhileArmed(t *testing.T) {
	// While winuse acts, the physical Esc key-down is swallowed (Codex
	// swallows the key) and latched; its key-up is swallowed too, so the
	// app never sees half a press.
	l := &escLatch{}
	l.arm()
	defer l.disarm()

	if r := physicalEscDown.event(l); r != escSwallow {
		t.Errorf("physical Esc down while armed: verdict %v, want swallow", r)
	}
	if !l.stopped() {
		t.Error("a press while armed must latch")
	}
	if r := (escEvent{msg: wmKeyUp, vk: vkEscape}).event(l); r != escSwallow {
		t.Errorf("the swallowed press's key-up: verdict %v, want swallow", r)
	}
	// The up of a swallowed down stays swallowed even after the scope
	// ends: the pairing must survive the arm state flipping.
	if r := (escEvent{msg: wmKeyUp, vk: vkEscape}).event(l); r != escPass {
		t.Errorf("a second key-up: verdict %v, want pass (its down was already paired)", r)
	}
}

func TestEscLatchIgnoresInjectedKeys(t *testing.T) {
	// Injected events — winuse's own press-key Escape, any other
	// injector's — never latch and never swallow, in both directions,
	// armed or not. This is what keeps `press-key Escape` working.
	l := &escLatch{}
	l.arm()
	defer l.disarm()

	for _, tc := range []struct {
		name  string
		event escEvent
	}{
		{"injected down", escEvent{msg: wmKeyDown, vk: vkEscape, flags: llkhfInjected}},
		{"injected up", escEvent{msg: wmKeyUp, vk: vkEscape, flags: llkhfInjected}},
		{"injected with winuse's tag", escEvent{msg: wmKeyDown, vk: vkEscape, flags: llkhfInjected}},
	} {
		if r := tc.event.event(l); r != escPass {
			t.Errorf("%s: verdict %v, want pass", tc.name, r)
		}
	}
	if l.stopped() {
		t.Error("an injected Esc must not latch")
	}
}

func TestEscLatchSwallowsOnlyThePairedKeyUp(t *testing.T) {
	// A press that reached an app (down passed through) must not have its
	// key-up swallowed by a later armed scope: an app would believe Esc is
	// still held.
	l := &escLatch{}
	l.arm()
	l.disarm() // back to unarmed
	// The user presses Esc while nothing is armed: down and up both pass.
	if r := physicalEscDown.event(l); r != escPass {
		t.Fatalf("down while not armed: verdict %v, want pass", r)
	}
	l.arm()
	defer l.disarm()
	if r := (escEvent{msg: wmKeyUp, vk: vkEscape}).event(l); r != escPass {
		t.Errorf("an unpaired key-up while armed: verdict %v, want pass", r)
	}
}

func TestEscLatchPassesOtherKeysAndSyskeyForms(t *testing.T) {
	// Other keys pass while armed; the Alt+Esc syskey forms of the Esc
	// key are treated as Esc presses (win32.md §8 checks both message
	// forms); nCode < 0 always passes unread.
	l := &escLatch{}
	l.arm()
	defer l.disarm()

	for _, tc := range []struct {
		name  string
		event escEvent
		want  escHookResult
	}{
		{"another key", escEvent{msg: wmKeyDown, vk: 'A'}, escPass},
		{"another key up", escEvent{msg: wmKeyUp, vk: 'A'}, escPass},
		{"nCode below zero", escEvent{nCode: -1, msg: wmKeyDown, vk: vkEscape}, escPass},
		{"injected syskey", escEvent{msg: wmSysKeyDown, vk: vkEscape, flags: llkhfInjected}, escPass},
		{"physical syskey down while armed", escEvent{msg: wmSysKeyDown, vk: vkEscape}, escSwallow},
	} {
		if r := tc.event.event(l); r != tc.want {
			t.Errorf("%s: verdict %v, want %v", tc.name, r, tc.want)
		}
	}
	if !l.stopped() {
		t.Error("the syskey Esc press must latch like a plain one")
	}
	if r := (escEvent{msg: wmSysKeyUp, vk: vkEscape}).event(l); r != escSwallow {
		t.Errorf("the syskey press's up: verdict %v, want swallow", r)
	}
}

func TestEscLatchNestedScopesKeepThePress(t *testing.T) {
	// A Batch arms around its steps' Actions: a press latched in an inner
	// scope stays latched for the outer one to see, and only the
	// outermost Disarm clears it.
	l := &escLatch{}
	l.arm() // the Batch
	l.arm() // a step's Action
	if r := physicalEscDown.event(l); r != escSwallow {
		t.Fatalf("press inside a nested scope: verdict %v, want swallow", r)
	}
	l.disarm() // the step ends; the press stays latched for the Batch
	if !l.stopped() {
		t.Error("the press must stay latched for the enclosing scope")
	}
	l.disarm() // the Batch ends
	if l.stopped() {
		t.Error("the outermost Disarm must clear the latch")
	}
}

func TestEscLatchDisarmWithoutArmIsHarmless(t *testing.T) {
	// A stray Disarm (a bug elsewhere) must not make the count negative
	// and swallow presses of the next scope.
	l := &escLatch{}
	l.disarm()
	l.disarm()
	l.arm()
	if l.stopped() {
		t.Error("a stray disarm must not latch anything")
	}
	if r := physicalEscDown.event(l); r != escSwallow {
		t.Fatalf("press after stray disarms: verdict %v, want swallow", r)
	}
	l.disarm()
	if l.stopped() {
		t.Error("the scope ended; the latch must clear")
	}
}

func TestEscLatchPassiveScopeLatchesButPassesThrough(t *testing.T) {
	// A Headless scope (ADR 0010): the user's Esc still stops winuse, but
	// the key reaches the app they are typing in — down and up alike.
	l := &escLatch{}
	l.armPassive()
	if r := physicalEscDown.event(l); r != escPass {
		t.Errorf("physical Esc down in a passive scope: verdict %v, want pass", r)
	}
	if !l.stopped() {
		t.Error("a press in a passive scope must latch")
	}
	if r := (escEvent{msg: wmKeyUp, vk: vkEscape}).event(l); r != escPass {
		t.Errorf("its key-up: verdict %v, want pass (the down was not swallowed)", r)
	}
	// Injected Esc never latches, passive or not.
	l2 := &escLatch{}
	l2.armPassive()
	if r := (escEvent{msg: wmKeyDown, vk: vkEscape, flags: llkhfInjected}).event(l2); r != escPass || l2.stopped() {
		t.Errorf("injected Esc in a passive scope: verdict %v, stopped %v; want pass and no latch", r, l2.stopped())
	}
	l.disarmPassive()
	if l.stopped() {
		t.Error("leaving the last passive scope must clear the latch")
	}
}

func TestEscLatchSwallowingScopeWinsOverPassive(t *testing.T) {
	// A Batch with a Headed step arms the swallowing scope for its whole
	// run; a Headless step inside it arms passively. The swallow wins, and
	// the step ending must not clear the press the Batch still has to see.
	for _, order := range []string{"armed first", "passive first"} {
		t.Run(order, func(t *testing.T) {
			l := &escLatch{}
			if order == "armed first" {
				l.arm()
				l.armPassive()
			} else {
				l.armPassive()
				l.arm()
			}
			if r := physicalEscDown.event(l); r != escSwallow {
				t.Errorf("Esc down with both scopes open: verdict %v, want swallow", r)
			}
			if r := (escEvent{msg: wmKeyUp, vk: vkEscape}).event(l); r != escSwallow {
				t.Errorf("its key-up: verdict %v, want swallow (paired)", r)
			}
			l.disarmPassive()
			if !l.stopped() {
				t.Error("the passive scope ended inside the armed one; the press must stay latched")
			}
			l.disarm()
			if l.stopped() {
				t.Error("no scope left; the latch must clear")
			}
		})
	}
	// The other way round: an armed scope ending inside a passive one
	// keeps the press for the passive scope.
	l := &escLatch{}
	l.armPassive()
	l.arm()
	physicalEscDown.event(l)
	l.disarm()
	if !l.stopped() {
		t.Error("the armed scope ended inside a passive one; the press must stay latched")
	}
	// With only the passive scope left, a press passes through again.
	if r := physicalEscDown.event(l); r != escPass {
		t.Errorf("Esc down after the armed scope ended: verdict %v, want pass", r)
	}
	l.disarmPassive()
	if l.stopped() {
		t.Error("no scope left; the latch must clear")
	}
}

func TestEscLatchPassiveScopesNestAndStrayDisarmsAreHarmless(t *testing.T) {
	l := &escLatch{}
	l.disarmPassive() // stray: must not go negative
	l.armPassive()    // an all-Headless Batch
	l.armPassive()    // its step
	physicalEscDown.event(l)
	l.disarmPassive()
	if !l.stopped() {
		t.Error("the Batch's passive scope is still open; the press must stay latched")
	}
	l.disarmPassive()
	if l.stopped() {
		t.Error("the outermost passive scope ended; the latch must clear")
	}
	// Nothing open: a press passes and does not latch.
	if r := physicalEscDown.event(l); r != escPass || l.stopped() {
		t.Errorf("press with no scope: verdict %v, stopped %v; want pass, no latch", r, l.stopped())
	}
}

func TestEscWatcherNeverInstallsInOfflineTests(t *testing.T) {
	// The hard rule: no offline test may install the real hook on the
	// live desktop. Both constructors refuse from inside a test binary
	// (LiveDesktopGuard inside the install job), and nothing they could
	// have installed survives.
	w, err := NewEscWatcher()
	if err == nil {
		w.Close()
		t.Fatal("the fallback watcher must refuse to install the hook inside a test binary")
	}
	if !errors.Is(err, ErrLiveDesktopInTest) {
		t.Errorf("error = %v, want the live-desktop refusal", err)
	}

	// The shared-thread form installs through the same guarded job.
	w2, err := NewEscWatcherOnUI(func(job func()) error {
		job()
		return nil
	})
	if err == nil {
		w2.Close()
		t.Fatal("the shared-thread watcher must refuse to install the hook inside a test binary")
	}
	if !errors.Is(err, ErrLiveDesktopInTest) {
		t.Errorf("error = %v, want the live-desktop refusal", err)
	}
}

func TestEscWatcherArmDisarmStoppedThroughTheWatcher(t *testing.T) {
	// The watcher's exported surface is the latch's, with a nil receiver
	// safe to call (a Services with no watcher).
	w := &EscWatcher{}
	w.Arm()
	if w.Stopped() {
		t.Error("nothing pressed yet")
	}
	w.latch.pressed.Store(true)
	if !w.Stopped() {
		t.Error("the latched press must be visible")
	}
	w.Disarm()
	if w.Stopped() {
		t.Error("the scope ended; the latch must clear")
	}

	// The passive surface: latched without swallowing, cleared on leave.
	w.ArmPassive()
	w.latch.pressed.Store(true)
	if !w.Stopped() {
		t.Error("a press latched in a passive scope must be visible")
	}
	w.DisarmPassive()
	if w.Stopped() {
		t.Error("the passive scope ended; the latch must clear")
	}

	var nilWatch *EscWatcher
	nilWatch.Arm()
	nilWatch.ArmPassive()
	if nilWatch.Stopped() {
		t.Error("a nil watcher must never report stopped")
	}
	nilWatch.DisarmPassive()
	nilWatch.Disarm()
	nilWatch.Close()
}

// Esc stops every agent (multi-agent 05): a press during a running scope
// advances the stop generation a waiting request compares; a press while
// only requests wait is recorded too and passes through, without leaving a
// latch for the next command; a request that arrives after the press sees
// no stop.
func TestEscLatchStopsWaitingRequests(t *testing.T) {
	l := &escLatch{}
	l.arm() // the running Action
	waiting := l.beginWait()
	if l.stoppedSince(waiting) {
		t.Fatal("stopped before any press")
	}
	physicalEscDown.event(l)
	if !l.stopped() || !l.stoppedSince(waiting) {
		t.Error("the press must stop the running and the waiting request")
	}
	l.disarm()
	l.endWait()
	later := l.beginWait()
	if l.stoppedSince(later) || l.stopped() {
		t.Error("a request that arrives after the press must run")
	}
	l.endWait()

	// Only waiting requests: the press is recorded, passes through and
	// latches nothing.
	l = &escLatch{}
	g := l.beginWait()
	if r := physicalEscDown.event(l); r != escPass {
		t.Errorf("a press while only waiting: verdict %v, want pass", r)
	}
	if !l.stoppedSince(g) || l.stopped() {
		t.Error("the waiting request must stop, with no latch left for the next command")
	}
	l.endWait()
	l.endWait() // a stray end is harmless
	if l.waiting.Load() != 0 {
		t.Errorf("waiting = %d", l.waiting.Load())
	}
	// Nothing in flight: a press records nothing.
	g = l.gen.Load()
	physicalEscDown.event(l)
	if l.gen.Load() != g {
		t.Error("a press with nothing in flight must not count")
	}
}
