package win

import (
	"errors"
	"testing"
)

// TestPresenceSceneCallsReachDirectComposition builds the presence
// overlay's composition objects on a real device, without a window or a
// target, so nothing reaches the screen: a wrong vtable slot or a float
// argument that does not arrive fails a call here.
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
	s := &presenceScene{d3d: d3d, ctx: ctx, dev: dev}
	for _, v := range []*comRef{&s.root, &s.glow, &s.pill, &s.sheenBox, &s.sheen} {
		if *v, err = dcVisual(dev); err != nil {
			t.Fatal(err)
		}
		defer comRelease(*v)
	}
	if err := errors.Join(
		dcAddVisual(s.root, s.glow, true, nil),
		dcAddVisual(s.root, s.pill, true, s.glow),
		dcAddVisual(s.pill, s.sheenBox, true, nil),
		dcAddVisual(s.sheenBox, s.sheen, true, nil),
	); err != nil {
		t.Fatal(err)
	}
	if s.rootFx, err = dcEffectGroup(dev); err != nil {
		t.Fatal(err)
	}
	defer comRelease(s.rootFx)
	if s.glowFx, err = dcEffectGroup(dev); err != nil {
		t.Fatal(err)
	}
	defer comRelease(s.glowFx)
	if s.clip, err = dcRectangleClip(dev); err != nil {
		t.Fatal(err)
	}
	defer comRelease(s.clip)
	if err := errors.Join(dcSetEffect(s.root, s.rootFx), dcSetEffect(s.glow, s.glowFx), dcSetClip(s.sheenBox, s.clip)); err != nil {
		t.Fatal(err)
	}
	if err := s.setGlow(glowStrips(640, 360, 1.5, cursorAccent)); err != nil {
		t.Fatalf("setGlow: %v", err)
	}
	art := pillArt{s: surface{w: 300, h: 60, pix: make([]uint32, 300*60)}, body: Rect{Left: 10, Top: 10, Right: 290, Bottom: 50}}
	if err := s.setPill(art, 100, 20, 1.5); err != nil {
		t.Fatalf("setPill: %v", err)
	}
	if err := s.enter(0, false, 1.5); err != nil {
		t.Fatalf("enter: %v", err)
	}
	if err := s.leave(0.6); err != nil {
		t.Fatalf("leave: %v", err)
	}
	if err := s.commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	s.dropGlow()
	comRelease(s.pillSurf)
	comRelease(s.sheenSurf)

	// Each overload pair: the animation overload refuses no animation, the
	// value overload takes zero. Swapped slots would do the opposite.
	for _, c := range []struct {
		name string
		o    comRef
		slot uintptr
	}{
		{"visual OffsetX", s.sheen, slotVisualOffsetX},
		{"visual OffsetY", s.pill, slotVisualOffsetY},
		{"effect group Opacity", s.rootFx, slotGroupOpacity},
		{"clip Left", s.clip, slotClipLeft},
		{"clip Bottom", s.clip, slotClipBottom},
		{"clip last radius", s.clip, slotClipRadiusLast},
	} {
		if err := dcAnimate(c.o, c.slot, nil); err == nil {
			t.Errorf("%s: slot %d took no animation, so it is not the animation overload", c.name, c.slot)
		}
		if err := setFloat(c.o, c.slot, 0); err != nil {
			t.Errorf("%s: slot %d refused the value 0: %v", c.name, c.slot+1, err)
		}
	}
}
