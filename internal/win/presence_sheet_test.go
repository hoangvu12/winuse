package win

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPresenceSheet(t *testing.T) {
	dir := os.Getenv("WINUSE_OVERLAY_SHEET")
	if dir == "" {
		t.Skip("presence sheet: set WINUSE_OVERLAY_SHEET=<dir> to render the presence overlay to PNG")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	text := newLabelText()
	if text == nil {
		t.Fatal("no memory DC for the label's text")
	}
	defer text.close()
	savePNG(t, filepath.Join(dir, "presence-cluster.png"), presenceCluster(text))
	savePNG(t, filepath.Join(dir, "presence-cluster-motion.png"), presenceMotion(text))
	savePNG(t, filepath.Join(dir, "presence-desktop.png"), presenceDesktop(text))
	savePNG(t, filepath.Join(dir, "one-vs-two-agents.png"), oneVersusTwo(t, text))
	savePNG(t, filepath.Join(dir, "pill-zoom.png"), pillZoom(text))
}

func savePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", path)
}

var (
	presenceBgLight = color.RGBA{R: 0xEE, G: 0xEF, B: 0xF2, A: 0xFF}
	presenceBgDark  = color.RGBA{R: 0x1C, G: 0x1E, B: 0x23, A: 0xFF}
	presenceBgSheet = color.RGBA{R: 0x2A, G: 0x2D, B: 0x33, A: 0xFF}
)

func fillImg(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

type clusterState struct {
	rootOp, offsetY   float64
	orbScale, angle   float64
	energy            float64
	labelScale, label float64
	words             [3]float64
}

var restingCluster = clusterState{rootOp: 1, orbScale: 1, labelScale: 1, label: 1, words: [3]float64{1, 1, 1}}

func springValue(el, delay time.Duration, a, b float64, d time.Duration) float64 {
	if el <= delay {
		return a
	}
	t, td := (el - delay).Seconds(), d.Seconds()
	tp := springPeak * td
	peak := b + (b-a)*springOvershoot
	switch {
	case t < tp:
		u := 1 - t/tp
		return a + (peak-a)*(1-u*u*u)
	case t < td:
		return peak + (b-peak)*smoothstep((t-tp)/(td-tp))
	}
	return b
}

func easeInValue(el time.Duration, a, b float64, d time.Duration) float64 {
	u := clamp01(el.Seconds() / d.Seconds())
	return a + (b-a)*u*u*u
}

func shimmerAt(el time.Duration) [3]float64 {
	var op [3]float64
	tt := el % shimmerLoop
	for i := range op {
		at := time.Duration(i) * shimmerStagger
		op[i] = 1
		if tt > at && tt < at+shimmerDip {
			f := (tt - at).Seconds() / (shimmerDip.Seconds() / 2)
			if f > 1 {
				f = 2 - f
			}
			op[i] = 1 - (1-shimmerDipTo)*f
		}
	}
	return op
}

func enteringCluster(el time.Duration, scale float64) clusterState {
	st := clusterState{
		rootOp:     smoothstep(el.Seconds() / presenceFadeIn.Seconds()),
		offsetY:    springValue(el, 0, -clusterDrop*scale, 0, clusterEnter),
		orbScale:   springValue(el, 0, orbEnterFrom, 1, clusterEnter),
		angle:      360 * el.Seconds() / orbTurn.Seconds(),
		energy:     energyAt(0, el),
		labelScale: springValue(el, labelDelay, labelPopFrom, 1, labelPop),
		words:      shimmerAt(el),
	}
	if el > labelDelay {
		st.label = smoothstep((el - labelDelay).Seconds() / presenceFadeIn.Seconds())
	}
	return st
}

func endingCluster(el time.Duration) clusterState {
	st := restingCluster
	st.energy = 1
	st.labelScale = easeInValue(el, 1, labelDotScale, labelCollapse)
	st.label = easeInValue(el, 1, 0, labelCollapse)
	st.orbScale = easeInValue(el, 1, orbDotScale, orbCollapse)
	if el > presenceFadeHold {
		st.rootOp = 1 - smoothstep((el-presenceFadeHold).Seconds()/(presenceFadeOut-presenceFadeHold).Seconds())
	}
	return st
}

func sample(s *surface, x, y float64) [4]float64 {
	x, y = x-0.5, y-0.5
	x0, y0 := math.Floor(x), math.Floor(y)
	fx, fy := x-x0, y-y0
	var out [4]float64
	for _, c := range [4]struct {
		dx, dy int
		w      float64
	}{{0, 0, (1 - fx) * (1 - fy)}, {1, 0, fx * (1 - fy)}, {0, 1, (1 - fx) * fy}, {1, 1, fx * fy}} {
		px, py := int(x0)+c.dx, int(y0)+c.dy
		if px < 0 || py < 0 || px >= s.w || py >= s.h || c.w == 0 {
			continue
		}
		p := s.pix[py*s.w+px]
		for i := range out {
			out[i] += c.w * float64(p>>(8*uint(3-i))&0xFF)
		}
	}
	return out
}

func drawTransformed(img *image.RGBA, s *surface, x, y float64, c fpoint, k, deg, op float64) {
	if k <= 0 || op <= 0 {
		return
	}
	cos, sin := math.Cos(deg*math.Pi/180), math.Sin(deg*math.Pi/180)
	reach := math.Hypot(float64(s.w), float64(s.h)) * k
	cx, cy := x+c.X, y+c.Y
	for py := int(cy - reach); py <= int(cy+reach); py++ {
		for px := int(cx - reach); px <= int(cx+reach); px++ {
			if !(image.Point{X: px, Y: py}).In(img.Rect) {
				continue
			}
			dx, dy := (float64(px)+0.5-cx)/k, (float64(py)+0.5-cy)/k
			p := sample(s, c.X+dx*cos+dy*sin, c.Y-dx*sin+dy*cos)
			a := p[0] * op / 255
			if a <= 0 {
				continue
			}
			d := img.RGBAAt(px, py)
			mix := func(v float64, b uint8) uint8 { return uint8(math.Min(255, v*op+float64(b)*(1-a))) }
			img.SetRGBA(px, py, color.RGBA{R: mix(p[1], d.R), G: mix(p[2], d.G), B: mix(p[3], d.B), A: 255})
		}
	}
}

func drawCluster(img *image.RGBA, art clusterArt, st clusterState, x, y int) {
	oy := float64(y) + st.offsetY
	label := newSurface(art.label.l.w, art.label.l.h)
	copy(label.pix, art.label.body.pix)
	for i, w := range art.label.words {
		for j, p := range w.pix {
			label.pix[j] = over(label.pix[j], dimPixel(p, st.words[i]))
		}
	}
	drawTransformed(img, &label, float64(x+int(art.labelAt.X)), oy+float64(art.labelAt.Y), art.labelCentre, st.labelScale, 0, st.label*st.rootOp)
	body := newSurface(art.orb.side, art.orb.side)
	copy(body.pix, art.orb.idle.pix)
	for j, p := range art.orb.active.pix {
		body.pix[j] = over(body.pix[j], dimPixel(p, st.energy))
	}
	ox, oyy := float64(x+int(art.orbAt.X)), oy+float64(art.orbAt.Y)
	drawTransformed(img, &art.orb.shadow, ox, oyy, art.orbCentre, st.orbScale, 0, st.rootOp)
	drawTransformed(img, &body, ox, oyy, art.orbCentre, st.orbScale, st.angle, st.rootOp)
	drawTransformed(img, &art.orb.glyph, ox, oyy, art.orbCentre, st.orbScale, 0, st.rootOp)
}

func presenceCaption(img *image.RGBA, text *labelText, s string, x, y int, c color.RGBA) {
	r := Rect{Left: int32(x), Top: int32(y), Right: int32(x) + 600, Bottom: int32(y) + 18}
	cov := text.cover(Rect{Right: r.Width(), Bottom: r.Height()}, s, 12, labelHintFace, labelHintWeight, false, 13)
	for j := range int(r.Height()) {
		for i := range int(r.Width()) {
			v := cov[j*int(r.Width())+i]
			px, py := x+i, y+j
			if v <= 0 || !(image.Point{X: px, Y: py}).In(img.Rect) {
				continue
			}
			d := img.RGBAAt(px, py)
			m := func(a, b uint8) uint8 { return uint8(float64(a)*(1-v) + float64(b)*v) }
			img.SetRGBA(px, py, color.RGBA{R: m(d.R, c.R), G: m(d.G, c.G), B: m(d.B, c.B), A: 255})
		}
	}
}

var (
	sheetOne     = []presenceAgent{{label: "claude", color: CursorPalette[0]}}
	sheetSeveral = []presenceAgent{{label: "claude", color: CursorPalette[0]}, {label: "reviewer", color: CursorPalette[1]}, {label: "", color: cursorAccent}}
	sheetLong    = []presenceAgent{{label: "an-agent-with-a-very-long-name-indeed-that-goes-on-and-on", color: CursorPalette[2]}, {label: "reviewer", color: CursorPalette[1]}}
	sheetMany    = []presenceAgent{{label: "claude", color: CursorPalette[0]}, {label: "reviewer", color: CursorPalette[1]}, {label: "codex", color: CursorPalette[4]}, {label: "tester", color: CursorPalette[7]}, {label: "", color: cursorAccent}}
	sheetTwo     = []presenceAgent{{label: "claude", color: CursorPalette[0]}, {label: "reviewer", color: CursorPalette[1]}}
)

func presenceCluster(text *labelText) image.Image {
	working := restingCluster
	working.energy, working.angle, working.words = 1, 25, shimmerAt(1500*time.Millisecond)
	rows := []struct {
		name string
		live []presenceAgent
		st   clusterState
		maxW float64
	}{
		{"one Agent, idle", sheetOne, restingCluster, 0},
		{"one Agent, working", sheetOne, working, 0},
		{"two Agents, shimmer at 1.5 s", sheetTwo, working, 0},
		{"three Agents", sheetSeveral, working, 0},
		{"five Agents: two named, the rest counted", sheetMany, working, 0},
		{"a long name beside a short one, the long one cut", sheetLong, restingCluster, 360},
		{"ending, 60 ms in", sheetOne, endingCluster(60 * time.Millisecond), 0},
		{"ending, 130 ms in", sheetOne, endingCluster(130 * time.Millisecond), 0},
	}
	scales := []float64{1, 1.5, 2}
	const tileW, tileH, head = 460, 110, 22
	width := 0
	for _, s := range scales {
		width += 2 * int(tileW*s)
	}
	height := 0
	for range rows {
		height += head + int(tileH*2)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	fillImg(img, img.Rect, presenceBgSheet)
	y := 0
	for _, row := range rows {
		presenceCaption(img, text, row.name, 8, y+3, color.RGBA{R: 0xDD, G: 0xDD, B: 0xDD, A: 0xFF})
		y += head
		x := 0
		for _, s := range scales {
			for _, theme := range []struct {
				bg color.RGBA
				lt labelTheme
			}{{presenceBgLight, labelLight}, {presenceBgDark, labelDark}} {
				w, h := int(tileW*s), int(tileH*2)
				fillImg(img, image.Rect(x, y, x+w, y+h), theme.bg)
				maxW := int32(w - 20)
				if row.maxW > 0 {
					maxW = int32(row.maxW * s)
				}
				art := renderCluster(text, presenceLook(defaultPresence, row.live), s, theme.lt, maxW)
				drawCluster(img, art, row.st, x+(w-int(art.w))/2, y+int(scaled(clusterTop, s))-int(art.orbTop))
				x += w
			}
		}
		y += int(tileH * 2)
	}
	return img
}

func presenceMotion(text *labelText) image.Image {
	const scale = 1.5
	enter := []time.Duration{0, 40, 80, 120, 160, 200, 260, 340, 420, 600}
	end := []time.Duration{0, 30, 60, 90, 120, 150, 180, 200}
	const cellW, cellH, head = 380, 170, 20
	cols := max(len(enter), len(end))
	img := image.NewRGBA(image.Rect(0, 0, cols*cellW, 4*(cellH+head)))
	fillImg(img, img.Rect, presenceBgSheet)
	y := 0
	for _, theme := range []struct {
		bg color.RGBA
		lt labelTheme
	}{{presenceBgLight, labelLight}, {presenceBgDark, labelDark}} {
		art := renderCluster(text, presenceLook(defaultPresence, sheetOne), scale, theme.lt, 600)
		for _, seq := range []struct {
			name  string
			times []time.Duration
			at    func(time.Duration) clusterState
		}{
			{"enter", enter, func(el time.Duration) clusterState { return enteringCluster(el, scale) }},
			{"end", end, endingCluster},
		} {
			for i, ms := range seq.times {
				el := ms * time.Millisecond
				x := i * cellW
				presenceCaption(img, text, fmt.Sprintf("%s %d ms", seq.name, ms), x+6, y+2, color.RGBA{R: 0xDD, G: 0xDD, B: 0xDD, A: 0xFF})
				fillImg(img, image.Rect(x+2, y+head, x+cellW-2, y+head+cellH), theme.bg)
				drawCluster(img, art, seq.at(el), x+(cellW-int(art.w))/2, y+head+int(scaled(clusterTop, scale))+int(clusterDrop*scale)-int(art.orbTop))
			}
			y += cellH + head
		}
	}
	return img
}

func fakeDesktop(img *image.RGBA, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		f := float64(y-r.Min.Y) / float64(r.Dy())
		c := color.RGBA{R: uint8(40 + 30*f), G: uint8(70 + 40*f), B: uint8(110 + 50*f), A: 255}
		fillImg(img, image.Rect(r.Min.X, y, r.Max.X, y+1), c)
	}
	w, h := r.Dx(), r.Dy()
	fillImg(img, image.Rect(r.Min.X+w/12, r.Min.Y+h/7, r.Min.X+w/2, r.Min.Y+h*5/6), color.RGBA{R: 0xF3, G: 0xF3, B: 0xF3, A: 255})
	fillImg(img, image.Rect(r.Min.X+w/12, r.Min.Y+h/7, r.Min.X+w/2, r.Min.Y+h/7+32), color.RGBA{R: 0xE4, G: 0xE6, B: 0xEA, A: 255})
	fillImg(img, image.Rect(r.Min.X+w*11/20, r.Min.Y+h/5, r.Min.X+w*11/12, r.Min.Y+h*4/5), color.RGBA{R: 0x3A, G: 0x40, B: 0x4C, A: 255})
	fillImg(img, image.Rect(r.Min.X, r.Max.Y-48*h/1080, r.Max.X, r.Max.Y), color.RGBA{R: 0x1F, G: 0x22, B: 0x28, A: 255})
}

func presenceDesktop(text *labelText) image.Image {
	const W, H = 1920, 1080
	img := image.NewRGBA(image.Rect(0, 0, W, 2*H+40))
	fillImg(img, img.Rect, presenceBgSheet)
	working := restingCluster
	working.energy, working.angle, working.words = 1, 25, shimmerAt(900*time.Millisecond)
	for i, lt := range []labelTheme{labelLight, labelDark} {
		top := i * (H + 40)
		fakeDesktop(img, image.Rect(0, top, W, top+H))
		art := renderCluster(text, presenceLook(defaultPresence, sheetOne), 1, lt, int32(W*labelMaxWidth))
		drawCluster(img, art, working, (W-int(art.w))/2, top+int(scaled(clusterTop, 1))-int(art.orbTop))
	}
	return img
}

func oneVersusTwo(t *testing.T, text *labelText) image.Image {
	scales := []float64{1, 1.5, 2}
	const tileW, tileH, head = 420, 190, 22
	width := 0
	for _, s := range scales {
		width += 2 * int(tileW*s)
	}
	img := image.NewRGBA(image.Rect(0, 0, width, 2*(head+tileH*2)))
	fillImg(img, img.Rect, presenceBgSheet)
	working := restingCluster
	working.energy, working.angle = 1, 25
	for row, live := range [][]presenceAgent{sheetOne, sheetTwo} {
		y := row * (head + tileH*2)
		presenceCaption(img, text, []string{"one Agent: its colour, no tag, no name in the label", "two Agents: a tag on each cursor, both named in the label"}[row], 8, y+3, color.RGBA{R: 0xDD, G: 0xDD, B: 0xDD, A: 0xFF})
		y += head
		x := 0
		for _, s := range scales {
			for _, theme := range []struct {
				bg color.RGBA
				lt labelTheme
			}{{presenceBgLight, labelLight}, {presenceBgDark, labelDark}} {
				w := int(tileW * s)
				fillImg(img, image.Rect(x, y, x+w, y+tileH*2), theme.bg)
				art := renderCluster(text, presenceLook(defaultPresence, live), s, theme.lt, int32(w-20))
				drawCluster(img, art, working, x+(w-int(art.w))/2, y+int(scaled(clusterTop, s))-int(art.orbTop))
				for i, a := range live {
					cw := sheetWin(t, a.color)
					tip := fpoint{X: float64(x) + (60+170*float64(i))*s, Y: float64(y) + 110*s}
					name := ""
					if len(live) > 1 {
						name = a.label
					}
					look := cw.lookAt(tip, name, Rect{Left: int32(x), Top: int32(y), Right: int32(x + w), Bottom: int32(y + tileH*2)}, s)
					pix, at := cw.frame(look, 1, 0)
					pasteCursor(img, pix, at, tip)
				}
				x += w
			}
		}
	}
	return img
}

func pillZoom(text *labelText) image.Image {
	const zoom, pad = 6, 4
	var (
		centreLine = color.RGBA{R: 0xFF, G: 0x40, B: 0x40, A: 0xFF}
		xLines     = color.RGBA{R: 0x20, G: 0xC8, B: 0xE8, A: 0xFF}
		inkEdge    = color.RGBA{R: 0xFF, G: 0xC0, B: 0x20, A: 0xFF}
	)
	type tile struct {
		live  []presenceAgent
		bg    color.RGBA
		theme labelTheme
	}
	tiles := []tile{{sheetOne, presenceBgLight, labelLight}, {sheetOne, presenceBgDark, labelDark}, {sheetTwo, presenceBgLight, labelLight}, {sheetTwo, presenceBgDark, labelDark}}
	var arts []labelArt
	width, height := 0, 0
	for _, tl := range tiles {
		a := renderLabel(text, presenceLook(defaultPresence, tl.live), 1, tl.theme, 900)
		arts = append(arts, a)
		width = max(width, int(a.l.body.Width())+2*pad)
		height += int(a.l.body.Height()) + 2*pad
	}
	img := image.NewRGBA(image.Rect(0, 0, width*zoom, height*zoom))
	fillImg(img, img.Rect, presenceBgSheet)
	top := 0
	for i, a := range arts {
		b := a.l.body
		w, h := int(b.Width())+2*pad, int(b.Height())+2*pad
		small := image.NewRGBA(image.Rect(0, 0, w, h))
		fillImg(small, small.Rect, tiles[i].bg)
		flat := newSurface(a.l.w, a.l.h)
		copy(flat.pix, a.body.pix)
		for _, word := range a.words {
			for j, p := range word.pix {
				flat.pix[j] = over(flat.pix[j], p)
			}
		}
		ox, oy := pad-int(b.Left), pad-int(b.Top)
		paste(small, &flat, ox, oy)
		for y := range h {
			for x := range w {
				fillImg(img, image.Rect(x*zoom, (top+y)*zoom, (x+1)*zoom, (top+y+1)*zoom), small.RGBAAt(x, y))
			}
		}
		line := func(y float64, c color.RGBA) {
			py := int((float64(top+oy) + y) * zoom)
			fillImg(img, image.Rect(0, py, w*zoom, py+1), c)
		}
		box := func(r Rect, c color.RGBA) {
			x0, y0, x1, y1 := (int(r.Left)+ox)*zoom, (top+oy+int(r.Top))*zoom, (int(r.Right)+ox)*zoom, (top+oy+int(r.Bottom))*zoom
			fillImg(img, image.Rect(x0, y0, x1, y0+1), c)
			fillImg(img, image.Rect(x0, y1, x1, y1+1), c)
			fillImg(img, image.Rect(x0, y0, x0+1, y1), c)
			fillImg(img, image.Rect(x1, y0, x1+1, y1+1), c)
		}
		ink := measureLabelInk(a)
		for _, r := range append(append([]Rect{ink.key, ink.how}, ink.dots...), ink.names...) {
			box(r, inkEdge)
		}
		line(a.baseline, xLines)
		line(a.baseline-text.xHeight(scaled(labelFontPx, 1), labelHintFace, labelHintWeight), xLines)
		line(midY(b), centreLine)
		top += h
	}
	return img
}
