package win

import (
	"errors"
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
	s := &presenceScene{d3d: d3d, ctx: ctx, dev: dev}
	defer func() {
		for i := len(s.owned) - 1; i >= 0; i-- {
			comRelease(s.owned[i])
		}
	}()
	for _, v := range []*comRef{&s.root, &s.glow, &s.pill} {
		if *v, err = s.keep(dcVisual(dev)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(
		dcAddVisual(s.root, s.glow, true, nil),
		dcAddVisual(s.root, s.pill, true, s.glow),
	); err != nil {
		t.Fatal(err)
	}
	if err := s.buildAnimated(); err != nil {
		t.Fatalf("buildAnimated: %v", err)
	}
	if err := s.setGlow(glowStrips(640, 360, 1.5, cursorAccent)); err != nil {
		t.Fatalf("setGlow: %v", err)
	}
	blank := surface{w: 300, h: 60, pix: make([]uint32, 300*60)}
	art := pillArt{s: blank, shine: blank, body: Rect{Left: 10, Top: 10, Right: 290, Bottom: 50}, text: Rect{Left: 26, Top: 10, Right: 200, Bottom: 50}}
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
	comRelease(s.shineSurf)

	for _, c := range []struct {
		name string
		o    comRef
		slot uintptr
	}{
		{"visual OffsetY", s.pill, animSlotVisualOffsetY},
		{"effect group Opacity", s.rootFx, animSlotGroupOpacity},
		{"clip Left", s.shineClips[0], animSlotClipLeft},
		{"clip Right", s.shineClips[0], animSlotClipRight},
		{"clip Bottom", s.shineClips[0], animSlotClipBottom},
	} {
		if err := dcAnimate(c.o, c.slot, nil); err == nil {
			t.Errorf("%s: slot %d took no animation, so it is not the animation overload", c.name, c.slot)
		}
		if err := setFloat(c.o, c.slot, 0); err != nil {
			t.Errorf("%s: slot %d refused the value 0: %v", c.name, c.slot+1, err)
		}
	}
}
