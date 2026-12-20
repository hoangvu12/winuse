package win

import (
	"image/color"
	"strings"
	"time"
)

const defaultAgentName = "winuse"

type presenceModel struct {
	agents []presenceAgent
}

type presenceAgent struct {
	label string
	color color.RGBA
	last  time.Time
}

func (m *presenceModel) touch(label string, c color.RGBA, now time.Time) {
	for i := range m.agents {
		if m.agents[i].label == label {
			m.agents[i].color, m.agents[i].last = c, now
			return
		}
	}
	m.agents = append(m.agents, presenceAgent{label: label, color: c, last: now})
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

// clusterParts is what the label says: the status naming the live Agents,
// a coloured dot per Agent when several are live, and the stop hint as
// its key and the words after it.
type clusterParts struct {
	status   string
	dots     []color.RGBA
	key, how string
}

func presenceLook(c presenceConfig, live []presenceAgent) clusterParts {
	names := make([]string, 0, len(live))
	var dots []color.RGBA
	for _, a := range live {
		if a.label == "" {
			names = append(names, defaultAgentName)
		} else {
			names = append(names, capName(sanitizeLabel(a.label)))
		}
		if len(live) > 1 {
			dots = append(dots, a.color)
		}
	}
	key, how, _ := strings.Cut(c.stopHint, " ")
	return clusterParts{status: presenceStatus(c, names), dots: dots, key: key, how: how}
}
