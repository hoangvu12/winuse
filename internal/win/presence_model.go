package win

import (
	"image/color"
	"strconv"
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

type agentChip struct {
	name  string
	color color.RGBA
}

type clusterParts struct {
	agents   []agentChip
	more     string
	key, how string
}

func presenceLook(c presenceConfig, live []presenceAgent) clusterParts {
	parts := clusterParts{}
	parts.key, parts.how, _ = strings.Cut(c.stopHint, " ")
	shown := live
	if len(live) > labelAgentsShown {
		shown = live[:labelAgentsShown-1]
		parts.more = "+" + strconv.Itoa(len(live)-len(shown))
	}
	for _, a := range shown {
		name := defaultAgentName
		if a.label != "" {
			name = capName(sanitizeLabel(a.label))
		}
		parts.agents = append(parts.agents, agentChip{name: name, color: a.color})
	}
	if len(live) == 0 {
		parts.agents = []agentChip{{name: defaultAgentName, color: c.accent}}
	}
	return parts
}
