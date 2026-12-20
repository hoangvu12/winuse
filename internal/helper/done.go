package helper

// The end of an Agent's turn: `winuse done`, and the same cleanup when the
// Agent goes idle. It releases the keys and mouse buttons winuse still
// holds and puts the real pointer back where the user left it before a
// hover kept it elsewhere, unless the user has moved it since. The
// in-control overlay needs nothing: every Action hides it on its way out.
// The Agent's cursor fades through agentFader when the Cursor offers it.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hoangvu12/winuse/internal/agent"
)

// DoneCommand is the explicit end of an Agent's turn.
const DoneCommand = "done"

// pointerTrip is where the user had the pointer before an Agent's hovers
// kept it, and where winuse left it after the last of them.
type pointerTrip struct {
	homeX, homeY int32
	leftX, leftY int32
}

// finishState is each Agent's pointer trip and idle timer.
type finishState struct {
	mu     sync.Mutex
	trips  map[string]pointerTrip
	timers map[string]*time.Timer
}

func newFinishState() *finishState {
	return &finishState{trips: map[string]pointerTrip{}, timers: map[string]*time.Timer{}}
}

// agentFader is a Cursor that can fade one Agent's cursor now.
type agentFader interface {
	FadeAgent(who agent.Identity)
}

// notePointerKept records, after a Headed run whose hover kept the
// pointer, where the user had it and where winuse left it. A later hover
// that starts where the last one left the pointer keeps the first home.
func (s Services) notePointerKept(ctx context.Context, r *politeRun) {
	d := r.saved
	if !r.keepPointer || !d.cursorOK || !d.leftOK {
		return
	}
	id := AgentOf(ctx).ID
	s.finish.mu.Lock()
	defer s.finish.mu.Unlock()
	trip, ok := s.finish.trips[id]
	if !ok || !near(d.cursorX, trip.leftX) || !near(d.cursorY, trip.leftY) {
		trip.homeX, trip.homeY = d.cursorX, d.cursorY
	}
	trip.leftX, trip.leftY = d.leftX, d.leftY
	s.finish.trips[id] = trip
}

// finishAgent cleans up after who and says what it did.
func (s Services) finishAgent(who agent.Identity) string {
	var did []string
	if n := s.releaseHeld(); n > 0 {
		s.flushInput()
		did = append(did, fmt.Sprintf("released %d held keys and buttons", n))
	}
	s.finish.mu.Lock()
	trip, ok := s.finish.trips[who.ID]
	delete(s.finish.trips, who.ID)
	s.finish.mu.Unlock()
	if ok && s.CursorPos != nil && s.PutCursor != nil {
		if x, y, cur := s.CursorPos(); cur && near(x, trip.leftX) && near(y, trip.leftY) {
			if err := s.PutCursor(trip.homeX, trip.homeY); err == nil {
				did = append(did, fmt.Sprintf("put the pointer back at %d,%d", trip.homeX, trip.homeY))
			}
		} else if cur {
			did = append(did, "left the pointer where the user moved it")
		}
	}
	if f, ok := s.Cursor.(agentFader); ok {
		f.FadeAgent(who)
	}
	if len(did) == 0 {
		return "done: nothing to clean up\n"
	}
	return "done: " + strings.Join(did, "; ") + "\n"
}

// done is `winuse done`.
func done(s Services) Command {
	return func(ctx context.Context, _ json.RawMessage) (string, *Error) {
		return s.finishAgent(AgentOf(ctx)), nil
	}
}

// finishWhenIdle restarts the Agent's idle timer after each of its
// commands. It fires shortly before the helper's own idle exit, the
// moment the Agent's screenshots and cursor go too, and runs the same
// cleanup as done on the desktop lane.
func (s Services) finishWhenIdle(cmd Command) Command {
	if s.Shots == nil || s.Shots.Idle <= 0 {
		return cmd
	}
	after := s.Shots.Idle - s.Shots.Idle/10
	finish := s.serialized(func(ctx context.Context, _ json.RawMessage) (string, *Error) {
		return s.finishAgent(AgentOf(ctx)), nil
	})
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		defer func() {
			who := AgentOf(ctx)
			s.finish.mu.Lock()
			defer s.finish.mu.Unlock()
			if t := s.finish.timers[who.ID]; t != nil {
				t.Stop()
			}
			s.finish.timers[who.ID] = time.AfterFunc(after, func() {
				ctx, cancel := context.WithTimeout(withAgent(context.Background(), who), time.Minute)
				defer cancel()
				_, _ = finish(ctx, nil)
			})
		}()
		return cmd(ctx, args)
	}
}
