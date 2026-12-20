package win

import (
	"errors"
	"time"
)

type presenceScene struct {
	d3d, ctx, dev, target comRef
	root, glow, pill      comRef
	sheenBox, sheen       comRef
	rootFx, glowFx, clip  comRef
	owned                 []comRef

	glowParts []comRef
	pillSurf  comRef
	sheenSurf comRef
	sheenH    int32
	body      Rect
}

func newPresenceScene(hwnd uintptr) (*presenceScene, error) {
	s := &presenceScene{}
	built := false
	defer func() {
		if !built {
			s.release()
		}
	}()
	var err error
	if s.d3d, s.ctx, err = d3d11Device(d3dDriverHardware); err != nil {
		if s.d3d, s.ctx, err = d3d11Device(d3dDriverWARP); err != nil {
			return nil, err
		}
	}
	dxgi, err := comQuery(s.d3d, &iidIDXGIDevice)
	if err != nil {
		return nil, err
	}
	s.dev, err = dcompDevice(dxgi)
	comRelease(dxgi)
	if err != nil {
		return nil, err
	}
	if s.target, err = dcTarget(s.dev, hwnd); err != nil {
		return nil, err
	}
	for _, v := range []*comRef{&s.root, &s.glow, &s.pill, &s.sheenBox, &s.sheen} {
		if *v, err = s.keep(dcVisual(s.dev)); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(
		dcSetRoot(s.target, s.root),
		dcAddVisual(s.root, s.glow, true, nil),
		dcAddVisual(s.root, s.pill, true, s.glow),
		dcAddVisual(s.pill, s.sheenBox, true, nil),
		dcAddVisual(s.sheenBox, s.sheen, true, nil),
	); err != nil {
		return nil, err
	}
	if dcompAnimates {
		if s.rootFx, err = s.keep(dcEffectGroup(s.dev)); err != nil {
			return nil, err
		}
		if s.glowFx, err = s.keep(dcEffectGroup(s.dev)); err != nil {
			return nil, err
		}
		if s.clip, err = s.keep(dcRectangleClip(s.dev)); err != nil {
			return nil, err
		}
		if err := errors.Join(dcSetEffect(s.root, s.rootFx), dcSetEffect(s.glow, s.glowFx), dcSetClip(s.sheenBox, s.clip)); err != nil {
			return nil, err
		}
	}
	built = true
	return s, nil
}

func (s *presenceScene) keep(o comRef, err error) (comRef, error) {
	if err == nil {
		s.owned = append(s.owned, o)
	}
	return o, err
}

func (s *presenceScene) valid() bool { return dcDeviceValid(s.dev) }

func (s *presenceScene) commit() error { return dcCommit(s.dev) }

func (s *presenceScene) setGlow(strips []placedArt) error {
	dcRemoveAllVisuals(s.glow)
	s.dropGlow()
	for _, st := range strips {
		surf, err := dcUpload(s.dev, s.ctx, &st.s)
		if err != nil {
			return err
		}
		s.glowParts = append(s.glowParts, surf)
		v, err := dcVisual(s.dev)
		if err != nil {
			return err
		}
		s.glowParts = append(s.glowParts, v)
		if err := errors.Join(dcSetContent(v, surf), dcTranslate(v, float32(st.x), float32(st.y)), dcAddVisual(s.glow, v, true, nil)); err != nil {
			return err
		}
	}
	return nil
}

func (s *presenceScene) dropGlow() {
	for _, o := range s.glowParts {
		comRelease(o)
	}
	s.glowParts = nil
}

func (s *presenceScene) setPill(art pillArt, x, y int32, scale float64) error {
	surf, err := dcUpload(s.dev, s.ctx, &art.s)
	if err != nil {
		return err
	}
	if err := dcSetContent(s.pill, surf); err != nil {
		comRelease(surf)
		return err
	}
	comRelease(s.pillSurf)
	s.pillSurf = surf
	s.body = art.body
	if err := dcTranslate(s.pill, float32(x), float32(y)); err != nil {
		return err
	}
	if !dcompAnimates {
		return nil
	}
	if h := art.body.Height(); h != s.sheenH {
		sheen := sheenArt(scale, h)
		surf, err := dcUpload(s.dev, s.ctx, &sheen)
		if err != nil {
			return err
		}
		if err := dcSetContent(s.sheen, surf); err != nil {
			comRelease(surf)
			return err
		}
		comRelease(s.sheenSurf)
		s.sheenSurf, s.sheenH = surf, h
	}
	b := art.body
	rad := pillCorner * scale
	errs := []error{
		dcTranslate(s.sheen, 0, float32(b.Top)),
		setFloat(s.clip, animSlotClipLeft, float64(b.Left)),
		setFloat(s.clip, animSlotClipTop, float64(b.Top)),
		setFloat(s.clip, animSlotClipRight, float64(b.Right)),
		setFloat(s.clip, animSlotClipBottom, float64(b.Bottom)),
	}
	for slot := uintptr(animSlotClipRadiusFirst); slot <= animSlotClipRadiusLast; slot += 2 {
		errs = append(errs, setFloat(s.clip, slot, rad))
	}
	return errors.Join(errs...)
}

func (s *presenceScene) enter(from float64, reduced bool, scale float64) error {
	if !dcompAnimates {
		return nil
	}
	if reduced {
		return errors.Join(setFloat(s.rootFx, animSlotGroupOpacity, 1), setFloat(s.glowFx, animSlotGroupOpacity, 1),
			setFloat(s.sheen, animSlotVisualOffsetX, -sheenWidth*scale*4), setFloat(s.pill, animSlotVisualOffsetY, 0))
	}
	errs := []error{s.ease(s.rootFx, animSlotGroupOpacity, from, 1, presenceFadeIn)}
	if from <= 0 {
		errs = append(errs, s.ease(s.pill, animSlotVisualOffsetY, -pillSlide*scale, 0, presenceFadeIn))
	}
	errs = append(errs, s.breathe(), s.sweep(scale))
	return errors.Join(errs...)
}

func (s *presenceScene) leave(from float64) error {
	if !dcompAnimates {
		return nil
	}
	return s.ease(s.rootFx, animSlotGroupOpacity, from, 0, presenceFadeOut)
}

func (s *presenceScene) ease(o comRef, slot uintptr, a, b float64, d time.Duration) error {
	return s.animate(o, slot, func(an comRef) error {
		return errors.Join(addSmoothstep(an, 0, a, b, d.Seconds()), animEnd(an, d.Seconds(), b))
	})
}

func (s *presenceScene) breathe() error {
	return s.animate(s.glowFx, animSlotGroupOpacity, func(an comRef) error {
		mid, amp := (glowBreathHigh+glowBreathLow)/2, (glowBreathHigh-glowBreathLow)/2
		return animSine(an, 0, mid, amp, 1/presenceBreath.Seconds(), 90)
	})
}

func (s *presenceScene) sweep(scale float64) error {
	w := float64(scaled(sheenWidth, scale))
	from, to := float64(s.body.Left)-w, float64(s.body.Right)
	return s.animate(s.sheen, animSlotVisualOffsetX, func(an comRef) error {
		rest, run := presenceSheenRest.Seconds(), presenceSheenSweep.Seconds()
		return errors.Join(
			animCubic(an, 0, from, 0, 0, 0),
			addSmoothstep(an, rest, from, to, run),
			animRepeat(an, rest+run, rest+run),
		)
	})
}

func addSmoothstep(an comRef, at, from, to, dur float64) error {
	k := to - from
	return animCubic(an, at, from, 0, 3*k/(dur*dur), -2*k/(dur*dur*dur))
}

func (s *presenceScene) animate(o comRef, slot uintptr, build func(comRef) error) error {
	an, err := dcAnimation(s.dev)
	if err != nil {
		return err
	}
	defer comRelease(an)
	if err := build(an); err != nil {
		return err
	}
	return dcAnimate(o, slot, an)
}

func (s *presenceScene) release() {
	s.dropGlow()
	comRelease(s.pillSurf)
	comRelease(s.sheenSurf)
	for i := len(s.owned) - 1; i >= 0; i-- {
		comRelease(s.owned[i])
	}
	for _, o := range []comRef{s.target, s.dev, s.ctx, s.d3d} {
		comRelease(o)
	}
	*s = presenceScene{}
}
