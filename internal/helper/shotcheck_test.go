package helper

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/shot"
)

type clickWithShot struct {
	protocol.ClickArgs
	Shot string `json:"shot"`
}

func shotClick(id string) clickWithShot {
	return clickWithShot{ClickArgs: protocol.ClickArgs{Window: "101", Point: &protocol.Point{X: 400, Y: 235}, Headed: true}, Shot: id}
}

func takeShot(t *testing.T, s *shotSpy, cmds map[string]Command) string {
	t.Helper()
	out, cmdErr := runJSON(t, cmds, "get-window-state", windowRef{Window: "101", Screenshot: true})
	if cmdErr != nil {
		t.Fatalf("screenshot: %v", cmdErr.Error())
	}
	i := strings.LastIndex(out, ", shot ")
	j := strings.LastIndex(out, ")")
	if i < 0 || j < i {
		t.Fatalf("no shot ID on the Screenshot line:\n%s", out)
	}
	return out[i+len(", shot ") : j]
}

func TestClickWithShotTranslatesAMovedWindow(t *testing.T) {
	s := newShotSpy(t)
	s.frame = syntheticFrame(800, 470, 100, 200)
	cmds := CommandsWith(s.svc)
	id := takeShot(t, s, cmds)

	s.origin = image.Point{X: 150, Y: 260}
	s.frame = syntheticFrame(800, 470, 150, 260)
	if _, cmdErr := runJSON(t, cmds, "click", shotClick(id)); cmdErr != nil {
		t.Fatalf("click --shot %s on a moved window: %v", id, cmdErr.Error())
	}
	if len(s.clicks) != 1 || s.clicks[0] != [2]int32{550, 495} {
		t.Errorf("clicks = %v, want one at (550, 495), translated with the window", s.clicks)
	}
}

func TestClickWithShotRefusesAStaleScreenshot(t *testing.T) {
	cases := []struct {
		name    string
		id      func(real string) string
		change  func(s *shotSpy)
		wantMsg string
	}{
		{"unknown ID", func(string) string { return "zz" }, func(*shotSpy) {}, "unknown screenshot ID zz"},
		{"resized", func(r string) string { return r }, func(s *shotSpy) { s.frame = syntheticFrame(900, 470, 100, 200) }, "window 101 was resized since screenshot"},
		{"redrawn", func(r string) string { return r }, func(s *shotSpy) {
			f := syntheticFrame(800, 470, 100, 200)
			for y := 100; y < 370; y++ {
				for x := 200; x < 600; x++ {
					f.Image.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
				}
			}
			s.frame = f
		}, "window 101 shows different content since screenshot"},
		{"minimized", func(r string) string { return r }, func(s *shotSpy) { s.minimized = true }, "window 101 is minimized since screenshot"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newShotSpy(t)
			s.frame = syntheticFrame(800, 470, 100, 200)
			cmds := CommandsWith(s.svc)
			id := takeShot(t, s, cmds)
			tc.change(s)
			_, cmdErr := runJSON(t, cmds, "click", shotClick(tc.id(id)))
			if cmdErr == nil || !strings.Contains(cmdErr.Msg, tc.wantMsg) || !strings.HasSuffix(cmdErr.Msg, "nothing was sent") {
				t.Fatalf("error = %v, want %q and nothing sent", cmdErr, tc.wantMsg)
			}
			if len(s.clicks) != 0 {
				t.Errorf("a refused click must send nothing: %v", s.clicks)
			}
		})
	}
}

func TestClickWithAnotherWindowsShot(t *testing.T) {
	s := newShotSpy(t)
	cmds := CommandsWith(s.svc)
	other := s.svc.Shots.Record(AgentOf(t.Context()).ID, 202, shot.Mapping{Scale: 1, Width: 800, Height: 470, Coverage: image.Rect(0, 0, 800, 470)})
	_, cmdErr := runJSON(t, cmds, "click", shotClick(other))
	if cmdErr == nil || !strings.Contains(cmdErr.Msg, "is not this agent's screenshot of window 101") {
		t.Fatalf("error = %v, want the other-window refusal", cmdErr)
	}
}
