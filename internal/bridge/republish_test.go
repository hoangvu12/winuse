package bridge_test

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/bridge"
)

// TestSameHostImage: a running host under a new name (the user, winuse
// update or install.ps1 renamed the running winuse.exe to replace it) is
// still the host its bridge file names; another program at a reused pid is
// not.
func TestSameHostImage(t *testing.T) {
	for _, c := range []struct {
		recorded, now string
		want          bool
	}{
		{`C:\w\winuse.exe`, `c:\W\WINUSE.EXE`, true},
		{`C:\w\winuse.exe`, `C:\w\winuse.old.exe`, true},
		{`C:\w\winuse.exe`, `C:\elsewhere\winuse-0.1.exe`, true},
		// install.ps1 (GetRandomFileName) and winuse update (hex) rename
		// the running file aside; the host keeps running from it.
		{`C:\w\winuse.exe`, `C:\w\winuse.exe.old-ojyi33tp.p0p`, true},
		{`C:\w\winuse.exe`, `C:\w\winuse.exe.old-1a2b3c4d`, true},
		{`C:\w\winuse.exe`, `C:\Windows\notepad.exe`, false},
		{`C:\w\winuse.exe`, `C:\w\winuse.txt`, false},
		{`C:\w\winuse.exe`, `C:\w\notwinuse.exe.old-1a2b3c4d`, false},
		{`C:\w\host.exe`, `C:\w\winuse.exe`, false},
	} {
		if got := bridge.SameHostImage(c.recorded, c.now); got != c.want {
			t.Errorf("SameHostImage(%q, %q) = %v", c.recorded, c.now, got)
		}
	}
}

func TestHostRepublishesARemovedOrReplacedBridgeFileAndMarksItGoneOnExit(t *testing.T) {
	dir := t.TempDir()
	inR, inW := io.Pipe()
	cfg := bridge.HostConfig{Dir: dir, Origin: bridge.Origin, PID: 4100, Republish: 20 * time.Millisecond,
		Listen: func() (net.Listener, error) { return net.Listen("tcp", "127.0.0.1:0") }}
	done := make(chan error, 1)
	go func() { done <- bridge.ServeHost(cfg, inR, io.Discard) }()
	bridge.WriteFrame(inW, []byte(`{"hello":{"browser":"brave","instance":"ab12cd34","version":"0.2.0","build":"b1"}}`))
	path := filepath.Join(dir, "brave-ab12cd34.json")
	waitFor := func(exists bool) bool {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(path); (err == nil) == exists {
				return true
			}
			time.Sleep(5 * time.Millisecond)
		}
		return false
	}
	if !waitFor(true) {
		t.Fatal("the bridge file never appeared")
	}
	os.Remove(path)
	if !waitFor(true) {
		t.Fatal("the deleted bridge file was not written again")
	}
	live := bridge.List(dir, nil)
	if len(live) != 1 {
		t.Fatalf("live bridges = %+v", live)
	}
	earlier := fmt.Sprintf(`{"pid":4099,"browser":"brave","instance":"ab12cd34","gone":%d}`, time.Now().Unix())
	os.WriteFile(path, []byte(earlier), 0o600)
	deadline := time.Now().Add(3 * time.Second)
	for len(bridge.List(dir, nil)) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := bridge.List(dir, nil); len(got) != 1 || got[0].Token != live[0].Token {
		t.Fatalf("after an earlier host marked the file gone, live bridges = %+v", got)
	}
	inW.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the host did not exit")
	}
	if got := bridge.List(dir, nil); len(got) != 0 {
		t.Errorf("the bridge file of an ended host still lists as live: %+v", got)
	}
	if gone := bridge.ListGone(dir); len(gone) != 1 || gone[0].Instance != "ab12cd34" || gone[0].Token != "" {
		t.Errorf("gone bridges after the host ended = %+v", gone)
	}
}
