//go:build !amd64

package win

import "errors"

const dcompAnimates = false

var errNoFloatArgs = errors.New("DirectComposition animations need float arguments, which Go's syscalls pass on amd64 only")

func animCubic(comRef, float64, float64, float64, float64, float64) error { return errNoFloatArgs }
func animSine(comRef, float64, float64, float64, float64, float64) error  { return errNoFloatArgs }
func animRepeat(comRef, float64, float64) error                           { return errNoFloatArgs }
func animEnd(comRef, float64, float64) error                              { return errNoFloatArgs }
func setFloat(comRef, uintptr, float64) error                             { return errNoFloatArgs }
