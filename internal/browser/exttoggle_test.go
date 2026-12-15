package browser

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/bridge"
	"github.com/hoangvu12/winuse/internal/bridge/bridgetest"
	"github.com/hoangvu12/winuse/internal/cdp"
)

func toggledChrome(t *testing.T) *extFake {
	t.Helper()
	f := newExtFake(t)
	f.install("chrome")
	f.process("chrome", extensionBrowserPID)
	s := f.serve(extensionBrowserPID)
	f.listen(s.Port(), "", extensionBrowserPID)
	f.toggle("chrome", s.Port(), "/devtools/browser/fake")
	return f
}

const extensionNote = "note: the winuse extension is the preferred route to Chrome and is not loaded there; run winuse browser ext install chrome --load\n"

func TestAHeldToggleConnectionYieldsToTheExtension(t *testing.T) {
	ctx := context.Background()
	reach := map[string]func(m *Manager) (*Connection, error){
		"browser command": func(m *Manager) (*Connection, error) { return m.Connection(ctx, "chrome") },
		"window command":  func(m *Manager) (*Connection, error) { return m.WindowConnection(ctx, "chrome", extensionBrowserPID) },
	}
	for name, get := range reach {
		t.Run(name, func(t *testing.T) {
			f := toggledChrome(t)
			m := NewManager(f.sys)
			defer m.Close()
			toggle, err := get(m)
			if err != nil || toggle.Mode != ModeToggle {
				t.Fatalf("before the extension = %+v, %v", toggle, err)
			}

			f.connect("chrome", "ab12cd34", &bridgetest.Extension{Tabs: []bridgetest.Tab{{TargetID: "U1", URL: "https://mine.test/"}}})
			c, err := get(m)
			if err != nil || c.Mode != ModeExtension || c.PID != extensionBrowserPID {
				t.Fatalf("after the extension loaded = %+v, %v", c, err)
			}
			select {
			case <-toggle.Client.Done():
			case <-time.After(2 * time.Second):
				t.Error("the toggle connection stayed open")
			}
			out, err := m.Status(ctx, "chrome")
			if want := "ok chrome connected: your running browser through the winuse extension, 1 tab\n"; err != nil || out != want {
				t.Errorf("status = %q, %v\nwant %q", out, err, want)
			}
		})
	}
}

func TestATurnedOffExtensionIsNotBypassedThroughTheToggle(t *testing.T) {
	ctx := context.Background()
	stop := map[string]struct {
		kind Kind
		set  func(f *extFake)
	}{
		"paused": {ExtPaused, func(f *extFake) {
			f.connect("chrome", "ab12cd34", nil).SetPaused(true)
		}},
		"unreachable": {ExtUnreachable, func(f *extFake) {
			f.connect("chrome", "ab12cd34", nil)
			f.sys.OpenBridge = func(context.Context, bridge.Info) (cdp.Transport, error) {
				return nil, errors.New("no answer")
			}
		}},
	}
	for name, tc := range stop {
		t.Run(name, func(t *testing.T) {
			f := toggledChrome(t)
			tc.set(f)
			f.listen(9222, "ws://127.0.0.1:9222/devtools/browser/p", extensionBrowserPID)

			_, err := NewManager(f.sys).Status(ctx, "chrome")
			problemOf(t, err, tc.kind)
			_, err = NewManager(f.sys).Status(ctx, "")
			problemOf(t, err, tc.kind)
			_, err = NewManager(f.sys).WindowConnection(ctx, "chrome", extensionBrowserPID)
			problemOf(t, err, tc.kind)
			if n := f.dialCount(); n != 0 {
				t.Errorf("dialed the user's Chrome %d times around its extension", n)
			}

			f.process("chrome", 100)
			launched := f.serve(100)
			f.ownProfile("chrome", ModeLaunch, launched.Port())
			c, err := NewManager(f.sys).Connection(ctx, "chrome")
			if err != nil || c.Mode != ModeLaunch || c.PID != 100 {
				t.Errorf("with a launched Chrome = %+v, %v; want the launch profile", c, err)
			}
		})
	}
}

func TestAnExtensionThatJustWentAwayIsNotBypassedThroughTheToggle(t *testing.T) {
	ctx := context.Background()
	f := toggledChrome(t)
	if err := f.connect("chrome", "ab12cd34", nil).Close(); err != nil {
		t.Fatal(err)
	}

	_, err := NewManager(f.sys).WindowConnection(ctx, "chrome", extensionBrowserPID)
	problemOf(t, err, ExtReconnecting)
	_, err = NewManager(f.sys).Status(ctx, "chrome")
	problemOf(t, err, ExtReconnecting)
	if n := f.dialCount(); n != 0 {
		t.Errorf("dialed the user's Chrome %d times while its extension reconnected", n)
	}
}

func TestAWindowCommandWaitsForTheExtensionToReconnect(t *testing.T) {
	ctx := context.Background()
	f := toggledChrome(t)
	ext := f.connect("chrome", "ab12cd34", &bridgetest.Extension{Tabs: []bridgetest.Tab{{TargetID: "U1", URL: "https://mine.test/"}}})
	ext.Close()
	go func() {
		time.Sleep(200 * time.Millisecond)
		ext.Reconnect()
	}()

	m := NewManager(f.sys)
	defer m.Close()
	c, err := m.WindowConnection(ctx, "chrome", extensionBrowserPID)
	if err != nil || c.Mode != ModeExtension {
		t.Fatalf("window connection = %+v, %v; want the extension once it reconnected", c, err)
	}
	if n := f.dialCount(); n != 0 {
		t.Errorf("dialed the user's Chrome %d times while its extension reconnected", n)
	}
}

func TestStatusThroughTheToggleNamesTheExtension(t *testing.T) {
	f := toggledChrome(t)
	m := NewManager(f.sys)
	defer m.Close()
	out, err := m.Status(context.Background(), "chrome")
	if want := "ok chrome connected: your real profile through the inspect toggle, 0 tabs\n" + extensionNote; err != nil || out != want {
		t.Errorf("status = %q, %v\nwant %q", out, err, want)
	}

	g := newFake(t)
	g.install("chrome")
	g.process("chrome", 100)
	s := g.serve(100)
	g.ownProfile("chrome", ModeLaunch, s.Port())
	out, err = NewManager(g.sys).Status(context.Background(), "chrome")
	if want := "ok chrome connected: winuse's own profile, 0 tabs\n"; err != nil || out != want {
		t.Errorf("launched status = %q, %v\nwant %q", out, err, want)
	}
}
