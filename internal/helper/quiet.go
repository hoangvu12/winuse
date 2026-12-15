package helper

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/hoangvu12/winuse/internal/page"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/win"
)

const quietGap = 300 * time.Millisecond

type readTarget struct {
	agent  string
	window uint64
	tab    holdKey
}

func targetOf(ctx context.Context, id uint64) readTarget {
	k := readTarget{agent: AgentOf(ctx).ID, window: id}
	if bt := tabTargetOf(ctx); bt != nil {
		k.window, k.tab = 0, tabKeyOf(bt)
	}
	return k
}

type recentAction struct {
	at    time.Time
	watch *settledRecord
}

type recentActions struct {
	mu      sync.Mutex
	pending map[readTarget]recentAction
}

func (s Services) measureAction(name string, cmd Command) Command {
	if !protocol.Observable(name) || name == "batch" {
		return cmd
	}
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		lanes, _ := laneSetOf(ctx)
		return s.runMeasured(ctx, lanes.window, name, cmd, args)
	}
}

func (s Services) runMeasured(ctx context.Context, id uint64, name string, cmd Command, args json.RawMessage) (string, *Error) {
	if s.recent == nil || !protocol.Observable(name) || id == 0 || name == "close-window" {
		return cmd(ctx, args)
	}
	start := s.Now()
	rec := &settledRecord{}
	out, e := cmd(context.WithValue(ctx, settledRecordKey{}, rec), args)
	if e != nil {
		return out, e
	}
	now := s.Now()
	s.recent.mu.Lock()
	for k, a := range s.recent.pending {
		if now.Sub(a.at) >= page.SettleBound {
			delete(s.recent.pending, k)
		}
	}
	s.recent.pending[targetOf(ctx, id)] = recentAction{now, rec}
	s.recent.mu.Unlock()
	if !observing(ctx) {
		record(ctx, func(f *responseFields) {
			target := "Window"
			if tabTargetOf(ctx) != nil || protocol.IsNavCommand(name) || name == "eval" {
				target = "Page"
			}
			if f.Settle == nil {
				f.Settle = &protocol.Settle{Target: target, Status: "not measured", AfterMS: now.Sub(start).Milliseconds()}
			}
			if rec.set {
				f.Settle = settleField("Page", rec.r)
			}
		})
	}
	return out, nil
}

func (s Services) takeRecent(ctx context.Context, id uint64) recentAction {
	if s.recent == nil {
		return recentAction{}
	}
	k := targetOf(ctx, id)
	s.recent.mu.Lock()
	defer s.recent.mu.Unlock()
	a := s.recent.pending[k]
	delete(s.recent.pending, k)
	return a
}

func (s Services) beforeRead(ctx context.Context, w win.WindowInfo) string {
	a := s.takeRecent(ctx, w.ID)
	if a.watch == nil || s.Now().Sub(a.at) >= page.SettleBound {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, page.SettleBound)
	defer cancel()
	ctx = context.WithValue(ctx, settledRecordKey{}, a.watch)
	if bt := tabTargetOf(ctx); bt != nil {
		if bt.session == "" || bt.tab.Internal {
			return ""
		}
		return s.settleNote(ctx, bt.conn.Client, bt.session)
	}
	if s.Pages != nil && s.Pages.Browser(w) != "" && s.live() != nil {
		if note := s.settleWindow(ctx, w); note != "" {
			return note
		}
	}
	if s.WatchApp == nil || ctx.Err() != nil {
		return ""
	}
	watch, err := s.WatchApp(w)
	if err != nil || watch == nil {
		return ""
	}
	defer watch.Close()
	start := s.Now()
	last := start
	for {
		sample := watch.Sample()
		now := s.Now()
		if !sample.OK || s.Esc.Stopped() {
			return ""
		}
		if !sample.UIWaiting || watch.Pending() {
			last = now
		}
		if sample.Changed.After(last) {
			last = sample.Changed
		}
		elapsed := now.Sub(start)
		need := quietGap - now.Sub(last)
		if need <= 0 || elapsed >= page.SettleBound || ctx.Err() != nil {
			return measured(ctx, "Window", page.SettleResult{Settled: need <= 0, After: elapsed})
		}
		s.Sleep(min(need, page.SettlePoll, page.SettleBound-elapsed))
	}
}

func settleField(target string, r page.SettleResult) *protocol.Settle {
	status := "quiet"
	if !r.Settled {
		status = "still changing"
	}
	return &protocol.Settle{Target: target, Status: status, AfterMS: r.After.Milliseconds()}
}

func measured(ctx context.Context, target string, r page.SettleResult) string {
	field := settleField(target, r)
	record(ctx, func(f *responseFields) { f.Settle = field })
	if !r.Settled && r.Busy != "" {
		return notePrefix + r.Note() + "\n"
	}
	return settleLine(field)
}

func settleLine(field *protocol.Settle) string {
	elapsed := seconds(time.Duration(field.AfterMS) * time.Millisecond)
	if field.Status == "idle" {
		return notePrefix + "App idle after " + elapsed + "; the next read checks for quiet\n"
	}
	if field.Status == "not measured" {
		return notePrefix + "Action took " + elapsed + "; the next read checks for quiet\n"
	}
	line := notePrefix + "the " + field.Target + " " + field.Status + " after " + elapsed
	if field.Status == "quiet" {
		line += "; quiet is not finished: for slow work, wait <window> change --until text <text>"
	}
	return line + "\n"
}
