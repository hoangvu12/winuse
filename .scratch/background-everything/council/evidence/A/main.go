package main

import (
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	wtsapi   = syscall.NewLazyDLL("wtsapi32.dll")

	pCreateDesktopW      = user32.NewProc("CreateDesktopW")
	pCloseDesktop        = user32.NewProc("CloseDesktop")
	pSetThreadDesktop    = user32.NewProc("SetThreadDesktop")
	pGetThreadDesktop    = user32.NewProc("GetThreadDesktop")
	pRegisterClassExW    = user32.NewProc("RegisterClassExW")
	pCreateWindowExW     = user32.NewProc("CreateWindowExW")
	pDestroyWindow       = user32.NewProc("DestroyWindow")
	pDefWindowProcW      = user32.NewProc("DefWindowProcW")
	pShowWindow          = user32.NewProc("ShowWindow")
	pIsZoomed            = user32.NewProc("IsZoomed")
	pIsIconic            = user32.NewProc("IsIconic")
	pGetActiveWindow     = user32.NewProc("GetActiveWindow")
	pGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	pGetWindowPlacement  = user32.NewProc("GetWindowPlacement")
	pSetWindowPlacement  = user32.NewProc("SetWindowPlacement")
	pPeekMessageW        = user32.NewProc("PeekMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessageW    = user32.NewProc("DispatchMessageW")
	pSendMessageW        = user32.NewProc("SendMessageW")
	pGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	pGetCurrentThreadId  = kernel32.NewProc("GetCurrentThreadId")
	pWTSIsChildEnabled   = wtsapi.NewProc("WTSIsChildSessionsEnabled")
	pWTSGetChildId       = wtsapi.NewProc("WTSGetChildSessionId")
)

type wndClassEx struct {
	cbSize, style                       uint32
	lpfnWndProc                         uintptr
	cbClsExtra, cbWndExtra              int32
	hInstance, hIcon, hCursor, hbrBack  uintptr
	lpszMenuName, lpszClassName, hIconS uintptr
}

type point struct{ x, y int32 }
type rect struct{ l, t, r, b int32 }
type placement struct {
	length, flags, showCmd uint32
	min, max               point
	normal                 rect
	device                 rect
}
type msg struct {
	hwnd    uintptr
	message uint32
	wp, lp  uintptr
	time    uint32
	pt      point
	priv    uint32
}

const (
	WM_ACTIVATE        = 0x0006
	WM_SYSCOMMAND      = 0x0112
	SC_MAXIMIZE        = 0xF030
	SW_SHOW            = 5
	SW_SHOWNOACTIVATE  = 4
	SW_SHOWMAXIMIZED   = 3
	SW_SHOWMINNOACTIVE = 7
	WPF_RESTORETOMAX   = 2
	WS_OVERLAPPEDWIN   = 0x00CF0000
)

var activations = map[uintptr]int{}

func wndProc(h uintptr, m uint32, wp, lp uintptr) uintptr {
	if m == WM_ACTIVATE && wp&0xFFFF != 0 {
		activations[h]++
	}
	r, _, _ := pDefWindowProcW.Call(h, uintptr(m), wp, lp)
	return r
}

func pump() {
	var m msg
	deadline := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(deadline) {
		for {
			r, _, _ := pPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
			if r == 0 {
				break
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func u16(s string) uintptr { p, _ := syscall.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }

var cls = u16("memberProbeWnd")

func newWin(title string) uintptr {
	hinst, _, _ := pGetModuleHandleW.Call(0)
	h, _, _ := pCreateWindowExW.Call(0, cls, u16(title), WS_OVERLAPPEDWIN, 100, 100, 400, 300, 0, 0, hinst, 0)
	return h
}

func flag(r uintptr) bool { return r != 0 }

func scenario(name string, act func(w2 uintptr)) {
	w1 := newWin("W1")
	w2 := newWin("W2")
	pShowWindow.Call(w2, SW_SHOWNOACTIVATE)
	pShowWindow.Call(w1, SW_SHOW)
	pump()
	a0, _, _ := pGetActiveWindow.Call()
	activations[w2] = 0
	act(w2)
	pump()
	a1, _, _ := pGetActiveWindow.Call()
	z, _, _ := pIsZoomed.Call(w2)
	ic, _, _ := pIsIconic.Call(w2)
	fmt.Printf("%-58s before:W1active=%v after:W1active=%v W2active=%v W2activations=%d zoomed=%v iconic=%v\n",
		name, a0 == w1, a1 == w1, a1 == w2, activations[w2], flag(z), flag(ic))
	pDestroyWindow.Call(w1)
	pDestroyWindow.Call(w2)
	pump()
}

func main() {
	runtime.LockOSThread()
	var enabled int32
	r, _, e := pWTSIsChildEnabled.Call(uintptr(unsafe.Pointer(&enabled)))
	fmt.Printf("WTSIsChildSessionsEnabled ok=%v enabled=%v err=%v\n", r != 0, enabled != 0, e)
	var child uint32
	r, _, e = pWTSGetChildId.Call(uintptr(unsafe.Pointer(&child)))
	fmt.Printf("WTSGetChildSessionId ok=%v id=%d err=%v\n", r != 0, child, e)

	fgBefore, _, _ := pGetForegroundWindow.Call()
	const DESKTOP_ALL = 0x01FF
	hd, _, e := pCreateDesktopW.Call(u16("winuse-bg-member-probe"), 0, 0, 0, DESKTOP_ALL, 0)
	if hd == 0 {
		fmt.Println("CreateDesktop failed:", e)
		return
	}
	defer pCloseDesktop.Call(hd)
	if r, _, e := pSetThreadDesktop.Call(hd); r == 0 {
		fmt.Println("SetThreadDesktop failed:", e)
		return
	}
	hinst, _, _ := pGetModuleHandleW.Call(0)
	wc := wndClassEx{lpfnWndProc: syscall.NewCallback(wndProc), hInstance: hinst, lpszClassName: cls}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	scenario("A ShowWindow(SW_MAXIMIZE)", func(w uintptr) { pShowWindow.Call(w, SW_SHOWMAXIMIZED) })
	scenario("B SetWindowPlacement(showCmd=SW_SHOWMAXIMIZED)", func(w uintptr) {
		var p placement
		p.length = uint32(unsafe.Sizeof(p))
		pGetWindowPlacement.Call(w, uintptr(unsafe.Pointer(&p)))
		p.showCmd = SW_SHOWMAXIMIZED
		pSetWindowPlacement.Call(w, uintptr(unsafe.Pointer(&p)))
	})
	scenario("C SendMessage(WM_SYSCOMMAND,SC_MAXIMIZE)", func(w uintptr) { pSendMessageW.Call(w, WM_SYSCOMMAND, SC_MAXIMIZE, 0) })
	scenario("D minnoactive + RESTORETOMAXIMIZED + SW_SHOWNOACTIVATE", func(w uintptr) {
		var p placement
		p.length = uint32(unsafe.Sizeof(p))
		pGetWindowPlacement.Call(w, uintptr(unsafe.Pointer(&p)))
		p.flags |= WPF_RESTORETOMAX
		p.showCmd = SW_SHOWMINNOACTIVE
		pSetWindowPlacement.Call(w, uintptr(unsafe.Pointer(&p)))
		pump()
		pShowWindow.Call(w, SW_SHOWNOACTIVATE)
	})
	fgAfter, _, _ := pGetForegroundWindow.Call()
	fmt.Printf("foreground before=%x after(read from hidden-desktop thread)=%x\n", fgBefore, fgAfter)
}
