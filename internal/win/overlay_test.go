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
	blue, green := color.RGBA{B: 200, A: 255}, color.RGBA{G: 200, A: 255}
	m.touch("", blue, t0)
	m.touch("claude", green, t0.Add(5*time.Second))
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
	m.touch("claude", green, t0.Add(12*time.Second))
	if got := m.until(linger); !got.Equal(t0.Add(22 * time.Second)) {
		t.Errorf("a new touch extends the linger to %v, want 22 s", got.Sub(t0))
	}
	if got := m.prune(t0.Add(23*time.Second), linger); len(got) != 0 {
		t.Errorf("after every linger nothing is live, got %+v", got)
	}
}

func TestPresenceLookUsesTheAgentsOwnColourAloneAndTheAccentForSeveral(t *testing.T) {
	green := color.RGBA{G: 200, A: 255}
	cfg := defaultPresence
	parts, accent := presenceLook(cfg, []presenceAgent{{label: "", accent: cursorAccent}})
	if parts.status != "winuse is using your computer" || parts.hint != "Esc to stop" || accent != cursorAccent {
		t.Errorf("the default Agent alone: %+v in %v", parts, accent)
	}
	parts, accent = presenceLook(cfg, []presenceAgent{{label: "claude", accent: green}})
	if parts.status != "claude is using your computer" || accent != green {
		t.Errorf("claude alone: %+v in %v, want its own colour", parts, accent)
	}
	parts, accent = presenceLook(cfg, []presenceAgent{{label: "claude", accent: green}, {label: "", accent: cursorAccent}})
	if parts.status != "claude and winuse are using your computer" || accent != cfg.accent {
		t.Errorf("two Agents: %+v in %v, want the configured accent", parts, accent)
	}
}

func TestPresenceStatusListsUpToThreeNamesThenCounts(t *testing.T) {
	c := defaultPresence
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"a"}, "a is using your computer"},
		{[]string{"a", "b"}, "a and b are using your computer"},
		{[]string{"a", "b", "c"}, "a, b and c are using your computer"},
		{[]string{"a", "b", "c", "d", "e"}, "a, b and 3 others are using your computer"},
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

func TestGlowIsStrongestAtTheEdgesAndClearInside(t *testing.T) {
	const w, h = 800, 600
	strips := glowStrips(w, h, 1, cursorAccent)
	alpha := func(x, y int32) uint32 {
		for _, s := range strips {
			if x >= s.x && x < s.x+int32(s.s.w) && y >= s.y && y < s.y+int32(s.s.h) {
				return s.s.pix[int(y-s.y)*s.s.w+int(x-s.x)] >> 24
			}
		}
		return 0
	}
	edge, in, mid := alpha(400, 0), alpha(400, 15), alpha(400, 300)
	if float64(edge) < glowPeak*255*0.9 || in >= edge || in == 0 || mid != 0 {
		t.Errorf("glow alpha at the edge %d, 15 px in %d, the middle %d", edge, in, mid)
	}
	if alpha(0, 0) < edge || alpha(w-1, 300) == 0 || alpha(400, h-1) == 0 {
		t.Error("every edge glows, the corners most")
	}
	var covered int
	for _, s := range strips {
		covered += s.s.w * s.s.h
	}
	if covered >= w*h/2 {
		t.Errorf("the strips cover %d pixels: only the edges need any", covered)
	}
}

func TestPillLayoutPlacesTheStatusDotAndHintInARowAndCapsTheWidth(t *testing.T) {
	l := layoutPill(200, 6, 80, 1, 1000)
	if l.status.Width() != 200 || l.dot.Left <= l.status.Right || l.hint.Left <= l.dot.Right || l.hint.Right >= l.body.Right {
		t.Errorf("parts %+v %+v %+v in body %+v", l.status, l.dot, l.hint, l.body)
	}
	if l.body.Left != l.margin || l.w != l.body.Width()+2*l.margin || l.body.Height() != scaled(pillHeight, 1) {
		t.Errorf("body %+v in %dx%d with margin %d", l.body, l.w, l.h, l.margin)
	}
	narrow := layoutPill(2000, 6, 80, 1, 500)
	if narrow.body.Width() != 500 || narrow.hint.Width() != 80 {
		t.Errorf("a long status is cut so the pill is 500 wide and the hint whole: %+v %+v", narrow.body, narrow.hint)
	}
	big := layoutPill(400, 12, 160, 2, 4000)
	if big.body.Height() != 2*l.body.Height() {
		t.Errorf("at 200 %% the pill is %d high, want %d", big.body.Height(), 2*l.body.Height())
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

func TestTheDefaultPillShowsItsWholeTextOnA1920WideScreen(t *testing.T) {
	text := newPillText()
	if text == nil {
		t.Skip("no memory DC for the pill's text")
	}
	defer text.close()
	parts, accent := presenceLook(defaultPresence, []presenceAgent{{label: "", accent: cursorAccent}})
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		maxW := int32(1920 * pillMaxWidth)
		if art := renderPill(text, parts, scale, accent, maxW); art.status != "winuse is using your computer" {
			t.Errorf("at %v%% the pill reads %q", scale*100, art.status)
		}
	}
	if art := renderPill(text, parts, 1, accent, 200); !strings.HasSuffix(art.status, "...") || len(art.status) >= len(parts.status) {
		t.Errorf("on a narrow screen the status is cut with an ellipsis, got %q", art.status)
	}
}
