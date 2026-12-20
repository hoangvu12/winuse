package win

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PointerGuardCommand is the hidden subcommand that runs the pointer guard:
// a watchdog process that blanks the system cursors while a Headed Action
// sends real input, and puts the user's cursor scheme back when told to,
// when its parent helper dies, or when the pointer has been hidden for
// pointerHiddenMax. SetSystemCursor changes the cursor for the whole
// session and outlives the process that called it, which is why a process
// of its own does it.
const PointerGuardCommand = "__pointer-guard"

// pointerHiddenMax bounds how long the guard keeps the pointer hidden
// without being told to show it again.
const pointerHiddenMax = 2 * time.Minute

// pointerMarkerName is written under %LOCALAPPDATA%\winuse while the
// pointer is hidden, holding the guard's pid. A helper that starts and
// finds it with that guard gone restores the cursors (both processes
// died while the pointer was hidden).
const pointerMarkerName = "pointer-hidden"

var (
	procCreateCursor    = user32.NewProc("CreateCursor")
	procCopyIcon        = user32.NewProc("CopyIcon")
	procDestroyCursor   = user32.NewProc("DestroyCursor")
	procSetSystemCursor = user32.NewProc("SetSystemCursor")
)

const spiSetCursors = 0x0057

// The standard system cursors (OCR_* in winuser.h).
var systemCursorIDs = []uintptr{
	32512, 32513, 32514, 32515, 32516, 32642, 32643, 32644, 32645, 32646,
	32648, 32649, 32650, 32651, 32671, 32672,
}

const (
	guardHide = iota
	guardShow
	guardQuit
	guardReady
)

var guardEventSuffixes = [...]string{"-hide", "-show", "-quit", "-ready"}

// pointerGuard is the helper's side of the guard: it starts the watchdog
// on first use and drives it through named manual-reset events, keeping
// exactly one of hide and show set so the watchdog reads the wanted state,
// never a sequence it could miss.
type pointerGuard struct {
	mu      sync.Mutex
	events  [4]windows.Handle
	running bool
	broken  bool
	gen     int
	pending *time.Timer
}

func (g *pointerGuard) hide() {
	if LiveDesktopGuard() != nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cancelPending()
	if !g.start() {
		return
	}
	windows.ResetEvent(g.events[guardShow])
	windows.SetEvent(g.events[guardHide])
}

// showAfter shows the pointer after d unless it is hidden again first, so
// back-to-back Headed Actions keep it hidden and the give-back's jump of
// the real pointer happens before it reappears.
func (g *pointerGuard) showAfter(d time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.running {
		return
	}
	g.cancelPending()
	gen := g.gen
	g.pending = time.AfterFunc(d, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.gen == gen {
			g.signalShow()
		}
	})
}

func (g *pointerGuard) showNow() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cancelPending()
	if g.running {
		g.signalShow()
	}
}

func (g *pointerGuard) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cancelPending()
	if g.running {
		g.signalShow()
		windows.SetEvent(g.events[guardQuit])
	}
	for i, h := range g.events {
		if h != 0 {
			windows.CloseHandle(h)
			g.events[i] = 0
		}
	}
	g.running = false
	g.broken = true
}

func (g *pointerGuard) cancelPending() {
	g.gen++
	if g.pending != nil {
		g.pending.Stop()
		g.pending = nil
	}
}

func (g *pointerGuard) signalShow() {
	windows.ResetEvent(g.events[guardHide])
	windows.SetEvent(g.events[guardShow])
}

// start launches the watchdog once and waits for it to be ready. A guard
// that cannot start never hides the pointer.
func (g *pointerGuard) start() bool {
	if g.running || g.broken {
		return g.running
	}
	prefix := pointerGuardPrefix(uint32(os.Getpid()), time.Now().UnixNano())
	for i, suffix := range guardEventSuffixes {
		name, _ := windows.UTF16PtrFromString(prefix + suffix)
		h, err := windows.CreateEvent(nil, 1, 0, name)
		if err != nil {
			log.Printf("the pointer guard is unavailable, Headed Actions keep the pointer visible: %v", err)
			g.broken = true
			return false
		}
		g.events[i] = h
	}
	if err := spawnPointerGuard(prefix); err != nil {
		log.Printf("the pointer guard did not start, Headed Actions keep the pointer visible: %v", err)
		g.broken = true
		return false
	}
	if ev, _ := windows.WaitForSingleObject(g.events[guardReady], 3000); ev != windows.WAIT_OBJECT_0 {
		log.Printf("the pointer guard did not answer, Headed Actions keep the pointer visible")
		windows.SetEvent(g.events[guardQuit])
		g.broken = true
		return false
	}
	g.running = true
	return true
}

func pointerGuardPrefix(pid uint32, nonce int64) string {
	return fmt.Sprintf(`Local\winuse-pointer-%d-%x`, pid, nonce)
}

func spawnPointerGuard(prefix string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, PointerGuardCommand, strconv.Itoa(os.Getpid()), prefix)
	cmd.Dir = filepath.Dir(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: detachedProcess | createNewProcessGroup}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func parsePointerGuardArgs(args []string) (uint32, string, error) {
	if len(args) != 2 {
		return 0, "", errors.New("usage: winuse " + PointerGuardCommand + " <parent-pid> <event-prefix>")
	}
	pid, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || pid == 0 {
		return 0, "", fmt.Errorf("%s: bad parent pid %q", PointerGuardCommand, args[0])
	}
	if !strings.HasPrefix(args[1], `Local\winuse-pointer-`) {
		return 0, "", fmt.Errorf("%s: bad event prefix %q", PointerGuardCommand, args[1])
	}
	return uint32(pid), args[1], nil
}

// RunPointerGuard is the watchdog process (PointerGuardCommand): it
// returns only after the pointer is visible again.
func RunPointerGuard(args []string) int {
	pid, prefix, err := parsePointerGuardArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	parent, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return 1
	}
	defer windows.CloseHandle(parent)
	var ev [4]windows.Handle
	for i, suffix := range guardEventSuffixes {
		name, _ := windows.UTF16PtrFromString(prefix + suffix)
		h, err := windows.OpenEvent(windows.SYNCHRONIZE|windows.EVENT_MODIFY_STATE, false, name)
		if err != nil {
			return 1
		}
		defer windows.CloseHandle(h)
		ev[i] = h
	}
	windows.SetEvent(ev[guardReady])

	hidden, tripped := false, false
	var since time.Time
	for {
		want, timeout := ev[guardHide], uint32(windows.INFINITE)
		switch {
		case hidden:
			want = ev[guardShow]
			timeout = uint32(max(pointerHiddenMax-time.Since(since), 0) / time.Millisecond)
		case tripped:
			want = ev[guardShow]
		}
		r, err := windows.WaitForMultipleObjects([]windows.Handle{parent, ev[guardQuit], want}, false, timeout)
		switch {
		case err == nil && r == windows.WAIT_OBJECT_0+2:
			switch {
			case hidden:
				restoreSystemCursors()
				hidden = false
			case tripped:
				tripped = false
			default:
				hidden = blankSystemCursors()
				since = time.Now()
			}
		case err == nil && r == uint32(windows.WAIT_TIMEOUT):
			restoreSystemCursors()
			hidden, tripped = false, true
		default:
			if hidden {
				restoreSystemCursors()
			}
			return 0
		}
	}
}

func pointerMarkerPath() string {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "winuse", pointerMarkerName)
}

func blankSystemCursors() bool {
	if LiveDesktopGuard() != nil {
		return false
	}
	if p := pointerMarkerPath(); p != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(strconv.Itoa(os.Getpid())), 0o644)
	}
	and := make([]byte, 32*32/8)
	for i := range and {
		and[i] = 0xFF
	}
	xor := make([]byte, 32*32/8)
	hMod, _, _ := procGetModuleHandleW.Call(0)
	blank, _, _ := procCreateCursor.Call(hMod, 0, 0, 32, 32, uintptr(unsafe.Pointer(&and[0])), uintptr(unsafe.Pointer(&xor[0])))
	if blank == 0 {
		restoreSystemCursors()
		return false
	}
	defer procDestroyCursor.Call(blank)
	for _, id := range systemCursorIDs {
		// SetSystemCursor takes ownership of (and destroys) the cursor it is
		// given, so each id gets its own copy.
		if c, _, _ := procCopyIcon.Call(blank); c != 0 {
			if r, _, _ := procSetSystemCursor.Call(c, id); r == 0 {
				procDestroyCursor.Call(c)
			}
		}
	}
	return true
}

func restoreSystemCursors() {
	if LiveDesktopGuard() != nil {
		return
	}
	procSystemParametersInfoW.Call(spiSetCursors, 0, 0, 0)
	if p := pointerMarkerPath(); p != "" {
		_ = os.Remove(p)
	}
}

// repairPointer restores the cursors when a pointer guard died while the
// pointer was hidden and its helper died with it.
func repairPointer() {
	p := pointerMarkerPath()
	if p == "" {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	if pointerMarkerStale(string(data), processAlive) {
		log.Printf("restoring the system cursors a pointer guard left hidden")
		restoreSystemCursors()
	}
}

func pointerMarkerStale(content string, alive func(pid uint32) bool) bool {
	pid, err := strconv.ParseUint(strings.TrimSpace(content), 10, 32)
	return err != nil || !alive(uint32(pid))
}

func processAlive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, err := windows.WaitForSingleObject(h, 0)
	return err == nil && ev == uint32(windows.WAIT_TIMEOUT)
}
