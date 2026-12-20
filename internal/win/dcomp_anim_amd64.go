package win

import (
	"math"
	"syscall"
)

// Go's Windows syscall path copies the first four integer arguments into
// XMM0-XMM3 on amd64 only, so float arguments reach DirectComposition here
// and nowhere else; see dcomp_anim_other.go.
const dcompAnimates = true

func f32(v float64) uintptr { return uintptr(math.Float32bits(float32(v))) }
func f64(v float64) uintptr { return uintptr(math.Float64bits(v)) }

func animCubic(a comRef, at, c0, c1, c2, c3 float64) error {
	r, _, _ := syscall.SyscallN(vslot(a, 5), uintptr(a), f64(at), f32(c0), f32(c1), f32(c2), f32(c3))
	return hrErr("AddCubic", r)
}

func animSine(a comRef, at, bias, amplitude, hz, phaseDeg float64) error {
	r, _, _ := syscall.SyscallN(vslot(a, 6), uintptr(a), f64(at), f32(bias), f32(amplitude), f32(hz), f32(phaseDeg))
	return hrErr("AddSinusoidal", r)
}

func animRepeat(a comRef, at, span float64) error {
	r, _, _ := syscall.SyscallN(vslot(a, 7), uintptr(a), f64(at), f64(span))
	return hrErr("AddRepeat", r)
}

func animEnd(a comRef, at, value float64) error {
	r, _, _ := syscall.SyscallN(vslot(a, 8), uintptr(a), f64(at), f32(value))
	return hrErr("End", r)
}

func setFloat(o comRef, animSlot uintptr, v float64) error {
	r, _, _ := syscall.SyscallN(vslot(o, animSlot+1), uintptr(o), f32(v))
	return hrErr("set", r)
}
