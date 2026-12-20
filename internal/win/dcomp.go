package win

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Vtable slots are counted from the Windows SDK 10.0.26100.0 headers
// (dcomp.h, dcompanimation.h, d3d11.h). MSVC lays out adjacent overloads of
// a virtual method in reverse declaration order, so each dcomp.h pair
// declared as Set(float) then Set(IDCompositionAnimation*) has the
// animation overload in the lower slot (win32metadata lists them the same
// way).

type comRef = unsafe.Pointer

var (
	d3d11DLL                     = windows.NewLazySystemDLL("d3d11.dll")
	dcompDLL                     = windows.NewLazySystemDLL("dcomp.dll")
	procD3D11CreateDevice        = d3d11DLL.NewProc("D3D11CreateDevice")
	procDCompositionCreateDevice = dcompDLL.NewProc("DCompositionCreateDevice")
	procGetWindowDisplayAffinity = user32.NewProc("GetWindowDisplayAffinity")
)

var (
	iidIDXGIDevice         = windows.GUID{Data1: 0x54ec77fa, Data2: 0x1377, Data3: 0x44e6, Data4: [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}
	iidIDCompositionDevice = windows.GUID{Data1: 0xC37EA93A, Data2: 0xE7AA, Data3: 0x450D, Data4: [8]byte{0xB1, 0x6F, 0x97, 0x46, 0xCB, 0x04, 0x07, 0xF3}}
	iidID3D11Texture2D     = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

const (
	d3dDriverHardware      = 1
	d3dDriverWARP          = 5
	d3d11CreateBGRA        = 0x20
	d3d11SDKVersion        = 7
	dxgiFormatB8G8R8A8     = 87
	dxgiAlphaPremultiplied = 1
)

func vslot(o comRef, i uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(o)
	return *(*uintptr)(unsafe.Add(vtbl, i*unsafe.Sizeof(uintptr(0))))
}

func hrErr(op string, r uintptr) error {
	if int32(r) >= 0 {
		return nil
	}
	return fmt.Errorf("%s: HRESULT 0x%08x", op, uint32(r))
}

func comRelease(o comRef) {
	if o != nil {
		syscall.SyscallN(vslot(o, 2), uintptr(o))
	}
}

func comQuery(o comRef, iid *windows.GUID) (comRef, error) {
	var out comRef
	r, _, _ := syscall.SyscallN(vslot(o, 0), uintptr(o), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, hrErr("QueryInterface", r)
}

func d3d11Device(driver uintptr) (dev, ctx comRef, err error) {
	if err := procD3D11CreateDevice.Find(); err != nil {
		return nil, nil, err
	}
	r, _, _ := procD3D11CreateDevice.Call(0, driver, 0, d3d11CreateBGRA, 0, 0, d3d11SDKVersion,
		uintptr(unsafe.Pointer(&dev)), 0, uintptr(unsafe.Pointer(&ctx)))
	return dev, ctx, hrErr("D3D11CreateDevice", r)
}

func dcompDevice(dxgi comRef) (comRef, error) {
	if err := procDCompositionCreateDevice.Find(); err != nil {
		return nil, err
	}
	var dev comRef
	r, _, _ := procDCompositionCreateDevice.Call(uintptr(dxgi), uintptr(unsafe.Pointer(&iidIDCompositionDevice)), uintptr(unsafe.Pointer(&dev)))
	return dev, hrErr("DCompositionCreateDevice", r)
}

func dcCommit(dev comRef) error {
	r, _, _ := syscall.SyscallN(vslot(dev, 3), uintptr(dev))
	return hrErr("Commit", r)
}

func dcTarget(dev comRef, hwnd uintptr) (comRef, error) {
	var t comRef
	r, _, _ := syscall.SyscallN(vslot(dev, 6), uintptr(dev), hwnd, 1, uintptr(unsafe.Pointer(&t)))
	return t, hrErr("CreateTargetForHwnd", r)
}

func dcVisual(dev comRef) (comRef, error) {
	var v comRef
	r, _, _ := syscall.SyscallN(vslot(dev, 7), uintptr(dev), uintptr(unsafe.Pointer(&v)))
	return v, hrErr("CreateVisual", r)
}

func dcSurface(dev comRef, w, h int) (comRef, error) {
	var s comRef
	r, _, _ := syscall.SyscallN(vslot(dev, 8), uintptr(dev), uintptr(w), uintptr(h),
		dxgiFormatB8G8R8A8, dxgiAlphaPremultiplied, uintptr(unsafe.Pointer(&s)))
	return s, hrErr("CreateSurface", r)
}

func dcEffectGroup(dev comRef) (comRef, error) {
	var g comRef
	r, _, _ := syscall.SyscallN(vslot(dev, 23), uintptr(dev), uintptr(unsafe.Pointer(&g)))
	return g, hrErr("CreateEffectGroup", r)
}

func dcScaleTransform(dev comRef) (comRef, error) {
	var t comRef
	r, _, _ := syscall.SyscallN(vslot(dev, 13), uintptr(dev), uintptr(unsafe.Pointer(&t)))
	return t, hrErr("CreateScaleTransform", r)
}

func dcRotateTransform(dev comRef) (comRef, error) {
	var t comRef
	r, _, _ := syscall.SyscallN(vslot(dev, 14), uintptr(dev), uintptr(unsafe.Pointer(&t)))
	return t, hrErr("CreateRotateTransform", r)
}

func dcAnimation(dev comRef) (comRef, error) {
	var a comRef
	r, _, _ := syscall.SyscallN(vslot(dev, 25), uintptr(dev), uintptr(unsafe.Pointer(&a)))
	return a, hrErr("CreateAnimation", r)
}

func dcDeviceValid(dev comRef) bool {
	var valid int32
	r, _, _ := syscall.SyscallN(vslot(dev, 26), uintptr(dev), uintptr(unsafe.Pointer(&valid)))
	return int32(r) >= 0 && valid != 0
}

func dcSetRoot(target, visual comRef) error {
	r, _, _ := syscall.SyscallN(vslot(target, 3), uintptr(target), uintptr(visual))
	return hrErr("SetRoot", r)
}

const (
	animSlotVisualOffsetY = 5
	animSlotGroupOpacity  = 3
	animSlotScaleX        = 3
	animSlotScaleY        = 5
	animSlotScaleCentreX  = 7
	animSlotScaleCentreY  = 9
	animSlotRotateAngle   = 3
	animSlotRotateCentreX = 5
	animSlotRotateCentreY = 7
)

func dcAnimate(o comRef, slot uintptr, anim comRef) error {
	r, _, _ := syscall.SyscallN(vslot(o, slot), uintptr(o), uintptr(anim))
	return hrErr("animate", r)
}

type d2dMatrix struct{ M11, M12, M21, M22, DX, DY float32 }

func dcTranslate(visual comRef, x, y float32) error {
	m := d2dMatrix{M11: 1, M22: 1, DX: x, DY: y}
	r, _, _ := syscall.SyscallN(vslot(visual, 8), uintptr(visual), uintptr(unsafe.Pointer(&m)))
	return hrErr("SetTransform", r)
}

func dcSetTransform(visual, transform comRef) error {
	r, _, _ := syscall.SyscallN(vslot(visual, 7), uintptr(visual), uintptr(transform))
	return hrErr("SetTransform", r)
}

func dcSetEffect(visual, effect comRef) error {
	r, _, _ := syscall.SyscallN(vslot(visual, 10), uintptr(visual), uintptr(effect))
	return hrErr("SetEffect", r)
}

func dcSetContent(visual, content comRef) error {
	r, _, _ := syscall.SyscallN(vslot(visual, 15), uintptr(visual), uintptr(content))
	return hrErr("SetContent", r)
}

func dcAddVisual(parent, child comRef, above bool, reference comRef) error {
	var a uintptr
	if above {
		a = 1
	}
	r, _, _ := syscall.SyscallN(vslot(parent, 16), uintptr(parent), uintptr(child), a, uintptr(reference))
	return hrErr("AddVisual", r)
}

func dcRemoveAllVisuals(parent comRef) {
	syscall.SyscallN(vslot(parent, 18), uintptr(parent))
}

type d3dBox struct{ Left, Top, Front, Right, Bottom, Back uint32 }

// BeginDraw hands out a texture in a shared atlas, so the pixels go at
// the offset it returns.
func dcUpload(dev, ctx comRef, s *surface) (comRef, error) {
	surf, err := dcSurface(dev, s.w, s.h)
	if err != nil {
		return nil, err
	}
	var tex comRef
	var off point
	r, _, _ := syscall.SyscallN(vslot(surf, 3), uintptr(surf), 0, uintptr(unsafe.Pointer(&iidID3D11Texture2D)),
		uintptr(unsafe.Pointer(&tex)), uintptr(unsafe.Pointer(&off)))
	if err := hrErr("BeginDraw", r); err != nil {
		comRelease(surf)
		return nil, err
	}
	box := d3dBox{Left: uint32(off.X), Top: uint32(off.Y), Right: uint32(off.X) + uint32(s.w), Bottom: uint32(off.Y) + uint32(s.h), Back: 1}
	syscall.SyscallN(vslot(ctx, 48), uintptr(ctx), uintptr(tex), 0, uintptr(unsafe.Pointer(&box)),
		uintptr(unsafe.Pointer(&s.pix[0])), uintptr(s.w*4), 0)
	comRelease(tex)
	syscall.SyscallN(vslot(ctx, 111), uintptr(ctx))
	r, _, _ = syscall.SyscallN(vslot(surf, 4), uintptr(surf))
	if err := hrErr("EndDraw", r); err != nil {
		comRelease(surf)
		return nil, err
	}
	return surf, nil
}

func windowExcludedFromCapture(hwnd uintptr) bool {
	var a uint32
	r, _, _ := procGetWindowDisplayAffinity.Call(hwnd, uintptr(unsafe.Pointer(&a)))
	return r != 0 && a == wdaExcludeFromCapture
}
