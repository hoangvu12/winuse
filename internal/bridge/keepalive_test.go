package bridge_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/hoangvu12/winuse/internal/agent"
	"github.com/hoangvu12/winuse/internal/bridge"
	"github.com/hoangvu12/winuse/internal/bridge/bridgetest"
	"github.com/hoangvu12/winuse/internal/cdp"
)

// eventually polls cond for a second.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal(what)
}

func TestHostAnswersTheExtensionsHeartbeat(t *testing.T) {
	ext, _ := startExt(t, &bridgetest.Extension{})
	ext.Ping(7)
	eventually(t, "no pong for ping 7", func() bool { return slices.Contains(ext.Pongs(), 7) })
}

// rawHelper is a helper connection that answers nothing by itself.
func rawHelper(t *testing.T, ext *bridgetest.Extension) (net.Conn, *bufio.Reader) {
	t.Helper()
	nc, err := net.Dial("tcp", ext.Info.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	auth, _ := json.Marshal(map[string]string{"token": ext.Info.Token})
	if err := bridge.WriteFrame(nc, auth); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(nc)
	if _, err := bridge.ReadFrame(br, 4<<10); err != nil {
		t.Fatal(err)
	}
	return nc, br
}

func TestHostClosesAHelperThatStopsAnsweringItsPings(t *testing.T) {
	ext, _ := startExt(t, &bridgetest.Extension{Keepalive: 10 * time.Millisecond, Tabs: []bridgetest.Tab{{TargetID: "T1", URL: "https://a.test/"}}})
	nc, br := rawHelper(t, ext)
	ping, err := bridge.ReadFrame(br, 4<<10)
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Ping int `json:"ping"`
	}
	json.Unmarshal(ping, &p)
	pong, _ := json.Marshal(map[string]int{"pong": p.Ping})
	bridge.WriteFrame(nc, pong)
	bridge.WriteFrame(nc, []byte(`{"id":1,"method":"Target.attachToTarget","params":{"targetId":"T1"}}`))
	eventually(t, "the attach never reached the extension", func() bool { return ext.Conns() == 1 })

	eventually(t, "a helper that went silent kept its connection", func() bool { return ext.Conns() == 0 })
}

func TestHostKeepsAHelperThatAnswers(t *testing.T) {
	ext, _ := startExt(t, &bridgetest.Extension{Keepalive: 10 * time.Millisecond, Tabs: []bridgetest.Tab{{TargetID: "T1", URL: "https://a.test/"}}})
	c := dial(t, ext)
	if _, err := c.Call(ctx(t), "Target.attachToTarget", map[string]string{"targetId": "T1"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := c.Call(ctx(t), "Target.getTargets", nil); err != nil || ext.Conns() != 1 {
		t.Errorf("after ten pings: %v, %d connections", err, ext.Conns())
	}
}

func TestCommandsCarryTheirAgent(t *testing.T) {
	ext, _ := startExt(t, &bridgetest.Extension{Tabs: []bridgetest.Tab{{TargetID: "T1", URL: "https://a.test/"}}})
	c := dial(t, ext)
	a := agent.NewContext(ctx(t), agent.Identity{ID: "agent-a"})
	b := agent.NewContext(ctx(t), agent.Identity{ID: "agent-b"})
	if _, err := c.CallSession(a, "T1", "Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": 1, "y": 1}); err != nil {
		t.Fatal(err)
	}
	_, err := c.CallSession(b, "T1", "Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": 1, "y": 1})
	var ce *cdp.Error
	if !errors.As(err, &ce) || ce.Code != bridge.CodeOwned || ce.Data != "an agent" {
		t.Fatalf("agent-b in agent-a's tab: %v", err)
	}
	var agents []string
	for _, cmd := range ext.Commands() {
		agents = append(agents, cmd.Agent)
	}
	if !slices.Equal(agents, []string{"agent-a", "agent-b"}) {
		t.Errorf("agents = %q", agents)
	}
}
