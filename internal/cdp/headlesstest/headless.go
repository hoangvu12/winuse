// Package headlesstest runs tests against a real headless Chrome or Edge:
// a temporary profile, no window, file:// pages only. The browser comes
// from its usual install places or from WINUSE_TEST_BROWSER; with none,
// or under -short, Start skips the test.
package headlesstest

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/cdp"
	"github.com/hoangvu12/winuse/internal/win"
)

func browserPath() string {
	if p := os.Getenv("WINUSE_TEST_BROWSER"); p != "" {
		return p
	}
	for _, p := range []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Start launches the browser and returns a client and the session of its
// one page. The browser is killed when the test ends.
func Start(t *testing.T) (*cdp.Client, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("-short: no browser")
	}
	exe := browserPath()
	if exe == "" {
		t.Skip("no Chrome or Edge found; set WINUSE_TEST_BROWSER to run this test")
	}
	profile := t.TempDir()
	// A GUI program; NoConsoleWindow keeps any console child of it windowless.
	cmd := win.NoConsoleWindow(exec.Command(exe, "--headless=new", "--user-data-dir="+profile, "--remote-debugging-port=0",
		"--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-extensions",
		"--disable-background-networking", "--window-size=1280,900", "about:blank"))
	if err := cmd.Start(); err != nil {
		t.Skipf("starting %s: %v", exe, err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	portFile := filepath.Join(profile, "DevToolsActivePort")
	var lines []string
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		data, err := os.ReadFile(portFile)
		if err == nil {
			if lines = strings.Split(strings.TrimSpace(string(data)), "\n"); len(lines) == 2 {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatalf("%s wrote no DevToolsActivePort", exe)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ws, err := cdp.DialWS(ctx, "ws://127.0.0.1:"+strings.TrimSpace(lines[0])+strings.TrimSpace(lines[1]), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c := cdp.NewClient(ws)
	t.Cleanup(func() { c.Close() })
	res, err := c.Call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"})
	if err != nil {
		t.Fatal(err)
	}
	var tg struct {
		TargetID string `json:"targetId"`
	}
	json.Unmarshal(res, &tg)
	res, err = c.Call(ctx, "Target.attachToTarget", map[string]any{"targetId": tg.TargetID, "flatten": true})
	if err != nil {
		t.Fatal(err)
	}
	var at struct {
		SessionID string `json:"sessionId"`
	}
	json.Unmarshal(res, &at)
	return c, at.SessionID
}

// Load opens a local file in the session's page and waits for it to load.
func Load(t *testing.T, ctx context.Context, c *cdp.Client, session, file string) {
	t.Helper()
	u := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(file)}
	if _, err := c.CallSession(ctx, session, "Page.navigate", map[string]any{"url": u.String()}); err != nil {
		t.Fatal(err)
	}
	for {
		var state string
		if v, err := Eval(ctx, c, session, "document.readyState+'|'+location.href"); err == nil {
			json.Unmarshal(v, &state)
		}
		if strings.HasPrefix(state, "complete|file:") {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s did not load (%s)", file, state)
		case <-time.After(30 * time.Millisecond):
		}
	}
}

// Eval runs expr in the page, awaiting it when it is a promise, and returns
// its value as JSON.
func Eval(ctx context.Context, c *cdp.Client, session, expr string) (json.RawMessage, error) {
	res, err := c.CallSession(ctx, session, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true})
	if err != nil {
		return nil, err
	}
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	return r.Result.Value, json.Unmarshal(res, &r)
}
