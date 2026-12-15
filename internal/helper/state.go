package helper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hoangvu12/winuse/internal/apps"
	"image"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hoangvu12/winuse/internal/browser"
	"github.com/hoangvu12/winuse/internal/extract"
	"github.com/hoangvu12/winuse/internal/keys"
	"github.com/hoangvu12/winuse/internal/notes"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/shot"
	"github.com/hoangvu12/winuse/internal/uia"
	"github.com/hoangvu12/winuse/internal/wgc"
	"github.com/hoangvu12/winuse/internal/win"
	"github.com/hoangvu12/winuse/internal/wstate"
)

// TreeReader reads one Window's tree through UI Automation on the helper's
// locked COM thread. The real implementation is uia.Client; tests fake it
// with recorded trees (seam 2 at the command level).
type TreeReader interface {
	Capture(ctx context.Context, hwnd uint64, title, app string, budget time.Duration) (*wstate.Tree, error)
}

// ElementPointer is the element-side half of Actions: resolving an
// Element Index of a Window's latest Window State to the screen point to
// inject input at (scrolling the Element into view, clickable point or
// bounds centre), on the UIA worker. The real implementation is
// *uia.Client (Actions defaults to Trees when it is one); later Action
// tickets add their own element work as separate interfaces type-asserted
// from Services.Actions (ticket 07's ElementActor in setvalue.go: set
// value, secondary actions) rather than widening this one.
type ElementPointer interface {
	ElementPoint(ctx context.Context, hwnd uint64, index int) (uia.Point, error)
}

// EscWatch is the helper's Esc-stop service (ticket 12): Arm and Disarm
// bracket every scope the user can stop with the physical Esc key (an
// Action, a Batch, a launch wait — nestable), and Stopped reports whether
// the user pressed it inside the scope (cleared when the outermost scope
// ends, so a stop never leaks into the next command). The real watcher is
// *win.EscWatcher — the low-level keyboard hook on the UI thread;
// CommandsWith installs a no-op when there is none (offline tests, a
// helper whose hook could not start), so every command still runs.
type EscWatch interface {
	Arm()
	Disarm()
	Stopped() bool
}

// Services carries the commands' dependencies so tests can inject fakes
// (the desktop enumeration, the tree source and the Action pipeline's
// Win32 steps); zero values fall back to the real ones.
type Services struct {
	recent  *recentActions
	Windows func() ([]win.WindowInfo, error) // visible Windows; nil: the live desktop
	Trees   TreeReader                       // nil: a real UI Automation client (lazy COM)
	Budget  time.Duration                    // tree-read time limit; 0: uia.DefaultTreeBudget

	// The Action pipeline (ticket 05). Nil values fall back to the real
	// Win32 implementations; tests fake them so offline tests never
	// activate a window or inject input.
	Locked    func() (locked bool, desktop string)                                     // locked-desktop refusal
	Integrity func(win.WindowInfo) error                                               // administrator-Window refusal
	Activate  func(hwnd uint64) error                                                  // foreground activation + verification
	Actions   ElementPointer                                                           // element-side Action work (UIA worker); a HeadlessActor too routes Element Actions Headless
	Click     func(target uint64, x, y int32, button win.MouseButton, count int) error // SendInput click

	// The Headless Actions (ADR 0010, headless.go). Ready replaces the
	// activation: it refuses a Window that cannot take a pattern call
	// without the foreground (a modal dialog, minimized); nil falls back to
	// win.HeadlessReady. Cursor is the Agent Cursor that shows a Headless
	// Action instead of the banner; nil means no cursor (offline tests, a
	// helper whose cursor could not start). The real one is
	// *win.AgentCursor, wired by Main.
	Ready  func(hwnd uint64) error
	Cursor Cursor

	// Keyboard input (ticket 06). Nil values fall back to the real
	// SendInput implementations; tests fake them. stopped is the Esc-stop
	// checkpoint (ticket 12), polled between typing batches.
	TypeText  func(text string, stopped func() bool) error // Unicode key-event typing
	PressKeys func(chord keys.Chord) error                 // key or chord press (downs in order, ups in reverse)

	// The keyboard routes (ADR 0011, Decision 4; keyroute.go). KeyRoute is
	// the Window probe press-key and type-text route on, read after the
	// Window resolves and before anything is sent; nil (Services built
	// without defaultServices) keeps every key and text Headed.
	// DialogCommand posts a classic dialog's WM_COMMAND(id, BN_CLICKED);
	// EditState and ReplaceSel are the Headless type-text route into a
	// classic edit control. defaultServices fills the real ones; tests fake
	// them so offline tests never send a message.
	KeyRoute      func(hwnd uint64) win.KeyTarget                      // the dialog, its default and Cancel buttons, the focused control
	DialogCommand func(dialog uint64, id uint16, control uint64) error // PostMessage(WM_COMMAND)
	EditState     func(edit uint64) (win.EditState, error)             // WM_GETTEXTLENGTH and EM_GETSEL
	ReplaceSel    func(edit uint64, text string) error                 // SendMessageTimeout(EM_REPLACESEL, TRUE)

	// select-text's classic edit route (headless-max ticket 10,
	// selecttext.go): EditControl reads the window behind an Element's
	// NativeWindowHandle, SetEditSel selects in it; EditState (above) reads
	// the length and the selection back. Nil values fall back to the real
	// calls; tests fake them so offline tests never send a message.
	EditControl func(hwnd uint64) win.Control           // class, style and enabled state, never the text
	SetEditSel  func(edit uint64, start, end int) error // SendMessageTimeout(EM_SETSEL, start, end)

	// invoke-menu's classic menu bar route (headless-max ticket 08,
	// invokemenu.go): MenuBar reads the Window's menu bar, ReadMenu one
	// menu's items, InitMenuPopup lets the App update a submenu before it
	// is read, MenuItemRect places the Agent Cursor on the bar item, and
	// MenuCommand posts the command. Nil values fall back to the real
	// calls; tests fake them so offline tests never send a message.
	MenuBar       func(hwnd uint64) uint64                    // GetMenu: 0 when the Window has no classic menu bar
	ReadMenu      func(menu uint64) ([]win.MenuItem, error)   // the items of one HMENU, by position
	InitMenuPopup func(hwnd, submenu uint64, pos int) error   // SendMessageTimeout(WM_INITMENUPOPUP)
	MenuItemRect  func(hwnd uint64, pos int) (win.Rect, bool) // GetMenuItemRect of a menu bar item
	MenuCommand   func(hwnd uint64, id uint16) error          // PostMessage(WM_COMMAND, MAKEWPARAM(id, 0))

	// The ContextMenu Secondary Action (headless-max ticket 09,
	// contextmenu.go): PostContextMenu opens a classic control's menu,
	// PopupMenu and MenuOwner read an open `#32768` (with ReadMenu above),
	// PostMenuKey posts an item's mnemonic to it, CancelMenu closes it
	// through its owner, and PostMenuEscape closes a menu with Escape.
	// Menus holds the menu each Agent's own Action opened, for the close
	// on its next Action elsewhere (defaultServices creates it). Nil
	// values fall back to the real calls; tests fake them.
	PostContextMenu func(control uint64) error               // PostMessage(WM_CONTEXTMENU, control, -1)
	PopupMenu       func(menu uint64) uint64                 // SendMessageTimeout(MN_GETHMENU): 0 when unreadable
	MenuOwner       func(menu uint64) uint64                 // GetGUIThreadInfo hwndMenuOwner: 0 outside menu mode
	PostMenuKey     func(menu uint64, key rune) (int, error) // WM_KEYDOWN, WM_KEYUP of a mnemonic
	CancelMenu      func(owner uint64) error                 // SendMessageTimeout(WM_CANCELMODE)
	PostMenuEscape  func(menu uint64) (int, error)           // Escape to the menu, or a PopupHost's input windows
	Menus           *agentMenus

	// Posted Keys (ADR 0011, Decision 5; keyroute.go): press-key and
	// type-text with `post`. Each returns how many messages it posted, so
	// a failure can tell "nothing was sent" from a partial post. Nil values
	// fall back to the real PostMessage calls; tests fake them.
	PostKeys func(target uint64, chord keys.Chord) (int, error) // WM_KEYDOWN in order, WM_KEYUP in reverse
	PostText func(target uint64, text string) (int, error)      // WM_CHAR per UTF-16 unit
	// PostChord posts a chord with modifiers through attached key state
	// (headless-max ticket 07, win.PostChord); nil falls back to the real
	// one.
	PostChord func(top, target uint64, plan win.ChordPlan) (int, error)

	// Posted Clicks and posted wheel scrolls (headless-max ticket 12,
	// postclick.go): ChildAtPoint finds the control under a screen point
	// from the target Window down; PostClick and PostWheel post to it and
	// return how many messages they posted. Nil values fall back to the
	// real Win32 calls; tests fake them so offline tests never post.
	ChildAtPoint func(top uint64, sx, sy int32) (hwnd uint64, cx, cy int32, class string)
	PostClick    func(target uint64, cx, cy int32, button win.MouseButton, count int, mods win.Modifiers) (int, error)
	PostWheel    func(target uint64, sx, sy, dx, dy int32, mods win.Modifiers) (int, error)

	// HoldModifiers holds the modifier keys of a Headed click or wheel
	// with SendInput and returns their release (desktop-parity ticket 06,
	// modifiers.go). Nil falls back to win.HoldModifiers; tests fake it so
	// offline tests never send input.
	HoldModifiers func(m win.Modifiers) (release func() error, err error)

	// The Chromium and Electron message route (headless-max ticket 20,
	// chromium.go): text and one key inside the activation pair, clicks as
	// mouse messages, all sent to the top-level Chrome_WidgetWin_1; each
	// returns how many messages it sent. Nil values fall back to the real
	// Win32 calls; tests fake them so offline tests never send.
	ChromiumText  func(top uint64, text string, stopped func() bool) (int, error)
	ChromiumKey   func(top uint64, k keys.Key) (int, error)
	ChromiumClick func(top uint64, sx, sy int32, button win.MouseButton, count int) (int, error)

	// The Esc stop (ticket 12): nil falls back to a no-op (no physical-Esc
	// stopping); tests fake it with a latch they can press.
	Esc EscWatch
	// The screenshot services (tickets 08 and 09). Nil values fall back
	// to the real ones; tests fake them so offline tests never capture the
	// screen. Screenshots and zoom are headless by default (ADR 0011):
	// CaptureHeadless, after Minimized refuses a minimized Window. Capture
	// is the full chain that --headed runs after activation.
	Capture         func(hwnd uint64) (shot.Frame, error)  // the full chain (Windows.Graphics.Capture → region → PrintWindow)
	CaptureHeadless func(hwnd uint64) (shot.Frame, error)  // the headless chain (Windows.Graphics.Capture → PrintWindow)
	Minimized       func(hwnd uint64) bool                 // the Window is minimized: nothing to capture headless
	Shots           *shot.Store                            // per-Window latest screenshot mappings (`@x,y`, zoom)
	FrameOrigin     func(hwnd uint64) (image.Point, error) // the Window's extended frame bounds top-left, read fresh at Action time
	// PageContent is a Chromium Window's web content area on the screen
	// (win.ChromiumContentRect): the Agent Cursor's page-to-screen origin,
	// before the UIA document Element (browser-ux 04). Nil asks UIA alone.
	PageContent func(hwnd uint64) (win.Rect, bool)

	// The pointer input (ticket 10). Nil values fall back to the real
	// SendInput implementations; tests fake them. dx/dy are Codex's
	// scroll amounts (positive right/down, wheel units — the win layer
	// flips the vertical to wheel semantics). Drag's stopped is the abort
	// checkpoint between its interpolation steps (the Esc stop or the
	// request's deadline, finding 10); drop holds the button down at the
	// end point first (--drop-delay, desktop-parity 13).
	Scroll func(target uint64, x, y, dx, dy int32) error                                            // wheel scroll at a point
	Drag   func(target uint64, fx, fy, tx, ty int32, drop time.Duration, stopped func() bool) error // left-button drag, from point to point
	Hover  func(target uint64, x, y int32) error                                                    // move the pointer and leave it there

	// Polite real input (multi-agent ticket 08, polite.go): the user's
	// input quiet time, a WM_NULL round trip, the cursor's read and
	// put-back, and the release of held keys and buttons. Nil values fall
	// back to the real ones, which read nothing and send nothing inside a
	// test binary; tests fake them.
	InputIdle   func() time.Duration
	SyncWindow  func(hwnd uint64) error
	CursorPos   func() (x, y int32, ok bool)
	PutCursor   func(x, y int32) error
	ReleaseHeld func() (int, error)
	// AllWindows lists every visible top-level Window, popup menus
	// included (win.Collect, set by Main): polite.go's check for what an
	// Action left open. Nil: unchecked, as in the offline tests.
	AllWindows func() ([]win.WindowInfo, error)
	polite     *politeState

	// The Window Actions (ADR 0011, windowactions.go). Nil values fall
	// back to the real non-activating Win32 calls; tests fake them so
	// offline tests never place or close a real Window. Minimized (above)
	// is their iconic probe too. Sleep paces their verification polls;
	// tests fake it so a poll runs instantly.
	RestoreWindow     func(hwnd uint64) error                      // ShowWindowAsync(SW_SHOWNOACTIVATE)
	MinimizeWindow    func(hwnd uint64) error                      // ShowWindowAsync(SW_SHOWMINNOACTIVE)
	MoveWindow        func(hwnd uint64, x, y int32) error          // SetWindowPos: visible frame top-left, no activation, no z-order change
	ResizeWindow      func(hwnd uint64, width, height int32) error // SetWindowPos: visible frame size, no activation, no z-order change
	CloseWindow       func(hwnd uint64) error                      // PostMessage(WM_CLOSE)
	WindowFrame       func(hwnd uint64) (win.Rect, error)          // the visible frame (extended frame bounds) move and resize set
	Maximized         func(hwnd uint64) bool                       // IsZoomed
	RestoresMaximized func(hwnd uint64) bool                       // WPF_RESTORETOMAXIMIZED: the minimized Window was maximized
	WindowOpen        func(hwnd uint64) bool                       // the Window still exists and is visible
	Foreground        func() uint64                                // GetForegroundWindow: restore-window's and launch-app's self-activation check
	WindowPID         func(hwnd uint64) uint32                     // the Window's process: another Window of the same App
	Sleep             func(d time.Duration)                        // the verification polls' pause; nil: time.Sleep
	// MaximizeWindow is maximize-window's call (desktop-parity ticket 11),
	// ShowWindowAsync(SW_MAXIMIZE): it activates, so it runs only after the
	// Headed pipeline's activation.
	MaximizeWindow func(hwnd uint64) error

	// StartApp starts a resolved App for launch-app with a non-activating
	// show state (headless-max ticket 01). Nil falls back to apps.StartApp;
	// tests fake it so offline tests never start a process. launch-app's
	// Window polls use Windows, Foreground and Sleep above.
	StartApp func(spec apps.Spec, opts win.LaunchOptions) (pid uint32, err error)

	// OpenProcess opens one process of an App for close-app (desktop-parity
	// ticket 10, closeapp.go), to wait for its exit and, with terminate, to
	// end it under --force. Nil falls back to win.OpenAppProcess; tests
	// fake it so offline tests never open or end a process. close-app's
	// closes and polls use CloseWindow, WindowOpen and Sleep above.
	OpenProcess func(pid uint32, terminate bool) (AppProcess, error)

	// The Windows an Action opened (desktop-parity 02, opened.go):
	// Surfaces lists every visible top-level window, unfiltered, menus and
	// popups included (win.Collect), for the before-and-after diff and for
	// resolving a reported menu's Window ID. Nil falls back to win.Collect,
	// which refuses inside an offline test binary (the diff is then
	// skipped); tests fake it.
	Surfaces func() ([]win.WindowInfo, error)
	// WatchApp watches the target's App while an Action settles (speed
	// ticket 01, ADR 0019): it hears the App's top-level windows show and
	// samples whether the App went quiet, so the settle looks as a Window
	// shows and stops once the App is quiet. Nil falls back to
	// win.WatchApp, which refuses inside an offline test binary (the
	// settle then polls its full 300 ms); tests fake it.
	WatchApp func(target win.WindowInfo) (AppWatch, error)

	// The in-control indicator (ticket 13): raised over the target Window
	// for the duration of every Action, click-through, never focused, and
	// hidden around every capture. Nil means no indicator (offline tests;
	// a helper whose indicator could not start). The real one is
	// *win.Overlay, wired by Main; the Esc keyboard hook of ticket 12 will
	// join its UI thread.
	Overlay Overlay

	// The Browser Connections (browser.go, browser merge ticket 01): one
	// persistent connection per browser for the helper's lifetime. Nil
	// falls back to a *browser.Manager over browser.Live, which probes and
	// dials nothing until a browser command runs (and refuses to in a test
	// binary); helper.Main wires its own so it can close it on exit.
	Browser BrowserService
	// Pages reads a browser Window's Page through its Browser Connection,
	// for the one Window State of a browser Window (pagestate.go, browser
	// merge ticket 04). Nil falls back to a reader over Browser; tests
	// fake it with recorded reads.
	Pages PageReader

	// The status probes (desktop parity ticket 16, status.go), all
	// read-only. Started is when the helper started and Now the clock its
	// uptime is read on; OwnIntegrity, DPIAwareness and WindowsBuild read
	// the helper process and the machine. Nil and zero values fall back to
	// the real ones (Started: when CommandsWith ran, at helper start);
	// Locked (above) is the desktop probe. Tests fake them.
	Started      time.Time
	Now          func() time.Time
	OwnIntegrity func() (uint32, error) // the helper's integrity level RID
	DPIAwareness func() string          // the helper's DPI awareness, named
	WindowsBuild func() string          // the Windows build, named
	// Agents remembers the Agents the helper served (agents.go,
	// multi-agent ticket 02) for the status report; nil: a fresh log.
	Agents *agentLog

	// The clipboard (desktop parity ticket 01, clipboard.go). Nil falls
	// back to the live *win.Clipboard, one per helper, so an abandoned
	// read refuses the clipboard commands after it; tests fake it.
	Clipboard ClipboardService

	// The displays (desktop parity ticket 08, display.go). Displays lists
	// the monitors; CaptureDisplay captures one, through
	// Windows.Graphics.Capture, then its screen region, with the indicator
	// and the Agent Cursor hidden. Nil falls back to the real ones; tests
	// fake them so offline tests never capture the screen.
	Displays       func() ([]win.Display, error)
	CaptureDisplay func(d win.Display) (shot.Frame, error)

	// PostOverflowEscape closes the open tray overflow (desktop parity
	// ticket 09, shell.go): Escape posted to its XAML island's input
	// windows, returning how many messages were posted. Nil falls back to
	// win.PostOverflowEscape; tests fake it.
	PostOverflowEscape func(hwnd uint64) (int, error)
	// ShellKind names the shell surface a Window ID is from its class and
	// process ("" for any other window), the shell guard's first, cheap
	// check. Nil falls back to win.ShellKindOf, which answers "" inside a
	// go test binary; tests fake it.
	ShellKind func(hwnd uint64) string

	// The lanes (multi-agent ticket 06, lanes.go) replace the one action
	// gate: a lane per UI thread for Headless and Posted Actions, a lane per
	// browser Window's Page for Page Actions, and one desktop lane for
	// Headed Actions and the commands that name no Window. Created by
	// defaultServices so one helper shares them; reads take none.
	// WindowThread reads a Window's UI thread (nil: the Window's own lane);
	// LaneWait is how long a request waits for its lanes (0: 12 s, clamped
	// by its budget).
	lanes        *laneManager
	WindowThread func(hwnd uint64) uint32
	LaneWait     time.Duration

	// WindowHung tells that a Window's UI thread is not responding
	// (multi-agent ticket 07, hung.go): an Action on it is refused with
	// nothing sent. Nil checks nothing.
	WindowHung func(hwnd uint64) bool

	// The Window identity check (multi-agent ticket 09, identity.go):
	// WindowIdentity reads what a Window ID names now (its process, that
	// process's start time, its class); windowIDs records what each one
	// named when it was listed or read, shared by every agent. Nil
	// WindowIdentity falls back to win.WindowIdentity, which refuses inside
	// an offline test binary (nothing is then checked); tests fake it.
	WindowIdentity func(hwnd uint64) (win.WindowOwner, bool)
	windowIDs      *windowRecords

	// notifications is what each Agent's notification numbers stand for
	// (desktop parity ticket 18, notifications.go); nil: a fresh log.
	notifications *notificationLog

	// Tab targets (background-tabs, ADR 0017, tabtarget.go): the Tabs held
	// alive for the Agents working in them, and each Agent's Window States
	// of its Tab targets. Created by defaultServices.
	tabHolds  *tabHolds
	tabStates *tabStateStore

	// assetBlocks are the Tabs tab new opened and what each blocking Tab
	// blocks (assets.go, bladebro-ideas 28). Created by defaultServices.
	assetBlocks *assetBlocks

	// The Notes a Window State shows (ADR 0024, windownotes.go): NoteStore
	// opens the Notes store, nil showing none (offline tests that do not
	// set a temp store; Main wires notes.Default); notesSeen is the keys
	// each Agent's reads covered, created by defaultServices.
	NoteStore func() (*notes.Store, error)
	notesSeen *notesSeen
}

// CommandsWith builds the command registry over the given services.
// Commands() wires the real ones.
//
// Commands that activate a Window, inject input or show the overlay are
// serialized on the helper-wide action gate (finding 11): one winuse
// command controls the desktop at a time, exactly what codex-parity's
// "one request at a time" promises. Observation-only commands —
// list-windows, get-window, list-apps, the plain tree read, record-tree,
// launch-app, list-displays, status — stay concurrent; get-window-state's --screenshot branch
// and zoom join the serialized set inside their handlers.
func CommandsWith(s Services) map[string]Command {
	s = defaultServices(s)
	// The indicator's brackets nest (finding 12): a Batch brackets its
	// whole run and the steps' own brackets ride inside without hiding
	// the indicator between Actions. Wrapping before the commands are
	// built wires every bracket (and every capture's HideWhile) through
	// the nesting.
	if s.Overlay != nil {
		s.Overlay = newBracketOverlay(s.Overlay)
	}
	// The Start-apps listing is shared by list-apps and launch-app and
	// cached for the helper's lifetime (it is a ~1 s PowerShell call).
	store := &apps.StoreSource{Run: apps.GetStartApps}
	cmds := map[string]Command{
		"list-windows":             listWindows(s),
		"get-window":               getWindow(s),
		"get-window-state":         func(ctx context.Context, args json.RawMessage) (string, *Error) { return getWindowState(s, ctx, args) },
		"find":                     find(s),
		"record-tree":              func(ctx context.Context, args json.RawMessage) (string, *Error) { return recordTree(s, ctx, args) },
		"zoom":                     zoom(s),
		"click":                    click(s),
		"activate-window":          activateWindow(s),
		"restore-window":           restoreWindow(s),
		"minimize-window":          minimizeWindow(s),
		"move-window":              moveWindow(s),
		"resize-window":            resizeWindow(s),
		"close-window":             closeWindow(s),
		"type-text":                typeText(s),
		"press-key":                pressKey(s),
		"set-value":                setValue(s),
		"perform-secondary-action": performSecondaryAction(s),
		"scroll":                   scroll(s),
		"select-text":              selectText(s),
		"invoke-menu":              invokeMenu(s),
		"drag":                     drag(s),
		"hover":                    hover(s),
		"list-apps":                listApps(store),
		"launch-app":               launchApp(s, store),
		"close-app":                closeApp(s),
		StatusCommand:              statusCommand(s),
		"maximize-window":          maximizeWindow(s), // windowactions.go, desktop-parity ticket 11
	}
	// The Batch dispatches its steps to the other commands, and brackets
	// itself as one armed Esc scope and one overlay bracket around them
	// (batch.go, tickets 11 and 12, finding 12). It dispatches to the raw
	// step commands: the batch as a whole is serialized below, and the
	// action gate is not reentrant.
	s.noteShell(cmds) // shell.go, desktop parity ticket 09: the Batch's steps too
	cmds["batch"] = batch(cmds, s)
	// The Browser Connection commands (browser.go).
	for name, cmd := range browserCommands(s) {
		cmds[name] = cmd
	}
	// The tab commands (tabs.go, browser merge ticket 07).
	for name, cmd := range tabCommands(s) {
		cmds[name] = cmd
	}
	// The page-only Actions (pagecommands.go, browser merge ticket 06).
	for name, cmd := range pageCommands(s) {
		cmds[name] = cmd
	}
	cmds["read"] = pageRead(s) // read.go, bladebro-ideas ticket 25
	// The clipboard's Desktop commands (clipboard.go, desktop parity
	// ticket 01): serialized below like the Actions.
	for name, cmd := range clipboardCommands(s) {
		cmds[name] = cmd
	}
	// The displays' Desktop commands (display.go, desktop parity ticket
	// 08): list-displays only reads; screenshot is serialized like the
	// Window screenshot, since it hides the indicator and the cursor.
	cmds["list-displays"] = listDisplays(s)
	cmds["screenshot"] = displayScreenshot(s)
	cmds["extract"] = extractCommand(s) // extract.go: a Page's or a native list's rows as JSON, reads only
	cmds["logs"] = logsCommand(s)       // logs.go: a Tab's failed requests and CSP errors, reads only
	// The notifications' Desktop commands (notifications.go, desktop parity
	// ticket 18): list-notifications only reads; the two actions take the
	// desktop lane below. open-shell (openshell.go) is Headed only.
	cmds["list-notifications"] = listNotifications(s)
	cmds["notification-action"] = notificationAction(s)
	cmds["notification-dismiss"] = notificationDismiss(s)
	cmds["open-shell"] = openShell(s)
	// The Notes (notes.go, ADR 0024): they read and write notes.json only.
	for name, cmd := range noteCommands(s) {
		cmds[name] = cmd
	}

	// The serialized registry: every control-path command runs alone, the
	// Actions that can open a Window report it (opened.go), and so does an
	// Action whose App took the foreground (selfactivation.go). The Batch
	// keeps the raw step commands, so it reports once around all its steps.
	// Every command but status records the Agent it ran for (agents.go).
	out := make(map[string]Command, len(cmds))
	for name, cmd := range cmds {
		switch {
		case name == "wait":
			cmd = s.waitGated(cmd) // waits.go: a desktop wait only reads, a Page wait is serialized
		case !observationOnlyCommand(name):
			// The Window identity check runs once the command holds the
			// gate, before anything else looks at the Window (identity.go).
			// A hung App is refused next (hung.go), before anything is sent;
			// then the menu the Agent left open closes (contextmenu.go).
			cmd = s.laned(name, s.checkWindow(s.refuseHung(s.closeLeftMenu(name, s.measureAction(name, s.reportAfter(name, cmd))))))
			// A refusal that may pass on its own (a disabled Element, a modal
			// dialog, a reference not found yet) waits briefly outside the
			// lanes, then the command runs again on them (briefwait.go).
			cmd = s.briefWaited(name, cmd)
		default:
			cmd = s.recordReads(name, cmd) // identity.go: what a read Window ID names
		}
		// --observe reads the Window once the command released its lanes
		// (observe.go, speed observe); another command refuses the flag.
		cmd = s.observed(name, cmd)
		if name != StatusCommand {
			cmd = s.tracked(name, cmd)
		}
		cmd = s.tracedWindow(cmd)      // a traced run names its Window (trace.go, desktop-parity ticket 19)
		cmd = s.tabTargeted(name, cmd) // a <window>:<tab> target runs on its Tab (tabtarget.go, ADR 0017)
		if name != "wait" && !observationOnlyCommand(name) {
			cmd = actionDelivered(cmd) // delivery.go: an Action's failure says whether it was sent
		}
		out[name] = cmd
	}
	return out
}

// observationOnlyCommand reports whether a command never activates a
// Window, injects input or shows the overlay, so it may run concurrently
// with a serialized one (finding 11). get-window-state is listed here for
// its plain tree read; its --screenshot branch serializes inside the
// handler. launch-app starts a process and watches for its Window — it
// injects nothing. The browser-* commands start, connect to and close
// browsers without touching the desktop's input, and can wait a minute or
// more for the user (an approval prompt, the inspect toggle, a profile
// copy), so they never hold the action gate; the manager serializes its
// own dials.
func observationOnlyCommand(name string) bool {
	switch name {
	case "list-windows", "get-window", "list-apps", "get-window-state", "find", "record-tree", "launch-app",
		"tab-list",      // reads a browser Window's Tabs only (tabs.go)
		"list-displays", // a Desktop command that only reads the monitors (display.go)
		"extract",       // reads a Page's rows in an isolated world, or a native list's (extract.go)
		"logs",          // reads a Tab's log, which winuse keeps (logs.go)
		StatusCommand:   // read-only probes (status.go): never waits behind an Action
		return true
	case "list-notifications": // a Desktop command that only reads the toast banners (notifications.go)
		return true
	}
	// The note commands touch no Window (notes.go); the store has its own lock.
	return strings.HasPrefix(name, "browser-") || strings.HasPrefix(name, "note-")
}

// WaitingEscWatch is the Esc service's side of stopping requests that wait
// for their turn (multi-agent 05): *win.EscWatcher. An EscWatch that does
// not implement it (the test fakes, the no-op) stops only running work.
type WaitingEscWatch interface {
	BeginWait() uint64
	EndWait()
	StoppedSince(gen uint64) bool
}

var _ WaitingEscWatch = (*win.EscWatcher)(nil)

// escWaitPoll is how often a waiting request looks for the user's Esc.
const escWaitPoll = 25 * time.Millisecond

// gateWait is one request's wait for its lanes (lanes.go).
type gateWait struct {
	esc   WaitingEscWatch // nil: no waiting stops
	gen   uint64
	ended bool
}

// beginWait starts a request's wait: from here a press stops it.
func (s Services) beginWait() *gateWait {
	w := &gateWait{}
	if ew, ok := s.Esc.(WaitingEscWatch); ok {
		w.esc, w.gen = ew, ew.BeginWait()
	}
	return w
}

// acquireOr waits for one lane until the request's budget ends, the user
// presses Esc or limit fires: ok is false then, and timedOut says the
// limit fired. The waiting scope stays open across a request's lanes: the
// caller ends it (end).
func (w *gateWait) acquireOr(ctx context.Context, lane chan struct{}, limit <-chan time.Time) (ok, timedOut bool) {
	select {
	case lane <- struct{}{}:
		return true, false // a free lane is taken whatever the timers say
	default:
	}
	var tick <-chan time.Time
	if w.esc != nil {
		t := time.NewTicker(escWaitPoll)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case lane <- struct{}{}:
			return true, false
		case <-ctx.Done():
			return false, false
		case <-limit:
			return false, true
		case <-tick:
			if w.stopped() {
				return false, false
			}
		}
	}
}

// stopped reports whether the user pressed Esc since the wait began.
func (w *gateWait) stopped() bool {
	return w.esc != nil && w.esc.StoppedSince(w.gen)
}

// end leaves the waiting scope once.
func (w *gateWait) end() {
	if w.esc != nil && !w.ended {
		w.ended = true
		w.esc.EndWait()
	}
}

// noopEscWatch is the Esc service when there is no watcher: no armed
// scopes, no stops. Commands still run; the user just cannot stop them
// with Esc (a helper whose hook could not start logs it).
type noopEscWatch struct{}

func (noopEscWatch) Arm()          {}
func (noopEscWatch) Disarm()       {}
func (noopEscWatch) Stopped() bool { return false }

// defaultServices fills a Services' zero values with the real
// implementations: the desktop enumeration, the UIA client and budget, the
// Action pipeline's Win32 steps, and the screenshot chain —
// Windows.Graphics.Capture first (ticket 09), then the GDI fallbacks
// (region, PrintWindow).
func defaultServices(s Services) Services {
	if s.recent == nil {
		s.recent = &recentActions{pending: make(map[readTarget]recentAction)}
	}
	if s.Windows == nil {
		s.Windows = func() ([]win.WindowInfo, error) {
			all, err := win.Collect()
			if err != nil {
				return nil, err
			}
			return win.VisibleWindows(all), nil
		}
	}
	if s.Trees == nil {
		s.Trees = uia.New()
	}
	if s.Budget <= 0 {
		s.Budget = uia.DefaultTreeBudget
	}
	if s.Locked == nil {
		s.Locked = win.DesktopLocked
	}
	if s.Integrity == nil {
		s.Integrity = win.CheckWindowIntegrity
	}
	if s.Activate == nil {
		s.Activate = win.Activate
	}
	if s.Ready == nil {
		s.Ready = win.HeadlessReady
	}
	if s.Actions == nil {
		if ep, ok := s.Trees.(ElementPointer); ok {
			s.Actions = ep
		}
	}
	if s.Click == nil {
		s.Click = win.MouseClick
	}
	if s.TypeText == nil {
		s.TypeText = win.TypeText
	}
	if s.PressKeys == nil {
		s.PressKeys = win.PressChord
	}
	if s.KeyRoute == nil {
		s.KeyRoute = win.ProbeKeyTarget
	}
	if s.DialogCommand == nil {
		s.DialogCommand = win.PostDialogCommand
	}
	if s.EditState == nil {
		s.EditState = win.ReadEditState
	}
	if s.ReplaceSel == nil {
		s.ReplaceSel = win.ReplaceSelection
	}
	if s.EditControl == nil {
		s.EditControl = win.ReadControl
	}
	if s.SetEditSel == nil {
		s.SetEditSel = win.SetEditSelection
	}
	if s.MenuBar == nil {
		s.MenuBar = win.MenuBar
	}
	if s.ReadMenu == nil {
		s.ReadMenu = win.ReadMenu
	}
	if s.InitMenuPopup == nil {
		s.InitMenuPopup = win.InitMenuPopup
	}
	if s.MenuItemRect == nil {
		s.MenuItemRect = win.MenuBarItemRect
	}
	if s.MenuCommand == nil {
		s.MenuCommand = win.PostMenuCommand
	}
	if s.PostContextMenu == nil {
		s.PostContextMenu = win.PostContextMenu
	}
	if s.PopupMenu == nil {
		s.PopupMenu = win.PopupMenu
	}
	if s.MenuOwner == nil {
		s.MenuOwner = win.MenuOwner
	}
	if s.PostMenuKey == nil {
		s.PostMenuKey = win.PostMenuKey
	}
	if s.CancelMenu == nil {
		s.CancelMenu = win.CancelMenu
	}
	if s.PostMenuEscape == nil {
		s.PostMenuEscape = win.PostMenuEscape
	}
	if s.Menus == nil {
		s.Menus = newAgentMenus()
	}
	if s.PostKeys == nil {
		s.PostKeys = win.PostKeys
	}
	if s.PostText == nil {
		s.PostText = win.PostText
	}
	if s.PostChord == nil {
		s.PostChord = win.PostChord
	}
	if s.ChildAtPoint == nil {
		s.ChildAtPoint = win.ChildAtPoint
	}
	if s.PostClick == nil {
		s.PostClick = win.PostClick
	}
	if s.PostWheel == nil {
		s.PostWheel = win.PostWheel
	}
	if s.HoldModifiers == nil {
		s.HoldModifiers = win.HoldModifiers
	}
	if s.ChromiumText == nil {
		s.ChromiumText = win.SendChromiumText
	}
	if s.ChromiumKey == nil {
		s.ChromiumKey = win.SendChromiumKey
	}
	if s.ChromiumClick == nil {
		s.ChromiumClick = win.SendChromiumClick
	}
	if s.Esc == nil {
		s.Esc = noopEscWatch{}
	}
	if s.Scroll == nil {
		s.Scroll = win.MouseScroll
	}
	if s.Drag == nil {
		s.Drag = win.MouseDrag
	}
	if s.Hover == nil {
		s.Hover = win.MouseHover
	}
	if s.Shots == nil {
		s.Shots = shot.NewStore()
	}
	if s.Capture == nil || s.CaptureHeadless == nil || s.CaptureDisplay == nil {
		// The capture chains (spec, Observation details): Windows.Graphics
		// Capture first (ticket 09, Codex's method — falling back on any
		// failure, black frame or timeout), then the GDI fallbacks. The full
		// chain (--headed) tries the Window's screen region, then
		// PrintWindow; the headless chain (ADR 0011) only PrintWindow; a
		// display (desktop-parity ticket 08) falls back to its screen
		// region. All share one wgc method, which logs its captures into
		// the helper log. With an indicator or an Agent Cursor wired, every
		// method captures with them hidden (ticket 13, ADR 0010), so
		// winuse's own screenshots never contain them.
		wgcCapture := wgc.New()
		wgcCapture.Log = log.Printf
		if s.Capture == nil {
			s.Capture = shot.Chain{Methods: captureMethodsHiding(s.Overlay, s.Cursor, wgcCapture)}.CaptureWindow
		}
		if s.CaptureHeadless == nil {
			s.CaptureHeadless = shot.Chain{Methods: headlessCaptureMethods(s.Overlay, s.Cursor, wgcCapture)}.CaptureWindow
		}
		if s.CaptureDisplay == nil {
			s.CaptureDisplay = displayCapture(s.Overlay, s.Cursor, wgcCapture)
		}
	}
	if s.Displays == nil {
		s.Displays = win.ListDisplays
	}
	if s.Minimized == nil {
		s.Minimized = win.IsMinimized
	}
	if s.FrameOrigin == nil {
		s.FrameOrigin = win.FrameOrigin
	}
	if s.PageContent == nil {
		s.PageContent = win.ChromiumContentRect
	}
	if s.RestoreWindow == nil {
		s.RestoreWindow = win.RestoreNoActivate
	}
	if s.MinimizeWindow == nil {
		s.MinimizeWindow = win.MinimizeNoActivate
	}
	if s.MoveWindow == nil {
		s.MoveWindow = win.MoveNoActivate
	}
	if s.ResizeWindow == nil {
		s.ResizeWindow = win.ResizeNoActivate
	}
	if s.CloseWindow == nil {
		s.CloseWindow = win.PostClose
	}
	if s.WindowFrame == nil {
		s.WindowFrame = win.WindowFrame
	}
	if s.Maximized == nil {
		s.Maximized = win.IsMaximized
	}
	if s.RestoresMaximized == nil {
		s.RestoresMaximized = win.RestoresToMaximized
	}
	if s.WindowOpen == nil {
		s.WindowOpen = win.WindowOpen
	}
	if s.Foreground == nil {
		s.Foreground = win.ForegroundWindow
	}
	if s.WindowPID == nil {
		s.WindowPID = win.WindowPID
	}
	if s.InputIdle == nil {
		s.InputIdle = win.InputIdle
	}
	if s.SyncWindow == nil {
		s.SyncWindow = win.SyncWindow
	}
	if s.CursorPos == nil {
		s.CursorPos = win.CursorPos
	}
	if s.PutCursor == nil {
		s.PutCursor = win.PutCursor
	}
	if s.ReleaseHeld == nil {
		s.ReleaseHeld = win.ReleaseHeld
	}
	if s.polite == nil {
		s.polite = &politeState{}
	}
	if s.Sleep == nil {
		s.Sleep = time.Sleep
	}
	if s.MaximizeWindow == nil {
		s.MaximizeWindow = win.Maximize
	}
	if s.StartApp == nil {
		s.StartApp = apps.StartApp
	}
	if s.PostOverflowEscape == nil {
		s.PostOverflowEscape = win.PostOverflowEscape
	}
	if s.ShellKind == nil {
		s.ShellKind = win.ShellKindOf
	}
	if s.OpenProcess == nil {
		s.OpenProcess = openAppProcess
	}
	if s.Surfaces == nil {
		s.Surfaces = func() ([]win.WindowInfo, error) {
			// Read-only, but an offline test must not depend on the
			// user's desktop: the diff is skipped there.
			if err := win.LiveDesktopGuard(); err != nil {
				return nil, err
			}
			return win.Collect()
		}
	}
	if s.WatchApp == nil {
		s.WatchApp = func(target win.WindowInfo) (AppWatch, error) {
			w, err := win.WatchApp(target.ID)
			if err != nil {
				return nil, err
			}
			return w, nil
		}
	}
	if s.Browser == nil {
		s.Browser = browser.NewManager(browser.Live())
	}
	if s.Pages == nil {
		s.Pages = newLivePages(s.Browser, s.Maximized)
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Agents == nil {
		s.Agents = newAgentLog()
	}
	if s.Started.IsZero() {
		s.Started = s.Now()
	}
	if s.OwnIntegrity == nil {
		s.OwnIntegrity = func() (uint32, error) { return win.IntegrityLevel(0) }
	}
	if s.DPIAwareness == nil {
		s.DPIAwareness = win.DPIAwareness
	}
	if s.WindowsBuild == nil {
		s.WindowsBuild = win.WindowsBuild
	}
	if s.Clipboard == nil {
		s.Clipboard = win.NewClipboard()
	}
	if s.WindowIdentity == nil {
		s.WindowIdentity = win.WindowIdentity
	}
	if s.windowIDs == nil {
		s.windowIDs = newWindowRecords()
	}
	if s.notifications == nil {
		s.notifications = newNotificationLog()
	}
	if s.lanes == nil {
		s.lanes = newLaneManager()
	}
	if s.tabHolds == nil {
		s.tabHolds = newTabHolds()
	}
	if s.tabStates == nil {
		s.tabStates = newTabStateStore()
	}
	if s.assetBlocks == nil {
		s.assetBlocks = newAssetBlocks()
	}
	if s.notesSeen == nil {
		s.notesSeen = newNotesSeen()
	}
	if s.WindowThread == nil {
		s.WindowThread = win.WindowThreadID
	}
	if s.WindowHung == nil {
		s.WindowHung = win.WindowHung
	}
	return s
}

// windowRef is the shared argument shape of commands that name a Window.
type windowRef struct {
	Window     string `json:"window"`           // a Window ID, or an App name (exactly one Window)
	Screenshot bool   `json:"screenshot"`       // get-window-state --screenshot: capture and save a screenshot too
	Headed     bool   `json:"headed,omitempty"` // with --screenshot: activate, then capture through the full chain (ADR 0011)

	// The partial reads (desktop-parity 04, find.go): --root reads one
	// Element's subtree (--depth levels, --interactive Elements only);
	// --skeleton the whole Window three levels deep.
	Root        string `json:"root,omitempty"`
	Depth       int    `json:"depth,omitempty"`
	Interactive bool   `json:"interactive,omitempty"`
	Skeleton    bool   `json:"skeleton,omitempty"`

	// The output budgets of a full read (speed 05, views.go):
	// --interactive and --depth above, --compact, --max-chars N and --out
	// <file> (an absolute path) shape what is printed of the Window State,
	// which is stored whole. MaxChars nil is the default cap (speed 13,
	// defaultMaxChars), 0 no cap; Full prints Codex's text byte for byte.
	Compact  bool   `json:"compact,omitempty"`
	MaxChars *int   `json:"max_chars,omitempty"`
	Out      string `json:"out,omitempty"`
	Full     bool   `json:"full,omitempty"`
	// Visible prints only the Elements on screen: a Page's scrolled-away
	// Elements are left out (wstate.View.Visible).
	Visible bool `json:"visible,omitempty"`
	// URLs prints a Page link's URL after its line (--urls,
	// bladebro-ideas 01; wstate.View.URLs). Not with Full.
	URLs bool `json:"urls,omitempty"`
	// MarkOffscreen prints every Element and marks the off-screen ones
	// (wstate.View.MarkOffscreen): winuse run's read; no CLI flag.
	MarkOffscreen bool `json:"mark_offscreen,omitempty"`

	// Diff prints what changed since the Agent's latest Window State of
	// the Window, as --observe=diff does (reliability-council 10, ADR
	// 0021): a full read only, under the same budgets.
	Diff bool `json:"diff,omitempty"`
}

// getWindowState answers `winuse get-window-state <window>`: the resolved
// Window's State as Codex's depth-first, indented, numbered tree. A read
// that hits the tree budget returns the partial tree with a note. With
// --screenshot (screenshot.go), the Window is captured without activation
// (activated first under --headed), the image saved scaled (to the
// model's image budget, shot.FitScale; JPEG q80) with its path printed and
// its mapping recorded for `@x,y` references and zoom regions. The output
// budgets (views.go) shape what is printed of the tree; --diff prints what
// changed since the Agent's latest Window State of the Window instead.
func getWindowState(s Services, ctx context.Context, args json.RawMessage) (out string, failure *Error) {
	var a windowRef
	if err := parseArgs(args, &a); err != nil {
		return "", Fail("get-window-state: "+err.Error(), "run winuse get-window-state <window> [--screenshot] [--timeout <seconds>]")
	}
	if ferr := windowStateInput(a); ferr != nil {
		return "", ferr
	}
	ctx = uia.WithSettle(ctx, stateSettle(ctx))
	w, rerr := resolveWindow(s, a.Window)
	if rerr != nil {
		return "", rerr
	}
	note := s.beforeRead(ctx, w)
	defer func() {
		if failure == nil {
			out += note
		}
	}()
	if out, serr, ok := windowStateShape(s, ctx, w, a); ok {
		if serr != nil {
			return out, serr
		}
		// A partial read merges no Page: a browser Window covers its App's
		// Notes only, and its site's on its next full read.
		return s.stateWithNotes(ctx, a, s.stateNoteKeys(w, ""), func(windowRef) (string, *Error) { return out, nil })
	}
	if a.Screenshot {
		// The screenshot path captures with the indicator and the Agent
		// Cursor hidden, and activates under --headed: serialize it like an
		// Action (finding 11), while the plain tree read stays concurrent.
		return s.serialized(func(ctx context.Context, args json.RawMessage) (string, *Error) {
			return windowStateScreenshot(s, ctx, w, a)
		})(ctx, args)
	}
	before, what := s.baselineOf(ctx, w, a)
	var pageURL string // the merged Page's, for its Notes (windownotes.go)
	tree, terr := readWindowTree(s, withReadURL(ctx, &pageURL), w)
	if terr != nil {
		return "", terr
	}
	return s.stateWithNotes(ctx, a, s.stateNoteKeys(w, pageURL), func(a windowRef) (string, *Error) {
		return renderState(tree, a, strconv.FormatUint(w.ID, 10), before, what)
	})
}

// windowStateInput checks get-window-state's flags alone, before the
// Window resolves: the ones a read cannot take together (budgetError, the
// partial reads' and --screenshot's and --diff's). A Batch runs it on a
// get-window-state step while it prepares (batchcheck.go).
func windowStateInput(a windowRef) *Error {
	if e := budgetError(a); e != nil {
		return e
	}
	switch {
	case a.Screenshot && (a.Root != "" || a.Skeleton):
		return Fail("get-window-state: --screenshot goes with a full read, not --root or --skeleton", windowStateUsage)
	case a.Diff && (a.Root != "" || a.Skeleton):
		return Fail("get-window-state: --diff compares a full read with your last one; --root and --skeleton read part of the Window",
			"drop --diff to read the part, or --root/--skeleton to diff the whole Window")
	case a.Skeleton && a.Root != "":
		return Fail("get-window-state: --skeleton reads the whole Window and --root one Element; pass one", windowStateUsage)
	case a.Skeleton && a.Depth != 0:
		return Fail(fmt.Sprintf("get-window-state: --skeleton reads %d levels; --depth goes with a full read or --root <element>", uia.SkeletonDepth), windowStateUsage)
	case a.Root != "" && (a.Compact || a.Out != ""):
		return Fail("get-window-state: --compact and --out shape a full read; --root takes --depth, --interactive, --max-chars and --full", windowStateUsage)
	}
	return nil
}

// baselineOf is what a read of w compares with: the Agent's latest Window
// State of w, taken before the read replaces it (nil: none), which --diff
// prints the changes since and a read past its cap uses to keep changed
// Page landmarks open (bladebro-ideas 08); and, with --diff, the Window's
// name in the diff's text.
func (s Services) baselineOf(ctx context.Context, w win.WindowInfo, a windowRef) ([]wstate.Element, string) {
	before := s.storedState(ctx, w.ID)
	if !a.Diff {
		return before, ""
	}
	return before, "window " + strconv.FormatUint(w.ID, 10)
}

// stateSettle is the Chromium settle budget of a get-window-state under
// ctx (desktop-parity ticket 14): uia.DefaultChromiumSettle, widened by
// whatever a caller-set --timeout adds to the default request budget, so
// a cold Chromium tree gets the extra time. The request's deadline still
// bounds the settle (uia's settlePolls).
func stateSettle(ctx context.Context) time.Duration {
	dl, ok := ctx.Deadline()
	if !ok {
		return uia.DefaultChromiumSettle
	}
	extra := time.Until(dl) - protocol.RequestTimeout
	if extra <= 0 {
		return uia.DefaultChromiumSettle
	}
	return uia.DefaultChromiumSettle + extra
}

// recordArgs is record-tree's argument shape.
type recordArgs struct {
	Window string `json:"window"`
	File   string `json:"file"` // absolute output path (the CLI resolves it)
	// Table records the Window's list or grid as extract reads it
	// (extract.NativeRead, ticket 27) instead of its tree.
	Table bool `json:"table,omitempty"`
}

// recordTree answers `winuse record-tree <window> <file>`: it captures a
// real Window's tree and saves it as a fixture file in the recorder's
// format (wstate.Tree JSON) for the seam-2 offline rendering tests.
func recordTree(s Services, ctx context.Context, args json.RawMessage) (string, *Error) {
	var a recordArgs
	if err := parseArgs(args, &a); err != nil {
		return "", Fail("record-tree: "+err.Error(), "run winuse record-tree <window> <file>")
	}
	if strings.TrimSpace(a.File) == "" {
		return "", Fail("record-tree: an output file is required", "run winuse record-tree <window> <file>")
	}
	w, rerr := resolveWindow(s, a.Window)
	if rerr != nil {
		return "", rerr
	}
	if a.Table {
		return recordTable(s, ctx, w, a.File)
	}
	tree, err := s.Trees.Capture(ctx, w.ID, w.Title, win.AppExeName(w), s.Budget)
	if err != nil {
		return "", treeReadError(err)
	}
	now := time.Now()
	tree.Format = wstate.FixtureFormat
	tree.Captured = &now
	tree.Source = fmt.Sprintf("recorded by winuse record-tree from %q (Window %d)", w.Title, w.ID)
	data, err := json.MarshalIndent(tree, "", "  ")
	if err != nil {
		return "", Fail("encoding the fixture: "+err.Error(), "")
	}
	if err := writeFileAtomic(a.File, append(data, '\n')); err != nil {
		return "", Fail("writing "+a.File+": "+err.Error(), "")
	}
	note := ""
	if len(tree.Notes) > 0 {
		note = " (" + strings.Join(tree.Notes, "; ") + ")"
	}
	return fmt.Sprintf("recorded %s: %d elements%s\n", a.File, len(tree.Elements), note), nil
}

// recordTable answers `winuse record-tree <window> <file> --table`: the
// list or grid extract picks on the Window, read as extract reads it
// (default limit), saved in the extract.NativeRead fixture format for
// internal/extract's offline tests (ticket 27).
func recordTable(s Services, ctx context.Context, w win.WindowInfo, file string) (string, *Error) {
	ex, ok := s.Trees.(NativeExtractor)
	if !ok {
		return "", Fail("record-tree --table is unavailable: no UIA client", "")
	}
	read, found, err := ex.ExtractNative(ctx, w.ID, -1, extract.NativeLimit, s.Budget)
	if err != nil {
		return "", treeReadError(err)
	}
	if !found {
		return "", Fail(fmt.Sprintf("window %d shows no list or grid to record", w.ID), "record a Window that shows a list or grid, or record its tree without --table")
	}
	now := time.Now()
	read.Format, read.Captured = extract.NativeFormat, &now
	read.Source = fmt.Sprintf("recorded by winuse record-tree --table from %q (Window %d)", w.Title, w.ID)
	data, err := json.MarshalIndent(read, "", "  ")
	if err != nil {
		return "", Fail("encoding the fixture: "+err.Error(), "")
	}
	if err := writeFileAtomic(file, append(data, '\n')); err != nil {
		return "", Fail("writing "+file+": "+err.Error(), "")
	}
	label := ""
	if read.Name != "" {
		label = " " + strconv.Quote(read.Name)
	}
	return fmt.Sprintf("recorded %s: %s%s, %d children\n", file, read.Role, label, len(read.Children)), nil
}

// parseArgs unmarshals a command's arguments, refusing missing or malformed
// JSON with a usage-flavoured message.
func parseArgs(args json.RawMessage, v any) error {
	if len(args) == 0 || string(args) == "null" {
		return errors.New("arguments are required")
	}
	if err := json.Unmarshal(args, v); err != nil {
		return errors.New("invalid arguments: " + err.Error())
	}
	return nil
}

// resolveWindow names a Window by Window ID or App name over the live
// desktop (see win.ResolveWindow for the matching rules). A Window ID
// that list-windows drops resolves too when it is an open menu or popup
// (win.OpenedSurface), so the agent can read the Window an Action
// reported opening.
func resolveWindow(s Services, ref string) (win.WindowInfo, *Error) {
	ws, err := s.Windows()
	if err != nil {
		return win.WindowInfo{}, Fail("enumerating windows: "+err.Error(), "")
	}
	w, rerr := win.ResolveWindow(ws, ref)
	if rerr != nil {
		if popup, ok := s.popupByID(ref); ok {
			return popup, nil // a menu or popup an Action reported (opened.go)
		}
		var re *win.ResolveError
		if errors.As(rerr, &re) {
			return win.WindowInfo{}, &Error{Msg: re.Msg, Hint: re.Hint, Exit: 1}
		}
		return win.WindowInfo{}, Fail(rerr.Error(), "")
	}
	return w, nil
}

// transientTreeRead reports a tree read that failed on a Window that is
// still open and was not refused (uia.TreeReadError): a poll reads again,
// and a scan over several Windows skips it (reliability-council 04).
func transientTreeRead(err error) bool {
	var tre *uia.TreeReadError
	return errors.As(err, &tre) && !tre.Refused()
}

// treeReadError maps a capture failure to a user-facing error. Context
// deadlines stay plain: the server's central timeout policy answers those.
func treeReadError(err error) *Error {
	if errors.Is(err, context.DeadlineExceeded) {
		return Fail("the tree read did not complete in time", "retry; if it keeps failing, the app's accessibility tree is slow")
	}
	hint := ""
	var unread *uia.TreeReadError
	switch {
	case errors.Is(err, uia.ErrWindowGone):
		hint = "the Window may have closed; run winuse list-windows"
	case errors.As(err, &unread) && unread.Refused():
		hint = "the Window is open but refuses UI Automation reads; start winuse from an elevated terminal to read administrator Windows, or request a screenshot"
	case errors.As(err, &unread):
		hint = "the Window is still open but its app did not answer the read; run the command again, or request a screenshot if it keeps failing"
	case errors.Is(err, uia.ErrInit):
		hint = "UI Automation could not start in the helper; report this if it persists"
	}
	return Fail(err.Error(), hint)
}

// writeFileAtomic writes a file via a temp sibling + rename, so a reader
// never sees a partial fixture.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
