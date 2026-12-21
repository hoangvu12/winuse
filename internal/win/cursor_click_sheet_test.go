package win

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func clickFrames(scale float64, presses int, span time.Duration) []cursorFrame {
	m := cursorModel{idle: time.Hour}
	m.startClick(t0.Add(-time.Second), Rect{}, scale, true)
	m.appear = t0.Add(-time.Hour)
	for range presses {
		m.startClick(t0, Rect{}, scale, false)
	}
	var frames []cursorFrame
	for el := time.Duration(0); el <= span; el += cursorFrameInterval {
		frames = append(frames, m.advance(t0.Add(el)))
	}
	return frames
}

func paintClickAt(img *image.RGBA, w *cursorWin, look cursorLook, f cursorFrame, at fpoint) {
	f.Tip, f.RingAt = at, at
	paintFrame(img, w, look, f)
}

var farWork = Rect{Left: -1 << 20, Top: -1 << 20, Right: 1 << 20, Bottom: 1 << 20}

func clickStrip(t *testing.T, path string, bg color.RGBA, name string, presses int) {
	const perRow, cardH, foot = 16, 150, 16
	cardW := 150
	if name != "" {
		cardW = 250
	}
	frames := clickFrames(2, presses, 504*time.Millisecond)
	rows := (len(frames) + perRow - 1) / perRow
	img := image.NewRGBA(image.Rect(0, 0, perRow*(cardW+2), rows*(cardH+foot+4)))
	fillRect(img, img.Rect, sheetBg)
	cw := sheetWin(t, cursorAccent)
	w := sheetWin(t, CursorPalette[1])
	look := w.lookAt(fpoint{}, name, farWork, 2)
	for i, f := range frames {
		x, y := (i%perRow)*(cardW+2), (i/perRow)*(cardH+foot+4)
		card := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
		fillRect(card, card.Rect, bg)
		paintClickAt(card, w, look, f, fpoint{X: 70, Y: 64})
		paste(img, rgbaSurface(card), x, y)
		caption(img, cw, fmt.Sprintf("%d ms", (time.Duration(i)*cursorFrameInterval).Milliseconds()), image.Rect(x, y+cardH, x+cardW, y+cardH+foot), 0.9)
	}
	writePNG(t, path, img)
}

func rgbaSurface(img *image.RGBA) *surface {
	s := newSurface(int32(img.Rect.Dx()), int32(img.Rect.Dy()))
	for i := range s.pix {
		s.pix[i] = 0xFF<<24 | uint32(img.Pix[4*i])<<16 | uint32(img.Pix[4*i+1])<<8 | uint32(img.Pix[4*i+2])
	}
	return &s
}

type mockButton struct {
	name                string
	bg, face, edge, ink color.RGBA
	label               string
}

var mockButtons = []mockButton{
	{"a dark app's accent button", color.RGBA{R: 0x20, G: 0x20, B: 0x20, A: 0xFF}, color.RGBA{R: 0xB4, G: 0xA7, B: 0xE8, A: 0xFF}, color.RGBA{R: 0xB4, G: 0xA7, B: 0xE8, A: 0xFF}, color.RGBA{R: 0x1B, G: 0x1B, B: 0x1B, A: 0xFF}, "="},
	{"a white button", color.RGBA{R: 0xF3, G: 0xF3, B: 0xF3, A: 0xFF}, color.RGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}, color.RGBA{R: 0xD0, G: 0xD0, B: 0xD0, A: 0xFF}, color.RGBA{R: 0x1B, G: 0x1B, B: 0x1B, A: 0xFF}, "Save"},
}

func drawMockButton(card *image.RGBA, cw *cursorWin, b mockButton, scale, glow float64, accent color.RGBA) (centre fpoint) {
	fillRect(card, card.Rect, b.bg)
	w, h := 84*scale, 44*scale
	cx, cy := float64(card.Rect.Dx())/2, float64(card.Rect.Dy())/2
	l, tp, r, bt := cx-w/2, cy-h/2, cx+w/2, cy+h/2
	s := newSurface(int32(card.Rect.Dx()), int32(card.Rect.Dy()))
	sd := func(x, y float64) float64 { return roundRectSD(l, tp, r, bt, 5*scale, x, y) }
	if glow > 0 {
		s.fillSoft(s.bounds(), accent, glow, func(x, y float64) float64 { return shadowStrength(sd(x, y)-2*scale, 7*scale) })
	}
	s.fillSDF(s.bounds(), b.edge, 1, func(x, y float64) float64 { return sd(x, y) - scale })
	s.fillSDF(s.bounds(), b.face, 1, sd)
	if glow > 0 {
		s.fillSDF(s.bounds(), accent, glow*0.3, sd)
	}
	paste(card, &s, 0, 0)
	captionIn(card, cw, b.label, image.Rect(int(l), int(tp), int(r), int(bt)), 1.3*scale, b.ink)
	return fpoint{X: cx, Y: cy}
}

func clickOnButtons(t *testing.T, path string, scale float64, glowing bool) {
	times := []int{0, 16, 32, 56, 88, 128, 184, 256, 344}
	agents := []color.RGBA{CursorPalette[1], cursorAccent, CursorPalette[7]}
	cardW, cardH, foot := int(150*scale), int(104*scale), 16
	img := image.NewRGBA(image.Rect(0, 0, len(times)*(cardW+2), len(mockButtons)*len(agents)*(cardH+foot+4)))
	fillRect(img, img.Rect, sheetBg)
	cw := sheetWin(t, cursorAccent)
	frames := clickFrames(scale, 1, cursorRingSpan)
	y := 0
	for _, b := range mockButtons {
		for _, accent := range agents {
			w := sheetWin(t, accent)
			for i, ms := range times {
				at := time.Duration(ms) * time.Millisecond
				x := i * (cardW + 2)
				card := image.NewRGBA(image.Rect(0, 0, cardW, cardH))
				glow := 0.0
				if glowing {
					glow = 0.7 * math.Pow(1-clamp01(at.Seconds()/0.3), 2)
				}
				centre := drawMockButton(card, cw, b, scale, glow, accent)
				paintClickAt(card, w, cursorLook{Scale: scale}, frames[at/cursorFrameInterval], centre)
				paste(img, rgbaSurface(card), x, y)
				caption(img, cw, fmt.Sprintf("%s, %d ms", b.name, at.Milliseconds()), image.Rect(x, y+cardH, x+cardW, y+cardH+foot), 0.8)
			}
			y += cardH + foot + 4
		}
	}
	writePNG(t, path, img)
}

func TestAgentCursorClickSheets(t *testing.T) {
	dir := sheetDir(t)
	for _, v := range []struct {
		file    string
		bg      color.RGBA
		name    string
		presses int
	}{
		{"click-strip-light-one-agent.png", sheetLight, "", 1},
		{"click-strip-dark-one-agent.png", sheetDark, "", 1},
		{"click-strip-light-two-agents.png", sheetLight, "claude", 1},
		{"click-strip-dark-two-agents.png", sheetDark, "claude", 1},
		{"double-click-strip-light.png", sheetLight, "", 2},
	} {
		clickStrip(t, filepath.Join(dir, v.file), v.bg, v.name, v.presses)
	}
	clickOnButtons(t, filepath.Join(dir, "click-on-buttons-100.png"), 1, false)
	clickOnButtons(t, filepath.Join(dir, "click-on-buttons-200.png"), 2, false)
	clickOnButtons(t, filepath.Join(dir, "mock-target-glow-200.png"), 2, true)
}
