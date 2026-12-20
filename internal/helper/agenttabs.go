package helper

// The Agents' own Tabs (ADR 0025): through the winuse extension each Agent
// owns the Tabs it opened and the Tabs it acted in, and the commands here
// end its work, claim a Tab it listed, hand a Tab over to the user and
// name its tab group.
//
//	tab done <window> [--keep <tab>]...   close the Agent's Tabs, release the
//	                                      user's, keep the marked ones
//	tab claim <window> <tab>              own a Tab the Agent listed, if its
//	                                      title and URL are still the ones
//	                                      tab list showed; also ends a stop
//	tab handover <window> <tab> [--why]   show the user the Tab with a
//	                                      hand-back bar (logins, CAPTCHAs)
//	tab group <window> <name>             rename the Agent's tab group
//
// Every one of them is the extension's: on a launched, cloned or toggled
// browser they refuse with nothing sent.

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

// tabWorkArgs are the arguments of tab done, claim, handover and group;
// internal/cli builds them.
type tabWorkArgs struct {
	Window string   `json:"window"`
	Tab    string   `json:"tab,omitempty"`  // claim, handover
	Keep   []string `json:"keep,omitempty"` // done: tab ids to keep open
	Why    string   `json:"why,omitempty"`  // handover: what the user is to do
	Name   string   `json:"name,omitempty"` // group: the group's new title
}

// agentTabCommands are the handlers, by wire name.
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

// extensionTabs resolves the Window's Browser Connection for a command
// that only the extension serves; anything else is refused, nothing sent.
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

// agentTabError maps a failed extension call of these commands.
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

// resolveOwnTab finds a tab id among every Tab of the Window's browser.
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
		d, err := page.EndWork(ctx, bc.conn.Client, keep)
		if err != nil {
			return "", agentTabError(err, bc)
		}
		return renderDone(d), nil
	}
}

// renderDone says what tab done did: "ok closed 2, released 1, kept 1
// (ab12cd34)".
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
		if err := page.NameGroup(ctx, bc.conn.Client, strings.TrimSpace(a.Name)); err != nil {
			return "", agentTabError(err, bc)
		}
		return okOutput, nil
	}
}

// ---- the Tabs an Agent listed ----

// tabSnapshot is a Tab as tab list showed it to an Agent.
type tabSnapshot struct {
	title, url string
}

// listedTabs remembers, per Agent, the Tabs tab list showed it last, so tab
// claim acts only on a Tab that is still the one the Agent saw: a tab id
// the browser gave another page since is refused (fail closed).
var listedTabs = &tabSnapshots{m: map[string]map[string]tabSnapshot{}}

type tabSnapshots struct {
	mu sync.Mutex
	m  map[string]map[string]tabSnapshot // Agent ID -> target id -> what it saw
}

// maxListedAgents caps the Agents whose lists are kept; the map is cleared
// past it.
const maxListedAgents = 64

func (t *tabSnapshots) record(agentID string, tabs []page.Tab) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.m) >= maxListedAgents {
		t.m = map[string]map[string]tabSnapshot{}
	}
	seen := t.m[agentID]
	if seen == nil {
		seen = map[string]tabSnapshot{}
		t.m[agentID] = seen
	}
	for _, tab := range tabs {
		seen[tab.TargetID] = tabSnapshot{title: tab.Title, url: tab.URL}
	}
}

func (t *tabSnapshots) check(agentID string, bc browserConn, tab page.Tab) *Error {
	t.mu.Lock()
	snap, ok := t.m[agentID][tab.TargetID]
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

// ---- the Agent's name and colour in the extension ----

// registeredAgents remembers what each connection was told about each
// Agent, so the extension hears of a name or colour once.
var registeredAgents sync.Map // agentKey -> "name\x00color"

type agentKey struct {
	c  *cdp.Client
	id string
}

// registerAgent tells the extension behind conn the requesting Agent's
// cursor name and colour, for its in-page cursor and badges. Other
// connections are left alone. Best effort: a failure only costs the
// default look.
func (s Services) registerAgent(ctx context.Context, conn *browser.Connection) {
	if conn == nil || conn.Mode != browser.ModeExtension {
		return
	}
	who := AgentOf(ctx)
	name, hex := s.agentStyle(who)
	k := agentKey{conn.Client, who.ID}
	if v, ok := registeredAgents.Load(k); ok && v == name+"\x00"+hex {
		return
	}
	if err := page.RegisterAgent(ctx, conn.Client, name, hex); err == nil {
		registeredAgents.Store(k, name+"\x00"+hex)
	}
}

// agentStyle is the Agent's name and cursor colour as #rrggbb, as its
// Agent Cursor shows them.
func (s Services) agentStyle(who agent.Identity) (string, string) {
	name := "winuse"
	if who.ID != agent.DefaultID {
		if n := cursorName(who); n != "" {
			name = n
		}
	}
	c := win.DefaultCursorColor()
	if set, ok := s.Cursor.(*cursorSet); ok {
		if got, ok := set.colorOf(who); ok {
			c = got
		}
	} else if got, ok := win.ParseCursorColor(who.Color); ok {
		c = got
	}
	return name, hexColor(c)
}

func hexColor(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// tabOwnerMark is tab list's mark after a Tab an Agent holds: "" for none.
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
