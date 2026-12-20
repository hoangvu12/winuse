package shot

import (
	"image"
	"image/color"
	"testing"

	"github.com/hoangvu12/winuse/internal/agent"
)

func filled(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func paint(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

func TestRedrawn(t *testing.T) {
	white := color.RGBA{240, 240, 240, 255}
	base := filled(800, 600, white)
	was := Fingerprint(base)

	if Redrawn(was, Fingerprint(filled(800, 600, white))) {
		t.Error("the same content must not count as redrawn")
	}

	hover := filled(800, 600, white)
	paint(hover, image.Rect(100, 100, 130, 130), color.RGBA{200, 220, 255, 255})
	if Redrawn(was, Fingerprint(hover)) {
		t.Error("a small hover highlight must not count as redrawn")
	}

	dialog := filled(800, 600, white)
	paint(dialog, image.Rect(200, 150, 600, 450), color.RGBA{40, 40, 40, 255})
	if !Redrawn(was, Fingerprint(dialog)) {
		t.Error("a dialog over the middle must count as redrawn")
	}

	if Redrawn(Print{}, Fingerprint(dialog)) {
		t.Error("a screenshot without a fingerprint has nothing to compare")
	}
}

func TestScreenshotIDs(t *testing.T) {
	s := NewStore()
	m := Mapping{Scale: 1, Width: 10, Height: 10, Coverage: image.Rect(0, 0, 10, 10)}
	first := s.Record(agent.DefaultID, 101, m)
	second := s.Record(agent.DefaultID, 202, m)
	if first == "" || first == second {
		t.Fatalf("IDs %q and %q must be set and differ", first, second)
	}
	if a, hwnd, sh, ok := s.ByID(second); !ok || a != agent.DefaultID || hwnd != 202 || sh.ID != second {
		t.Fatalf("ByID(%q) = %q, %d, %+v, %v", second, a, hwnd, sh, ok)
	}
	third := s.Record(agent.DefaultID, 101, m)
	if _, _, _, ok := s.ByID(first); ok {
		t.Errorf("a replaced screenshot %q must no longer be found", first)
	}
	if latest, _ := s.Latest(agent.DefaultID, 101); latest.ID != third {
		t.Errorf("latest of window 101 = %q, want %q", latest.ID, third)
	}
}
