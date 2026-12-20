package win

import (
	"testing"
)

func TestPresenceSceneCallsReachDirectComposition(t *testing.T) {
	d3d, ctx, err := d3d11Device(d3dDriverWARP)
	if err != nil {
		t.Skipf("no Direct3D 11 WARP device: %v", err)
	}
	defer comRelease(d3d)
	defer comRelease(ctx)
	dxgi, err := comQuery(d3d, &iidIDXGIDevice)
	if err != nil {
		t.Fatal(err)
	}
	dev, err := dcompDevice(dxgi)
	comRelease(dxgi)
	if err != nil {
		t.Skipf("no DirectComposition device: %v", err)
	}
	defer comRelease(dev)
	if !dcDeviceValid(dev) {
		t.Fatal("a new device reports itself invalid")
	}
	text := newLabelText()
	if text == nil {
		t.Skip("no memory DC for the label's text")
	}
	defer text.close()
	s := &presenceScene{d3d: d3d, ctx: ctx, dev: dev}
	defer func() {
		s.dropSurfaces()
		for i := len(s.owned) - 1; i >= 0; i-- {
			comRelease(s.owned[i])
		}
	}()
	if err := s.build(); err != nil {
		t.Fatalf("build: %v", err)
	}
	parts := presenceLook(defaultPresence, []presenceAgent{{label: "a", color: CursorPalette[0]}, {label: "b", color: CursorPalette[1]}})
	if err := s.setCluster(renderCluster(text, parts, 1.5, labelLight, 900), 100, 20); err != nil {
		t.Fatalf("setCluster: %v", err)
	}
	for name, step := range map[string]func() error{
		"enter":    func() error { return s.enter(0, false, 1.5) },
		"re-enter": func() error { return s.enter(0.4, false, 1.5) },
		"reduced":  func() error { return s.enter(0, true, 1.5) },
		"popLabel": s.popLabel,
		"energize": func() error { return s.energize(0.3) },
		"leave":    func() error { return s.leave(0.6) },
		"commit":   s.commit,
	} {
		if err := step(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	for _, c := range []struct {
		name string
		o    comRef
		slot uintptr
	}{
		{"visual OffsetY", s.cluster, animSlotVisualOffsetY},
		{"effect group Opacity", s.rootFx, animSlotGroupOpacity},
		{"scale ScaleX", s.orb.scale, animSlotScaleX},
		{"scale ScaleY", s.orb.scale, animSlotScaleY},
		{"scale CenterX", s.label.scale, animSlotScaleCentreX},
		{"scale CenterY", s.label.scale, animSlotScaleCentreY},
		{"rotate Angle", s.orb.turn, animSlotRotateAngle},
		{"rotate CenterX", s.orb.turn, animSlotRotateCentreX},
		{"rotate CenterY", s.orb.turn, animSlotRotateCentreY},
	} {
		if err := dcAnimate(c.o, c.slot, nil); err == nil {
			t.Errorf("%s: slot %d took no animation, so it is not the animation overload", c.name, c.slot)
		}
		if err := setFloat(c.o, c.slot, 0); err != nil {
			t.Errorf("%s: slot %d refused the value 0: %v", c.name, c.slot+1, err)
		}
	}
	if err := dcSetTransform(s.label.visual, nil); err != nil {
		t.Errorf("a visual takes no transform object: %v", err)
	}
}
