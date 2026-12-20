package win

import (
	"image/color"
	"time"
)

const defaultAgentName = "winuse"

type presenceModel struct {
	agents []presenceAgent
}

type presenceAgent struct {
	label  string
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

func (m *presenceModel) prune(now time.Time, linger time.Duration) []presenceAgent {
	kept := m.agents[:0]
	for _, a := range m.agents {
		if now.Sub(a.last) < linger {
			kept = append(kept, a)
		}
	}
	m.agents = kept
	return kept
}

func (m *presenceModel) until(linger time.Duration) time.Time {
	var t time.Time
	for _, a := range m.agents {
		if e := a.last.Add(linger); e.After(t) {
			t = e
		}
	}
	return t
}

func presenceLook(c presenceConfig, live []presenceAgent) (pillParts, color.RGBA) {
	names := make([]string, 0, len(live))
	for _, a := range live {
		if a.label == "" {
			names = append(names, defaultAgentName)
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
