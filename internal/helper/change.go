package helper

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/uia"
	"github.com/hoangvu12/winuse/internal/wstate"
)

type changeReader interface {
	ChangeBaseline(context.Context, uint64) ([]wstate.Element, []wstate.Element, bool, bool)
	StageRead(context.Context, uint64) (context.Context, func([]wstate.Element) error)
}

type changeSample struct {
	tree   *wstate.Tree
	finish func([]wstate.Element) error
}

func (s Services) waitChange(ctx context.Context, a protocol.WaitArgs, want time.Duration, stopped func() bool) (string, *Error) {
	start := s.Now()
	w, e := resolveWindow(s, a.Window)
	if e != nil {
		return "", e
	}
	ref := strconv.FormatUint(w.ID, 10)
	what := "window " + ref
	bt := tabTargetOf(ctx)
	agent := AgentOf(ctx).ID
	var base, all []wstate.Element
	var partial bool
	var poll func() (changeSample, *Error)
	if bt != nil {
		what = fmt.Sprintf("tab %s of window %d", bt.short(), w.ID)
		ref = ""
		k := tabKeyOf(bt)
		prev, ok := s.tabStates.get(agent, k)
		if ok {
			base, all, partial = prev.elements, prev.elements, prev.partial
		}
		poll = func() (changeSample, *Error) {
			p := s
			p.tabStates = newTabStateStore()
			tree, e := p.readTabTree(ctx, bt)
			if e != nil {
				return changeSample{}, e
			}
			next, ok := p.tabStates.get(agent, k)
			if !ok {
				return changeSample{}, waitWindowClosed(what)
			}
			if next.partial {
				return changeSample{}, nil
			}
			return changeSample{tree, func(before []wstate.Element) error {
				if before == nil {
					return nil
				}
				s.tabStates.mu.Lock()
				defer s.tabStates.mu.Unlock()
				if s.tabStates.states[agent][k] != prev {
					return uia.ErrSuperseded
				}
				s.tabStates.states[agent][k] = next
				return nil
			}}, nil
		}
	} else {
		reader, ok := s.Trees.(changeReader)
		if !ok {
			return "", Fail("this helper cannot stage a Window State", "")
		}
		var paged bool
		base, all, partial, paged = reader.ChangeBaseline(ctx, w.ID)
		poll = func() (changeSample, *Error) {
			pctx, finish := reader.StageRead(ctx, w.ID)
			tree, e := readWindowTree(s, pctx, w)
			if e != nil {
				finish(nil)
				return changeSample{}, e
			}
			current, _, incomplete, merged := reader.ChangeBaseline(pctx, w.ID)
			if incomplete || len(current) == 0 || paged && !merged {
				finish(nil)
				return changeSample{}, nil
			}
			return changeSample{tree, finish}, nil
		}
	}
	if len(base) == 0 || partial {
		return "", Fail("wait change needs this agent's full Window State of "+what, "run winuse get-window-state "+a.Window+" first")
	}
	quiet := quietGap
	if a.QuietMS > 0 {
		quiet = time.Duration(a.QuietMS) * time.Millisecond
	}
	var last changeSample
	defer func() {
		if last.finish != nil {
			last.finish(nil)
		}
	}()
	var since time.Time
	var changed, holds, quietNow bool
	for ctx.Err() == nil {
		if stopped() {
			return "", escStopBeforeActError()
		}
		if !s.WindowOpen(w.ID) {
			return "", waitWindowClosed(what)
		}
		if _, _, err := s.reusedID(w.ID); err != nil {
			return "", err
		}
		next, err := poll()
		if stopped() {
			if next.finish != nil {
				next.finish(nil)
			}
			return "", escStopBeforeActError()
		}
		if err != nil {
			if !s.WindowOpen(w.ID) {
				return "", waitWindowClosed(what)
			}
			if ctx.Err() != nil {
				break
			}
			return "", err
		}
		now := s.Now()
		if next.tree == nil {
			since = time.Time{}
		} else {
			if last.tree == nil || len(wstate.Diff(last.tree.Elements, next.tree.Elements)) != 0 || since.IsZero() {
				since = now
			}
			if last.finish != nil {
				last.finish(nil)
			}
			last = next
			changed = len(wstate.Diff(base, last.tree.Elements)) != 0
			holds = changeCondition(a, last.tree)
			quietNow = now.Sub(since) >= quiet && now.Sub(start) <= want && ctx.Err() == nil
			if changed && holds && quietNow {
				break
			}
		}
		left := want - now.Sub(start)
		if left <= 0 {
			break
		}
		pause := min(treeWaitPoll, left)
		if changed && holds && !since.IsZero() {
			pause = min(pause, quiet-now.Sub(since))
		}
		s.Sleep(pause)
	}
	if stopped() {
		return "", escStopBeforeActError()
	}
	if !s.WindowOpen(w.ID) {
		return "", waitWindowClosed(what)
	}
	if _, _, err := s.reusedID(w.ID); err != nil {
		return "", err
	}
	if !changed {
		seen := "no change"
		if last.tree == nil {
			seen = "no complete Window State was read"
		}
		return "", waitTimeoutError("a change in "+what, want, seen, "check the Window State")
	}
	text, e := renderState(last.tree, windowRef{Diff: true}, ref, all, what)
	if e != nil {
		return "", e
	}
	err := last.finish(all)
	last.finish = nil
	if err != nil {
		return "", Fail(err.Error(), "read the Window State again")
	}
	s.sawWindow(w.ID)
	s.takeRecent(ctx, w.ID)
	if !holds || !quietNow || since.IsZero() {
		seen := "changed but still changing"
		if !holds {
			seen = "changed but --until was not satisfied"
		}
		e := waitTimeoutError("a quiet change in "+what, want, seen, "the diff is the last complete read")
		e.Out = text
		return "", e
	}
	return text + notePrefix + "changed and quiet for " + quiet.String() + "\n", nil
}

func changeCondition(a protocol.WaitArgs, t *wstate.Tree) bool {
	switch a.Until {
	case "text":
		return treeHasText(t, a.Value)
	case "gone":
		_, err := wstate.ResolveElementRef(t.Elements, a.Ref)
		var missing *wstate.NoMatchRefError
		return errors.As(err, &missing)
	}
	return true
}
