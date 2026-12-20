package win

import (
	"image/color"
	"math"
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

// paint composites what at returns for each pixel centre of box over s.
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

// orbShape is the orb's lobed outline: a core with orbLobes round lobes
// around it, blended, reaching r from c.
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

// drawOrbBody draws the orb filled with stops from top to bottom: the
// fill, two soft inner rims, a light towards the edge and a hairline.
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

// drawOrbGlyph draws the small arrowhead resting in the orb's middle, in
// a diagonal gradient.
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

// orbArt is the orb's layers, each a side×side square with the orb's
// centre at its middle: the shadow, the body at rest, the body at work
// (shown over it while the Agents act) and the arrowhead.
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
	dots         []Rect
	status       Rect
	key, how     Rect
	statusCut    bool
}

func layoutLabel(dots int, statusW, keyW, howW int32, scale float64, maxW int32) labelLayout {
	pad, gap := scaled(labelPadX, scale), scaled(labelGap, scale)
	keyPad, keyGap := scaled(labelKeyPadX, scale), scaled(labelKeyGap, scale)
	dot, dotGap, dotText := scaled(labelDot, scale), scaled(labelDotGap, scale), scaled(labelDotTextGap, scale)
	bh := scaled(labelHeight, scale)
	margin := int32(math.Ceil((labelShadowY + 2*labelShadowBlur + 1) * scale))
	dotsW := int32(0)
	if dots > 0 {
		dotsW = int32(dots)*dot + int32(dots-1)*dotGap + dotText
	}
	capW := keyW + 2*keyPad
	fixed := 2*pad + dotsW + gap + capW + keyGap + howW
	l := labelLayout{h: bh + 2*margin, margin: margin}
	if room := maxW - fixed; statusW > room {
		statusW = max(room, 0)
		l.statusCut = true
	}
	bw := fixed + statusW
	l.w = bw + 2*margin
	l.body = Rect{Left: margin, Top: margin, Right: margin + bw, Bottom: margin + bh}
	x := l.body.Left + pad
	mid := (l.body.Top + l.body.Bottom) / 2
	for range dots {
		l.dots = append(l.dots, Rect{Left: x, Top: mid - dot/2, Right: x + dot, Bottom: mid - dot/2 + dot})
		x += dot + dotGap
	}
	if dots > 0 {
		x += dotText - dotGap
	}
	l.status = Rect{Left: x, Top: l.body.Top, Right: x + statusW, Bottom: l.body.Bottom}
	x = l.status.Right + gap
	kh := scaled(labelKeyHeight, scale)
	l.key = Rect{Left: x, Top: mid - kh/2, Right: x + capW, Bottom: mid - kh/2 + kh}
	x = l.key.Right + keyGap
	l.how = Rect{Left: x, Top: l.body.Top, Right: x + howW, Bottom: l.body.Bottom}
	return l
}

// labelArt is the label: its capsule with the dots and the stop hint, and
// the status text as three copies, each strongest over its own part of
// the text, that add up to the whole text while none is dimmed.
type labelArt struct {
	body   surface
	words  [3]surface
	l      labelLayout
	status string
}

// shimmerWeights is how much of the text at u (0 its left end, 1 its
// right) each of the three copies holds; they add up to 1.
func shimmerWeights(u float64) [3]float64 {
	e := shimmerEdges
	lead := clamp01((e[1] - u) / (e[1] - e[0]))
	trail := clamp01((u - e[2]) / (e[3] - e[2]))
	return [3]float64{lead, 1 - lead - trail, trail}
}

func renderLabel(t *labelText, parts clusterParts, scale float64, theme labelTheme, maxW int32) labelArt {
	h := scaled(labelFontPx, scale)
	kh := scaled(labelKeyFontPx, scale)
	statusW := t.measure(parts.status, h, labelFace, labelStatusWeight)
	keyW := t.measure(parts.key, kh, labelHintFace, labelHintWeight)
	howW := t.measure(parts.how, h, labelHintFace, labelHintWeight)
	l := layoutLabel(len(parts.dots), statusW, keyW, howW, scale, maxW)
	a := labelArt{l: l, body: newSurface(l.w, l.h)}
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
		s.fillSDF(Rect{Left: d.Left - 1, Top: d.Top - 1, Right: d.Right + 1, Bottom: d.Bottom + 1}, parts.dots[i], 1, func(x, y float64) float64 {
			return math.Hypot(x-cx, y-cy) - r
		})
	}
	k := l.key
	kl, kt, kr, kb := float64(k.Left), float64(k.Top), float64(k.Right), float64(k.Bottom)
	s.fillSDF(k, theme.key, theme.keyOpacity, func(x, y float64) float64 {
		return roundRectSD(kl, kt, kr, kb, labelKeyCorner*scale, x, y)
	})
	if cov, _ := t.cover(k, parts.key, kh, labelHintFace, labelHintWeight, false, true); cov != nil {
		s.inkCoverage(k, cov, theme.keyInk, 1)
	}
	if cov, _ := t.cover(l.how, parts.how, h, labelHintFace, labelHintWeight, false, false); cov != nil {
		s.inkCoverage(l.how, cov, theme.ink, theme.hintOpacity)
	}
	for i := range a.words {
		a.words[i] = newSurface(l.w, l.h)
	}
	cov, drawn := t.cover(l.status, parts.status, h, labelFace, labelStatusWeight, l.statusCut, false)
	a.status = drawn
	r := l.status
	w := int(r.Width())
	for j := range int(r.Height()) {
		for i := range w {
			c := cov[j*w+i]
			if c <= 0 {
				continue
			}
			alpha := c * theme.statusOpacity
			at := (int(r.Top)+j)*int(l.w) + int(r.Left) + i
			for n, wn := range shimmerWeights((float64(i) + 0.5) / float64(w)) {
				if wn > 0 {
					a.words[n].pix[at] = premultiply(theme.ink, 1-math.Pow(1-alpha, wn))
				}
			}
		}
	}
	return a
}

// inkCoverage composites c at opacity op over r wherever cov (one value
// per pixel of r, row by row) covers.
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

// clusterArt is the whole cluster: the orb above the label, the label's
// top tucked under the orb's bottom. The positions are in the cluster.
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
	labelTop := int32(o.c.Y+o.r) - scaled(labelOverlap, scale) - c.label.l.margin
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
	dc    uintptr
	bmp   uintptr
	orig  uintptr
	pix   surface
	fonts map[labelFont]uintptr
}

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
	return &labelText{dc: dc, fonts: map[labelFont]uintptr{}}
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
// spaces them unevenly. It returns the text as drawn. DrawText's end
// ellipsis can cut text that GetTextExtentPoint32 measured to fit exactly,
// so it is asked for only when the layout cut.
func (t *labelText) cover(r Rect, text string, h int32, face string, weight int32, cut, centre bool) ([]float64, string) {
	u, err := windows.UTF16FromString(text)
	const k = labelTextSuper
	if err != nil || r.Width() <= 0 || r.Height() <= 0 || !t.canvas(r.Width()*k, r.Height()*k) {
		return nil, ""
	}
	f := t.font(labelFont{h * k, face, weight})
	if f == 0 {
		return nil, ""
	}
	flags := uint32(dtLeft | dtVCenter | dtSingleLine | dtNoPrefix)
	if centre {
		flags |= dtCenter
	}
	if cut {
		flags |= dtEndEllipsis | dtModifyString
		u = append(u, 0, 0, 0, 0) // DT_MODIFYSTRING may write up to four characters more
	}
	t.pix.clear()
	old, _, _ := procSelectObject.Call(t.dc, f)
	procSetBkMode.Call(t.dc, bkModeTransparent)
	procSetTextColor.Call(t.dc, uintptr(overlayTextColor))
	local := Rect{Right: r.Width() * k, Bottom: r.Height() * k}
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
	return cov, windows.UTF16ToString(u)
}
