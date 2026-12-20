package bridgetest

// The Agents' tabs of ADR 0025, as background.js keeps them: owners by
// target id, implicit claims by acting methods, stopped Agents, and the
// Winuse.agent, claimTab, done, handover and nameGroup methods.

import (
	"encoding/json"
	"fmt"

	"github.com/hoangvu12/winuse/internal/bridge"
)

const defaultAgent = "default"

type owner struct {
	agent    string
	created  bool
	implicit bool
	mark     string
}

type agents struct {
	owners  map[string]*owner // tab target id -> its owner
	stopped map[string]bool   // Agents the user's Cancel stopped
	names   map[string]string // Agent -> the name Winuse.agent registered
	colors  map[string]string // Agent -> the colour Winuse.agent registered
	groups  map[string]string // Agent -> Winuse.nameGroup's title
}

// stopExempt mirrors background.js's STOP_EXEMPT.
var stopExempt = map[string]bool{
	bridge.MethodWindows:      true,
	bridge.MethodAgent:        true,
	bridge.MethodClaimTab:     true,
	bridge.MethodDone:         true,
	"Target.getTargets":       true,
	"Target.detachFromTarget": true,
}

func (a *agents) init() {
	if a.owners == nil {
		a.owners = map[string]*owner{}
		a.stopped = map[string]bool{}
		a.names = map[string]string{}
		a.colors = map[string]string{}
		a.groups = map[string]string{}
	}
}

func (a *agents) name(agent string) string {
	if n := a.names[agent]; n != "" {
		return n
	}
	if agent == defaultAgent {
		return "winuse"
	}
	return "an agent"
}

// EmitBrowser is a browser-level event the extension sends every winuse
// connection that sent it a command (background.js's broadcast), as its
// downloads events are.
func (e *Extension) EmitBrowser(method string, params any) {
	raw, _ := json.Marshal(params)
	e.mu.Lock()
	seen := map[int]bool{}
	for _, c := range e.commands {
		seen[c.Conn] = true
	}
	e.mu.Unlock()
	for c := range seen {
		e.send(map[string]any{"c": c, "m": map[string]any{"method": method, "params": json.RawMessage(raw)}})
	}
}

// Cancel is the user's Cancel on the debugging bar of a tab: it detaches
// with the reason canceled_by_user, and the Agents that worked in the tab
// (the ones in users, and its owner) are stopped.
func (e *Extension) Cancel(tabID string, users ...string) {
	e.mu.Lock()
	e.init()
	for _, u := range users {
		e.stopped[u] = true
	}
	if o := e.owners[tabID]; o != nil {
		e.stopped[o.agent] = true
	}
	delete(e.attached, tabID)
	e.mu.Unlock()
	e.forward(tabID, map[string]any{"method": "Target.detachedFromTarget", "params": map[string]string{"sessionId": tabID, "targetId": tabID, "reason": "canceled_by_user"}})
}

// Stopped reports whether the user's Cancel stopped the Agent.
func (e *Extension) Stopped(agent string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.stopped[agent]
}

// Own makes a tab an Agent's, as if it had opened it.
func (e *Extension) Own(tabID, agent string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.own(tabID, agent, true, false)
}

// Owner is the Agent that holds a tab, with its mark; "" for none.
func (e *Extension) Owner(tabID string) (agent, mark string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if o := e.owners[tabID]; o != nil {
		return o.agent, o.mark
	}
	return "", ""
}

// HandBack is the user's click on a hand-over bar.
func (e *Extension) HandBack(tabID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if o := e.owners[tabID]; o != nil {
		o.mark = ""
	}
	e.sync()
}

// AgentStyle is the name and colour Winuse.agent registered for an Agent.
func (e *Extension) AgentStyle(agent string) (name, color string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.init()
	return e.names[agent], e.colors[agent]
}

// GroupTitle is Winuse.nameGroup's title for an Agent.
func (e *Extension) GroupTitle(agent string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.init()
	return e.groups[agent]
}

// own records an owner. Call with mu held.
func (e *Extension) own(tabID, agent string, created, implicit bool) {
	e.init()
	e.owners[tabID] = &owner{agent: agent, created: created, implicit: implicit}
	e.sync()
}

// sync copies the owners onto the listed tabs. Call with mu held.
func (e *Extension) sync() {
	e.init()
	for i := range e.Tabs {
		t := &e.Tabs[i]
		t.Owner, t.OwnerName, t.Mark = "", "", ""
		if o := e.owners[t.TargetID]; o != nil {
			t.Owner, t.OwnerName, t.Mark = o.agent, e.name(o.agent), o.mark
		}
	}
}

func (e *Extension) childOf(sessionID string) (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	parent, ok := e.children[sessionID]
	return parent, ok
}

func (e *Extension) stoppedFor(agent, method string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.init()
	if e.stopped[agent] && !stopExempt[method] {
		return e.stoppedError(agent)
	}
	return nil
}

func (e *Extension) stoppedError(agent string) error {
	return &bridgeError{code: bridge.CodeStopped, msg: "the user pressed Cancel on the browser's debugging bar, which stopped " + e.name(agent) + "'s browser work", data: e.name(agent)}
}

// ownedByOther refuses another Agent's tab. Call with mu held.
func (e *Extension) ownedByOther(tabID, agent string) error {
	e.init()
	if o := e.owners[tabID]; o != nil && o.agent != agent {
		return &bridgeError{code: bridge.CodeOwned, msg: e.name(o.agent) + " is working in this tab", data: e.name(o.agent)}
	}
	return nil
}

// mayAct is background.js's mayAct: another Agent's tab or a tab handed
// to the user is refused, a tab nobody holds becomes the Agent's.
func (e *Extension) mayAct(tabID, agent string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.ownedByOther(tabID, agent); err != nil {
		return err
	}
	o := e.owners[tabID]
	if o != nil && o.mark == "handover" {
		return &bridgeError{code: bridge.CodeHandedOver, msg: e.name(agent) + " handed this tab to the user, who has not handed it back yet", data: e.name(agent)}
	}
	if o == nil && e.hasTab(tabID) {
		e.own(tabID, agent, false, true)
	}
	return nil
}

func (e *Extension) hasTab(tabID string) bool {
	for _, t := range e.Tabs {
		if t.TargetID == tabID {
			return true
		}
	}
	return false
}

// agentCall answers the Agents' Winuse methods; ok is false for any other.
func (e *Extension) agentCall(agent, method string, params json.RawMessage) (res any, err error, ok bool) {
	var p struct {
		TargetID string   `json:"targetId"`
		Explicit bool     `json:"explicit"`
		Keep     []string `json:"keep"`
		Name     string   `json:"name"`
		Color    string   `json:"color"`
		Title    string   `json:"title"`
	}
	json.Unmarshal(params, &p)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.init()
	switch method {
	case bridge.MethodAgent:
		e.names[agent], e.colors[agent] = p.Name, p.Color
		e.sync()
		return nil, nil, true
	case bridge.MethodNameGroup:
		e.groups[agent] = p.Title
		return nil, nil, true
	case bridge.MethodClaimTab, bridge.MethodHandover:
		if !e.hasTab(p.TargetID) {
			return nil, fmt.Errorf("no tab with target id %s", p.TargetID), true
		}
		if err := e.refuseBrowserPage(p.TargetID); err != nil {
			return nil, err, true
		}
		if err := e.ownedByOther(p.TargetID, agent); err != nil {
			return nil, err, true
		}
		if method == bridge.MethodClaimTab && e.stopped[agent] {
			if !p.Explicit {
				return nil, e.stoppedError(agent), true
			}
			delete(e.stopped, agent)
		}
		o := e.owners[p.TargetID]
		if o == nil {
			o = &owner{agent: agent}
			e.owners[p.TargetID] = o
		}
		o.implicit = false
		if method == bridge.MethodHandover {
			o.mark = "handover"
		}
		e.sync()
		return map[string]any{}, nil, true
	case bridge.MethodDone:
		keep := map[string]bool{}
		for _, id := range p.Keep {
			keep[id] = true
		}
		out := map[string][]string{"closed": {}, "released": {}, "kept": {}}
		for id, o := range e.owners {
			if o.agent != agent {
				continue
			}
			delete(e.owners, id)
			switch {
			case keep[id]:
				out["kept"] = append(out["kept"], id)
			case o.created:
				out["closed"] = append(out["closed"], id)
				for i, t := range e.Tabs {
					if t.TargetID == id {
						e.Tabs = append(e.Tabs[:i:i], e.Tabs[i+1:]...)
						break
					}
				}
			default:
				out["released"] = append(out["released"], id)
			}
			delete(e.attached, id)
		}
		e.sync()
		return out, nil, true
	}
	return nil, nil, false
}
