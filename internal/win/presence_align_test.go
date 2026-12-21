package win

import (
	"math"
	"testing"
)

type labelInk struct {
	dots, names []Rect
	key, how    Rect
}

func inkBox(r Rect, strength func(x, y int) float64) Rect {
	most := 0.0
	for y := int(r.Top); y < int(r.Bottom); y++ {
		for x := int(r.Left); x < int(r.Right); x++ {
			most = math.Max(most, strength(x, y))
		}
	}
	box := Rect{Left: r.Right, Top: r.Bottom, Right: r.Left, Bottom: r.Top}
	for y := int(r.Top); y < int(r.Bottom); y++ {
		for x := int(r.Left); x < int(r.Right); x++ {
			if most > 0 && strength(x, y) >= 0.4*most {
				box = Rect{Left: min(box.Left, int32(x)), Top: min(box.Top, int32(y)), Right: max(box.Right, int32(x)+1), Bottom: max(box.Bottom, int32(y)+1)}
			}
		}
	}
	return box
}

func measureLabelInk(a labelArt) labelInk {
	l := a.l
	unlike := func(refX int32) func(x, y int) float64 {
		return func(x, y int) float64 {
			p, q := a.body.pix[y*a.body.w+x], a.body.pix[y*a.body.w+int(refX)]
			d := 0.0
			for shift := uint(0); shift <= 24; shift += 8 {
				d += math.Abs(float64(p>>shift&0xFF) - float64(q>>shift&0xFF))
			}
			return d
		}
	}
	var ink labelInk
	for _, d := range l.dots {
		ink.dots = append(ink.dots, inkBox(Rect{Left: d.Left - 1, Top: d.Top - 2, Right: d.Right + 1, Bottom: d.Bottom + 2}, unlike(d.Left-3)))
	}
	for _, n := range l.names {
		ink.names = append(ink.names, inkBox(n, func(x, y int) float64 {
			sum := 0.0
			for _, w := range a.words {
				sum += float64(w.pix[y*w.w+x] >> 24)
			}
			return sum
		}))
	}
	in := l.key.Height() / 8
	ink.key = inkBox(Rect{Left: l.key.Left + in + 2, Top: l.key.Top + in, Right: l.key.Right - in - 2, Bottom: l.key.Bottom - in}, unlike(l.key.Left+in+1))
	ink.how = inkBox(l.how, unlike(l.how.Left-2))
	return ink
}

func midY(r Rect) float64 { return float64(r.Top+r.Bottom) / 2 }

func TestTheLabelsRowSitsOnThePillsCentreLineAndOneBaseline(t *testing.T) {
	text := newLabelText()
	if text == nil {
		t.Skip("no memory DC for the label's text")
	}
	defer text.close()
	two := []agentChip{{name: "xox", color: CursorPalette[0]}, {name: "claude", color: CursorPalette[1]}}
	for _, scale := range []float64{1, 1.5, 2} {
		for _, theme := range []labelTheme{labelLight, labelDark} {
			a := renderLabel(text, clusterParts{agents: two, key: "Esc", how: "xox"}, scale, theme, 4000)
			ink := measureLabelInk(a)
			centre := midY(a.l.body)
			t.Logf("scale %v: x-height centre %+.1f px off the pill's centre line, dot %+.1f px off the x-height centre, Esc baseline %+d px off the row's; claude %d px under the pill's top and %d px over its bottom",
				scale, midY(ink.how)-centre, midY(ink.dots[0])-midY(ink.names[0]), ink.key.Bottom-ink.how.Bottom,
				ink.names[1].Top-a.l.body.Top, a.l.body.Bottom-ink.names[1].Bottom)
			for what, r := range map[string]Rect{"the name's x-height": ink.names[0], "the hint's x-height": ink.how, "a dot": ink.dots[0], "the other dot": ink.dots[1], "the key-cap": a.l.key} {
				if off := midY(r) - centre; math.Abs(off) > 1 {
					t.Errorf("scale %v: %s is centred %+.1f px off the pill's centre line", scale, what, off)
				}
			}
			for what, r := range map[string]Rect{"the name": ink.names[0], "an ascender name": ink.names[1], "Esc": ink.key} {
				if off := r.Bottom - ink.how.Bottom; off < -1 || off > 1 {
					t.Errorf("scale %v: %s stands %+d px off the hint's baseline", scale, what, off)
				}
			}
		}
	}
}
