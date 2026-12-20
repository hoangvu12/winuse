package uia

import (
	"errors"
	"testing"
)

func TestChanged(t *testing.T) {
	box := rect{100, 200, 180, 230}
	root := rect{0, 0, 800, 600}
	mark := func(rid string, pid int32, b rect) elementMark { return elementMark{runtimeID: rid, pid: pid, box: b} }
	shift := func(r rect, dx, dy int32) rect { return rect{r.Left + dx, r.Top + dy, r.Right + dx, r.Bottom + dy} }
	tests := []struct {
		name      string
		was, now  elementMark
		rootNow   rect
		boundsToo bool
		changed   bool
	}{
		{"same", mark("42.1", 7, box), mark("42.1", 7, box), root, true, false},
		{"other runtime ID", mark("42.1", 7, box), mark("42.2", 7, box), root, true, true},
		{"other process", mark("42.1", 7, box), mark("42.1", 8, box), root, true, true},
		{"a few pixels off", mark("42.1", 7, box), mark("42.1", 7, shift(box, 5, -4)), root, true, false},
		{"moved away", mark("42.1", 7, box), mark("42.1", 7, shift(box, 0, 60)), root, true, true},
		{"resized", mark("42.1", 7, box), mark("42.1", 7, rect{100, 200, 400, 230}), root, true, true},
		{"window moved with it", mark("42.1", 7, box), mark("42.1", 7, shift(box, 300, 120)), shift(root, 300, 120), true, false},
		{"moved after an Action", mark("42.1", 7, box), mark("42.1", 7, shift(box, 0, 60)), root, false, false},
		{"no bounds now", mark("42.1", 7, box), mark("42.1", 7, rect{}), root, true, false},
		{"other runtime ID after an Action", mark("42.1", 7, box), mark("42.9", 7, box), root, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := changed(tt.was, tt.now, root, tt.rootNow, tt.boundsToo)
			if (got != "") != tt.changed {
				t.Fatalf("changed() = %q, want changed=%v", got, tt.changed)
			}
		})
	}
}

func TestElementChangedErrorIsStale(t *testing.T) {
	err := error(&ElementChangedError{Index: 7, What: "it moved or resized"})
	if !errors.Is(err, ErrStale) {
		t.Fatal("an ElementChangedError must match ErrStale, so every Action reports nothing sent")
	}
	if got, want := err.Error(), "element 7 changed since the last read (it moved or resized)"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}
