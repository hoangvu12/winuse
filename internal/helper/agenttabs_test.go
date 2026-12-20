package helper

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hoangvu12/winuse/internal/agent"
	"github.com/hoangvu12/winuse/internal/bridge/bridgetest"
	"github.com/hoangvu12/winuse/internal/protocol"
)

// runFor runs a command for one Agent.
func runFor(t *testing.T, r *tabRig, who, cmd string, args any) (string, *Error) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	ctx := agent.NewContext(context.Background(), agent.Identity{ID: who, Label: who})
	return r.cmds[cmd](ctx, raw)
}

func TestTabListShowsWhoHoldsEachTab(t *testing.T) {
	ext, conn := extensionBrowser(t)
	r := newTabRig(t, conn, nil, nil, nil)
	ext.Own("E1000000000000000000000000000001", "a")
	ext.Own("E3000000000000000000000000000003", "b")
	if _, e := runFor(t, r, "b", "tab-handover", tabWorkArgs{Window: "301", Tab: "e3000000"}); e != nil {
		t.Fatal(e)
	}
	out, e := runFor(t, r, "a", "tab-list", protocol.TabArgs{Window: "301"})
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{
		`e1000000 "Inbox" https://mail.test/ [yours]`,
		"* e2000000 \"Docs\" https://docs.test/\n",
		"https://long.test/ [handed to the user]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("tab list lacks %q:\n%s", want, out)
		}
	}
	out, _ = runFor(t, r, "b", "tab-list", protocol.TabArgs{Window: "301"})
	if !strings.Contains(out, `https://mail.test/ [a's]`) {
		t.Errorf("another Agent's Tab is not named:\n%s", out)
	}
}

func TestTabClaimNeedsTheTabTheAgentListed(t *testing.T) {
	ext, conn := extensionBrowser(t)
	r := newTabRig(t, conn, nil, nil, nil)
	claim := tabWorkArgs{Window: "301", Tab: "e1000000"}

	if _, e := runFor(t, r, "c1", "tab-claim", claim); e == nil || !strings.Contains(e.Msg, "you have not listed tab e1000000") {
		t.Errorf("an unlisted Tab: %+v", e)
	}
	if _, e := runFor(t, r, "c1", "tab-list", protocol.TabArgs{Window: "301"}); e != nil {
		t.Fatal(e)
	}
	ext.Set([]bridgetest.Tab{
		{TargetID: "E1000000000000000000000000000001", Title: "Bank", URL: "https://bank.test/", TabID: 11, WindowID: 1},
		{TargetID: "E2000000000000000000000000000002", Title: "Docs", URL: "https://docs.test/", TabID: 12, WindowID: 1, Active: true},
	}, []bridgetest.Window{{WindowID: 1, Left: 100, Top: 60, Width: 1200, Height: 800, State: "normal"}})
	if _, e := runFor(t, r, "c1", "tab-claim", claim); e == nil || !strings.Contains(e.Msg, "changed since you listed it") || e.Code != protocol.CodeStaleRef {
		t.Errorf("a Tab that changed: %+v", e)
	}
	if owner, _ := ext.Owner("E1000000000000000000000000000001"); owner != "" {
		t.Errorf("a refused claim still made the Tab %q's", owner)
	}

	if _, e := runFor(t, r, "c1", "tab-list", protocol.TabArgs{Window: "301"}); e != nil {
		t.Fatal(e)
	}
	if _, e := runFor(t, r, "c1", "tab-claim", claim); e != nil {
		t.Fatal(e)
	}
	if owner, _ := ext.Owner("E1000000000000000000000000000001"); owner != "c1" {
		t.Errorf("owner = %q, want c1", owner)
	}
}

func TestTabClaimEndsTheStopOfCancel(t *testing.T) {
	ext, conn := extensionBrowser(t)
	r := newTabRig(t, conn, nil, nil, nil)
	ext.Own("E1000000000000000000000000000001", "s1")
	ext.Cancel("E1000000000000000000000000000001")

	_, e := runFor(t, r, "s1", "tab-new", protocol.TabArgs{Window: "301"})
	if e == nil || !strings.Contains(e.Msg, "pressed Cancel") || !strings.Contains(e.Hint, "go on only if they ask you to") {
		t.Fatalf("a stopped Agent's tab new: %+v", e)
	}
	if _, e := runFor(t, r, "s1", "tab-list", protocol.TabArgs{Window: "301"}); e != nil {
		t.Fatalf("tab list after a stop: %+v", e)
	}
	if _, e := runFor(t, r, "s1", "tab-claim", tabWorkArgs{Window: "301", Tab: "e2000000"}); e != nil {
		t.Fatal(e)
	}
	if ext.Stopped("s1") {
		t.Error("tab claim did not end the stop")
	}
}

func TestTabDoneClosesTheAgentsTabsAndKeepsTheMarkedOnes(t *testing.T) {
	ext, conn := extensionBrowser(t)
	r := newTabRig(t, conn, nil, nil, nil)
	for range 2 {
		if _, e := runFor(t, r, "d1", "tab-new", protocol.TabArgs{Window: "301"}); e != nil {
			t.Fatal(e)
		}
	}
	ext.Own("E1000000000000000000000000000001", "someone else")
	out, e := runFor(t, r, "d1", "tab-list", protocol.TabArgs{Window: "301"})
	if e != nil {
		t.Fatal(e)
	}
	var keep string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasSuffix(line, "[yours]") {
			keep = strings.Fields(strings.TrimPrefix(line, "*"))[0]
			break
		}
	}
	if keep == "" {
		t.Fatalf("no Tab of d1 listed:\n%s", out)
	}
	out, e = runFor(t, r, "d1", "tab-done", tabWorkArgs{Window: "301", Keep: []string{keep}})
	if e != nil || !strings.HasPrefix(out, "ok closed 1, released 0, kept 1 ("+keep+")") {
		t.Errorf("tab done = %q, %+v", out, e)
	}
	out, _ = runFor(t, r, "d1", "tab-list", protocol.TabArgs{Window: "301"})
	if strings.Contains(out, "[yours]") || !strings.Contains(out, keep) || !strings.Contains(out, "[an agent's]") {
		t.Errorf("after tab done:\n%s", out)
	}
}

func TestAgentTabCommandsNeedTheExtension(t *testing.T) {
	b := launchedBrowser(t)
	r := newTabRig(t, b.Connection(t), nil, b, nil)
	_, e := r.run(t, "tab-done", tabWorkArgs{Window: "301"})
	if e == nil || !strings.Contains(e.Msg, "tab done works through the winuse extension") {
		t.Errorf("tab done on a launched browser: %+v", e)
	}
}

func TestTheExtensionLearnsTheAgentsNameAndColor(t *testing.T) {
	ext, conn := extensionBrowser(t)
	r := newTabRig(t, conn, nil, nil, nil)
	ctx := agent.NewContext(context.Background(), agent.Identity{ID: "n1", Label: "codex", Color: "#336699"})
	raw, _ := json.Marshal(protocol.EvalArgs{Window: "301", Expression: "1"})
	CommandsWith(r.svc)["eval"](ctx, raw)
	name, color := ext.AgentStyle("n1")
	if name == "" || color != "#336699" {
		t.Errorf("registered %q %q", name, color)
	}
}
