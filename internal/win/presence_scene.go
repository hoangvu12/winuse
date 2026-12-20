package win

import (
	"errors"
	"time"
)

// presenceScene is the cluster's DirectComposition tree:
//
//	root (fade)
//	└ cluster (placed at the top centre; drops in)
//	  ├ labelHolder → label (pops in and collapses; fades) → three status copies (shimmer)
//	  └ orbHolder → orb (grows in and collapses)
//	                ├ orbShadow
//	                ├ lobes (turns) → energy (fades in while the Agents act)
//	                └ glyph
type presenceScene struct {
	d3d, ctx, dev, target comRef

	root, cluster        comRef
	labelHolder, label   comRef
	words                [3]comRef
	orbHolder, orb       comRef
	orbShadow, lobes     comRef
	energy, glyph        comRef
	rootFx, labelFx      comRef
	energyFx             comRef
	wordFx               [3]comRef
	orbScale, labelScale comRef
	orbTurn              comRef
	owned                []comRef
	surfaces             []comRef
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
	visuals := []*comRef{&s.root, &s.cluster, &s.labelHolder, &s.label, &s.orbHolder, &s.orb, &s.orbShadow, &s.lobes, &s.glyph}
	for i := range s.words {
		visuals = append(visuals, &s.words[i])
	}
	for _, v := range visuals {
		var err error
		if *v, err = s.keep(dcVisual(s.dev)); err != nil {
			return err
		}
	}
	errs := []error{
		dcAddVisual(s.root, s.cluster, true, nil),
		dcAddVisual(s.cluster, s.labelHolder, true, nil),
		dcAddVisual(s.cluster, s.orbHolder, true, s.labelHolder),
		dcAddVisual(s.labelHolder, s.label, true, nil),
		dcAddVisual(s.orbHolder, s.orb, true, nil),
		dcAddVisual(s.orb, s.orbShadow, true, nil),
		dcAddVisual(s.orb, s.lobes, true, s.orbShadow),
		dcAddVisual(s.orb, s.glyph, true, s.lobes),
	}
	for _, w := range s.words {
		errs = append(errs, dcAddVisual(s.label, w, true, nil))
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
	if s.energy, err = s.keep(dcVisual(s.dev)); err != nil {
		return err
	}
	for _, g := range []*comRef{&s.rootFx, &s.labelFx, &s.energyFx, &s.wordFx[0], &s.wordFx[1], &s.wordFx[2]} {
		if *g, err = s.keep(dcEffectGroup(s.dev)); err != nil {
			return err
		}
	}
	for _, t := range []*comRef{&s.orbScale, &s.labelScale} {
		if *t, err = s.keep(dcScaleTransform(s.dev)); err != nil {
			return err
		}
	}
	if s.orbTurn, err = s.keep(dcRotateTransform(s.dev)); err != nil {
		return err
	}
	errs := []error{
		dcAddVisual(s.lobes, s.energy, true, nil),
		dcSetEffect(s.root, s.rootFx),
		dcSetEffect(s.label, s.labelFx),
		dcSetEffect(s.energy, s.energyFx),
		dcSetTransform(s.orb, s.orbScale),
		dcSetTransform(s.label, s.labelScale),
		dcSetTransform(s.lobes, s.orbTurn),
		setFloat(s.energyFx, animSlotGroupOpacity, 0),
	}
	for i, w := range s.words {
		errs = append(errs, dcSetEffect(w, s.wordFx[i]))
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

// setCluster shows art with the cluster's top left at (x, y).
func (s *presenceScene) setCluster(art clusterArt, x, y int32) error {
	contents := []sceneContent{
		{s.orbShadow, &art.orb.shadow}, {s.lobes, &art.orb.idle}, {s.glyph, &art.orb.glyph},
		{s.label, &art.label.body},
		{s.words[0], &art.label.words[0]}, {s.words[1], &art.label.words[1]}, {s.words[2], &art.label.words[2]},
	}
	if s.energy != nil {
		contents = append(contents, sceneContent{s.energy, &art.orb.active})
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
		dcTranslate(s.orbHolder, float32(art.orbAt.X), float32(art.orbAt.Y)),
		dcTranslate(s.labelHolder, float32(art.labelAt.X), float32(art.labelAt.Y)),
	}
	if dcompAnimates {
		errs = append(errs,
			setFloat(s.orbScale, animSlotScaleCentreX, art.orbCentre.X),
			setFloat(s.orbScale, animSlotScaleCentreY, art.orbCentre.Y),
			setFloat(s.orbTurn, animSlotRotateCentreX, art.orbCentre.X),
			setFloat(s.orbTurn, animSlotRotateCentreY, art.orbCentre.Y),
			setFloat(s.labelScale, animSlotScaleCentreX, art.labelCentre.X),
			setFloat(s.labelScale, animSlotScaleCentreY, art.labelCentre.Y))
	}
	return errors.Join(errs...)
}

func (s *presenceScene) dropSurfaces() {
	for _, o := range s.surfaces {
		comRelease(o)
	}
	s.surfaces = nil
}

// enter shows the cluster from opacity from: from nothing the orb drops
// in and grows on a spring and the label pops in after it; with Windows'
// animations off everything is simply there.
func (s *presenceScene) enter(from float64, reduced bool, scale float64) error {
	if !dcompAnimates {
		return nil
	}
	if reduced {
		errs := []error{setFloat(s.rootFx, animSlotGroupOpacity, 1), setFloat(s.labelFx, animSlotGroupOpacity, 1),
			setFloat(s.cluster, animSlotVisualOffsetY, 0)}
		for _, t := range []comRef{s.orbScale, s.labelScale} {
			errs = append(errs, setFloat(t, animSlotScaleX, 1), setFloat(t, animSlotScaleY, 1))
		}
		for _, g := range s.wordFx {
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
			s.spring(s.orbScale, slot, 0, orbFrom, 1, clusterEnter),
			s.spring(s.labelScale, slot, labelDelay, labelPopFrom, 1, labelPop))
	}
	errs = append(errs, s.animate(s.labelFx, animSlotGroupOpacity, func(an comRef) error {
		return errors.Join(animCubic(an, 0, 0, 0, 0, 0), addSmoothstep(an, labelDelay.Seconds(), 0, 1, presenceFadeIn.Seconds()),
			animEnd(an, (labelDelay+presenceFadeIn).Seconds(), 1))
	}), s.turn(), s.shimmer())
	return errors.Join(errs...)
}

// popLabel springs the label back to size after it changed width.
func (s *presenceScene) popLabel() error {
	if !dcompAnimates {
		return nil
	}
	return errors.Join(s.spring(s.labelScale, animSlotScaleX, 0, labelResizeFrom, 1, labelPop),
		s.spring(s.labelScale, animSlotScaleY, 0, labelResizeFrom, 1, labelPop))
}

// energize brings the orb's working fill in from opacity from, holds it,
// and lets it fade back to the resting fill.
func (s *presenceScene) energize(from float64) error {
	if !dcompAnimates {
		return nil
	}
	return s.animate(s.energyFx, animSlotGroupOpacity, func(an comRef) error {
		rise := max(orbEnergyRise.Seconds()*(1-from), 1e-3)
		hold, fall := orbEnergyHold.Seconds(), orbEnergyFall.Seconds()
		return errors.Join(addSmoothstep(an, 0, from, 1, rise),
			animCubic(an, rise, 1, 0, 0, 0),
			addSmoothstep(an, rise+hold, 1, 0, fall),
			animEnd(an, rise+hold+fall, 0))
	})
}

// leave collapses the label to a dot, then the orb, and fades the cluster
// out from opacity from.
func (s *presenceScene) leave(from float64) error {
	if !dcompAnimates {
		return nil
	}
	var errs []error
	for _, slot := range []uintptr{animSlotScaleX, animSlotScaleY} {
		errs = append(errs,
			s.easeIn(s.labelScale, slot, 1, labelDotScale, labelCollapse),
			s.easeIn(s.orbScale, slot, 1, orbDotScale, orbCollapse))
	}
	errs = append(errs, s.easeIn(s.labelFx, animSlotGroupOpacity, 1, 0, labelCollapse),
		s.animate(s.rootFx, animSlotGroupOpacity, func(an comRef) error {
			hold, fade := presenceFadeHold.Seconds(), (presenceFadeOut - presenceFadeHold).Seconds()
			return errors.Join(animCubic(an, 0, from, 0, 0, 0), addSmoothstep(an, hold, from, 0, fade), animEnd(an, hold+fade, 0))
		}))
	return errors.Join(errs...)
}

func (s *presenceScene) turn() error {
	return s.animate(s.orbTurn, animSlotRotateAngle, func(an comRef) error {
		d := orbTurn.Seconds()
		return errors.Join(animCubic(an, 0, 0, 360/d, 0, 0), animRepeat(an, d, d))
	})
}

// shimmer dips each status copy in turn, left to right, then rests, for
// as long as the cluster shows.
func (s *presenceScene) shimmer() error {
	var errs []error
	for i, g := range s.wordFx {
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

// spring goes from a to b after delay over d like a lightly damped
// spring: fast out, past b by springOvershoot of the way, then settling.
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

// hold keeps v until until; nothing when until is the start.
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
