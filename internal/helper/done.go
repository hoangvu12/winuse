package helper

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

type pointerTrip struct {
	homeX, homeY int32
	leftX, leftY int32
}

type finishState struct {
	mu     sync.Mutex
	trips  map[string]pointerTrip
	timers map[string]*time.Timer
}

func newFinishState() *finishState {
	return &finishState{trips: map[string]pointerTrip{}, timers: map[string]*time.Timer{}}
}

type agentCursorCloser interface {
	CloseAgent(who agent.Identity)
}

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
	if f, ok := s.Cursor.(agentCursorCloser); ok {
		f.CloseAgent(who)
	}
	if len(did) == 0 {
		return "done: nothing to clean up\n"
	}
	return "done: " + strings.Join(did, "; ") + "\n"
}

func done(s Services) Command {
	return func(ctx context.Context, _ json.RawMessage) (string, *Error) {
		return s.finishAgent(AgentOf(ctx)), nil
	}
}

func (s Services) finishWhenIdle(cmd Command) Command {
	if s.Shots == nil || s.Shots.Idle <= 0 {
		return cmd
	}
	after := beforeIdleExit(s.Shots.Idle)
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

func beforeIdleExit(idle time.Duration) time.Duration { return idle - idle/10 }
