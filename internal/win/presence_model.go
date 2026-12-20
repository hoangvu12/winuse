package win

import (
	"image/color"
	"time"
)

// presenceModel is which Agents acted lately, so the pill can name them:
// an Agent stays in it for the linger after its last Action.
type presenceModel struct {
	agents []presenceAgent
}

type presenceAgent struct {
	label  string // "" is the default Agent, shown as "winuse"
	accent color.RGBA
	last   time.Time
}

func (m *presenceModel) touch(label string, accent color.RGBA, now time.Time) {
	for i := range m.agents {
		if m.agents[i].label == label {
			m.agents[i].accent, m.agents[i].last = accent, now
			return
		}
	}
	m.agents = append(m.agents, presenceAgent{label: label, accent: accent, last: now})
}

// live drops the Agents whose linger ran out and returns the rest, in the
// order they first acted.
func (m *presenceModel) live(now time.Time, linger time.Duration) []presenceAgent {
	kept := m.agents[:0]
	for _, a := range m.agents {
		if now.Sub(a.last) < linger {
			kept = append(kept, a)
		}
	}
	m.agents = kept
	return kept
}

// until is when the last Agent's linger runs out (zero with none).
func (m *presenceModel) until(linger time.Duration) time.Time {
	var t time.Time
	for _, a := range m.agents {
		if e := a.last.Add(linger); e.After(t) {
			t = e
		}
	}
	return t
}

// presenceLook is the pill's words and the overlay's accent for the live
// Agents: one Agent's own colour, the configured accent for several.
func presenceLook(c presenceConfig, live []presenceAgent) (pillParts, color.RGBA) {
	names := make([]string, 0, len(live))
	for _, a := range live {
		if a.label == "" {
			names = append(names, "winuse")
		} else {
			names = append(names, capName(sanitizeLabel(a.label)))
		}
	}
	accent := c.accent
	if len(live) == 1 {
		accent = live[0].accent
	}
	return pillParts{status: presenceStatus(c, names), hint: c.stopHint}, accent
}
