package win

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPointerGuardTakesItsParentAndEventPrefix(t *testing.T) {
	prefix := pointerGuardPrefix(4321, 0xbeef)
	pid, got, err := parsePointerGuardArgs([]string{"4321", prefix})
	if err != nil || pid != 4321 || got != prefix {
		t.Fatalf("parsed %d %q %v", pid, got, err)
	}
	for _, args := range [][]string{
		nil,
		{"4321"},
		{"0", prefix},
		{"x", prefix},
		{"4321", `Global\other`},
		{"4321", prefix, "extra"},
	} {
		if _, _, err := parsePointerGuardArgs(args); err == nil || !strings.Contains(err.Error(), PointerGuardCommand) && !strings.Contains(err.Error(), "usage") {
			t.Errorf("%q: want a refusal naming the command, got %v", args, err)
		}
	}
}

func TestAPointerMarkerIsRepairedOnlyWhenItsGuardIsGone(t *testing.T) {
	alive := map[uint32]bool{77: true}
	isAlive := func(pid uint32) bool { return alive[pid] }
	if pointerMarkerStale("77", isAlive) {
		t.Error("a marker whose guard still runs is that guard's to clear")
	}
	if !pointerMarkerStale("78\r\n", isAlive) {
		t.Error("a marker whose guard is gone means the pointer was left hidden")
	}
	if !pointerMarkerStale("garbage", isAlive) {
		t.Error("an unreadable marker is repaired")
	}
}

func TestAGuardThatNeverStartedNeitherHidesNorShows(t *testing.T) {
	var g pointerGuard
	g.hide() // refused offline by LiveDesktopGuard: no process, no events
	g.showAfter(0)
	g.showNow()
	if g.running || g.events != [4]windows.Handle{} {
		t.Errorf("an offline guard started: running %v, events %v", g.running, g.events)
	}
	g.close()
}
