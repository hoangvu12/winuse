package page

// The Agents' Tabs through the winuse extension (ADR 0025): the calls that
// register an Agent, claim a Tab, end an Agent's work, hand a Tab over to
// the user and name an Agent's tab group. Each one carries the Agent of
// its context (cdp.AgentCarrier), which is who the extension acts for.

import (
	"context"
	"encoding/json"

	"github.com/hoangvu12/winuse/internal/bridge"
	"github.com/hoangvu12/winuse/internal/cdp"
)

// RegisterAgent tells the extension the Agent's name and cursor colour
// (#rrggbb), which its in-page cursor, badges and hand-over bar use.
func RegisterAgent(ctx context.Context, c *cdp.Client, name, color string) error {
	_, err := c.Call(ctx, bridge.MethodAgent, map[string]any{"name": name, "color": color})
	return err
}

// ClaimTab makes a Tab the Agent's own. explicit is winuse tab claim,
// which also ends a stop the user's Cancel put on the Agent.
func ClaimTab(ctx context.Context, c *cdp.Client, targetID string, explicit bool) error {
	_, err := c.Call(ctx, bridge.MethodClaimTab, map[string]any{"targetId": targetID, "explicit": explicit})
	return err
}

// Done is what ending an Agent's work did to its Tabs, by target id.
type Done struct {
	Closed   []string `json:"closed"`
	Released []string `json:"released"`
	Kept     []string `json:"kept"`
}

// EndWork ends the Agent's work in the browser: the Tabs it opened close,
// the Tabs it acted in are released, and keep stay open, marked kept.
func EndWork(ctx context.Context, c *cdp.Client, keep []string) (Done, error) {
	if keep == nil {
		keep = []string{}
	}
	res, err := c.Call(ctx, bridge.MethodDone, map[string]any{"keep": keep})
	if err != nil {
		return Done{}, err
	}
	var d Done
	err = json.Unmarshal(res, &d)
	return d, err
}

// HandOver shows the user the Tab with a bar asking them to take over
// (why says what for). It returns at once; the Tab's Mark is "handover"
// until the user hands it back.
func HandOver(ctx context.Context, c *cdp.Client, targetID, why string) error {
	_, err := c.Call(ctx, bridge.MethodHandover, map[string]any{"targetId": targetID, "why": why})
	return err
}

// NameGroup renames the Agent's tab groups.
func NameGroup(ctx context.Context, c *cdp.Client, title string) error {
	_, err := c.Call(ctx, bridge.MethodNameGroup, map[string]any{"title": title})
	return err
}
