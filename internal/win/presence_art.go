package win

import (
	"image/color"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

type placedArt struct {
	x, y int32
	s    surface
}

func glowAlpha(d, thick float64) float64 {
	if d >= thick || thick <= 0 {
		return 0
	}
	return glowPeak * math.Pow(1-math.Max(d, 0)/thick, glowFalloff)
}

func glowStrips(w, h int32, scale float64, accent color.RGBA) []placedArt {
	t := min(scaled(glowThickness, scale), w/2, h/2)
	if t <= 0 {
		return nil
	}
	tint := mixColor(accent, cursorRimColor, glowLift)
	thick := float64(t)
	strip := func(x, y, sw, sh int32) placedArt {
		s := surface{w: int(sw), h: int(sh), pix: make([]uint32, int(sw)*int(sh))}
		for j := range s.h {
			py := float64(y+int32(j)) + 0.5
			ay := glowAlpha(math.Min(py, float64(h)-py), thick)
			for i := range s.w {
				px := float64(x+int32(i)) + 0.5
				ax := glowAlpha(math.Min(px, float64(w)-px), thick)
				if a := 1 - (1-ax)*(1-ay); a > 0 {
					s.pix[j*s.w+i] = premultiply(tint, a)
				}
			}
		}
		return placedArt{x: x, y: y, s: s}
	}
	strips := []placedArt{strip(0, 0, w, t), strip(0, h-t, w, t)}
	if h > 2*t {
		strips = append(strips, strip(0, t, t, h-2*t), strip(w-t, t, t, h-2*t))
	}
	return strips
}

type pillParts struct {
	status, hint string
}

type pillArt struct {
	s, shine   surface
	body, text Rect
	status     string
}

type pillLayout struct {
	w, h, margin int32
	body         Rect
	status, dot  Rect
	hint         Rect
	statusCut    bool
}

func layoutPill(statusW, dotW, hintW int32, scale float64, maxW int32) pillLayout {
	pad, gap := scaled(pillPadX, scale), scaled(pillGap, scale)
	bh := scaled(pillHeight, scale)
	margin := int32(math.Ceil((pillHaloBlur + 2) * scale))
	fixed := 2*pad + 2*gap + dotW + hintW
	l := pillLayout{h: bh + 2*margin, margin: margin}
	if room := maxW - fixed; statusW > room {
		statusW = max(room, 0)
		l.statusCut = true
	}
	bw := fixed + statusW
	l.w = bw + 2*margin
	l.body = Rect{Left: margin, Top: margin, Right: margin + bw, Bottom: margin + bh}
	x := l.body.Left + pad
	l.status = Rect{Left: x, Top: l.body.Top, Right: x + statusW, Bottom: l.body.Bottom}
	x = l.status.Right + gap
	l.dot = Rect{Left: x, Top: l.body.Top, Right: x + dotW, Bottom: l.body.Bottom}
	x = l.dot.Right + gap
	l.hint = Rect{Left: x, Top: l.body.Top, Right: x + hintW, Bottom: l.body.Bottom}
	return l
}

func drawPillBody(s *surface, l pillLayout, scale float64, accent color.RGBA) {
	b := l.body
	left, top, right, bottom := float64(b.Left), float64(b.Top), float64(b.Right), float64(b.Bottom)
	rad := pillCorner * scale
	blur := math.Max(pillHaloBlur*scale, 0.5)
	all := Rect{Right: int32(s.w), Bottom: int32(s.h)}
	s.fillSoft(all, mixColor(accent, cursorRimColor, pillHaloLift), pillHaloOpacity, func(x, y float64) float64 {
		d := math.Max(roundRectSD(left, top, right, bottom, rad, x, y), 0)
		return math.Exp(-2.5 * (d / blur) * (d / blur))
	})
	s.fillSDF(b, accent, 1, func(x, y float64) float64 {
		return roundRectSD(left, top, right, bottom, rad, x, y)
	})
}

const pillTextSuper = 4

type pillText struct {
	dc    uintptr
	bmp   uintptr
	orig  uintptr
	pix   surface
	fonts map[[2]int32]uintptr
}

func newPillText() *pillText {
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return nil
	}
	return &pillText{dc: dc, fonts: map[[2]int32]uintptr{}}
}

func (t *pillText) close() {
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

func (t *pillText) font(h, weight int32) uintptr {
	k := [2]int32{h, weight}
	if f, ok := t.fonts[k]; ok {
		return f
	}
	name, _ := windows.UTF16PtrFromString(pillFace)
	f, _, _ := procCreateFontW.Call(uintptr(int32ToU32(-h)), 0, 0, 0, uintptr(weight), 0, 0, 0,
		1, 0, 0, antialiasedQuality, 0, uintptr(unsafe.Pointer(name)))
	if f != 0 {
		t.fonts[k] = f
	}
	return f
}

func (t *pillText) measure(text string, h, weight int32) int32 {
	u, err := windows.UTF16FromString(text)
	if err != nil || len(u) <= 1 {
		return 0
	}
	f := t.font(h*pillTextSuper, weight)
	if f == 0 {
		return 0
	}
	old, _, _ := procSelectObject.Call(t.dc, f)
	defer procSelectObject.Call(t.dc, old)
	var sz sizeL
	procGetTextExtentPoint32W.Call(t.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return (sz.CX + pillTextSuper - 1) / pillTextSuper
}

func (t *pillText) canvas(w, h int32) bool {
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

// GDI leaves alpha zero where it draws, so draw draws white on black into
// a scratch DIB pillTextSuper times finer, whose averaged brightness
// becomes the coverage; GDI's own antialiasing at the pill's size hints
// the glyphs onto whole pixels and spaces them unevenly. It returns the
// text as drawn. DrawText's end ellipsis can cut text that GetTextExtentPoint32
// measured to fit exactly, so it is asked for only when the layout cut.
func (t *pillText) draw(dst *surface, r Rect, text string, h, weight int32, c color.RGBA, opacity float64, cut bool) string {
	u, err := windows.UTF16FromString(text)
	const k = pillTextSuper
	if err != nil || r.Width() <= 0 || r.Height() <= 0 || !t.canvas(r.Width()*k, r.Height()*k) {
		return ""
	}
	f := t.font(h*k, weight)
	if f == 0 {
		return ""
	}
	flags := uint32(dtLeft | dtVCenter | dtSingleLine | dtNoPrefix)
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
	for j := range int(r.Height()) {
		y := int(r.Top) + j
		if y < 0 || y >= dst.h {
			continue
		}
		for i := range int(r.Width()) {
			x := int(r.Left) + i
			if x < 0 || x >= dst.w {
				continue
			}
			cov := 0.0
			for sy := range k {
				row := (j*k + sy) * t.pix.w
				for sx := range k {
					cov += textCoverage(t.pix.pix[row+i*k+sx])
				}
			}
			if cov /= k * k; cov > 0 {
				dst.pix[y*dst.w+x] = over(dst.pix[y*dst.w+x], premultiply(c, cov*opacity))
			}
		}
	}
	return windows.UTF16ToString(u)
}

func renderPill(t *pillText, parts pillParts, scale float64, accent color.RGBA, maxW int32) pillArt {
	h := scaled(pillFontPx, scale)
	statusW := t.measure(parts.status, h, pillStatusWeight)
	dotW := t.measure(pillSeparator, h, pillHintWeight)
	hintW := t.measure(parts.hint, h, pillHintWeight)
	l := layoutPill(statusW, dotW, hintW, scale, maxW)
	s := surface{w: int(l.w), h: int(l.h), pix: make([]uint32, int(l.w)*int(l.h))}
	drawPillBody(&s, l, scale, accent)
	ink := pillTextColor(accent)
	status := t.draw(&s, l.status, parts.status, h, pillStatusWeight, ink, pillStatusOpacity, l.statusCut)
	t.draw(&s, l.dot, pillSeparator, h, pillHintWeight, ink, pillDotOpacity, false)
	t.draw(&s, l.hint, parts.hint, h, pillHintWeight, ink, 1, false)
	shine := surface{w: s.w, h: s.h, pix: make([]uint32, len(s.pix))}
	t.draw(&shine, l.status, parts.status, h, pillStatusWeight, ink, shimmerOpacity, l.statusCut)
	return pillArt{s: s, shine: shine, body: l.body, text: l.status, status: status}
}
