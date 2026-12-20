package win

import (
	"errors"
	"fmt"
	"image/color"
	"log"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	wsPopup = 0x80000000

	wsExLayered             = 0x00080000
	wsExTransparent         = 0x00000020
	wsExTopmost             = 0x00000008
	wsExNoRedirectionBitmap = 0x00200000

	lwaAlpha              = 0x2
	wdaExcludeFromCapture = 0x11

	swHide            = 0
	hwndTopmost       = ^uintptr(0)
	swpNoActivate     = 0x0010
	swpShowWindowFlag = 0x0040

	wmNCHitTest = 0x84

	monitorDefaultToNearestRect = 2
)

var (
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procSetLayeredWindowAttrs    = user32.NewProc("SetLayeredWindowAttributes")
	procSetWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")
	procSetWindowTextW           = user32.NewProc("SetWindowTextW")
	procMonitorFromRect          = user32.NewProc("MonitorFromRect")
	procDrawTextW                = user32.NewProc("DrawTextW")
	procSetTextColor             = gdi32.NewProc("SetTextColor")
	procSetBkMode                = gdi32.NewProc("SetBkMode")
	procCreateFontW              = gdi32.NewProc("CreateFontW")
)

// OverlayClassName is the presence overlay window's class name.
const OverlayClassName = "winuse.overlay"

// OverlayAccent is the presence orb's working colour, for checks that the
// overlay stays out of captures.
var OverlayAccent = orbActiveStops[3].c

const overlayTextColor = 0x00FFFFFF

const pointerRestoreDelay = 350 * time.Millisecond

// Overlay is the presence overlay. Its state lives on the UI thread, which
// it also offers to the Esc hook and the Agent Cursors through Do.
type Overlay struct {
	thread              *uiThread
	hwnd                uintptr
	excludedFromCapture atomic.Bool
	guard               pointerGuard

	model            presenceModel
	agent            string
	agentColor       color.RGBA
	headed           bool
	scene            *presenceScene
	sceneOff         bool
	text             *labelText
	shown            bool
	leaving          bool
	paused           bool
	fade             presenceFade
	energyFrom       float64
	energyStart      time.Time
	mon              Rect
	clusterKey       string
	labelWidth       int32
	expiry           *time.Timer
	unhookForeground func()
}

// presenceFade is the overlay's opacity ramp, mirrored on the CPU so an
// interrupted fade restarts from where DWM has it.
type presenceFade struct {
	from, to float64
	start    time.Time
	dur      time.Duration
}

func (f presenceFade) at(now time.Time) float64 {
	if f.dur <= 0 || !now.Before(f.start.Add(f.dur)) {
		return f.to
	}
	return f.from + (f.to-f.from)*smoothstep(float64(now.Sub(f.start))/float64(f.dur))
}

// energyAt is the orb's working fill el after it was brought in from
// opacity from (presenceScene.energize).
func energyAt(from float64, el time.Duration) float64 {
	rise := time.Duration(float64(orbEnergyRise) * (1 - from))
	switch {
	case el < rise:
		return from + (1-from)*smoothstep(float64(el)/float64(rise))
	case el < rise+orbEnergyHold:
		return 1
	case el < rise+orbEnergyHold+orbEnergyFall:
		return 1 - smoothstep(float64(el-rise-orbEnergyHold)/float64(orbEnergyFall))
	}
	return 0
}

// NewOverlay starts the UI thread and creates the hidden overlay window on
// it. It also restores the system cursors if a pointer guard died with the
// pointer hidden.
func NewOverlay() (*Overlay, error) {
	if LiveDesktopGuard() == nil {
		repairPointer()
	}
	hMod, _, _ := procGetModuleHandleW.Call(0)
	o := &Overlay{}
	t, err := startUIThread(func() error {
		if err := o.createWindow(hMod); err != nil {
			return err
		}
		o.unhookForeground = onForeground(o.raise)
		return nil
	})
	if err != nil {
		return nil, err
	}
	o.thread = t
	return o, nil
}

// Close hides the overlay, shows the pointer and stops the UI thread.
// Idempotent.
func (o *Overlay) Close() {
	if o.thread == nil {
		return
	}
	o.guard.close()
	_ = o.thread.do(func() {
		if o.expiry != nil {
			o.expiry.Stop()
		}
		if o.unhookForeground != nil {
			o.unhookForeground()
		}
		if o.scene != nil {
			o.scene.release()
			o.scene = nil
		}
		o.text.close()
		o.text = nil
	})
	o.thread.close()
}

// Show opens a Headed bracket near r, the target Window's bounds: the
// overlay shows for the Agent SetAgent named and the real pointer hides.
func (o *Overlay) Show(r Rect) error {
	if err := LiveDesktopGuard(); err != nil {
		return err
	}
	o.guard.hide()
	return o.thread.do(func() {
		o.headed = true
		o.present(o.agent, o.agentColor, r)
	})
}

// Hide closes the Headed bracket: the pointer comes back shortly and the
// overlay lingers.
func (o *Overlay) Hide() error {
	o.guard.showAfter(pointerRestoreDelay)
	return o.thread.do(func() {
		if !o.headed {
			return
		}
		o.headed = false
		o.model.touch(o.agent, o.agentColor, time.Now())
		o.schedule()
	})
}

// Touch shows the overlay for a Headless Action of the Agent label ("" the
// default Agent) whose colour is c, on the monitor of near.
func (o *Overlay) Touch(label string, c color.RGBA, near Rect) {
	if LiveDesktopGuard() != nil {
		return
	}
	_ = o.thread.do(func() {
		o.present(label, c, near)
	})
}

// Dismiss takes the overlay down at once and shows the pointer.
func (o *Overlay) Dismiss() {
	o.guard.showNow()
	_ = o.thread.do(func() {
		o.headed = false
		o.model = presenceModel{}
		o.leave(time.Now())
	})
}

// SetAgent names the Agent the next Headed bracket is for ("" the default
// Agent) and gives its colour; the name is also the window's accessible
// name.
func (o *Overlay) SetAgent(label string, c color.RGBA) error {
	return o.thread.do(func() {
		o.agent, o.agentColor = label, c
		if title, err := windows.UTF16PtrFromString(OverlayBannerText(label)); err == nil {
			procSetWindowTextW.Call(o.hwnd, uintptr(unsafe.Pointer(title)))
		}
	})
}

// OverlayBannerText is the overlay's accessible name.
func OverlayBannerText(agent string) string {
	if agent == "" {
		return "winuse is in control — press Esc to stop"
	}
	return "winuse is in control for " + agent + " — press Esc to stop"
}

// Do runs job on the overlay's UI thread, the thread the Esc hook and the
// Agent Cursors live on. The wait is bounded; jobs must stay quick, and
// must never inject input or touch UI Automation (win32.md §8).
func (o *Overlay) Do(job func()) error {
	return o.thread.do(job)
}

// HideWhile runs f with the overlay hidden from captures. When Windows
// confirmed WDA_EXCLUDEFROMCAPTURE no capture can see it, so it stays on
// screen; otherwise it is hidden, composed off the screen, and restored.
func (o *Overlay) HideWhile(f func()) {
	if o.excludedFromCapture.Load() {
		f()
		return
	}
	_ = o.thread.do(o.pause)
	defer func() { _ = o.thread.do(o.resume) }()
	f()
}

func (o *Overlay) pause() {
	if o.paused {
		return
	}
	o.paused = true
	if o.shown {
		procShowWindow.Call(o.hwnd, swHide)
		if procDwmFlush.Find() == nil {
			procDwmFlush.Call()
		}
	}
}

func (o *Overlay) resume() {
	if !o.paused {
		return
	}
	o.paused = false
	if o.shown {
		o.place(0, 0, 0, 0, swpNoMove|swpNoSize)
	}
}

func (o *Overlay) present(label string, c color.RGBA, r Rect) {
	now := time.Now()
	o.model.touch(label, c, now)
	if o.ensureScene() {
		mon, work, dpi := monitorOf(r)
		if err := o.render(now, mon, work, dpi); err != nil {
			log.Printf("drawing the presence overlay: %v", err)
		}
	}
	o.schedule()
}

func (o *Overlay) ensureScene() bool {
	if o.sceneOff {
		return false
	}
	if o.scene != nil && o.scene.valid() {
		return true
	}
	if o.scene != nil {
		o.scene.release()
	}
	if o.text == nil {
		o.text = newLabelText()
	}
	s, err := newPresenceScene(o.hwnd)
	if err != nil || o.text == nil {
		log.Printf("the presence overlay is unavailable: %v", err)
		o.scene, o.sceneOff = nil, true
		return false
	}
	o.scene, o.clusterKey, o.labelWidth = s, "", 0
	return true
}

func (o *Overlay) render(now time.Time, mon, work Rect, dpi uint32) error {
	scale := cursorScale(dpi)
	parts := presenceLook(presence, o.model.prune(now, presence.linger))
	if mon != o.mon {
		o.mon = mon
		o.place(mon.Left, mon.Top, mon.Width(), mon.Height(), 0)
	}
	theme := labelDark
	if appsUseLightTheme() {
		theme = labelLight
	}
	var errs []error
	maxW := int32(float64(work.Width()) * labelMaxWidth)
	if key := fmt.Sprint(parts, theme, dpi, maxW, work, mon); key != o.clusterKey {
		art := renderCluster(o.text, parts, scale, theme, maxW)
		x := work.Left - mon.Left + (work.Width()-art.w)/2
		y := work.Top - mon.Top + scaled(clusterTop, scale) - art.orbTop
		if err := o.scene.setCluster(art, x, y); err != nil {
			return err
		}
		o.clusterKey = key
		if w := art.label.l.body.Width(); w != o.labelWidth {
			if o.shown && !o.leaving && !reducedMotion() {
				errs = append(errs, o.scene.popLabel())
			}
			o.labelWidth = w
		}
	}
	if !o.shown || o.leaving {
		from := o.fade.at(now)
		o.fade = presenceFade{from: from, to: 1, start: now, dur: presenceFadeIn}
		errs = append(errs, o.scene.enter(from, reducedMotion(), scale))
		o.shown, o.leaving = true, false
		o.energyStart = time.Time{}
		if !o.paused {
			o.place(0, 0, 0, 0, swpNoMove|swpNoSize)
		}
	}
	from := 0.0
	if !o.energyStart.IsZero() {
		from = energyAt(o.energyFrom, now.Sub(o.energyStart))
	}
	o.energyFrom, o.energyStart = from, now
	errs = append(errs, o.scene.energize(from))
	return errors.Join(append(errs, o.scene.commit())...)
}

func (o *Overlay) schedule() {
	if o.expiry != nil {
		o.expiry.Stop()
		o.expiry = nil
	}
	if o.headed || !o.shown {
		return
	}
	d := time.Until(o.model.until(presence.linger))
	if d <= 0 {
		o.leave(time.Now())
		return
	}
	o.expiry = time.AfterFunc(d, func() { _ = o.thread.do(o.expire) })
}

func (o *Overlay) expire() {
	if o.headed || !o.shown {
		return
	}
	now := time.Now()
	if len(o.model.prune(now, presence.linger)) == 0 {
		o.leave(now)
		return
	}
	if o.scene != nil {
		_, work, dpi := monitorOf(o.mon)
		if err := o.render(now, o.mon, work, dpi); err != nil {
			log.Printf("drawing the presence overlay: %v", err)
		}
	}
	o.schedule()
}

func (o *Overlay) leave(now time.Time) {
	if !o.shown || o.leaving || o.scene == nil {
		return
	}
	from := o.fade.at(now)
	o.fade = presenceFade{from: from, to: 0, start: now.Add(presenceFadeHold), dur: presenceFadeOut - presenceFadeHold}
	o.leaving = true
	if err := errors.Join(o.scene.leave(from), o.scene.commit()); err != nil {
		log.Printf("fading the presence overlay out: %v", err)
	}
	wait := presenceFadeOut
	if !dcompAnimates {
		wait = 0
	}
	time.AfterFunc(wait, func() {
		_ = o.thread.do(func() {
			if o.leaving {
				o.shown, o.leaving = false, false
				procShowWindow.Call(o.hwnd, swHide)
			}
		})
	})
}

func (o *Overlay) raise() {
	if o.shown && !o.paused {
		o.place(0, 0, 0, 0, swpNoMove|swpNoSize)
	}
}

func (o *Overlay) place(x, y, w, h int32, flags uintptr) {
	if o.shown && !o.paused {
		flags |= swpShowWindowFlag
	}
	procSetWindowPos.Call(o.hwnd, hwndTopmost,
		uintptr(int32ToU32(x)), uintptr(int32ToU32(y)), uintptr(int32ToU32(w)), uintptr(int32ToU32(h)),
		flags|swpNoActivate)
}

func (o *Overlay) createWindow(hMod uintptr) error {
	name, _ := windows.UTF16PtrFromString(OverlayClassName)
	wc := wndclassExW{
		Size:      uint32(unsafe.Sizeof(wndclassExW{})),
		WndProc:   overlayWndProc,
		Instance:  hMod,
		ClassName: name,
	}
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && !errors.Is(err, windows.ERROR_CLASS_ALREADY_EXISTS) {
		return fmt.Errorf("registering the overlay window class: %w", err)
	}
	title, _ := windows.UTF16PtrFromString(OverlayBannerText(""))
	hwnd, _, err := procCreateWindowExW.Call(
		uintptr(wsExLayered|wsExTransparent|wsExTopmost|wsExToolWindow|wsExNoActivate|wsExNoRedirectionBitmap),
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), uintptr(wsPopup),
		0, 0, 1, 1, 0, 0, hMod, 0)
	if hwnd == 0 {
		return fmt.Errorf("creating the overlay window: %w", err)
	}
	o.hwnd = hwnd
	// A layered window shows nothing until its layering is set; full alpha
	// leaves every pixel to the DirectComposition content.
	if r, _, _ := procSetLayeredWindowAttrs.Call(hwnd, 0, 255, lwaAlpha); r == 0 {
		return errors.New("setting the overlay's layered window attributes failed")
	}
	procSetWindowDisplayAffinity.Call(hwnd, wdaExcludeFromCapture)
	o.excludedFromCapture.Store(windowExcludedFromCapture(hwnd))
	return nil
}

// appsUseLightTheme reports whether Windows shows apps in the light theme
// (Settings > Personalization > Colors); unknown is light.
func appsUseLightTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err != nil || v != 0
}

func monitorOf(r Rect) (mon, work Rect, dpi uint32) {
	mon, work, dpi = VirtualScreenRect(), VirtualScreenRect(), 96
	h, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), monitorDefaultToNearestRect)
	if h == 0 {
		return mon, work, dpi
	}
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(h, uintptr(unsafe.Pointer(&mi))); ok != 0 {
		mon, work = mi.Monitor, mi.Work
	}
	if procGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if hr, _, _ := procGetDpiForMonitor.Call(h, mdtEffectiveDPI, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); hr == 0 && dx != 0 {
			dpi = dx
		}
	}
	return mon, work, dpi
}

// wndclassExW is the Win32 WNDCLASSEXW (80 bytes on amd64 and arm64).
type wndclassExW struct {
	Size, Style        uint32
	WndProc            uintptr
	ClsExtra, WndExtra int32
	Instance           uintptr
	Icon               uintptr
	Cursor             uintptr
	Background         uintptr
	MenuName           *uint16
	ClassName          *uint16
	IconSm             uintptr
}

var _ [80]byte = [unsafe.Sizeof(wndclassExW{})]byte{}

var overlayWndProc = syscall.NewCallback(func(hwnd, message, wp, lp uintptr) uintptr {
	if message == wmNCHitTest {
		return htTransparent
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wp, lp)
	return r
})

// DrawText flags (DrawTextW docs).
const (
	dtCenter          = 0x0001
	dtVCenter         = 0x0004
	dtSingleLine      = 0x0020
	dtEndEllipsis     = 0x8000
	dtModifyString    = 0x10000
	bkModeTransparent = 1
)

// drawText draws text into r; the length ^uintptr(0) (-1) means
// null-terminated.
func drawText(hdc uintptr, text *uint16, r *Rect, flags uint32) {
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(r)), uintptr(flags))
}

var procGetDpiForWindow = user32.NewProc("GetDpiForWindow")

// dpiForWindow returns the window's DPI (96 when the API is missing,
// pre-1607 Windows, or unreadable).
func dpiForWindow(hwnd uintptr) int32 {
	if procGetDpiForWindow.Find() != nil {
		return 96
	}
	r, _, _ := procGetDpiForWindow.Call(hwnd)
	if r == 0 {
		return 96
	}
	return int32(r)
}
