package win

// The presence overlay's and the Agent Cursor's look, rendered offline with
// the overlay's own drawing code into PNG files, with no window created.
// Opt-in, never part of the default run:
//
//	WINUSE_OVERLAY_SHEET=<dir> go test ./internal/win/ -run TestPresenceSheet -v -count=1
//
// It writes <dir>/presence-desktop.png (a 1920×1080 desktop with the glow
// and the pill, at the glow's breath low and high), <dir>/presence-pills.png
// (pills at 100–200 %, one Agent, several, a long name, a light accent,
// a narrow screen, mid-sheen) and <dir>/cursor-halo.png (the arrow with its halo and tag
// on light and dark content, resting and pressed).

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestPresenceSheet(t *testing.T) {
	dir := os.Getenv("WINUSE_OVERLAY_SHEET")
	if dir == "" {
		t.Skip("presence sheet: set WINUSE_OVERLAY_SHEET=<dir> to render the presence overlay to PNG")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	text := newPillText()
	if text == nil {
		t.Fatal("no memory DC for the pill's text")
	}
	defer text.close()
	savePNG(t, filepath.Join(dir, "presence-desktop.png"), presenceDesktop(t, text))
	savePNG(t, filepath.Join(dir, "presence-pills.png"), presencePills(t, text))
	savePNG(t, filepath.Join(dir, "cursor-halo.png"), cursorHalo(t))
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

// fakeDesktop paints a wallpaper and two app windows, light and dark.
func fakeDesktop(img *image.RGBA, r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		f := float64(y-r.Min.Y) / float64(r.Dy())
		c := color.RGBA{R: uint8(40 + 30*f), G: uint8(70 + 40*f), B: uint8(110 + 50*f), A: 255}
		fillRect(img, image.Rect(r.Min.X, y, r.Max.X, y+1), c)
	}
	w, h := r.Dx(), r.Dy()
	fillRect(img, image.Rect(r.Min.X+w/12, r.Min.Y+h/7, r.Min.X+w/2, r.Min.Y+h*5/6), sheetLight)
	fillRect(img, image.Rect(r.Min.X+w/12, r.Min.Y+h/7, r.Min.X+w/2, r.Min.Y+h/7+32), color.RGBA{R: 0xE4, G: 0xE6, B: 0xEA, A: 255})
	fillRect(img, image.Rect(r.Min.X+w*11/20, r.Min.Y+h/5, r.Min.X+w*11/12, r.Min.Y+h*4/5), sheetApp)
	fillRect(img, image.Rect(r.Min.X, r.Max.Y-48*h/1080, r.Max.X, r.Max.Y), color.RGBA{R: 0x1F, G: 0x22, B: 0x28, A: 255})
}

// dimmed is s at opacity op.
func dimmed(s surface, op float64) *surface {
	out := &surface{w: s.w, h: s.h, pix: make([]uint32, len(s.pix))}
	for i, p := range s.pix {
		out.pix[i] = dimPixel(p, op)
	}
	return out
}

// pillWithSheen is the pill's pixels with the sheen at fraction f of its
// sweep, clipped to the body as the composition clip does.
func pillWithSheen(art pillArt, scale, f float64) *surface {
	out := &surface{w: art.s.w, h: art.s.h, pix: append([]uint32(nil), art.s.pix...)}
	sheen := sheenArt(scale, art.body.Height())
	x0 := float64(art.body.Left-int32(sheen.w)) + f*float64(art.body.Width()+int32(sheen.w))
	rad := pillCorner * scale
	b := art.body
	for j := range sheen.h {
		for i := range sheen.w {
			x, y := int(math.Round(x0))+i, int(b.Top)+j
			if x < 0 || x >= out.w || roundRectSD(float64(b.Left), float64(b.Top), float64(b.Right), float64(b.Bottom), rad, float64(x)+0.5, float64(y)+0.5) > 0 {
				continue
			}
			out.pix[y*out.w+x] = over(out.pix[y*out.w+x], sheen.pix[j*sheen.w+i])
		}
	}
	return out
}

func presenceDesktop(t *testing.T, text *pillText) image.Image {
	const W, H = 1920, 1080
	img := image.NewRGBA(image.Rect(0, 0, W, 2*H+40))
	fillRect(img, img.Rect, sheetBg)
	parts, accent := presenceLook(defaultPresence, []presenceAgent{{label: "", accent: cursorAccent}})
	for i, breath := range []float64{glowBreathLow, glowBreathHigh} {
		top := i * (H + 40)
		fakeDesktop(img, image.Rect(0, top, W, top+H))
		for _, st := range glowStrips(W, H, 1, accent) {
			paste(img, dimmed(st.s, breath), int(st.x), top+int(st.y))
		}
		art := renderPill(text, parts, 1, accent, int32(W*pillMaxWidth))
		x := (W - art.s.w) / 2
		y := top + int(scaled(pillTop, 1)-art.body.Top)
		paste(img, &art.s, x, y)
	}
	return img
}

func presencePills(t *testing.T, text *pillText) image.Image {
	violet, yellow := CursorPalette[0], CursorPalette[7]
	rows := []struct {
		live  []presenceAgent
		sheen float64
		maxW  float64 // logical pixels; 0: the cell's width
	}{
		{[]presenceAgent{{label: "", accent: cursorAccent}}, -1, 0},
		{[]presenceAgent{{label: "claude", accent: violet}}, -1, 0},
		{[]presenceAgent{{label: "claude", accent: violet}}, 0.45, 0},
		{[]presenceAgent{{label: "claude", accent: violet}, {label: "reviewer", accent: CursorPalette[2]}}, -1, 0},
		{[]presenceAgent{{label: "a", accent: violet}, {label: "b", accent: yellow}, {label: "c", accent: cursorAccent}, {label: "d", accent: cursorAccent}}, -1, 0},
		{[]presenceAgent{{label: "an-agent-with-a-very-long-name-indeed-that-goes-on", accent: yellow}}, -1, 0},
		{[]presenceAgent{{label: "claude", accent: violet}, {label: "reviewer", accent: yellow}}, -1, 300},
	}
	scales := []float64{1, 1.5, 2}
	const colW, rowH = 1100, 130
	img := image.NewRGBA(image.Rect(0, 0, colW*len(scales), rowH*len(rows)*2))
	for ri, row := range rows {
		parts, accent := presenceLook(defaultPresence, row.live)
		for si, scale := range scales {
			for bi, bg := range []color.RGBA{sheetLight, sheetDark} {
				r := image.Rect(si*colW, (2*ri+bi)*rowH, (si+1)*colW, (2*ri+bi+1)*rowH)
				fillRect(img, r, bg)
				maxW := int32(colW - 40)
				if row.maxW > 0 {
					maxW = int32(row.maxW * scale)
				}
				art := renderPill(text, parts, scale, accent, maxW)
				s := &art.s
				if row.sheen >= 0 {
					s = pillWithSheen(art, scale, row.sheen)
				}
				paste(img, s, r.Min.X+(colW-s.w)/2, r.Min.Y+(rowH-s.h)/2)
			}
		}
	}
	return img
}

func cursorHalo(t *testing.T) image.Image {
	scales := []float64{1, 1.5, 2}
	const cell = 220
	img := image.NewRGBA(image.Rect(0, 0, cell*len(scales)*2, cell*2))
	accents := []color.RGBA{cursorAccent, CursorPalette[0]}
	names := []string{"", "claude"}
	for si, scale := range scales {
		for ai := range accents {
			cw := sheetWin(t, accents[ai])
			for bi, bg := range []color.RGBA{sheetLight, sheetDark} {
				r := image.Rect((2*si+ai)*cell, bi*cell, (2*si+ai+1)*cell, (bi+1)*cell)
				fillRect(img, r, bg)
				tip := fpoint{X: float64(r.Min.X) + 50, Y: float64(r.Min.Y) + 50}
				look := cw.lookAt(tip, names[ai], Rect{Right: 4000, Bottom: 4000}, scale)
				s, at := cw.frame(look, 0, 1)
				pasteCursor(img, s, at, tip)
				pressed := fpoint{X: tip.X + 60, Y: tip.Y + 100}
				s, at = cw.frame(look, 0, 0.93)
				pasteCursor(img, s, at, pressed)
			}
		}
	}
	return img
}
