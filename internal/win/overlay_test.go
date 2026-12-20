package win

import (
	"image/color"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestPresenceNamesTheAgentsActiveWithinTheLinger(t *testing.T) {
	var m presenceModel
	m.touch("", cursorAccent, t0)
	m.touch("claude", CursorPalette[0], t0.Add(5*time.Second))
	linger := 10 * time.Second

	if got := m.prune(t0.Add(9*time.Second), linger); len(got) != 2 {
		t.Fatalf("9 s in both Agents are live, got %+v", got)
	}
	if got := m.until(linger); !got.Equal(t0.Add(15 * time.Second)) {
		t.Errorf("the overlay lasts until %v, want 15 s after the first touch", got.Sub(t0))
	}
	live := m.prune(t0.Add(11*time.Second), linger)
	if len(live) != 1 || live[0].label != "claude" {
		t.Fatalf("11 s in only claude is live, got %+v", live)
	}
	m.touch("claude", CursorPalette[0], t0.Add(12*time.Second))
	if got := m.until(linger); !got.Equal(t0.Add(22 * time.Second)) {
		t.Errorf("a new touch extends the linger to %v, want 22 s", got.Sub(t0))
	}
	if got := m.prune(t0.Add(23*time.Second), linger); len(got) != 0 {
		t.Errorf("after every linger nothing is live, got %+v", got)
	}
}

func TestPresenceLookNamesTheLiveAgentsAndDotsThemWhenSeveral(t *testing.T) {
	cfg := defaultPresence
	if parts := presenceLook(cfg, []presenceAgent{{label: ""}}); parts.status != "winuse · working" || parts.key != "Esc" || parts.how != "to stop" || parts.dots != nil {
		t.Errorf("the default Agent alone: %+v", parts)
	}
	if parts := presenceLook(cfg, []presenceAgent{{label: "claude", color: CursorPalette[1]}}); parts.status != "claude · working" || parts.dots != nil {
		t.Errorf("claude alone: %+v", parts)
	}
	parts := presenceLook(cfg, []presenceAgent{{label: "claude", color: CursorPalette[1]}, {label: "", color: cursorAccent}})
	if parts.status != "claude and winuse · working" || len(parts.dots) != 2 || parts.dots[0] != CursorPalette[1] || parts.dots[1] != cursorAccent {
		t.Errorf("two Agents: %+v", parts)
	}
}

func TestPresenceStatusListsUpToThreeNamesThenCounts(t *testing.T) {
	c := defaultPresence
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"a"}, "a · working"},
		{[]string{"a", "b"}, "a and b · working"},
		{[]string{"a", "b", "c"}, "a, b and c · working"},
		{[]string{"a", "b", "c", "d", "e"}, "a, b and 3 others · working"},
	} {
		if got := presenceStatus(c, tc.names); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.names, got, tc.want)
		}
	}
}

func TestPresenceConfigOverridesWhatItSetsAndIgnoresTheRest(t *testing.T) {
	c := parsePresenceConfig([]byte(`{"accent":"#ff8800","status":"{agent} is driving","stopHint":"Esc to cancel","lingerSeconds":3}`))
	if c.accent != (color.RGBA{R: 0xFF, G: 0x88, A: 0xFF}) || c.stopHint != "Esc to cancel" || c.linger != 3*time.Second {
		t.Errorf("parsed %+v", c)
	}
	if got := presenceStatus(c, []string{"a", "b"}); got != "a and b is driving" {
		t.Errorf("a status without its own plural serves several Agents too: %q", got)
	}
	bad := parsePresenceConfig([]byte(`{"accent":"blue","lingerSeconds":-1,"status":"  "}`))
	if bad != defaultPresence {
		t.Errorf("bad values keep the defaults: %+v", bad)
	}
	if parsePresenceConfig([]byte("not json")) != defaultPresence {
		t.Error("an unreadable file keeps the defaults")
	}
}

func TestLabelLayoutPutsDotsStatusKeyAndHintInARowAndCapsTheWidth(t *testing.T) {
	one := layoutLabel(0, 200, 20, 50, 1, 1000)
	if len(one.dots) != 0 || one.status.Left != one.body.Left+scaled(labelPadX, 1) || one.status.Width() != 200 {
		t.Errorf("one Agent: no dots, the status first: %+v", one)
	}
	if one.key.Left <= one.status.Right || one.how.Left <= one.key.Right || one.how.Right >= one.body.Right {
		t.Errorf("status %+v, key %+v, hint %+v in %+v", one.status, one.key, one.how, one.body)
	}
	several := layoutLabel(3, 200, 20, 50, 1, 1000)
	if len(several.dots) != 3 || several.dots[2].Right >= several.status.Left || several.body.Width() <= one.body.Width() {
		t.Errorf("three Agents: three dots before the status: %+v", several)
	}
	narrow := layoutLabel(0, 2000, 20, 50, 1, 400)
	if narrow.body.Width() != 400 || !narrow.statusCut || narrow.how.Width() != 50 {
		t.Errorf("a long status is cut so the label is 400 wide and the hint whole: %+v", narrow)
	}
	if big := layoutLabel(0, 400, 40, 100, 2, 4000); big.body.Height() != 2*one.body.Height() {
		t.Errorf("at 200 %% the label is %d high, want %d", big.body.Height(), 2*one.body.Height())
	}
}

func TestTheStatusCopiesAddUpToThePlainTextAndEachDimsItsOwnPart(t *testing.T) {
	text := newLabelText()
	if text == nil {
		t.Skip("no memory DC for the label's text")
	}
	defer text.close()
	parts := presenceLook(defaultPresence, []presenceAgent{{label: "reviewer"}})
	a := renderLabel(text, parts, 1.5, labelLight, 2000)
	r := a.l.status
	cov, _ := text.cover(r, parts.status, scaled(labelFontPx, 1.5), labelFace, labelStatusWeight, false, false)
	plain := newSurface(a.l.w, a.l.h)
	plain.inkCoverage(r, cov, labelLight.ink, labelLight.statusOpacity)
	composite := func(op [3]float64) surface {
		out := newSurface(a.l.w, a.l.h)
		for i, w := range a.words {
			for j, p := range w.pix {
				out.pix[j] = over(out.pix[j], dimPixel(p, op[i]))
			}
		}
		return out
	}
	alpha := func(p uint32) int { return int(p >> 24) }
	rest := composite([3]float64{1, 1, 1})
	var inked int
	for i, p := range plain.pix {
		if d := alpha(rest.pix[i]) - alpha(p); d < -2 || d > 2 {
			t.Fatalf("pixel %d: the copies add up to alpha %d, the plain text has %d", i, alpha(rest.pix[i]), alpha(p))
		}
		if alpha(p) > 0 {
			inked++
		}
	}
	if inked == 0 {
		t.Fatal("the status drew nothing")
	}
	third := int(r.Width()) / 3
	sum := func(s surface, x0, x1 int) (n int) {
		for y := r.Top; y < r.Bottom; y++ {
			for x := int(r.Left) + x0; x < int(r.Left)+x1; x++ {
				n += alpha(s.pix[int(y)*s.w+x])
			}
		}
		return n
	}
	midDipped := composite([3]float64{1, shimmerDipTo, 1})
	lw := int(float64(r.Width()) * shimmerEdges[0])
	if sum(midDipped, 0, lw) != sum(rest, 0, lw) {
		t.Error("dimming the middle copy dims the text's left end, which the leading copy holds alone")
	}
	if m := sum(midDipped, third, 2*third); m >= sum(rest, third, 2*third)*3/4 {
		t.Errorf("dimming the middle copy leaves the middle third at %d of %d", m, sum(rest, third, 2*third))
	}
}

func TestUIThreadRunsJobsInOrderOnLockedThread(t *testing.T) {
	th, err := startUIThread(func() error { return nil })
	if err != nil {
		t.Fatalf("starting the UI thread: %v", err)
	}
	defer th.close()

	// A job that stays busy for a moment, so the caller can observe its
	// own thread while the job provably occupies the UI thread (a thread
	// locked to the loop's goroutine can host no other).
	var jobTID atomic.Uint32
	started := make(chan struct{})
	busyDone := make(chan struct{})
	go func() {
		_ = th.do(func() {
			close(started)
			time.Sleep(50 * time.Millisecond)
			jobTID.Store(windows.GetCurrentThreadId())
		})
		close(busyDone)
	}()
	<-started
	callerTID := windows.GetCurrentThreadId()
	<-busyDone

	var ran atomic.Int32
	var mu sync.Mutex
	var order []uint32
	var threadIDs []uint32
	for i := 0; i < 3; i++ {
		err := th.do(func() {
			ran.Add(1)
			mu.Lock()
			order = append(order, uint32(i))
			threadIDs = append(threadIDs, windows.GetCurrentThreadId())
			mu.Unlock()
		})
		if err != nil {
			t.Fatalf("job %d: %v", i, err)
		}
	}
	if got := ran.Load(); got != 3 {
		t.Errorf("jobs run = %d, want 3 (do waits for completion)", got)
	}
	for i, v := range order {
		if v != uint32(i) {
			t.Errorf("job order = %v, want in-order execution", order)
			break
		}
	}
	for _, id := range threadIDs {
		if id != jobTID.Load() {
			t.Errorf("a job ran on thread %d, want the one locked UI thread %d", id, jobTID.Load())
		}
	}
	if jobTID.Load() == callerTID {
		t.Fatalf("the UI thread %d is the caller's thread; it must be a separate locked thread", jobTID.Load())
	}
}

func TestUIThreadCloseStopsJobs(t *testing.T) {
	th, err := startUIThread(func() error { return nil })
	if err != nil {
		t.Fatalf("starting the UI thread: %v", err)
	}
	th.close()
	// close is idempotent.
	th.close()

	if err := th.do(func() {}); err == nil {
		t.Error("a job posted after close must fail, not run")
	}
}

func TestUIThreadSetupFailureStopsTheThread(t *testing.T) {
	// A failing setup (class registration, window creation) must surface
	// the error and not leave a looping thread behind.
	_, err := startUIThread(func() error { return errUIThreadClosed })
	if err == nil {
		t.Fatal("a setup failure must be returned")
	}
}

// TestUIThreadTimeoutBoundsAWedgedJob keeps a job blocked past
// uiThreadTimeout and checks that do returns instead of hanging the
// caller. The wedged job then finishes (the thread recovers), which is
// the documented overlay behaviour: a late show or hide is harmless.
func TestUIThreadTimeoutBoundsAWedgedJob(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the uiThread timeout on purpose")
	}
	th, err := startUIThread(func() error { return nil })
	if err != nil {
		t.Fatalf("starting the UI thread: %v", err)
	}
	defer th.close()

	block := make(chan struct{})
	go func() { _ = th.do(func() { <-block }) }()
	// Give the wedging job a moment to start.
	time.Sleep(50 * time.Millisecond)

	done := make(chan error, 1)
	go func() { done <- th.do(func() {}) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a job queued behind a wedged job must time out, not appear to succeed")
		}
	case <-time.After(uiThreadTimeout + 2*time.Second):
		t.Fatal("do did not return within the timeout while the thread was wedged")
	}
	close(block) // un-wedge; the deferred close then stops the thread
}

func TestTheDefaultLabelShowsItsWholeTextOnA1920WideScreen(t *testing.T) {
	text := newLabelText()
	if text == nil {
		t.Skip("no memory DC for the label's text")
	}
	defer text.close()
	parts := presenceLook(defaultPresence, []presenceAgent{{label: ""}})
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		maxW := int32(1920 * labelMaxWidth)
		if art := renderCluster(text, parts, scale, labelDark, maxW); art.label.status != "winuse · working" {
			t.Errorf("at %v%% the label reads %q", scale*100, art.label.status)
		}
	}
	if art := renderLabel(text, parts, 1, labelLight, 150); !strings.HasSuffix(art.status, "...") || len(art.status) >= len(parts.status) {
		t.Errorf("on a narrow screen the status is cut with an ellipsis, got %q", art.status)
	}
}
