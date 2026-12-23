package helper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"strings"
	"sync"

	"github.com/hoangvu12/winuse/internal/agent"
	"github.com/hoangvu12/winuse/internal/browser"
	"github.com/hoangvu12/winuse/internal/cdp"
	"github.com/hoangvu12/winuse/internal/page"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/win"
)

type tabWorkArgs struct {
	Window string   `json:"window"`
	Tab    string   `json:"tab,omitempty"`
	Keep   []string `json:"keep,omitempty"`
	Why    string   `json:"why,omitempty"`
	Name   string   `json:"name,omitempty"`
}

func agentTabCommands(s Services) map[string]Command {
	return map[string]Command{
		"tab-done":     tabDone(s),
		"tab-claim":    tabClaim(s),
		"tab-handover": tabHandover(s),
		"tab-group":    tabGroup(s),
	}
}

func agentTabUsage(cmd string) string {
	switch cmd {
	case "tab-done":
		return "usage: winuse tab done <window> [--keep <tab>]..."
	case "tab-claim":
		return "usage: winuse tab claim <window> <tab>"
	case "tab-handover":
		return `usage: winuse tab handover <window> <tab> [--why "<what the user is to do>"]`
	}
	return "usage: winuse tab group <window> <name>"
}

func (s Services) extensionTabs(ctx context.Context, cmd string, a tabWorkArgs) (browserConn, *Error) {
	if strings.TrimSpace(a.Window) == "" {
		return browserConn{}, Fail(cmd+": a window reference is required", agentTabUsage(cmd))
	}
	bc, rerr := s.browserWindow(ctx, a.Window, "Tabs", "the tab commands")
	if rerr != nil {
		return browserConn{}, nothingSent(rerr)
	}
	if bc.conn.Mode != browser.ModeExtension {
		return browserConn{}, nothingSent(&Error{Msg: fmt.Sprintf("%s works through the winuse extension, and window %d is reached %s", strings.Replace(cmd, "-", " ", 1), bc.w.ID, bc.conn.Mode.Describe()),
			Hint: "close the Tabs you opened with winuse tab close " + bc.id() + " <tab>", Exit: 1, Code: protocol.CodeUsage})
	}
	return bc, nil
}

func agentTabError(err error, bc browserConn) *Error {
	if p, ok := browser.AsProblem(err, bc.name); ok {
		return nothingSent(Fail(p.Sentence(), p.Next()))
	}
	var ce *cdp.Error
	if errors.As(err, &ce) {
		return nothingSent(Fail("the browser refused: "+ce.Message, "read winuse tab list "+bc.id()))
	}
	return Fail(err.Error(), "read winuse tab list "+bc.id()+" before repeating it")
}

func resolveOwnTab(ctx context.Context, bc browserConn, ref string) (page.Tab, *Error) {
	tabs, err := page.ListTabs(ctx, bc.conn.Client)
	if err != nil {
		return page.Tab{}, tabListError(err, bc.w, bc.name)
	}
	tab, err := page.ResolveTab(tabs, ref)
	if err != nil {
		return page.Tab{}, &Error{Msg: fmt.Sprintf("%s in the %s of window %d", err.Error(), browser.DisplayName(bc.name), bc.w.ID),
			Hint: "list the Tabs and their ids: winuse tab list " + bc.id(), Exit: 1, Code: protocol.CodeNotFound}
	}
	return tab, nil
}

func tabDone(s Services) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a tabWorkArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail("tab-done: "+err.Error(), agentTabUsage("tab-done"))
		}
		bc, rerr := s.extensionTabs(ctx, "tab-done", a)
		if rerr != nil {
			return "", rerr
		}
		var keep []string
		for _, ref := range a.Keep {
			tab, rerr := resolveOwnTab(ctx, bc, ref)
			if rerr != nil {
				return "", nothingSent(rerr)
			}
			keep = append(keep, tab.TargetID)
		}
		if stoppedSinceArrival(ctx) {
			return "", escStopBeforeActError()
		}
		d, err := page.EndWork(ctx, bc.conn.Client, keep)
		if err != nil {
			return "", agentTabError(err, bc)
		}
		return renderDone(d), nil
	}
}

func renderDone(d page.Done) string {
	short := func(ids []string) string {
		out := make([]string, len(ids))
		for i, id := range ids {
			out[i] = page.TabID(id)
		}
		return strings.Join(out, ", ")
	}
	line := fmt.Sprintf("ok closed %d, released %d, kept %d", len(d.Closed), len(d.Released), len(d.Kept))
	if len(d.Kept) > 0 {
		line += " (" + short(d.Kept) + ")"
	}
	return line + "\n"
}

func tabClaim(s Services) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a tabWorkArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail("tab-claim: "+err.Error(), agentTabUsage("tab-claim"))
		}
		if strings.TrimSpace(a.Tab) == "" {
			return "", Fail("tab-claim: a tab id from winuse tab list is required", agentTabUsage("tab-claim"))
		}
		bc, rerr := s.extensionTabs(ctx, "tab-claim", a)
		if rerr != nil {
			return "", rerr
		}
		tab, rerr := resolveOwnTab(ctx, bc, a.Tab)
		if rerr != nil {
			return "", nothingSent(rerr)
		}
		if rerr := listedTabs.check(AgentOf(ctx).ID, bc, tab); rerr != nil {
			return "", nothingSent(rerr)
		}
		if stoppedSinceArrival(ctx) {
			return "", escStopBeforeActError()
		}
		if err := page.ClaimTab(ctx, bc.conn.Client, tab.TargetID, true); err != nil {
			return "", agentTabError(err, bc)
		}
		if tab.Active != nil && *tab.Active {
			return okOutput + notePrefix + "the user may be looking at this Tab: say what you are about to do in it\n", nil
		}
		return okOutput, nil
	}
}

func tabHandover(s Services) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a tabWorkArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail("tab-handover: "+err.Error(), agentTabUsage("tab-handover"))
		}
		if strings.TrimSpace(a.Tab) == "" {
			return "", Fail("tab-handover: a tab id from winuse tab list is required", agentTabUsage("tab-handover"))
		}
		bc, rerr := s.extensionTabs(ctx, "tab-handover", a)
		if rerr != nil {
			return "", rerr
		}
		tab, rerr := resolveOwnTab(ctx, bc, a.Tab)
		if rerr != nil {
			return "", nothingSent(rerr)
		}
		if stoppedSinceArrival(ctx) {
			return "", escStopBeforeActError()
		}
		if err := page.HandOver(ctx, bc.conn.Client, tab.TargetID, strings.TrimSpace(a.Why)); err != nil {
			return "", agentTabError(err, bc)
		}
		return fmt.Sprintf("ok tab %s is the user's now: it shows them a bar to hand it back\n"+
			"Note: tell the user what to do in it; winuse tab list %s marks it [handed to the user] until they hand it back, so read it every few seconds before you act in the Tab again\n",
			page.TabID(tab.TargetID), bc.id()), nil
	}
}

func tabGroup(s Services) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a tabWorkArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail("tab-group: "+err.Error(), agentTabUsage("tab-group"))
		}
		if strings.TrimSpace(a.Name) == "" {
			return "", Fail("tab-group: a name is required", agentTabUsage("tab-group"))
		}
		bc, rerr := s.extensionTabs(ctx, "tab-group", a)
		if rerr != nil {
			return "", rerr
		}
		if stoppedSinceArrival(ctx) {
			return "", escStopBeforeActError()
		}
		if err := page.NameGroup(ctx, bc.conn.Client, strings.TrimSpace(a.Name)); err != nil {
			return "", agentTabError(err, bc)
		}
		return okOutput, nil
	}
}

type tabSnapshot struct {
	title, url string
}

var listedTabs = &tabSnapshots{byAgent: map[string]map[string]tabSnapshot{}}

type tabSnapshots struct {
	mu      sync.Mutex
	byAgent map[string]map[string]tabSnapshot
}

const resetListsAtAgents = 64

func (t *tabSnapshots) record(agentID string, tabs []page.Tab) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.byAgent) >= resetListsAtAgents {
		t.byAgent = map[string]map[string]tabSnapshot{}
	}
	seen := t.byAgent[agentID]
	if seen == nil {
		seen = map[string]tabSnapshot{}
		t.byAgent[agentID] = seen
	}
	for _, tab := range tabs {
		seen[tab.TargetID] = tabSnapshot{title: tab.Title, url: tab.URL}
	}
}

func (t *tabSnapshots) check(agentID string, bc browserConn, tab page.Tab) *Error {
	t.mu.Lock()
	snap, ok := t.byAgent[agentID][tab.TargetID]
	t.mu.Unlock()
	short := page.TabID(tab.TargetID)
	if !ok {
		return Fail(fmt.Sprintf("you have not listed tab %s, so winuse cannot tell it is the one you mean", short),
			"run winuse tab list "+bc.id()+", check the Tab's title and URL, then claim it again")
	}
	if snap.title != tab.Title || snap.url != tab.URL {
		return &Error{Msg: fmt.Sprintf("tab %s changed since you listed it: it shows %q at %s now", short, tabTitle(tab.Title), tab.URL),
			Hint: "run winuse tab list " + bc.id() + " again and claim the Tab you mean", Exit: 1, Code: protocol.CodeStaleRef}
	}
	return nil
}

var registeredAgents sync.Map

type agentLook struct{ name, color string }

type agentKey struct {
	c  *cdp.Client
	id string
}

func (s Services) registerAgent(ctx context.Context, conn *browser.Connection) {
	if conn == nil || conn.Mode != browser.ModeExtension {
		return
	}
	who := AgentOf(ctx)
	name, hex := s.agentStyle(who)
	k := agentKey{conn.Client, who.ID}
	if v, ok := registeredAgents.Load(k); ok && v == (agentLook{name, hex}) {
		return
	}
	if err := page.RegisterAgent(ctx, conn.Client, name, hex); err == nil {
		registeredAgents.Store(k, agentLook{name, hex})
	}
}

func (s Services) agentStyle(who agent.Identity) (string, string) {
	name := "winuse"
	if who.ID != agent.DefaultID {
		if n := cursorName(who); n != "" {
			name = n
		}
	}
	return name, hexColor(s.agentColor(who))
}

func (s Services) agentColor(who agent.Identity) color.RGBA {
	if set, ok := s.Cursor.(*cursorSet); ok {
		if got, ok := set.colorOf(who); ok {
			return got
		}
	} else if got, ok := win.ParseCursorColor(who.Color); ok {
		return got
	}
	return win.DefaultCursorColor()
}

func hexColor(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func tabOwnerMark(t page.Tab, agentID string) string {
	switch {
	case t.Mark == "handover":
		return " [handed to the user]"
	case t.Owner == "":
		return ""
	case t.Owner == agentID:
		return " [yours]"
	case t.OwnerName != "":
		return " [" + t.OwnerName + "'s]"
	}
	return " [another agent's]"
}
