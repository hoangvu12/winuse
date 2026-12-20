package win

import (
	"errors"
	"time"
)

type presenceScene struct {
	d3d, ctx, dev, target comRef
	root, glow, pill      comRef
	rootFx, glowFx        comRef
	shine, shineClips     []comRef
	owned                 []comRef

	glowParts []comRef
	pillSurf  comRef
	shineSurf comRef
	text      Rect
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
	for _, v := range []*comRef{&s.root, &s.glow, &s.pill} {
		if *v, err = s.keep(dcVisual(s.dev)); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(
		dcSetRoot(s.target, s.root),
		dcAddVisual(s.root, s.glow, true, nil),
		dcAddVisual(s.root, s.pill, true, s.glow),
	); err != nil {
		return nil, err
	}
	if dcompAnimates {
		if err := s.buildAnimated(); err != nil {
			return nil, err
		}
	}
	built = true
	return s, nil
}

func (s *presenceScene) buildAnimated() error {
	var err error
	if s.rootFx, err = s.keep(dcEffectGroup(s.dev)); err != nil {
		return err
	}
	if s.glowFx, err = s.keep(dcEffectGroup(s.dev)); err != nil {
		return err
	}
	if err := errors.Join(dcSetEffect(s.root, s.rootFx), dcSetEffect(s.glow, s.glowFx)); err != nil {
		return err
	}
	for range shimmerBands {
		v, err := s.keep(dcVisual(s.dev))
		if err != nil {
			return err
		}
		c, err := s.keep(dcRectangleClip(s.dev))
		if err != nil {
			return err
		}
		if err := errors.Join(dcSetClip(v, c), dcAddVisual(s.pill, v, true, nil)); err != nil {
			return err
		}
		s.shine, s.shineClips = append(s.shine, v), append(s.shineClips, c)
	}
	return nil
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
	s.text = art.text
	if err := dcTranslate(s.pill, float32(x), float32(y)); err != nil {
		return err
	}
	if !dcompAnimates {
		return nil
	}
	shine, err := dcUpload(s.dev, s.ctx, &art.shine)
	if err != nil {
		return err
	}
	comRelease(s.shineSurf)
	s.shineSurf = shine
	var errs []error
	for i, v := range s.shine {
		c := s.shineClips[i]
		errs = append(errs, dcSetContent(v, shine),
			setFloat(c, animSlotClipTop, float64(art.text.Top)),
			setFloat(c, animSlotClipBottom, float64(art.text.Bottom)),
			setFloat(c, animSlotClipLeft, 0),
			setFloat(c, animSlotClipRight, 0))
	}
	return errors.Join(errs...)
}

func (s *presenceScene) enter(from float64, reduced bool, scale float64) error {
	if !dcompAnimates {
		return nil
	}
	if reduced {
		return errors.Join(setFloat(s.rootFx, animSlotGroupOpacity, 1), setFloat(s.glowFx, animSlotGroupOpacity, 1),
			setFloat(s.pill, animSlotVisualOffsetY, 0))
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
	w := shimmerWidth * scale
	from, to := float64(s.text.Left)-w, float64(s.text.Right)+w
	var errs []error
	for i, c := range s.shineClips {
		half := w * shimmerBands[i] / 2
		for _, edge := range []struct {
			slot uintptr
			off  float64
		}{{animSlotClipLeft, -half}, {animSlotClipRight, half}} {
			errs = append(errs, s.animate(c, edge.slot, func(an comRef) error {
				rest, run := presenceSheenRest.Seconds(), presenceSheenSweep.Seconds()
				return errors.Join(
					animCubic(an, 0, from+edge.off, 0, 0, 0),
					addSmoothstep(an, rest, from+edge.off, to+edge.off, run),
					animRepeat(an, rest+run, rest+run),
				)
			}))
		}
	}
	return errors.Join(errs...)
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
	comRelease(s.shineSurf)
	for i := len(s.owned) - 1; i >= 0; i-- {
		comRelease(s.owned[i])
	}
	for _, o := range []comRef{s.target, s.dev, s.ctx, s.d3d} {
		comRelease(o)
	}
	*s = presenceScene{}
}
