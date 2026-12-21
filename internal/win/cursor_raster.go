package win

// The Agent Cursor's pixels (headless ticket 03, cursor-look): a small
// rasterizer over a premultiplied 32bpp BGRA buffer — the layout
// UpdateLayeredWindow takes from a top-down DIB section (each pixel a
// little-endian 0xAARRGGBB). Pure, so the premultiplication, the
// compositing, the text blend and the shapes are tested offline; the
// window side points a surface at its DIB section's bits.
//
// Ported from vercel-labs/agent-desktop at HEAD 9eb9b29 (Apache-2.0; see
// third_party/agent-desktop/LICENSE), modified:
//   - crates/windows/src/system/cursor_overlay/rounded.rs: the soft
//     shadows (shadow_strength);
//   - crates/windows/src/system/cursor_overlay/fade.rs: dimming a
//     premultiplied pixel;
//   - crates/windows/src/system/cursor_overlay/text.rs: GDI draws only
//     the text, onto the tag;
// Our shapes are signed-distance functions antialiased by a one-pixel
// ramp at the edge (coverage = ½ − distance, clamped) rather than their
// supersampling.
//
// GDI leaves alpha zero wherever it draws, so the tag's text is drawn
// white on black into the cleared text rectangle and turned into coverage
// afterwards, then composited over the tag pixels that were there: the
// tag's alpha survives everywhere, its rounded ends included.

import (
	"image/color"
	"math"
)

var cursorAccent = presence.accent

// AgentCursorAccent is the cursor's accent colour as drawn, for the e2e
// test that checks winuse's own screenshots never contain the cursor.
func AgentCursorAccent() color.RGBA { return cursorAccent }

var (
	// cursorRimColor is the arrow's and the tag's white rim.
	cursorRimColor = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	// cursorShadowColor is the arrow's and the tag's shadow.
	cursorShadowColor = color.RGBA{A: 0xFF}
	// cursorTextColor is light text: white.
	cursorTextColor = color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	// cursorInkColor is dark text: a near-black, for light Agent colours.
	cursorInkColor = color.RGBA{R: 0x16, G: 0x18, B: 0x1D, A: 0xFF}
)

// pillTextColor is the text on a tag filled with accent: white or
// near-black, whichever contrasts more with it (WCAG relative luminance),
// as Miro, Mural, Pitch and Canva choose it. The palette's mid-tones take
// white, its yellow the near-black.
func pillTextColor(accent color.RGBA) color.RGBA {
	if contrast(cursorTextColor, accent) >= contrast(cursorInkColor, accent) {
		return cursorTextColor
	}
	return cursorInkColor
}

// contrast is the WCAG contrast ratio of a and b, from 1 to 21.
func contrast(a, b color.RGBA) float64 {
	la, lb := luminance(a), luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

// luminance is c's WCAG relative luminance.
func luminance(c color.RGBA) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

// mixColor is a mixed f of the way toward b.
func mixColor(a, b color.RGBA, f float64) color.RGBA {
	f = clamp01(f)
	m := func(x, y uint8) uint8 { return uint8(math.Round(float64(x) + (float64(y)-float64(x))*f)) }
	return color.RGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: m(a.A, b.A)}
}

// surface is a premultiplied BGRA pixel buffer, top-down, w×h.
type surface struct {
	w, h int
	pix  []uint32
}

// clear makes every pixel fully transparent.
func (s *surface) clear() {
	clear(s.pix)
}

// premultiply returns c at opacity a (∈ [0, 1], multiplied with c.A) as a
// premultiplied BGRA pixel.
func premultiply(c color.RGBA, a float64) uint32 {
	alpha := clamp01(a) * float64(c.A) / 255
	ch := func(v uint8) uint32 { return uint32(math.Round(float64(v) * alpha)) }
	return uint32(math.Round(alpha*255))<<24 | ch(c.R)<<16 | ch(c.G)<<8 | ch(c.B)
}

// over composites the premultiplied src over dst (Porter-Duff over):
// out = src + dst·(1 − αsrc).
func over(dst, src uint32) uint32 {
	sa := src >> 24
	if sa == 0xFF {
		return src
	}
	if src == 0 {
		return dst
	}
	inv := 255 - sa
	var out uint32
	for shift := uint32(0); shift <= 24; shift += 8 {
		s := (src >> shift) & 0xFF
		d := (dst >> shift) & 0xFF
		v := s + (d*inv+127)/255
		out |= min(v, 255) << shift
	}
	return out
}

// dimPixel multiplies every channel of a premultiplied pixel by f ∈ [0, 1]
// (fade.rs dim_pixel): colour and alpha together, so the pixel recedes
// rather than darkening.
func dimPixel(p uint32, f float64) uint32 {
	if f >= 1 {
		return p
	}
	f = clamp01(f)
	var out uint32
	for shift := uint32(0); shift <= 24; shift += 8 {
		out |= uint32(math.Round(float64((p>>shift)&0xFF)*f)) << shift
	}
	return out
}

// fillSDF paints c at opacity a wherever sd (the signed distance to the
// shape: negative inside) covers a pixel, antialiased over one pixel,
// composited over what is there. Only pixels in box are visited.
func (s *surface) fillSDF(box Rect, c color.RGBA, a float64, sd func(x, y float64) float64) {
	x0, y0 := max(int(box.Left), 0), max(int(box.Top), 0)
	x1, y1 := min(int(box.Right), s.w), min(int(box.Bottom), s.h)
	for y := y0; y < y1; y++ {
		cy := float64(y) + 0.5
		for x := x0; x < x1; x++ {
			cov := clamp01(0.5 - sd(float64(x)+0.5, cy))
			if cov <= 0 {
				continue
			}
			i := y*s.w + x
			s.pix[i] = over(s.pix[i], premultiply(c, a*cov))
		}
	}
}

// fillSoft paints c at opacity a·strength(pixel centre) across box, for a
// soft edge such as a shadow, where coverage is a gradient rather than a
// shape (rounded.rs fill_graded).
func (s *surface) fillSoft(box Rect, c color.RGBA, a float64, strength func(x, y float64) float64) {
	x0, y0 := max(int(box.Left), 0), max(int(box.Top), 0)
	x1, y1 := min(int(box.Right), s.w), min(int(box.Bottom), s.h)
	for y := y0; y < y1; y++ {
		cy := float64(y) + 0.5
		for x := x0; x < x1; x++ {
			v := strength(float64(x)+0.5, cy)
			if v <= 0 {
				continue
			}
			i := y*s.w + x
			s.pix[i] = over(s.pix[i], premultiply(c, a*v))
		}
	}
}

// shadowStrength is how strongly a shadow covers a point distance outside
// its shape (negative inside): full a blur's width inside, none a blur's
// width outside, smoothstepped between (rounded.rs shadow_strength).
func shadowStrength(distance, blur float64) float64 {
	t := clamp01((distance + blur) / (blur * 2))
	return 1 - t*t*(3-2*t)
}

// polygonSD is the signed distance from (x, y) to the closed polygon pts
// (negative inside, even-odd rule).
func polygonSD(pts []fpoint, x, y float64) float64 {
	best := math.Inf(1) // squared: one square root per point, not per edge
	inside := false
	j := len(pts) - 1
	for i := range pts {
		a, b := pts[j], pts[i]
		if (b.Y > y) != (a.Y > y) && x < (a.X-b.X)*(y-b.Y)/(a.Y-b.Y)+b.X {
			inside = !inside
		}
		dx, dy := b.X-a.X, b.Y-a.Y
		px, py := x-a.X, y-a.Y
		t := 0.0
		if l2 := dx*dx + dy*dy; l2 > 0 {
			t = clamp01((px*dx + py*dy) / l2)
		}
		ex, ey := px-t*dx, py-t*dy
		best = math.Min(best, ex*ex+ey*ey)
		j = i
	}
	if inside {
		return -math.Sqrt(best)
	}
	return math.Sqrt(best)
}

// segmentDist is the distance from (x, y) to the segment a–b.
func segmentDist(a, b fpoint, x, y float64) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = clamp01(((x-a.X)*dx + (y-a.Y)*dy) / l2)
	}
	return math.Hypot(x-(a.X+t*dx), y-(a.Y+t*dy))
}

// roundRectSD is the signed distance to the rounded rectangle r (float
// edges) with corner radius rad.
func roundRectSD(left, top, right, bottom, rad, x, y float64) float64 {
	cx, cy := (left+right)/2, (top+bottom)/2
	hw, hh := (right-left)/2, (bottom-top)/2
	rad = math.Max(math.Min(rad, math.Min(hw, hh)), 0)
	qx := math.Abs(x-cx) - (hw - rad)
	qy := math.Abs(y-cy) - (hh - rad)
	outside := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - rad
}

type cursorShape struct {
	pts   []fpoint
	r     float64
	round float64
}

func newCursorShape(scale, size, round, press float64) cursorShape {
	if size <= 0 || math.IsNaN(size) {
		size = 1
	}
	return cursorShape{pts: arrowPoints(scale * size), r: cursorDotRadius * scale * (1 - cursorPressDepth*press), round: clamp01(round)}
}

func (c cursorShape) sd(x, y float64) float64 {
	if c.round >= 1 {
		return math.Hypot(x, y) - c.r
	}
	a := polygonSD(c.pts, x, y)
	if c.round <= 0 {
		return a
	}
	return a*(1-c.round) + (math.Hypot(x, y)-c.r)*c.round
}

func needleSD(dir fpoint, length, head, tail, x, y float64) float64 {
	span := math.Max(length-head-tail, 0)
	dx, dy := -dir.X*span, -dir.Y*span
	t := 0.0
	if l2 := dx*dx + dy*dy; l2 > 0 {
		t = clamp01((x*dx + y*dy) / l2)
	}
	return math.Hypot(x-t*dx, y-t*dy) - (head + (tail-head)*t)
}

func (s *surface) paintInk(box Rect, scale, op float64, fill color.RGBA, sd func(x, y float64) float64) {
	rim, blur := cursorArrowRim*scale, cursorArrowShadowBlur*scale
	ox, oy := cursorArrowShadowX*scale, cursorArrowShadowY*scale
	x0, y0, x1, y1 := s.clipBox(box)
	for y := y0; y < y1; y++ {
		cy := float64(y) + 0.5
		for x := x0; x < x1; x++ {
			cx := float64(x) + 0.5
			var p uint32
			if v := shadowStrength(sd(cx-ox, cy-oy)-rim, blur); v > 0 {
				p = premultiply(cursorShadowColor, cursorArrowShadowOp*v)
			}
			d := sd(cx, cy)
			if cov := clamp01(0.5 - (d - rim)); cov > 0 {
				p = over(p, premultiply(cursorRimColor, cov))
			}
			if cov := clamp01(0.5 - d); cov > 0 {
				p = over(p, premultiply(fill, cov))
			}
			if p == 0 {
				continue
			}
			if op < 1 {
				p = dimPixel(p, op)
			}
			i := y*s.w + x
			s.pix[i] = over(s.pix[i], p)
		}
	}
}

func (s *surface) drawCursorShape(sh cursorShape, tip fpoint, scale, op float64, fill color.RGBA, box Rect) {
	s.paintInk(box, scale, op, fill, func(x, y float64) float64 { return sh.sd(x-tip.X, y-tip.Y) })
}

func (s *surface) drawFlight(f cursorFrame, tip fpoint, scale float64, fill color.RGBA, box Rect) {
	sh := newCursorShape(scale, f.Size, f.Round, f.Press)
	head, tail := f.NeedleWidth/2, cursorNeedleTail*scale
	s.paintInk(box, scale, f.Opacity, fill, func(x, y float64) float64 {
		x, y = x-tip.X, y-tip.Y
		return sh.sd(x, y)*(1-f.Needle) + needleSD(f.Heading, f.NeedleLen, head, tail, x, y)*f.Needle
	})
}

func (s *surface) drawEffects(f cursorFrame, off fpoint, scale float64, accent color.RGBA) {
	c := mixColor(accent, cursorRimColor, cursorRingLift)
	rim := cursorRingRim * scale
	if f.Ring {
		s.drawRing(f.RingAt.add(off), f.RingRadius, cursorRingWidth*scale, rim, f.RingOp, c)
	}
	if f.Burst {
		s.drawBurst(f.RingAt.add(off), f.BurstIn, f.BurstOut, cursorBurstWidth*scale, rim, f.BurstOp, c)
	}
	if f.Needle > 0 {
		s.drawFlight(f, f.Tip.add(off), scale, accent, s.bounds())
	}
}

func (s *surface) strokeLine(at fpoint, reach, rim, op float64, c color.RGBA, dist func(x, y float64) float64) {
	g := reach + rim + 1
	box := Rect{
		Left: int32(math.Floor(at.X - g)), Top: int32(math.Floor(at.Y - g)),
		Right: int32(math.Ceil(at.X + g)), Bottom: int32(math.Ceil(at.Y + g)),
	}
	x0, y0, x1, y1 := s.clipBox(box)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			d := dist(float64(x)+0.5-at.X, float64(y)+0.5-at.Y)
			under := clamp01(0.5 - (d - rim))
			if under <= 0 {
				continue
			}
			line := clamp01(0.5 - d)
			p := over(premultiply(cursorRimColor, op*cursorRingRimOpacity*(under-line)), premultiply(c, op*line))
			i := y*s.w + x
			s.pix[i] = over(s.pix[i], p)
		}
	}
}

func (s *surface) drawRing(at fpoint, radius, width, rim, op float64, c color.RGBA) {
	s.strokeLine(at, radius+width, rim, op, c, func(x, y float64) float64 {
		return math.Abs(math.Hypot(x, y)-radius) - width/2
	})
}

func (s *surface) drawBurst(at fpoint, in, out, width, rim, op float64, c color.RGBA) {
	var dirs [cursorBurstStrokes]fpoint
	for i := range dirs {
		a := (cursorBurstTurn + 360*float64(i)/cursorBurstStrokes) * math.Pi / 180
		dirs[i] = fpoint{X: math.Cos(a), Y: math.Sin(a)}
	}
	s.strokeLine(at, out+width, rim, op, c, func(x, y float64) float64 {
		d := math.Inf(1)
		for _, dir := range dirs {
			d = math.Min(d, segmentDist(dir.scaled(in), dir.scaled(out), x, y))
		}
		return d - width/2
	})
}

// drawPill draws the name tag into r as Mural draws a collaborator's tag
// (refs/README.md): a soft black shadow below, a white rim of
// cursorPillRim outside, and the body flat and opaque in the Agent's
// colour, its corners rounded by cursorPillRadius.
func (s *surface) drawPill(r Rect, scale float64, accent color.RGBA) {
	if r.Width() <= 0 || r.Height() <= 0 {
		return
	}
	l, t, rt, b := float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom)
	rad := pillRadius(r, scale)
	rim := cursorPillRim * scale
	off := cursorPillShadowOffset * scale
	blur := math.Max(cursorPillShadowBlur*scale, 0.5)
	box := pillShadowBounds(r, scale)
	s.fillSoft(box, cursorShadowColor, cursorPillShadowOpacity, func(x, y float64) float64 {
		return shadowStrength(roundRectSD(l, t+off, rt, b+off, rad, x, y)-rim, blur)
	})
	s.fillSDF(box, cursorRimColor, 1, func(x, y float64) float64 { return roundRectSD(l, t, rt, b, rad, x, y) - rim })
	s.fillSDF(r, accent, 1, func(x, y float64) float64 { return roundRectSD(l, t, rt, b, rad, x, y) })
}

func bilinear(pix []uint32, w, h int, x, y float64) uint32 {
	x, y = x-0.5, y-0.5
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := x-x0, y-y0
	var ch [4]float64
	for _, c := range [4]struct {
		dx, dy int
		w      float64
	}{{0, 0, (1 - fx) * (1 - fy)}, {1, 0, fx * (1 - fy)}, {0, 1, (1 - fx) * fy}, {1, 1, fx * fy}} {
		px, py := int(x0)+c.dx, int(y0)+c.dy
		if px < 0 || py < 0 || px >= w || py >= h || c.w == 0 {
			continue
		}
		p := pix[py*w+px]
		for i := range ch {
			ch[i] += c.w * float64(p>>(8*uint(i))&0xFF)
		}
	}
	var out uint32
	for i, v := range ch {
		out |= uint32(math.Round(v)) << (8 * uint(i))
	}
	return out
}

func (s *surface) drawTag(base []uint32, from, pill Rect, tip fpoint, p tagPose) {
	h := p.Heading
	c0 := rectCentre(pill)
	reach := (math.Abs(h.X)*float64(pill.Width()) + math.Abs(h.Y)*float64(pill.Height())) / 2
	c1 := tip.add(c0.add(tip.scaled(-1)).scaled(p.Grow)).add(h.scaled(-(p.Stretch - 1) * reach * p.Grow))
	forward := func(v fpoint) fpoint {
		along := v.X*h.X + v.Y*h.Y
		return v.scaled(p.Thin).add(h.scaled((p.Stretch - p.Thin) * along)).scaled(p.Grow)
	}
	back := func(v fpoint) fpoint {
		along := v.X*h.X + v.Y*h.Y
		return v.scaled(1 / p.Thin).add(h.scaled((1/p.Stretch - 1/p.Thin) * along)).scaled(1 / p.Grow)
	}
	box := Rect{Left: math.MaxInt32, Top: math.MaxInt32, Right: math.MinInt32, Bottom: math.MinInt32}
	for _, corner := range []fpoint{
		{X: float64(from.Left), Y: float64(from.Top)}, {X: float64(from.Right), Y: float64(from.Top)},
		{X: float64(from.Left), Y: float64(from.Bottom)}, {X: float64(from.Right), Y: float64(from.Bottom)},
	} {
		q := c1.add(forward(corner.add(c0.scaled(-1))))
		box.Left, box.Top = min(box.Left, int32(math.Floor(q.X))), min(box.Top, int32(math.Floor(q.Y)))
		box.Right, box.Bottom = max(box.Right, int32(math.Ceil(q.X))), max(box.Bottom, int32(math.Ceil(q.Y)))
	}
	x0, y0, x1, y1 := s.clipBox(box)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			q := c0.add(back(fpoint{X: float64(x) + 0.5 - c1.X, Y: float64(y) + 0.5 - c1.Y}))
			if px := bilinear(base, s.w, s.h, q.X, q.Y); px != 0 {
				s.pix[y*s.w+x] = over(s.pix[y*s.w+x], px)
			}
		}
	}
}

// clipBox clips r to the surface.
func (s *surface) clipBox(r Rect) (x0, y0, x1, y1 int) {
	return max(int(r.Left), 0), max(int(r.Top), 0), min(int(r.Right), s.w), min(int(r.Bottom), s.h)
}

// takeText readies r for GDI's text: it returns the pixels there (the
// tag) and clears them to black, for GDI to draw white text onto.
func (s *surface) takeText(r Rect) []uint32 {
	x0, y0, x1, y1 := s.clipBox(r)
	if x1 <= x0 || y1 <= y0 {
		return nil
	}
	saved := make([]uint32, 0, (x1-x0)*(y1-y0))
	for y := y0; y < y1; y++ {
		row := s.pix[y*s.w+x0 : y*s.w+x1]
		saved = append(saved, row...)
		clear(row)
	}
	return saved
}

// textCoverage is the coverage of a pixel GDI drew white text onto black:
// the mean of its channels, which also folds ClearType's three subpixel
// samples into one grayscale value (and keeps ClearType's light-on-dark
// weighting).
func textCoverage(p uint32) float64 {
	return float64(p>>16&0xFF+p>>8&0xFF+p&0xFF) / (3 * 255)
}

// putText composites c at the coverage GDI left in r over the pixels
// takeText saved from there, so every pixel keeps the tag's alpha.
func (s *surface) putText(r Rect, saved []uint32, c color.RGBA) {
	x0, y0, x1, y1 := s.clipBox(r)
	if x1 <= x0 || y1 <= y0 || len(saved) != (x1-x0)*(y1-y0) {
		return
	}
	k := 0
	for y := y0; y < y1; y++ {
		row := s.pix[y*s.w+x0 : y*s.w+x1]
		for x, p := range row {
			row[x] = over(saved[k], premultiply(c, textCoverage(p)))
			k++
		}
	}
}
