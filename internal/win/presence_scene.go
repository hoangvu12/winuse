package win

import (
	"errors"
	"time"
)

type presenceScene struct {
	d3d, ctx, dev, target comRef

	root, rootFx, cluster comRef
	label                 labelNodes
	orb                   orbNodes
	owned                 []comRef
	surfaces              []comRef
}

type labelNodes struct {
	holder, visual, fx, scale comRef
	words, wordFx             [3]comRef
}

type orbNodes struct {
	holder, visual, scale         comRef
	shadow, glyph                 comRef
	lobes, turn, energy, energyFx comRef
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
	if err := s.build(); err != nil {
		return nil, err
	}
	if err := dcSetRoot(s.target, s.root); err != nil {
		return nil, err
	}
	built = true
	return s, nil
}

func (s *presenceScene) build() error {
	visuals := []*comRef{&s.root, &s.cluster, &s.label.holder, &s.label.visual, &s.orb.holder, &s.orb.visual, &s.orb.shadow, &s.orb.lobes, &s.orb.glyph}
	for i := range s.label.words {
		visuals = append(visuals, &s.label.words[i])
	}
	for _, v := range visuals {
		var err error
		if *v, err = s.keep(dcVisual(s.dev)); err != nil {
			return err
		}
	}
	errs := []error{
		dcAddVisual(s.root, s.cluster, true, nil),
		dcAddVisual(s.cluster, s.label.holder, true, nil),
		dcAddVisual(s.cluster, s.orb.holder, true, s.label.holder),
		dcAddVisual(s.label.holder, s.label.visual, true, nil),
		dcAddVisual(s.orb.holder, s.orb.visual, true, nil),
		dcAddVisual(s.orb.visual, s.orb.shadow, true, nil),
		dcAddVisual(s.orb.visual, s.orb.lobes, true, s.orb.shadow),
		dcAddVisual(s.orb.visual, s.orb.glyph, true, s.orb.lobes),
	}
	for _, w := range s.label.words {
		errs = append(errs, dcAddVisual(s.label.visual, w, true, nil))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if !dcompAnimates {
		return nil
	}
	return s.buildAnimated()
}

func (s *presenceScene) buildAnimated() error {
	var err error
	if s.orb.energy, err = s.keep(dcVisual(s.dev)); err != nil {
		return err
	}
	for _, g := range []*comRef{&s.rootFx, &s.label.fx, &s.orb.energyFx, &s.label.wordFx[0], &s.label.wordFx[1], &s.label.wordFx[2]} {
		if *g, err = s.keep(dcEffectGroup(s.dev)); err != nil {
			return err
		}
	}
	for _, t := range []*comRef{&s.orb.scale, &s.label.scale} {
		if *t, err = s.keep(dcScaleTransform(s.dev)); err != nil {
			return err
		}
	}
	if s.orb.turn, err = s.keep(dcRotateTransform(s.dev)); err != nil {
		return err
	}
	errs := []error{
		dcAddVisual(s.orb.lobes, s.orb.energy, true, nil),
		dcSetEffect(s.root, s.rootFx),
		dcSetEffect(s.label.visual, s.label.fx),
		dcSetEffect(s.orb.energy, s.orb.energyFx),
		dcSetTransform(s.orb.visual, s.orb.scale),
		dcSetTransform(s.label.visual, s.label.scale),
		dcSetTransform(s.orb.lobes, s.orb.turn),
		setFloat(s.orb.energyFx, animSlotGroupOpacity, 0),
	}
	for i, w := range s.label.words {
		errs = append(errs, dcSetEffect(w, s.label.wordFx[i]))
	}
	return errors.Join(errs...)
}

func (s *presenceScene) keep(o comRef, err error) (comRef, error) {
	if err == nil {
		s.owned = append(s.owned, o)
	}
	return o, err
}

func (s *presenceScene) valid() bool { return dcDeviceValid(s.dev) }

func (s *presenceScene) commit() error { return dcCommit(s.dev) }

type sceneContent struct {
	v comRef
	s *surface
}

func (s *presenceScene) setCluster(art clusterArt, x, y int32) error {
	contents := []sceneContent{
		{s.orb.shadow, &art.orb.shadow}, {s.orb.lobes, &art.orb.idle}, {s.orb.glyph, &art.orb.glyph},
		{s.label.visual, &art.label.body},
		{s.label.words[0], &art.label.words[0]}, {s.label.words[1], &art.label.words[1]}, {s.label.words[2], &art.label.words[2]},
	}
	if s.orb.energy != nil {
		contents = append(contents, sceneContent{s.orb.energy, &art.orb.active})
	}
	var uploaded []comRef
	for _, c := range contents {
		surf, err := dcUpload(s.dev, s.ctx, c.s)
		if err == nil {
			uploaded = append(uploaded, surf)
			err = dcSetContent(c.v, surf)
		}
		if err != nil {
			for _, u := range uploaded {
				comRelease(u)
			}
			return err
		}
	}
	s.dropSurfaces()
	s.surfaces = uploaded
	errs := []error{
		dcTranslate(s.cluster, float32(x), float32(y)),
		dcTranslate(s.orb.holder, float32(art.orbAt.X), float32(art.orbAt.Y)),
		dcTranslate(s.label.holder, float32(art.labelAt.X), float32(art.labelAt.Y)),
	}
	if dcompAnimates {
		errs = append(errs,
			setFloat(s.orb.scale, animSlotScaleCentreX, art.orbCentre.X),
			setFloat(s.orb.scale, animSlotScaleCentreY, art.orbCentre.Y),
			setFloat(s.orb.turn, animSlotRotateCentreX, art.orbCentre.X),
			setFloat(s.orb.turn, animSlotRotateCentreY, art.orbCentre.Y),
			setFloat(s.label.scale, animSlotScaleCentreX, art.labelCentre.X),
			setFloat(s.label.scale, animSlotScaleCentreY, art.labelCentre.Y))
	}
	return errors.Join(errs...)
}

func (s *presenceScene) dropSurfaces() {
	for _, o := range s.surfaces {
		comRelease(o)
	}
	s.surfaces = nil
}

func (s *presenceScene) enter(from float64, reduced bool, scale float64) error {
	if !dcompAnimates {
		return nil
	}
	if reduced {
		errs := []error{setFloat(s.rootFx, animSlotGroupOpacity, 1), setFloat(s.label.fx, animSlotGroupOpacity, 1),
			setFloat(s.cluster, animSlotVisualOffsetY, 0)}
		for _, t := range []comRef{s.orb.scale, s.label.scale} {
			errs = append(errs, setFloat(t, animSlotScaleX, 1), setFloat(t, animSlotScaleY, 1))
		}
		for _, g := range s.label.wordFx {
			errs = append(errs, setFloat(g, animSlotGroupOpacity, 1))
		}
		return errors.Join(errs...)
	}
	errs := []error{s.ease(s.rootFx, animSlotGroupOpacity, from, 1, presenceFadeIn)}
	orbFrom := orbDotScale
	if from <= 0 {
		orbFrom = orbEnterFrom
		errs = append(errs, s.spring(s.cluster, animSlotVisualOffsetY, 0, -clusterDrop*scale, 0, clusterEnter))
	}
	for _, slot := range []uintptr{animSlotScaleX, animSlotScaleY} {
		errs = append(errs,
			s.spring(s.orb.scale, slot, 0, orbFrom, 1, clusterEnter),
			s.spring(s.label.scale, slot, labelDelay, labelPopFrom, 1, labelPop))
	}
	errs = append(errs, s.animate(s.label.fx, animSlotGroupOpacity, func(an comRef) error {
		return errors.Join(animCubic(an, 0, 0, 0, 0, 0), addSmoothstep(an, labelDelay.Seconds(), 0, 1, presenceFadeIn.Seconds()),
			animEnd(an, (labelDelay+presenceFadeIn).Seconds(), 1))
	}), s.turn(), s.shimmer())
	return errors.Join(errs...)
}

func (s *presenceScene) popLabel() error {
	if !dcompAnimates {
		return nil
	}
	return errors.Join(s.spring(s.label.scale, animSlotScaleX, 0, labelResizeFrom, 1, labelPop),
		s.spring(s.label.scale, animSlotScaleY, 0, labelResizeFrom, 1, labelPop))
}

func (s *presenceScene) energize(from float64) error {
	if !dcompAnimates {
		return nil
	}
	return s.animate(s.orb.energyFx, animSlotGroupOpacity, func(an comRef) error {
		rise := max(orbEnergyRise.Seconds()*(1-from), 1e-3)
		hold, fall := orbEnergyHold.Seconds(), orbEnergyFall.Seconds()
		return errors.Join(addSmoothstep(an, 0, from, 1, rise),
			animCubic(an, rise, 1, 0, 0, 0),
			addSmoothstep(an, rise+hold, 1, 0, fall),
			animEnd(an, rise+hold+fall, 0))
	})
}

func (s *presenceScene) leave(from float64) error {
	if !dcompAnimates {
		return nil
	}
	var errs []error
	for _, slot := range []uintptr{animSlotScaleX, animSlotScaleY} {
		errs = append(errs,
			s.easeIn(s.label.scale, slot, 1, labelDotScale, labelCollapse),
			s.easeIn(s.orb.scale, slot, 1, orbDotScale, orbCollapse))
	}
	errs = append(errs, s.easeIn(s.label.fx, animSlotGroupOpacity, 1, 0, labelCollapse),
		s.animate(s.rootFx, animSlotGroupOpacity, func(an comRef) error {
			hold, fade := presenceFadeHold.Seconds(), (presenceFadeOut - presenceFadeHold).Seconds()
			return errors.Join(animCubic(an, 0, from, 0, 0, 0), addSmoothstep(an, hold, from, 0, fade), animEnd(an, hold+fade, 0))
		}))
	return errors.Join(errs...)
}

func (s *presenceScene) turn() error {
	return s.animate(s.orb.turn, animSlotRotateAngle, func(an comRef) error {
		d := orbTurn.Seconds()
		return errors.Join(animCubic(an, 0, 0, 360/d, 0, 0), animRepeat(an, d, d))
	})
}

func (s *presenceScene) shimmer() error {
	var errs []error
	for i, g := range s.label.wordFx {
		errs = append(errs, s.animate(g, animSlotGroupOpacity, func(an comRef) error {
			at, half, loop := (time.Duration(i) * shimmerStagger).Seconds(), shimmerDip.Seconds()/2, shimmerLoop.Seconds()
			k := (shimmerDipTo - 1) / half
			return errors.Join(
				hold(an, at, 1),
				animCubic(an, at, 1, k, 0, 0),
				animCubic(an, at+half, shimmerDipTo, -k, 0, 0),
				animCubic(an, at+2*half, 1, 0, 0, 0),
				animRepeat(an, loop, loop))
		}))
	}
	return errors.Join(errs...)
}

func (s *presenceScene) ease(o comRef, slot uintptr, a, b float64, d time.Duration) error {
	return s.animate(o, slot, func(an comRef) error {
		return errors.Join(addSmoothstep(an, 0, a, b, d.Seconds()), animEnd(an, d.Seconds(), b))
	})
}

func (s *presenceScene) easeIn(o comRef, slot uintptr, a, b float64, d time.Duration) error {
	return s.animate(o, slot, func(an comRef) error {
		t := d.Seconds()
		return errors.Join(animCubic(an, 0, a, 0, 0, (b-a)/(t*t*t)), animEnd(an, t, b))
	})
}

func (s *presenceScene) spring(o comRef, slot uintptr, delay time.Duration, a, b float64, d time.Duration) error {
	return s.animate(o, slot, func(an comRef) error {
		at, t := delay.Seconds(), d.Seconds()
		tp := springPeak * t
		peak := b + (b-a)*springOvershoot
		k := peak - a
		return errors.Join(
			hold(an, at, a),
			animCubic(an, at, a, 3*k/tp, -3*k/(tp*tp), k/(tp*tp*tp)),
			addSmoothstep(an, at+tp, peak, b, t-tp),
			animEnd(an, at+t, b))
	})
}

func hold(an comRef, until, v float64) error {
	if until <= 0 {
		return nil
	}
	return animCubic(an, 0, v, 0, 0, 0)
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
	s.dropSurfaces()
	for i := len(s.owned) - 1; i >= 0; i-- {
		comRelease(s.owned[i])
	}
	for _, o := range []comRef{s.target, s.dev, s.ctx, s.d3d} {
		comRelease(o)
	}
	*s = presenceScene{}
}
