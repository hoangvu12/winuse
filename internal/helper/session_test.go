package helper

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/uia"
	"github.com/hoangvu12/winuse/internal/win"
)

type countingEsc struct {
	mu         sync.Mutex
	scopes     int
	waiting    int
	pressed    bool
	generation uint64
	downs      uint64
}

func (e *countingEsc) Arm()           { e.enter() }
func (e *countingEsc) ArmPassive()    { e.enter() }
func (e *countingEsc) Disarm()        { e.leave() }
func (e *countingEsc) DisarmPassive() { e.leave() }

func (e *countingEsc) enter() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scopes++
}

func (e *countingEsc) leave() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.scopes--
	if e.scopes == 0 {
		e.pressed = false
	}
}

func (e *countingEsc) Stopped() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.pressed
}

func (e *countingEsc) BeginWait() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.waiting++
	return e.generation
}

func (e *countingEsc) EndWait() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.waiting--
}

func (e *countingEsc) StoppedSince(generation uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.generation != generation
}

func (e *countingEsc) PhysicalEscKeyDowns() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.downs
}

func (e *countingEsc) physicalPress() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.downs++
	if e.scopes > 0 {
		e.pressed = true
	}
	if e.scopes > 0 || e.waiting > 0 {
		e.generation++
	}
}

type sessionHelper struct {
	*Server
	spy     *actionSpy
	esc     *countingEsc
	onClick func()
}

func newSessionHelper() *sessionHelper {
	h := &sessionHelper{spy: &actionSpy{point: uia.Point{X: 100, Y: 200}}, esc: &countingEsc{}, onClick: func() {}}
	services := h.spy.services()
	services.Esc = h.esc
	services.Click = func(uint64, int32, int32, win.MouseButton, int) error {
		h.spy.step("click")
		h.onClick()
		return nil
	}
	h.Server = New("0.1.0", time.Hour, 5*time.Second, CommandsWith(services), discardLogger())
	return h
}

func (h *sessionHelper) send(session, cmd string, args json.RawMessage) protocol.Response {
	return h.handle(&protocol.Request{V: protocol.Version, Ver: "0.1.0", Cmd: cmd, Args: args, Session: session})
}

func (h *sessionHelper) startSession(t *testing.T) string {
	t.Helper()
	resp := h.send("", protocol.SessionMarkCommand, nil)
	if !resp.OK || resp.Out == "" {
		t.Fatalf("starting a session: %+v", resp)
	}
	return resp.Out
}

func (h *sessionHelper) click(session string) protocol.Response {
	return h.send(session, "click", headedArgs(clickArgs("101", 2, 1, "left")))
}

func (h *sessionHelper) clicks() int {
	n := 0
	for _, step := range h.spy.recorded() {
		if step == "click" {
			n++
		}
	}
	return n
}

func wantStoppedSession(t *testing.T, resp protocol.Response) {
	t.Helper()
	if resp.OK || resp.Exit != protocol.ExitEsc || resp.Err != escStopMessage || resp.Code != protocol.CodeStopped || resp.Delivery != protocol.DeliveryNotDelivered {
		t.Errorf("response = %+v, want the Esc stop with nothing sent", resp)
	}
}

func TestEscDuringASessionRequestStopsTheRestOfTheSession(t *testing.T) {
	h := newSessionHelper()
	session := h.startSession(t)
	h.onClick = h.esc.physicalPress
	if resp := h.click(session); resp.Exit != protocol.ExitEsc {
		t.Fatalf("the pressed request = %+v, want exit 130", resp)
	}
	h.onClick = func() {}
	sent := len(h.spy.recorded())
	wantStoppedSession(t, h.click(session))
	wantStoppedSession(t, h.click(session))
	if after := h.spy.recorded(); len(after) != sent {
		t.Errorf("the stopped session still reached the desktop: %v", after[sent:])
	}
}

func TestEscBetweenSessionRequestsStopsEveryLaterCommand(t *testing.T) {
	h := newSessionHelper()
	session := h.startSession(t)
	if resp := h.click(session); !resp.OK {
		t.Fatalf("before the press: %+v", resp)
	}
	h.esc.physicalPress()
	sent := len(h.spy.recorded())
	for name := range h.commands {
		wantStoppedSession(t, h.send(session, name, nil))
	}
	if after := h.spy.recorded(); len(after) != sent {
		t.Errorf("the stopped session still reached the desktop: %v", after[sent:])
	}
}

func TestEscLeavesCommandsOutsideTheSessionRunning(t *testing.T) {
	h := newSessionHelper()
	h.startSession(t)
	h.esc.physicalPress()
	if resp := h.click(""); !resp.OK {
		t.Errorf("a command outside a session = %+v, want it to run", resp)
	}
	if resp := h.click(h.startSession(t)); !resp.OK {
		t.Errorf("a session started after the press = %+v, want it to run", resp)
	}
	if h.clicks() != 2 {
		t.Errorf("%d clicks ran, want 2", h.clicks())
	}
}

func TestSessionFromAnotherHelperIsRefused(t *testing.T) {
	session := newSessionHelper().startSession(t)
	restarted := newSessionHelper()
	resp := restarted.click(session)
	if resp.OK || resp.Exit != 1 || resp.Delivery != protocol.DeliveryNotDelivered || !strings.Contains(resp.Hint, "start a new winuse session") {
		t.Errorf("response = %+v, want a refusal that asks for a new session", resp)
	}
	if steps := restarted.spy.recorded(); slices.Contains(steps, "click") {
		t.Errorf("the refused click ran: %v", steps)
	}
}

func TestSessionNeedsAnEscStop(t *testing.T) {
	h := &sessionHelper{Server: New("0.1.0", time.Hour, 5*time.Second, CommandsWith((&actionSpy{}).services()), discardLogger())}
	resp := h.send("", protocol.SessionMarkCommand, nil)
	if resp.OK || resp.Exit != 1 || !strings.Contains(resp.Err, "Esc stop") || !strings.Contains(resp.Hint, "without a session") {
		t.Errorf("starting a session without an Esc stop = %+v, want a refusal that says how to go on", resp)
	}
	if resp := h.click(""); !resp.OK {
		t.Errorf("a command outside a session = %+v, want it to run", resp)
	}
}
