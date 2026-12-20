package win

// The Agent Cursor's contact sheets: the cursor is excluded from screen
// capture, so its look is checked by rendering frames with the view's own
// code (the sprites, the name tag and GDI's text, the effects, the
// model's moves) into PNG files, with no window created. Opt-in, never
// part of the default run:
//
//	WINUSE_CURSOR_SHEET=<dir> go test ./internal/win/ -run 'TestAgentCursor(ContactSheet|MorphStrip|DragStrip)' -v -count=1
//
// It writes cursor-sheet.png, labels.png, cursor-arrow-large.png,
// cursor-morph-strip.png and cursor-drag-strip.png into <dir>. With
// WINUSE_CURSOR_SHEET_CALC set to the Calculator GIF the README once had
// (.scratch/cursor-look/winuse-calculator-before.gif) it also writes
// <dir>/winuse-calculator.gif, clicked 7 + 2 = by the cursor driven by the
// real model.

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

// sheetWin is a cursorWin on a memory DC alone: the sprites, the tag's
// GDI text and the composition run as on screen, minus the window.
func sheetWin(t *testing.T, accent color.RGBA) *cursorWin {
	t.Helper()
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		t.Fatal("CreateCompatibleDC failed")
	}
	w := &cursorWin{accent: accent, fonts: map[int32]uintptr{}, arrow: &layeredWin{dc: dc}}
	t.Cleanup(func() {
		if w.arrow.bmp != 0 {
			procSelectObject.Call(dc, w.arrow.origBmp)
			procDeleteObject.Call(w.arrow.bmp)
		}
		procDeleteDC.Call(dc)
		for _, f := range w.fonts {
			procDeleteObject.Call(f)
		}
	})
	return w
}

// frame renders one frame of the cursor window: look with its tag, the
// arrow sized size and rounded round of the way into the dot. It returns
// the window's pixels and where the tip sits in them.
func (w *cursorWin) frame(look cursorLook, size, round float64) (*surface, fpoint) {
	return w.frameOf(look, spriteFor(size, round))
}

func (w *cursorWin) frameOf(look cursorLook, k spriteKey) (*surface, fpoint) {
	if !w.lookOK || look != w.look {
		w.lookOK = w.renderArrow(look)
		w.look = look
	}
	w.composeArrow(k)
	s := &surface{w: w.arrow.pix.w, h: w.arrow.pix.h, pix: append([]uint32(nil), w.arrow.pix.pix...)}
	return s, w.layout.Tip
}

// lookAt is the controller's look for a travel to tip (cursorUI.lookFor).
func (w *cursorWin) lookAt(tip fpoint, name string, work Rect, scale float64) cursorLook {
	return (&cursorUI{view: w}).lookFor(tip, name, work, scale)
}

// paintFrame puts a model frame on img as the windows show it: the
// effects window (the ring, the cursor in flight) under the arrow window.
func paintFrame(img *image.RGBA, w *cursorWin, look cursorLook, f cursorFrame) {
	if !f.Cursor {
		return
	}
	if r := effectsRect(f, look.Scale); r.Width() > 0 {
		fx := &surface{w: int(r.Width()), h: int(r.Height()), pix: make([]uint32, r.Width()*r.Height())}
		off := fpoint{X: float64(-r.Left), Y: float64(-r.Top)}
		all := Rect{Right: r.Width(), Bottom: r.Height()}
		if f.Ring {
			fx.drawRing(f.RingAt.add(off), f.RingRadius, cursorRingWidth*look.Scale, f.RingOp, mixColor(w.accent, cursorRimColor, cursorRingLift))
		}
		if f.Needle > 0 {
			fx.drawFlight(f, f.Tip.add(off), look.Scale, all)
		}
		paste(img, fx, int(r.Left), int(r.Top))
	}
	k := spriteFor(f.Size, f.Round)
	k.bare = f.Needle > 0
	s, at := w.frameOf(look, k)
	for i := range s.pix {
		s.pix[i] = dimPixel(s.pix[i], f.Opacity)
	}
	pasteCursor(img, s, at, f.Tip)
}

// paste composites the premultiplied s over img with s's (0, 0) at (x, y).
func paste(img *image.RGBA, s *surface, x, y int) {
	for j := 0; j < s.h; j++ {
		for i := 0; i < s.w; i++ {
			p := s.pix[j*s.w+i]
			if p == 0 || !image.Pt(x+i, y+j).In(img.Rect) {
				continue
			}
			o := img.PixOffset(x+i, y+j)
			inv := 255 - p>>24
			blend := func(src uint32, dst uint8) uint8 { return uint8(min(src+(uint32(dst)*inv+127)/255, 255)) }
			img.Pix[o] = blend(p>>16&0xFF, img.Pix[o])
			img.Pix[o+1] = blend(p>>8&0xFF, img.Pix[o+1])
			img.Pix[o+2] = blend(p&0xFF, img.Pix[o+2])
			img.Pix[o+3] = 0xFF
		}
	}
}

// pasteCursor puts a cursor frame on img with its tip at tip.
func pasteCursor(img *image.RGBA, s *surface, at, tip fpoint) {
	x, y := roundPoint(fpoint{X: tip.X - at.X, Y: tip.Y - at.Y})
	paste(img, s, int(x), int(y))
}

func fillRect(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	draw.Draw(img, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

// caption writes text (white, the tag's font) centred in r.
func caption(img *image.RGBA, cw *cursorWin, text string, r image.Rectangle, scale float64) {
	if !cw.arrow.resize(int32(r.Dx()), int32(r.Dy())) {
		return
	}
	cw.arrow.pix.clear()
	cw.drawLine(text, Rect{Right: int32(r.Dx()), Bottom: int32(r.Dy())}, cursorPillFontPx, scale, cursorTextColor, dtCenter)
	paste(img, &surface{w: cw.arrow.pix.w, h: cw.arrow.pix.h, pix: cw.arrow.pix.pix}, r.Min.X, r.Min.Y)
	cw.lookOK = false
}

var (
	sheetBg    = color.RGBA{R: 0x2A, G: 0x2D, B: 0x33, A: 0xFF}
	sheetLight = color.RGBA{R: 0xF3, G: 0xF3, B: 0xF3, A: 0xFF}
	sheetDark  = color.RGBA{R: 0x1B, G: 0x1D, B: 0x22, A: 0xFF}
	sheetApp   = color.RGBA{R: 0x3A, G: 0x40, B: 0x4C, A: 0xFF}
)

func sheetDir(t *testing.T) string {
	dir := os.Getenv("WINUSE_CURSOR_SHEET")
	if dir == "" {
		t.Skip("contact sheets: set WINUSE_CURSOR_SHEET=<dir> to render the Agent Cursor to PNG")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAgentCursorContactSheet(t *testing.T) {
	dir := sheetDir(t)
	const W, H = 1600, 2400
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	fillRect(img, img.Rect, sheetBg)
	cw := sheetWin(t, cursorAccent)
	def := sheetWin(t, cursorAccent)
	y := 16
	heading := func(text string) {
		caption(img, cw, text, image.Rect(0, y, W, y+30), 1.4)
		y += 38
	}
	card := func(x, w, h int, bg color.RGBA) image.Rectangle {
		r := image.Rect(x, y, x+w, y+h)
		fillRect(img, r, bg)
		return r
	}

	heading("Arrow: 100 % and 200 %, on light, dark and the accent (no name, no tag)")
	x := 16
	for _, bg := range []color.RGBA{sheetLight, sheetDark, cursorAccent} {
		for _, scale := range []float64{1, 2} {
			r := card(x, 150, 150, bg)
			s, at := def.frame(cursorLook{Scale: scale}, 1, 0)
			pasteCursor(img, s, at, fpoint{X: float64(r.Min.X) + 55, Y: float64(r.Min.Y) + 45})
			x += 160
		}
	}
	y += 170

	heading("Rounding into the dot (200 %): 0, ⅛ … 1")
	x = 16
	for k := 0; k <= 8; k++ {
		r := card(x, 116, 120, sheetLight)
		s, at := def.frame(cursorLook{Scale: 2}, 1, float64(k)/8)
		pasteCursor(img, s, at, fpoint{X: float64(r.Min.X) + 40, Y: float64(r.Min.Y) + 36})
		x += 121
	}
	y += 138

	heading("Click (200 %): the dot held, the arrow springing back out of the tip, and the ring, a frame every 60 ms")
	x = 16
	for k := 0; k <= 12; k++ {
		r := card(x, 116, 150, sheetLight)
		tip := fpoint{X: float64(r.Min.X) + 58, Y: float64(r.Min.Y) + 66}
		var m cursorModel
		m.startClick(t0.Add(-time.Second), Rect{Left: int32(tip.X), Top: int32(tip.Y), Right: int32(tip.X), Bottom: int32(tip.Y)}, 2, false)
		m.appear = t0.Add(-time.Hour)
		m.startClick(t0, Rect{}, 2, false)
		f := m.advance(t0.Add(time.Duration(k) * 60 * time.Millisecond))
		paintFrame(img, def, cursorLook{Scale: 2}, f)
		x += 121
	}
	y += 168

	heading("Name tags, shown when several Agents run: flat in the Agent's colour, white rim; 100 % and 200 %")
	labels := []struct {
		c    color.RGBA
		name string
	}{
		{CursorPalette[0], "reviewer"},
		{CursorPalette[1], "claude"},
		{CursorPalette[4], "codex"},
		{CursorPalette[7], "tester"},
	}
	labelsTop := y - 38
	for _, scale := range []float64{1, 2} {
		for _, bg := range []color.RGBA{sheetDark, sheetLight} {
			h := int(56 * scale)
			x = 16
			for _, l := range labels {
				w := int(180 * scale)
				r := card(x, w, h, bg)
				lw := sheetWin(t, l.c)
				tip := fpoint{X: float64(r.Min.X) + 14*scale, Y: float64(r.Min.Y) + 10*scale}
				look := lw.lookAt(tip, l.name, Rect{Left: int32(r.Min.X), Top: int32(r.Min.Y), Right: int32(r.Max.X), Bottom: H}, scale)
				s, at := lw.frame(look, 1, 0)
				pasteCursor(img, s, at, tip)
				x += w + 8
			}
			y += h + 8
		}
	}
	writePNG(t, filepath.Join(dir, "labels.png"), img.SubImage(image.Rect(0, labelsTop, W, y)))
	writePNG(t, filepath.Join(dir, "cursor-sheet.png"), img.SubImage(image.Rect(0, 0, W, min(y+16, H))))

	big := image.NewRGBA(image.Rect(0, 0, 400, 400))
	fillRect(big, big.Rect, sheetLight)
	bs, bat := def.frame(cursorLook{Scale: 12}, 1, 0)
	pasteCursor(big, bs, bat, fpoint{X: 60, Y: 60})
	writePNG(t, filepath.Join(dir, "cursor-arrow-large.png"), big)

	if calc := os.Getenv("WINUSE_CURSOR_SHEET_CALC"); calc != "" {
		renderCalculatorGIF(t, calc, filepath.Join(dir, "winuse-calculator.gif"))
	}
}

// renderStrip plays a model through frames and writes them to path: a
// panel with the whole move (the cursor every frame in flight and at rest
// at the end, a dot every frame), then one card per frame at 200 %, each
// with its time, the rounding and the needle.
func renderStrip(t *testing.T, path, title string, frames []cursorFrame, mark Rect) {
	const W, panelH, cardW, cardH, perRow = 1600, 520, 104, 128, 15
	rows := (len(frames) + perRow - 1) / perRow
	H := panelH + 48 + rows*(cardH+6)
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	fillRect(img, img.Rect, sheetBg)
	fillRect(img, image.Rect(0, 0, W, panelH), sheetApp)
	fillRect(img, image.Rect(int(mark.Left), int(mark.Top), int(mark.Right), int(mark.Bottom)), color.RGBA{R: 0x56, G: 0x5E, B: 0x6E, A: 0xFF})
	cw := sheetWin(t, cursorAccent)
	def := sheetWin(t, cursorAccent)
	for i, f := range frames {
		if f.Travelling || i == len(frames)-1 {
			paintFrame(img, def, cursorLook{Scale: 1}, f)
		}
	}
	dot := &surface{w: 3, h: 3, pix: make([]uint32, 9)}
	for i := range dot.pix {
		dot.pix[i] = premultiply(color.RGBA{R: 0xFF, G: 0xD0, B: 0x40, A: 0xFF}, 0.9)
	}
	for _, f := range frames {
		paste(img, dot, int(f.Tip.X)-1, int(f.Tip.Y)-1)
	}
	caption(img, cw, title, image.Rect(0, panelH-30, W, panelH-6), 1.1)
	caption(img, cw, "Every 8 ms frame at 200 %: time, how round (0 the arrow, 1 the dot) and how far into the needle", image.Rect(0, panelH+10, W, panelH+40), 1.1)
	for i, f := range frames {
		x, y := 8+(i%perRow)*(cardW+2), panelH+48+(i/perRow)*(cardH+6)
		cardImg := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
		fillRect(cardImg, cardImg.Rect, sheetLight)
		c := fpoint{X: cardW * 0.55, Y: cardH * 0.36}
		g := f
		shift := func(p fpoint) fpoint { return fpoint{X: c.X + 2*(p.X-f.Tip.X), Y: c.Y + 2*(p.Y-f.Tip.Y)} }
		g.Tip, g.RingAt = c, shift(f.RingAt)
		g.NeedleLen, g.NeedleWidth, g.RingRadius = 2*f.NeedleLen, 2*f.NeedleWidth, 2*f.RingRadius
		paintFrame(cardImg, def, cursorLook{Scale: 2}, g)
		draw.Draw(img, image.Rect(x, y, x+cardW, y+cardH), cardImg, image.Point{}, draw.Src)
		fillRect(img, image.Rect(x, y+cardH-30, x+cardW, y+cardH), sheetDark)
		caption(img, cw, fmt.Sprintf("%d ms", (time.Duration(i)*cursorFrameInterval).Milliseconds()), image.Rect(x, y+cardH-30, x+cardW, y+cardH-15), 0.8)
		caption(img, cw, fmt.Sprintf("round %.2f  needle %.2f", f.Round, f.Needle), image.Rect(x, y+cardH-16, x+cardW, y+cardH-1), 0.8)
	}
	writePNG(t, path, img)
}

// TestAgentCursorMorphStrip renders a long flight and the click at its
// end frame by frame into <dir>/cursor-morph-strip.png.
func TestAgentCursorMorphStrip(t *testing.T) {
	dir := sheetDir(t)
	m := cursorModel{idle: time.Hour}
	start := Rect{Left: 200, Top: 120, Right: 240, Bottom: 140}
	target := Rect{Left: 1380, Top: 380, Right: 1460, Bottom: 412}
	m.startClick(t0.Add(-time.Second), start, 1, true)
	m.appear = t0.Add(-time.Hour)
	m.startGlide(t0, start, target, 1, false, GlideFull)
	click := m.path.arrive
	end := m.path.dur + cursorLandHold + cursorRegrow + 40*time.Millisecond
	var frames []cursorFrame
	for el := time.Duration(0); el <= end; el += cursorFrameInterval {
		if el >= click && el-cursorFrameInterval < click {
			m.startClick(t0.Add(el), target, 1, false)
		}
		frames = append(frames, m.advance(t0.Add(el)))
	}
	renderStrip(t, filepath.Join(dir, "cursor-morph-strip.png"),
		fmt.Sprintf("A %.0f px hop at 100 %%: the arrow, the needle, the dot; it lands at %d ms and clicks, the arrow springs back", m.path.from.dist(m.path.to), click.Milliseconds()),
		frames, target)
}

// TestAgentCursorDragStrip renders a drag frame by frame into
// <dir>/cursor-drag-strip.png.
func TestAgentCursorDragStrip(t *testing.T) {
	dir := sheetDir(t)
	m := cursorModel{idle: time.Hour}
	from := Rect{Left: 160, Top: 380, Right: 200, Bottom: 400}
	to := Rect{Left: 1300, Top: 160, Right: 1340, Bottom: 180}
	m.startClick(t0.Add(-time.Second), from, 1, true)
	m.appear = t0.Add(-time.Hour)
	m.startDrag(t0, to, 1, false)
	var frames []cursorFrame
	for el := time.Duration(0); el <= m.path.dur+cursorLandHold+cursorRegrow+40*time.Millisecond; el += cursorFrameInterval {
		frames = append(frames, m.advance(t0.Add(el)))
	}
	renderStrip(t, filepath.Join(dir, "cursor-drag-strip.png"),
		fmt.Sprintf("A %.0f px drag at 100 %%: the dot the whole way, a needle at speed, the arrow again after the drop (%d ms)", m.path.from.dist(m.path.to), m.path.dur.Milliseconds()),
		frames, to)
}

func writePNG(t *testing.T, path string, img image.Image) {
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

// renderCalculatorGIF re-records the README's Calculator demo with the
// cursor: the original GIF's frames give the Calculator (the old cursor
// removed by a per-pixel median of three frames where it stood in
// different places) and its display after each click; the model drives
// the cursor exactly as the helper's Travel and Click do.
func renderCalculatorGIF(t *testing.T, src, dst string) {
	f, err := os.Open(src)
	if err != nil {
		t.Fatalf("the original Calculator GIF: %v", err)
	}
	g, err := gif.DecodeAll(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	W, H := g.Config.Width, g.Config.Height
	frames := make([]*image.RGBA, len(g.Image))
	acc := image.NewRGBA(image.Rect(0, 0, W, H))
	for i, fr := range g.Image {
		draw.Draw(acc, fr.Bounds(), fr, fr.Bounds().Min, draw.Over)
		frames[i] = image.NewRGBA(acc.Rect)
		copy(frames[i].Pix, acc.Pix)
	}
	const displayBottom = 185
	buttons := image.NewRGBA(acc.Rect)
	for i := 0; i < len(buttons.Pix); i += 4 {
		for c := range 3 {
			v := []uint8{frames[4].Pix[i+c], frames[12].Pix[i+c], frames[40].Pix[i+c]}
			sort.Slice(v, func(a, b int) bool { return v[a] < v[b] })
			buttons.Pix[i+c] = v[1]
		}
		buttons.Pix[i+3] = 0xFF
	}
	backdrop := func(state int) *image.RGBA {
		b := image.NewRGBA(acc.Rect)
		copy(b.Pix, buttons.Pix)
		draw.Draw(b, image.Rect(0, 0, W, displayBottom), frames[state], image.Point{}, draw.Src)
		return b
	}
	states := []*image.RGBA{backdrop(4), backdrop(12), backdrop(20), backdrop(24), backdrop(32)}

	keys := []Rect{
		{Left: 5, Top: 321, Right: 81, Bottom: 371},
		{Left: 242, Top: 426, Right: 318, Bottom: 476},
		{Left: 84, Top: 426, Right: 160, Bottom: 476},
		{Left: 241, Top: 479, Right: 318, Bottom: 530},
	}
	w := sheetWin(t, cursorAccent)
	window := Rect{Right: int32(W), Bottom: int32(H)}
	const step = 30 * time.Millisecond
	var (
		m     cursorModel
		out   []*image.RGBA
		state = 0
		now   = t0
	)
	shoot := func(d time.Duration) {
		for end := now.Add(d); now.Before(end); now = now.Add(step) {
			img := image.NewRGBA(acc.Rect)
			copy(img.Pix, states[state].Pix)
			paintFrame(img, w, cursorLook{Scale: 1}, m.advance(now))
			out = append(out, img)
		}
	}
	shoot(400 * time.Millisecond)
	for i, k := range keys {
		m.startGlide(now, window, k, 1, false, GlideFull)
		shoot(m.path.arrive)
		m.startClick(now, k, 1, false)
		state = i + 1
		shoot(450 * time.Millisecond)
	}
	shoot(1800 * time.Millisecond)
	writeGIF(t, dst, out, step)
}

// writeGIF encodes frames with one popularity palette and, after the
// first frame, only the rectangle that changed.
func writeGIF(t *testing.T, path string, frames []*image.RGBA, step time.Duration) {
	t.Helper()
	counts := map[[3]uint8]int{}
	for _, fr := range frames {
		for i := 0; i < len(fr.Pix); i += 4 {
			counts[[3]uint8{fr.Pix[i] &^ 7, fr.Pix[i+1] &^ 7, fr.Pix[i+2] &^ 7}]++
		}
	}
	type kc struct {
		k [3]uint8
		n int
	}
	var all []kc
	for k, n := range counts {
		all = append(all, kc{k, n})
	}
	sort.Slice(all, func(a, b int) bool { return all[a].n > all[b].n })
	var pal color.Palette
	for _, e := range all {
		if len(pal) == 256 {
			break
		}
		pal = append(pal, color.RGBA{R: e.k[0] | 4, G: e.k[1] | 4, B: e.k[2] | 4, A: 0xFF})
	}
	anim := &gif.GIF{}
	var prev *image.RGBA
	for _, fr := range frames {
		r := fr.Rect
		if prev != nil {
			r = image.Rectangle{}
			for y := 0; y < fr.Rect.Dy(); y++ {
				for x := 0; x < fr.Rect.Dx(); x++ {
					o := fr.PixOffset(x, y)
					if fr.Pix[o] != prev.Pix[o] || fr.Pix[o+1] != prev.Pix[o+1] || fr.Pix[o+2] != prev.Pix[o+2] {
						r = r.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			if r.Empty() {
				r = image.Rect(0, 0, 1, 1)
			}
		}
		p := image.NewPaletted(r, pal)
		draw.Draw(p, r, fr, r.Min, draw.Src)
		anim.Image = append(anim.Image, p)
		anim.Delay = append(anim.Delay, int(step/(10*time.Millisecond)))
		anim.Disposal = append(anim.Disposal, gif.DisposalNone)
		prev = fr
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := gif.EncodeAll(f, anim); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%d frames)", path, len(frames))
}

// BenchmarkCursorFrame measures the UI thread's drawing per frame (no
// UpdateLayeredWindow): a landing arrow (sprites kept), a new tag, a
// landing's frames with no sprite kept, and the effects window.
func BenchmarkCursorFrame(b *testing.B) {
	t := &testing.T{}
	w := sheetWin(t, cursorAccent)
	look := w.lookAt(fpoint{X: 500, Y: 400}, "claude", Rect{Right: 1920, Bottom: 1080}, 1)
	w.frame(look, 1, 0)
	b.Run("landing", func(b *testing.B) {
		for i := range b.N {
			w.composeArrow(spriteFor(0.45+0.65*float64(i%100)/100, 0))
		}
	})
	b.Run("new tag", func(b *testing.B) {
		for range b.N {
			w.renderArrow(look)
			w.composeArrow(spriteKey{})
		}
	})
	b.Run("landing, no sprite kept", func(b *testing.B) {
		var keys []spriteKey
		m := cursorModel{idle: time.Hour}
		m.startClick(t0.Add(-time.Second), Rect{Left: 100, Top: 900, Right: 100, Bottom: 900}, 1, true)
		m.startClick(t0, Rect{}, 1, false)
		for el := time.Duration(0); el <= cursorLandHold+cursorRegrow; el += cursorFrameInterval {
			f := m.advance(t0.Add(el))
			keys = append(keys, spriteFor(f.Size, f.Round))
		}
		b.ResetTimer()
		for i := range b.N {
			if i%len(keys) == 0 {
				clear(w.sprites)
			}
			w.composeArrow(keys[i%len(keys)])
		}
	})
	b.Run("ring", func(b *testing.B) {
		s := &surface{w: 80, h: 80, pix: make([]uint32, 80*80)}
		for i := range b.N {
			s.drawRing(fpoint{X: 40, Y: 40}, cursorRingFrom+float64(i%20), cursorRingWidth, 0.5, cursorAccent)
		}
	})
	b.Run("needle", func(b *testing.B) {
		s := &surface{w: 140, h: 60, pix: make([]uint32, 140*60)}
		f := cursorFrame{Opacity: 1, Size: 0.8, Round: 0.5, Needle: 1, NeedleLen: 100, NeedleWidth: 7.6, Heading: fpoint{X: 1}}
		for range b.N {
			s.drawFlight(f, fpoint{X: 120, Y: 30}, 1, Rect{Right: 140, Bottom: 60})
		}
	})
}
