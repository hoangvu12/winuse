package browser

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const askOK = `{"status":"ok","app":{"reachable":true},"problems":[]}`

// withAsk installs Ask with its CLI, running, its doctor answering doctor.
func withAsk(t *testing.T, doctor string) (*fakeMachine, *Manager) {
	t.Helper()
	f := newFake(t)
	exe := f.install("ask")
	writeFile(t, filepath.Join(filepath.Dir(exe), "ask-agent.exe"), "exe")
	f.process("ask", 700)
	f.sys.NativeDoctor = func(context.Context, string) ([]byte, error) { return []byte(doctor), nil }
	m := NewManager(f.sys)
	t.Cleanup(func() { m.Close() })
	return f, m
}

func TestAskIsChosenWhenNothingIsNamedOrPinned(t *testing.T) {
	f, m := withAsk(t, askOK)
	f.install("chrome")
	f.process("chrome", 100)
	ctx := context.Background()
	want := "ok ask route: its own CLI, the ask command\nplaybook: winuse skill browser-ask\n"
	for _, name := range []string{"", "ask", " Ask "} {
		if out, err := m.Status(ctx, name); err != nil || out != want {
			t.Errorf("Status(%q) = %q, %v", name, out, err)
		}
	}
	// A named or pinned other browser is never replaced by Ask.
	_, err := m.Status(ctx, "chrome")
	problemOf(t, err, NoDebugging)
	if err := f.sys.SetPin("chrome"); err != nil {
		t.Fatal(err)
	}
	_, err = m.Status(ctx, "")
	problemOf(t, err, NoDebugging)
	if out, err := m.Use(ctx, "ask"); err != nil || !strings.HasPrefix(out, "ok browser: ask (") {
		t.Fatalf("Use(ask) = %q, %v", out, err)
	}
	if out, err := m.Status(ctx, ""); err != nil || out != want {
		t.Errorf("Status with Ask pinned = %q, %v", out, err)
	}
	if n := len(f.startCalls()); n != 0 || f.dialCount() != 0 {
		t.Errorf("%d starts, %d dials; the native route needs none", n, f.dialCount())
	}
}

func TestABrokenAskCLINamesTheFallback(t *testing.T) {
	for _, c := range []struct{ name, doctor, detail string }{
		{"unreachable", `{"status":"failed","app":{"reachable":false},"problems":["x"]}`, `ask doctor cannot reach Ask: ["x"]`},
		{"not JSON", "oops", "ask doctor did not answer in JSON"},
	} {
		_, m := withAsk(t, c.doctor)
		_, err := m.Status(context.Background(), "")
		p := problemOf(t, err, NativeDown)
		if p.Detail != c.detail || !strings.Contains(p.Next(), "winuse browser ext install ask --load") {
			t.Errorf("%s: %q, next %q", c.name, p.Sentence(), p.Next())
		}
	}
	f, m := withAsk(t, "")
	f.sys.NativeDoctor = func(context.Context, string) ([]byte, error) { return nil, errors.New("timed out") }
	if _, err := m.Status(context.Background(), ""); problemOf(t, err, NativeDown).Detail != "timed out" {
		t.Errorf("err = %v", err)
	}
	f.running["ask_browser.exe"] = false
	_, err := m.Status(context.Background(), "")
	if p := problemOf(t, err, NativeDown); !strings.HasPrefix(p.Next(), "open it with winuse launch-app Ask") {
		t.Errorf("closed: next %q", p.Next())
	}
}

func TestADoctorProblemThatLeavesAskReachableIsANote(t *testing.T) {
	_, m := withAsk(t, `{"status":"warning","app":{"reachable":true},"problems":["old skill"]}`)
	out, err := m.Status(context.Background(), "")
	if err != nil || !strings.HasSuffix(out, "note: ask doctor says warning: [\"old skill\"]\n") {
		t.Errorf("Status = %q, %v", out, err)
	}
}

func TestExtInstallSkipsABrowserWithItsOwnCLI(t *testing.T) {
	f, m := withAsk(t, askOK)
	for _, name := range []string{"", "all"} {
		_, err := m.extTargets(name)
		problemOf(t, err, NativeOnly) // only Ask is installed
	}
	f.install("chrome")
	for _, name := range []string{"", "all"} {
		if got, err := m.extTargets(name); err != nil || len(got) != 1 || got[0].Name != "chrome" {
			t.Errorf("extTargets(%q) = %v, %v", name, got, err)
		}
	}
	if got, err := m.extTargets("ask"); err != nil || len(got) != 1 || got[0].Name != "ask" {
		t.Errorf("the named fallback: %v, %v", got, err)
	}
	if err := f.sys.SetPin("ask"); err != nil {
		t.Fatal(err)
	}
	_, err := m.extTargets("")
	problemOf(t, err, NativeOnly)
}

func TestLaunchCloneAndConnectLeaveAskAlone(t *testing.T) {
	f, m := withAsk(t, askOK)
	ctx := context.Background()
	_, err := m.Launch(ctx, "ask")
	problemOf(t, err, NativeOnly)
	_, err = m.Connect(ctx, "ask")
	problemOf(t, err, NativeOnly)
	_, err = m.Clone(ctx, CloneOptions{Browser: "ask"})
	problemOf(t, err, NativeOnly)
	if f.sys.Pin() != "" || len(f.startCalls()) != 0 {
		t.Errorf("pin %q, %d starts; want nothing changed", f.sys.Pin(), len(f.startCalls()))
	}
}

func TestExtensionHintsInAskNameItsCLIFirst(t *testing.T) {
	for _, k := range []Kind{NotRunning, NoDebugging, ExtNotLoaded, NoWindowEndpoint} {
		p := &Problem{Kind: k, Browser: "ask"}
		if !strings.HasPrefix(p.Next(), "use Ask's own CLI (winuse skill browser-ask); only if that fails: ") {
			t.Errorf("kind %d: %q", k, p.Next())
		}
	}
}

func TestABrokenAskCLIFallsBackToAConnectedExtension(t *testing.T) {
	f := newExtFake(t)
	exe := f.install("ask")
	writeFile(t, filepath.Join(filepath.Dir(exe), "ask-agent.exe"), "exe")
	f.process("ask", extensionBrowserPID)
	f.sys.NativeDoctor = func(context.Context, string) ([]byte, error) { return nil, errors.New("timed out") }
	f.connect("ask", "ab12cd34", nil)
	m := NewManager(f.sys)
	defer m.Close()
	out, err := m.Status(context.Background(), "")
	if err != nil || !strings.HasPrefix(out, "ok ask connected: your running browser through the winuse extension") ||
		!strings.HasSuffix(out, "note: this is the fallback; Ask's own CLI is not usable (timed out)\n") {
		t.Errorf("Status = %q, %v", out, err)
	}
}
