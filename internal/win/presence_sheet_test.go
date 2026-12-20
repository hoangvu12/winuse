package win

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
	if frame := os.Getenv("WINUSE_OVERLAY_FRAME"); frame != "" {
		savePNG(t, filepath.Join(dir, "pill-compare-after.png"), pillCompare(t, text, frame))
	}
}

// pillCompare crops a 1920x1080 video frame around its pill and sets our
// pill on the same background below it: the wallpaper under the frame's
// pill is blended between the rows just above and below it.
func pillCompare(t *testing.T, text *pillText, path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	crop := image.Rect(580, 25, 1300, 135)
	const zoom = 1.5
	w, h := int(float64(crop.Dx())*zoom), int(float64(crop.Dy())*zoom)
	out := image.NewRGBA(image.Rect(0, 0, w, 2*h))
	clean := image.NewRGBA(src.Bounds())
	const top, bottom = 37, 112
	for y := 0; y < 1080; y++ {
		for x := 0; x < 1920; x++ {
			if x < 760 || x >= 1130 || y <= top || y >= bottom {
				clean.Set(x, y, src.At(x, y))
				continue
			}
			f := float64(y-top) / float64(bottom-top)
			a := color.RGBAModel.Convert(src.At(x, top)).(color.RGBA)
			b := color.RGBAModel.Convert(src.At(x, bottom)).(color.RGBA)
			l := func(p, q uint8) uint8 { return uint8(float64(p) + (float64(q)-float64(p))*f) }
			clean.SetRGBA(x, y, color.RGBA{R: l(a.R, b.R), G: l(a.G, b.G), B: l(a.B, b.B), A: 255})
		}
	}
	art := renderPill(text, presenceLook(defaultPresence, []presenceAgent{{label: "claude"}}), 1, defaultPresence.accent, 1920*pillMaxWidth)
	shone := withShimmer(art, 1, -1)
	px := (1920 - shone.w) / 2
	py := int(scaled(pillTop, 1) - art.body.Top)
	for y := range shone.h {
		for x := range shone.w {
			p := shone.pix[y*shone.w+x]
			if p == 0 {
				continue
			}
			d := clean.RGBAAt(px+x, py+y)
			a := float64(p>>24) / 255
			mix := func(s uint32, b uint8) uint8 { return uint8(math.Min(255, float64(s)+float64(b)*(1-a))) }
			clean.SetRGBA(px+x, py+y, color.RGBA{R: mix(p>>16&0xFF, d.R), G: mix(p>>8&0xFF, d.G), B: mix(p&0xFF, d.B), A: 255})
		}
	}
	for row, img := range []image.Image{src, clean} {
		for y := range h {
			for x := range w {
				out.Set(x, row*h+y, img.At(crop.Min.X+int(float64(x)/zoom), crop.Min.Y+int(float64(y)/zoom)))
			}
		}
	}
	return out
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

func dimmed(s surface, op float64) *surface {
	out := &surface{w: s.w, h: s.h, pix: make([]uint32, len(s.pix))}
	for i, p := range s.pix {
		out.pix[i] = dimPixel(p, op)
	}
	return out
}

// withShimmer composites the shimmer bands as DirectComposition shows
// them with their centre a fraction f along the sweep; f < 0 shows none.
func withShimmer(art pillArt, scale, f float64) *surface {
	out := &surface{w: art.s.w, h: art.s.h, pix: append([]uint32(nil), art.s.pix...)}
	if f < 0 {
		return out
	}
	w := shimmerWidth * scale
	from, to := float64(art.text.Left)-w, float64(art.text.Right)+w
	c := from + (to-from)*f
	for _, band := range shimmerBands {
		half := w * band / 2
		for y := int(art.text.Top); y < int(art.text.Bottom); y++ {
			for x := max(int(c-half), 0); x < min(int(c+half), out.w); x++ {
				out.pix[y*out.w+x] = over(out.pix[y*out.w+x], art.shine.pix[y*out.w+x])
			}
		}
	}
	return out
}

func presenceDesktop(t *testing.T, text *pillText) image.Image {
	const W, H = 1920, 1080
	img := image.NewRGBA(image.Rect(0, 0, W, 2*H+40))
	fillRect(img, img.Rect, sheetBg)
	parts, accent := presenceLook(defaultPresence, []presenceAgent{{label: ""}}), defaultPresence.accent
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
	rows := []struct {
		live  []presenceAgent
		sheen float64
		maxW  float64
	}{
		{[]presenceAgent{{label: ""}}, -1, 0},
		{[]presenceAgent{{label: "claude"}}, -1, 0},
		{[]presenceAgent{{label: "claude"}}, 0.45, 0},
		{[]presenceAgent{{label: "claude"}, {label: "reviewer"}}, -1, 0},
		{[]presenceAgent{{label: "a"}, {label: "b"}, {label: "c"}, {label: "d"}}, -1, 0},
		{[]presenceAgent{{label: "an-agent-with-a-very-long-name-indeed-that-goes-on"}}, -1, 0},
		{[]presenceAgent{{label: "claude"}, {label: "reviewer"}}, -1, 300},
	}
	scales := []float64{1, 1.5, 2}
	const colW, rowH = 1100, 130
	img := image.NewRGBA(image.Rect(0, 0, colW*len(scales), rowH*len(rows)*2))
	for ri, row := range rows {
		parts, accent := presenceLook(defaultPresence, row.live), defaultPresence.accent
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
					s = withShimmer(art, scale, row.sheen)
				}
				paste(img, s, r.Min.X+(colW-s.w)/2, r.Min.Y+(rowH-s.h)/2)
			}
		}
	}
	return img
}

func cursorHalo(t *testing.T) image.Image {
	scales := []float64{1, 1.5, 2}
	const cell = 280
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
				s, at := cw.frame(look, 0, 1, 0)
				pasteCursor(img, s, at, tip)
				s, at = cw.frame(look, 0, 0.93, 0)
				pasteCursor(img, s, at, fpoint{X: tip.X + 60, Y: tip.Y + 100})
				s, at = cw.frame(look, 0, 1, 1)
				pasteCursor(img, s, at, fpoint{X: tip.X + 160, Y: tip.Y + 60})
			}
		}
	}
	return img
}
