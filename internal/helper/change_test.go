package helper

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/wstate"
)

type changingTrees struct {
	stored []wstate.Element
	sample func() *wstate.Tree
}

type stagedTreeKey struct{}

func (c *changingTrees) Capture(ctx context.Context, _ uint64, _, _ string, _ time.Duration) (*wstate.Tree, error) {
	t := c.sample()
	if p, ok := ctx.Value(stagedTreeKey{}).(*[]wstate.Element); ok {
		*p = t.Elements
	} else {
		c.stored = t.Elements
	}
	return t, nil
}
func (c *changingTrees) ChangeBaseline(_ context.Context, _ uint64) ([]wstate.Element, []wstate.Element, bool, bool) {
	return c.stored, c.stored, false, false
}
func (c *changingTrees) StageRead(ctx context.Context, _ uint64) (context.Context, func([]wstate.Element) error) {
	var next []wstate.Element
	return context.WithValue(ctx, stagedTreeKey{}, &next), func(before []wstate.Element) error {
		if before != nil {
			c.stored = next
		}
		return nil
	}
}

func TestChangeOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, until, want string
		elapsed           int
	}{
		{"text", "text", "changed and quiet for 300ms", 800},
		{"gone", "gone", "changed and quiet for 300ms", 800},
		{"busy", "", "changed but still changing", 650},
		{"same", "", "no change", 650},
		{"closed", "", "the Window closed", 250},
		{"reverted", "", "no change", 650},
		{"unfinished", "text", "--until was not satisfied", 650},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := observeFixture(t)
			before.Elements[1].Name = "Stop"
			middle := *after
			middle.Elements = append([]wstate.Element(nil), after.Elements...)
			middle.Elements[1].Name = "Stop"
			middle.Elements[26].Name = "Draft"
			d := newWaitDesk()
			s := d.services()
			s.Now = func() time.Time { return time.Unix(1, 0).Add(d.slept()) }
			trees := &changingTrees{stored: before.Elements}
			s.Trees = trees
			trees.sample = func() *wstate.Tree {
				if trees.stored[13].Toggle != "off" {
					t.Fatal("a poll replaced the baseline")
				}
				switch tc.name {
				case "same":
					return before
				case "reverted":
					if d.slept() > 0 {
						return before
					}
				case "busy":
					if d.slept() == 250*time.Millisecond || d.slept() == 650*time.Millisecond {
						return after
					}
				case "text", "gone":
					if d.slept() >= 500*time.Millisecond {
						return after
					}
				}
				return &middle
			}
			if tc.name == "closed" {
				d.open = func(n int) bool { return n < 2 }
			}
			a := protocol.WaitArgs{Window: "101", For: "change", Until: tc.until, TimeoutMS: 650}
			if tc.until == "gone" {
				a.Ref = "name:Stop"
			} else if tc.until == "text" {
				a.Value = "Saved"
			}
			if tc.elapsed == 800 {
				a.TimeoutMS = 1200
			}
			out, e := runCommand(t, CommandsWith(s), "wait", a)
			if e != nil {
				out = e.Out + e.Msg
			}
			if (e == nil) != (tc.elapsed == 800) || !strings.Contains(out, tc.want) || d.slept() != time.Duration(tc.elapsed)*time.Millisecond {
				t.Fatalf("after %v: %s", d.slept(), out)
			}
			if tc.name == "same" || tc.name == "closed" || tc.name == "reverted" {
				if trees.stored[13].Toggle != "off" {
					t.Fatal("lost old indexes")
				}
				return
			}
			if !strings.Contains(out, "~13 check box Notify me on") || trees.stored[13].Toggle != "on" {
				t.Fatalf("diff and stored read disagree: %s", out)
			}
		})
	}
}

func TestChangeOnATab(t *testing.T) {
	r := newBgRig(t)
	now := time.Unix(1, 0)
	r.svc.Now = func() time.Time { return now }
	r.svc.Sleep = func(d time.Duration) { now = now.Add(d) }
	r.svc.WindowOpen = func(uint64) bool { return true }
	r.cmds = CommandsWith(r.svc)
	const ref = "301:e200"
	if _, e := r.as(t, "a", "get-window-state", protocol.GetWindowArgs{Window: ref}); e != nil {
		t.Fatal(e)
	}
	if _, e := r.as(t, "a", "set-value", protocol.SetValueArgs{Window: ref, ElementIndex: idx(elEmail), Value: "Updated"}); e != nil {
		t.Fatal(e)
	}
	wait := protocol.WaitArgs{Window: ref, For: "change", Until: "text", Value: "Continue", TimeoutMS: 1000, QuietMS: 100}
	if _, e := r.as(t, "b", "wait", wait); e == nil || !strings.Contains(e.Msg, "full Window State") {
		t.Fatal(e)
	}
	out, e := r.as(t, "a", "wait", wait)
	if e != nil || !strings.Contains(out, "1 button Continue") || !strings.Contains(out, "quiet for 100ms") {
		t.Fatalf("%s %v", out, e)
	}
	if _, e := r.as(t, "a", "click", protocol.ClickArgs{Window: ref, Ref: "name:Continue"}); e != nil {
		t.Fatal(e)
	}
	r.noUserImpact(t)
}
