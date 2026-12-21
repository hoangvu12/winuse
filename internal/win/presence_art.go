package win

import (
	"image/color"
	"math"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

type gradientStop struct {
	at float64
	c  color.RGBA
}

func gradientAt(stops []gradientStop, t float64) color.RGBA {
	t = clamp01(t)
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].at {
			a, b := stops[i-1], stops[i]
			return mixColor(a.c, b.c, (t-a.at)/(b.at-a.at))
		}
	}
	return stops[len(stops)-1].c
}

func (s *surface) paint(box Rect, at func(x, y float64) uint32) {
	x0, y0 := max(int(box.Left), 0), max(int(box.Top), 0)
	x1, y1 := min(int(box.Right), s.w), min(int(box.Bottom), s.h)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if p := at(float64(x)+0.5, float64(y)+0.5); p != 0 {
				s.pix[y*s.w+x] = over(s.pix[y*s.w+x], p)
			}
		}
	}
}

func (s *surface) bounds() Rect { return Rect{Right: int32(s.w), Bottom: int32(s.h)} }

func newSurface(w, h int32) surface {
	return surface{w: int(w), h: int(h), pix: make([]uint32, int(w)*int(h))}
}

func smoothMin(a, b, k float64) float64 {
	h := math.Max(k-math.Abs(a-b), 0) / k
	return math.Min(a, b) - h*h*k/4
}

type orbShape struct {
	c fpoint
	r float64
}

func (o orbShape) sd(x, y float64) float64 {
	k := o.r / (orbLobeReach + orbLobeRadius)
	px, py := (x-o.c.X)/k, (y-o.c.Y)/k
	d := math.Hypot(px, py) - orbCoreRadius
	for i := range orbLobes {
		a := 2*math.Pi*float64(i)/orbLobes - math.Pi/2
		l := math.Hypot(px-orbLobeReach*math.Cos(a), py-orbLobeReach*math.Sin(a)) - orbLobeRadius
		d = smoothMin(d, l, orbLobeBlend)
	}
	return d * k
}

func (o orbShape) scaledBy(k float64) orbShape { return orbShape{c: o.c, r: o.r * k} }

func orbSide(scale float64) (side int32, shape orbShape) {
	r := orbSize * scale / 2
	margin := math.Ceil(orbShadowY*scale + 2*orbShadowBlur*scale + 1)
	side = int32(2 * (r + margin))
	return side, orbShape{c: fpoint{X: float64(side) / 2, Y: float64(side) / 2}, r: r}
}

var white = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}

func drawOrbBody(s *surface, o orbShape, scale float64, stops []gradientStop) {
	rimWide, rimThin := o.scaledBy(orbRimWideScale), o.scaledBy(orbRimThinScale)
	hair := orbHairline * scale
	s.paint(s.bounds(), func(x, y float64) uint32 {
		d := o.sd(x, y)
		cov := clamp01(0.5 - d)
		if cov <= 0 {
			return 0
		}
		t := (y - (o.c.Y - o.r)) / (2 * o.r)
		p := premultiply(mixColor(orbBase, gradientAt(stops, t), orbFillOpacity), 1)
		ring := func(sh orbShape, width, alpha float64) {
			if a := clamp01(width*scale/2 + 0.5 - math.Abs(sh.sd(x, y))); a > 0 {
				p = over(p, premultiply(white, alpha*a))
			}
		}
		ring(rimWide, orbRimWideWidth, orbRimWideAlpha)
		ring(rimThin, orbRimThinWidth, orbRimThinAlpha)
		if e := (math.Hypot(x-o.c.X, y-o.c.Y)/o.r - orbEdgeFrom) / (1 - orbEdgeFrom); e > 0 {
			p = over(p, premultiply(white, orbEdgeAlpha*clamp01(e)))
		}
		if h := clamp01(0.5 - (math.Abs(d+hair/2) - hair/2)); h > 0 {
			p = over(p, premultiply(orbHairlineInk, orbHairlineAlpha*h))
		}
		return dimPixel(p, cov)
	})
}

func drawOrbShadow(s *surface, o orbShape, scale float64) {
	blur, dy := orbShadowBlur*scale, orbShadowY*scale
	s.paint(s.bounds(), func(x, y float64) uint32 {
		v := shadowStrength(o.sd(x, y-dy), blur)
		if v <= 0 {
			return 0
		}
		return premultiply(color.RGBA{A: 0xFF}, orbShadowOpacity*v)
	})
}

func drawOrbGlyph(s *surface, o orbShape, scale float64) {
	size := orbGlyphSize * scale
	var cx, cy float64
	for _, p := range orbGlyphPoints {
		cx, cy = cx+p.X, cy+p.Y
	}
	n := float64(len(orbGlyphPoints))
	pts := make([]fpoint, len(orbGlyphPoints))
	for i, p := range orbGlyphPoints {
		pts[i] = fpoint{X: o.c.X + (p.X-cx/n)*size, Y: o.c.Y + (p.Y-cy/n)*size}
	}
	round := orbGlyphRound * scale
	s.paint(s.bounds(), func(x, y float64) uint32 {
		cov := clamp01(0.5 - (polygonSD(pts, x, y) - round))
		if cov <= 0 {
			return 0
		}
		t := ((x - pts[0].X) + (y - pts[0].Y)) / (2 * size)
		c := mixColor(orbGlyphFrom, orbGlyphTo, t)
		return premultiply(mixColor(c, white, orbGlyphLift*(1-clamp01(t))), cov)
	})
}

type orbArt struct {
	shadow, idle, active, glyph surface
	side                        int32
}

func renderOrb(scale float64) orbArt {
	side, o := orbSide(scale)
	a := orbArt{side: side, shadow: newSurface(side, side), idle: newSurface(side, side), active: newSurface(side, side), glyph: newSurface(side, side)}
	drawOrbShadow(&a.shadow, o, scale)
	drawOrbBody(&a.idle, o, scale, orbIdleStops)
	drawOrbBody(&a.active, o, scale, orbActiveStops)
	drawOrbGlyph(&a.glyph, o, scale)
	return a
}

type labelLayout struct {
	w, h, margin int32
	body         Rect
	dots, names  []Rect
	more         Rect
	key, how     Rect
}

func (l labelLayout) who() Rect {
	if len(l.names) == 0 {
		return Rect{}
	}
	return Rect{Left: l.names[0].Left, Top: l.body.Top, Right: l.names[len(l.names)-1].Right, Bottom: l.body.Bottom}
}

func fitWidths(ws []int32, room int32) []int32 {
	total := func(limit int32) (sum int32) {
		for _, w := range ws {
			sum += min(w, limit)
		}
		return sum
	}
	lo, hi := int32(0), slices.Max(ws)
	for lo < hi {
		if mid := (lo + hi + 1) / 2; total(mid) <= room {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	out := make([]int32, len(ws))
	for i, w := range ws {
		out[i] = min(w, lo)
	}
	return out
}

func layoutLabel(nameW []int32, moreW, keyW, howW int32, scale float64, maxW int32) labelLayout {
	pad := scaled(labelPadX, scale)
	dot, dotGap := scaled(labelDot, scale), scaled(labelDotGap, scale)
	agentGap, groupGap := scaled(labelAgentGap, scale), scaled(labelGroupGap, scale)
	keyPad, keyGap := scaled(labelKeyPadX, scale), scaled(labelKeyGap, scale)
	bh := scaled(labelHeight, scale)
	margin := int32(math.Ceil((labelShadowY + 2*labelShadowBlur + 1) * scale))
	capW := keyW + 2*keyPad
	n := int32(len(nameW))
	lead := pad
	if n == 0 {
		lead = scaled(labelKeyLead, scale)
	} else {
		fixed := 2*pad + n*(dot+dotGap) + (n-1)*agentGap + groupGap + capW + keyGap + howW
		if moreW > 0 {
			fixed += agentGap + moreW
		}
		nameW = fitWidths(nameW, max(maxW-fixed, 0))
	}
	l := labelLayout{h: bh + 2*margin, margin: margin}
	x := margin + lead
	top, mid := margin, margin+bh/2
	for _, w := range nameW {
		l.dots = append(l.dots, Rect{Left: x, Top: mid - dot/2, Right: x + dot, Bottom: mid - dot/2 + dot})
		x += dot + dotGap
		l.names = append(l.names, Rect{Left: x, Top: top, Right: x + w, Bottom: top + bh})
		x += w + agentGap
	}
	if moreW > 0 {
		l.more = Rect{Left: x, Top: top, Right: x + moreW, Bottom: top + bh}
		x += moreW + agentGap
	}
	if n > 0 {
		x += groupGap - agentGap
	}
	kh := scaled(labelKeyHeight, scale)
	l.key = Rect{Left: x, Top: mid - kh/2, Right: x + capW, Bottom: mid - kh/2 + kh}
	x = l.key.Right + keyGap
	l.how = Rect{Left: x, Top: top, Right: x + howW, Bottom: top + bh}
	l.body = Rect{Left: margin, Top: top, Right: l.how.Right + pad, Bottom: top + bh}
	l.w = l.body.Width() + 2*margin
	return l
}

type labelArt struct {
	body     surface
	words    [3]surface
	l        labelLayout
	names    []string
	baseline float64
}

func shimmerWeights(u float64) [3]float64 {
	e := shimmerEdges
	lead := clamp01((e[1] - u) / (e[1] - e[0]))
	trail := clamp01((u - e[2]) / (e[3] - e[2]))
	return [3]float64{lead, 1 - lead - trail, trail}
}

func renderLabel(t *labelText, parts clusterParts, scale float64, theme labelTheme, maxW int32) labelArt {
	h := scaled(labelFontPx, scale)
	kh := scaled(labelKeyFontPx, scale)
	nameWidth := func(s string) int32 { return t.measure(s, h, labelNameFace, labelNameWeight) }
	nameW := make([]int32, len(parts.agents))
	for i, ag := range parts.agents {
		nameW[i] = nameWidth(ag.name)
	}
	moreW := t.measure(parts.more, h, labelHintFace, labelHintWeight)
	keyW := t.measure(parts.key, kh, labelNameFace, labelNameWeight)
	howW := t.measure(parts.how, h, labelHintFace, labelHintWeight)
	l := layoutLabel(nameW, moreW, keyW, howW, scale, maxW)
	a := labelArt{l: l, body: newSurface(l.w, l.h)}
	a.baseline = float64(l.body.Top+l.body.Bottom)/2 + t.xHeight(h, labelHintFace, labelHintWeight)/2
	under := func(r Rect) float64 { return a.baseline - float64(r.Top) }
	s := &a.body
	b := l.body
	left, top, right, bottom := float64(b.Left), float64(b.Top), float64(b.Right), float64(b.Bottom)
	rad := (bottom - top) / 2
	sd := func(x, y float64) float64 { return roundRectSD(left, top, right, bottom, rad, x, y) }
	blur, dy := labelShadowBlur*scale, labelShadowY*scale
	s.fillSoft(s.bounds(), color.RGBA{A: 0xFF}, theme.shadowOpacity, func(x, y float64) float64 {
		if sd(x, y) < 0 {
			return 0
		}
		return shadowStrength(sd(x, y-dy), blur)
	})
	s.fillSDF(b, theme.fill, theme.fillOpacity, sd)
	border := labelBorder * scale
	s.fillSDF(b, theme.border, theme.borderOpacity, func(x, y float64) float64 {
		return math.Abs(sd(x, y)+border/2) - border/2
	})
	for i, d := range l.dots {
		cx, cy, r := float64(d.Left+d.Right)/2, float64(d.Top+d.Bottom)/2, float64(d.Width())/2
		s.fillSDF(Rect{Left: d.Left - 1, Top: d.Top - 1, Right: d.Right + 1, Bottom: d.Bottom + 1}, parts.agents[i].color, 1, func(x, y float64) float64 {
			return math.Hypot(x-cx, y-cy) - r
		})
	}
	k := l.key
	kl, kt, kr, kb := float64(k.Left), float64(k.Top), float64(k.Right), float64(k.Bottom)
	keySD := func(x, y float64) float64 { return roundRectSD(kl, kt, kr, kb, labelKeyCorner*scale, x, y) }
	s.fillSDF(k, theme.ink, theme.keyFill, keySD)
	s.fillSDF(k, theme.ink, theme.keyEdge, func(x, y float64) float64 {
		return math.Abs(keySD(x, y)+border/2) - border/2
	})
	if cov := t.cover(k, parts.key, kh, labelNameFace, labelNameWeight, true, under(k)); cov != nil {
		s.inkCoverage(k, cov, theme.ink, theme.keyInk)
	}
	for _, hint := range []struct {
		r    Rect
		text string
	}{{l.more, parts.more}, {l.how, parts.how}} {
		if cov := t.cover(hint.r, hint.text, h, labelHintFace, labelHintWeight, false, under(hint.r)); cov != nil {
			s.inkCoverage(hint.r, cov, theme.ink, theme.hintOpacity)
		}
	}
	for i := range a.words {
		a.words[i] = newSurface(l.w, l.h)
	}
	who := l.who()
	for i, r := range l.names {
		name := ellipsize(parts.agents[i].name, r.Width(), nameWidth)
		a.names = append(a.names, name)
		cov := t.cover(r, name, h, labelNameFace, labelNameWeight, false, under(r))
		w := int(r.Width())
		for j := range int(r.Height()) {
			for i := range w {
				c := cov[j*w+i]
				if c <= 0 {
					continue
				}
				alpha := c * theme.nameOpacity
				x := int(r.Left) + i
				at := (int(r.Top)+j)*int(l.w) + x
				for n, wn := range shimmerWeights((float64(x-int(who.Left)) + 0.5) / float64(who.Width())) {
					if wn > 0 {
						a.words[n].pix[at] = premultiply(theme.ink, 1-math.Pow(1-alpha, wn))
					}
				}
			}
		}
	}
	return a
}

func (s *surface) inkCoverage(r Rect, cov []float64, c color.RGBA, op float64) {
	w := int(r.Width())
	for j := range int(r.Height()) {
		y := int(r.Top) + j
		if y < 0 || y >= s.h {
			continue
		}
		for i := range w {
			x := int(r.Left) + i
			if v := cov[j*w+i]; v > 0 && x >= 0 && x < s.w {
				s.pix[y*s.w+x] = over(s.pix[y*s.w+x], premultiply(c, v*op))
			}
		}
	}
}

type clusterArt struct {
	orb         orbArt
	label       labelArt
	w, h        int32
	orbAt       point
	labelAt     point
	orbCentre   fpoint
	labelCentre fpoint
	orbTop      int32
}

func renderCluster(t *labelText, parts clusterParts, scale float64, theme labelTheme, maxW int32) clusterArt {
	c := clusterArt{orb: renderOrb(scale), label: renderLabel(t, parts, scale, theme, maxW)}
	side := c.orb.side
	_, o := orbSide(scale)
	c.orbTop = int32(o.c.Y - o.r)
	labelTop := int32(o.c.Y+o.r) + scaled(labelGapY, scale) - c.label.l.margin
	c.w = max(side, c.label.l.w)
	c.h = max(side, labelTop+c.label.l.h)
	c.orbAt = point{X: (c.w - side) / 2}
	c.labelAt = point{X: (c.w - c.label.l.w) / 2, Y: labelTop}
	c.orbCentre = o.c
	b := c.label.l.body
	c.labelCentre = fpoint{X: float64(b.Left+b.Right) / 2, Y: float64(b.Top+b.Bottom) / 2}
	return c
}

const labelTextSuper = 4

type labelText struct {
	dc      uintptr
	bmp     uintptr
	orig    uintptr
	pix     surface
	fonts   map[labelFont]uintptr
	metrics map[labelFont]fontMetrics
}

type fontMetrics struct{ ascent, xHeight int32 }

type labelFont struct {
	h      int32
	face   string
	weight int32
}

func newLabelText() *labelText {
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return nil
	}
	return &labelText{dc: dc, fonts: map[labelFont]uintptr{}, metrics: map[labelFont]fontMetrics{}}
}

func (t *labelText) close() {
	if t == nil {
		return
	}
	if t.bmp != 0 {
		procSelectObject.Call(t.dc, t.orig)
		procDeleteObject.Call(t.bmp)
	}
	for _, f := range t.fonts {
		procDeleteObject.Call(f)
	}
	procDeleteDC.Call(t.dc)
}

func (t *labelText) font(k labelFont) uintptr {
	if f, ok := t.fonts[k]; ok {
		return f
	}
	name, _ := windows.UTF16PtrFromString(k.face)
	f, _, _ := procCreateFontW.Call(uintptr(int32ToU32(-k.h)), 0, 0, 0, uintptr(k.weight), 0, 0, 0,
		1, 0, 0, antialiasedQuality, 0, uintptr(unsafe.Pointer(name)))
	if f != 0 {
		t.fonts[k] = f
	}
	return f
}

func (t *labelText) measure(text string, h int32, face string, weight int32) int32 {
	u, err := windows.UTF16FromString(text)
	if err != nil || len(u) <= 1 {
		return 0
	}
	f := t.font(labelFont{h * labelTextSuper, face, weight})
	if f == 0 {
		return 0
	}
	old, _, _ := procSelectObject.Call(t.dc, f)
	defer procSelectObject.Call(t.dc, old)
	var sz sizeL
	procGetTextExtentPoint32W.Call(t.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return (sz.CX + labelTextSuper - 1) / labelTextSuper
}

// GDI reports a font's ascent but not its x-height, so both are read off
// an "x" drawn at the top of the scratch DIB, in its fine pixels.
func (t *labelText) measured(k labelFont) fontMetrics {
	if m, ok := t.metrics[k]; ok {
		return m
	}
	f := t.font(k)
	u, _ := windows.UTF16FromString("x")
	if f == 0 || !t.canvas(2*k.h, 2*k.h) {
		return fontMetrics{}
	}
	t.pix.clear()
	old, _, _ := procSelectObject.Call(t.dc, f)
	procSetBkMode.Call(t.dc, bkModeTransparent)
	procSetTextColor.Call(t.dc, uintptr(overlayTextColor))
	local := Rect{Right: 2 * k.h, Bottom: 2 * k.h}
	drawText(t.dc, &u[0], &local, dtLeft|dtSingleLine|dtNoPrefix)
	procGdiFlush.Call()
	procSelectObject.Call(t.dc, old)
	top, bottom := int32(-1), int32(0)
	for y := range int32(t.pix.h) {
		for x := range t.pix.w {
			if textCoverage(t.pix.pix[int(y)*t.pix.w+x]) >= 0.5 {
				if top < 0 {
					top = y
				}
				bottom = y + 1
				break
			}
		}
	}
	m := fontMetrics{ascent: bottom, xHeight: bottom - max(top, 0)}
	t.metrics[k] = m
	return m
}

func (t *labelText) xHeight(h int32, face string, weight int32) float64 {
	return float64(t.measured(labelFont{h * labelTextSuper, face, weight}).xHeight) / labelTextSuper
}

func (t *labelText) canvas(w, h int32) bool {
	if t.bmp != 0 && int(w) == t.pix.w && int(h) == t.pix.h {
		return true
	}
	bi := bitmapInfo{Header: bitmapInfoHeader{
		Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: w, Height: -h,
		Planes: 1, BitCount: 32, Compression: biRGB,
	}}
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(t.dc, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return false
	}
	prev, _, _ := procSelectObject.Call(t.dc, bmp)
	if t.bmp == 0 {
		t.orig = prev
	} else {
		procDeleteObject.Call(t.bmp)
	}
	t.bmp = bmp
	t.pix = surface{w: int(w), h: int(h), pix: unsafe.Slice((*uint32)(bits), int(w)*int(h))}
	return true
}

// GDI leaves alpha zero where it draws, so cover draws white on black into
// a scratch DIB labelTextSuper times finer, whose averaged brightness
// becomes the coverage of each pixel of r (row by row); GDI's own
// antialiasing at the label's size hints the glyphs onto whole pixels and
// spaces them unevenly. DT_VCENTER centres the font's line box, which
// holds more room above the letters than below, so the text is drawn from
// the top with its baseline put baseline pixels under r's top instead.
func (t *labelText) cover(r Rect, text string, h int32, face string, weight int32, centre bool, baseline float64) []float64 {
	u, err := windows.UTF16FromString(text)
	const k = labelTextSuper
	font := labelFont{h * k, face, weight}
	ascent := t.measured(font).ascent
	if err != nil || r.Width() <= 0 || r.Height() <= 0 || !t.canvas(r.Width()*k, r.Height()*k) {
		return nil
	}
	f := t.font(font)
	if f == 0 {
		return nil
	}
	flags := uint32(dtLeft | dtSingleLine | dtNoPrefix | dtNoClip)
	if centre {
		flags |= dtCenter
	}
	t.pix.clear()
	old, _, _ := procSelectObject.Call(t.dc, f)
	procSetBkMode.Call(t.dc, bkModeTransparent)
	procSetTextColor.Call(t.dc, uintptr(overlayTextColor))
	local := Rect{Top: int32(math.Round(baseline*k)) - ascent, Right: r.Width() * k, Bottom: r.Height() * k}
	drawText(t.dc, &u[0], &local, flags)
	procGdiFlush.Call()
	procSelectObject.Call(t.dc, old)
	w := int(r.Width())
	cov := make([]float64, w*int(r.Height()))
	for j := range int(r.Height()) {
		for i := range w {
			v := 0.0
			for sy := range k {
				row := (j*k + sy) * t.pix.w
				for sx := range k {
					v += textCoverage(t.pix.pix[row+i*k+sx])
				}
			}
			cov[j*w+i] = v / (k * k)
		}
	}
	return cov
}
