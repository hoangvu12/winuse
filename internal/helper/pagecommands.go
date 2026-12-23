package helper

// The page-only Actions (browser merge ticket 06, spec "Routing and page
// Actions", ADR 0012): navigate, back, forward, reload, upload, dialog,
// wait and eval act on the active Tab of a browser Window over its Browser
// Connection. They are Headless and have no Headed form: no activation,
// no pointer, no keys, no banner, a passive Esc scope, and the Agent
// Cursor where there is a target (the address bar for navigation, the
// Page's document for a dialog, the file input for upload; none for wait
// and eval).
//
// The Tab is the one the Window shows now (page.FindTab, ticket 04's
// rule), so these need no Window State first. Its session is the Window
// State reader's own (page.Reader.TabSession), with the dialog and file
// chooser watch (page/watch.go): while the Page shows a JavaScript dialog,
// every Action but dialog fails at once and names `winuse dialog`.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"github.com/hoangvu12/winuse/internal/browser"
	"github.com/hoangvu12/winuse/internal/cdp"
	"github.com/hoangvu12/winuse/internal/page"
	"github.com/hoangvu12/winuse/internal/protocol"
	"github.com/hoangvu12/winuse/internal/win"
	"github.com/hoangvu12/winuse/internal/wstate"
)

// The page-only commands' usage lines, as the CLI prints them, are their
// argument hints.
var (
	uploadUsageHint = protocol.PageUsage("upload")
	dialogUsageHint = protocol.PageUsage("dialog")
	waitUsageHint   = protocol.PageUsage("wait")
	evalUsageHint   = protocol.PageUsage("eval")
)

// pageCommandsWord names the page-only Actions in a sentence: "navigate,
// back, ... and eval".
var pageCommandsWord = strings.Join(protocol.PageCommands[:len(protocol.PageCommands)-1], ", ") + " and " + protocol.PageCommands[len(protocol.PageCommands)-1]

// pageWaitDefault is wait's default timeout; pageWaitMargin is kept
// between any page wait and the request's deadline, to answer in time
// (the CLI asks for wait --timeout plus it as the request budget).
const (
	pageWaitDefault = 10 * time.Second
	pageWaitMargin  = protocol.WaitMargin
	// dialogClosedWait bounds how long dialog waits for the browser to say
	// the dialog closed, so the next Action does not see it still open.
	dialogClosedWait = 500 * time.Millisecond
)

// pageCommands are the page-only commands' handlers, by wire name.
func pageCommands(s Services) map[string]Command {
	return map[string]Command{
		"navigate": pageNav(s, "navigate"),
		"back":     pageNav(s, "back"),
		"forward":  pageNav(s, "forward"),
		"reload":   pageNav(s, "reload"),
		"upload":   pageUpload(s),
		"dialog":   pageDialog(s),
		"wait":     pageWait(s),
		"eval":     pageEval(s),
	}
}

// pageOnlyStep is the Batch's scope question for the page-only commands:
// they have no Headed route at all, and a Window that is no browser Page
// fails them before anything is sent. hover and drag are Headless in their
// Page Element forms only, which pageStep checks (a UIA Element form is
// Headed, desktop-parity 13).
func pageOnlyStep(kind string, args json.RawMessage) bool {
	return slices.Contains(protocol.PageCommands, kind)
}

// browserConn is a browser Window with its Browser Connection: what the
// tab commands and the page-only Actions start from.
type browserConn struct {
	w      win.WindowInfo
	name   string // the browser's short name
	conn   *browser.Connection
	g      page.Geometry        // the Window as the Tab lookup sees it
	geo    func() page.Geometry // g read again: the caption now (page.FindTabSettled)
	reader *page.Reader         // the Window State reader, whose Tab sessions the page Actions share
}

func (bc browserConn) id() string { return strconv.FormatUint(bc.w.ID, 10) }

// live is the helper's Pages service with its Browser Connections, or nil
// for a helper without them (a fake in tests).
func (s Services) live() *livePages {
	lp, _ := s.Pages.(*livePages)
	return lp
}

// browserWindow resolves the Window, names its browser and opens its
// Browser Connection. A Window that is no browser is refused: lacks names
// what it has none of ("Page", "Tabs"), and cmds the commands that need
// one. Nothing is sent to the browser.
func (s Services) browserWindow(ctx context.Context, ref, lacks, cmds string) (browserConn, *Error) {
	w, rerr := resolveWindow(s, ref)
	if rerr != nil {
		return browserConn{}, rerr
	}
	lp := s.live()
	if lp == nil {
		return browserConn{}, Fail("this winuse helper has no Browser Connections", "run winuse browser status")
	}
	name, conn, err := lp.open(ctx, w)
	switch {
	case name == "":
		return browserConn{}, Fail(fmt.Sprintf("window %d is not a browser Window, so it has no %s", w.ID, lacks),
			cmds+" act on Chrome, Edge, Brave, Chromium, Vivaldi and Opera Windows; run winuse list-windows")
	case err != nil:
		return browserConn{}, windowConnError(err, w, name)
	}
	s.registerAgent(ctx, conn)
	geo := func() page.Geometry { return lp.geometry(w) }
	return browserConn{w: w, name: name, conn: conn, g: geo(), geo: geo, reader: lp.reader}, nil
}

// pageWin is a browser Window's active Tab, ready for a page Action.
type pageWin struct {
	browserConn
	tab     page.Tab
	session string // "" while the Tab shows a browser page (tab.Internal)
	watch   *page.TabWatch
}

// pageWindow resolves the Window, its Browser Connection and the Tab it
// shows, and attaches the Tab's session (with its watch). A Tab that shows
// a browser page (chrome://newtab/) is not attached: runPageWindow refuses
// it, but for navigate. Nothing reaches the Page's input.
func (s Services) pageWindow(ctx context.Context, ref string) (pageWin, *Error) {
	bc, rerr := s.browserWindow(ctx, ref, "Page", pageCommandsWord)
	if rerr != nil {
		return pageWin{}, rerr
	}
	var tab page.Tab
	if bt := tabTargetOf(ctx); bt != nil {
		// A Tab target: its own Tab, shown or not (ADR 0017), as it is now.
		tab = bt.tab
		if now, err := page.TabNow(ctx, bc.conn.Client, tab.TargetID); err == nil {
			tab = now
		} else if errors.Is(err, page.ErrTabGone) {
			return pageWin{}, Fail(fmt.Sprintf("tab %s of window %d closed", bt.short(), bc.w.ID), "list the Tabs and their ids: winuse tab list "+bc.id())
		}
	} else {
		var err error
		if tab, err = page.FindTabSettled(ctx, bc.conn, bc.geo); err != nil {
			return pageWin{}, tabListError(err, bc.w, bc.name)
		}
	}
	pw := pageWin{browserConn: bc, tab: tab}
	if !tab.Internal {
		if rerr := pw.attach(ctx); rerr != nil {
			return pageWin{}, rerr
		}
	}
	s.pageDownloads(ctx, pw.conn)
	return pw, nil
}

// attach attaches the Tab's session, with its watch.
func (pw *pageWin) attach(ctx context.Context) *Error {
	session, err := pw.reader.TabSession(ctx, pw.conn, pw.tab.TargetID)
	if err != nil {
		if p, ok := browser.AsProblem(err, pw.name); ok {
			return Fail(p.Sentence(), p.Next())
		}
		return Fail(fmt.Sprintf("attaching to the Tab of window %d failed: %v", pw.w.ID, err), "retry; run winuse browser status "+pw.name+" if it keeps failing")
	}
	pw.session, pw.watch = session, page.WatchOf(pw.conn.Client, session)
	return nil
}

// browserPageError refuses a page Action on a Tab that shows a browser
// page (chrome://newtab/), which winuse never reads or acts in. Callers
// add "nothing was sent".
func browserPageError(w win.WindowInfo, tab page.Tab) *Error {
	id := strconv.FormatUint(w.ID, 10)
	return Fail(fmt.Sprintf("the active Tab of window %d shows a browser page (%s), which winuse does not read or act in", w.ID, tab.URL),
		"run winuse navigate "+id+" <url> to open a site")
}

// dialogHint names the dialog command for a Window.
func dialogHint(id string) string {
	return "run winuse dialog " + id + " accept or winuse dialog " + id + " dismiss (a prompt takes its text: winuse dialog " + id + " accept <text>)"
}

// dialogOpenError is the fast failure of an Action on a Page that shows a
// JavaScript dialog. Callers add "nothing was sent".
func dialogOpenError(w win.WindowInfo, d page.Dialog) *Error {
	return Fail(fmt.Sprintf("window %d shows %s, and its Page takes no input until it is answered", w.ID, d.Describe()),
		dialogHint(strconv.FormatUint(w.ID, 10)))
}

// pageNotReady maps page.Ready's refusal to the Action's failure, nil when
// the Page takes Actions. Callers add "nothing was sent".
func pageNotReady(w win.WindowInfo, err error) *Error {
	var open *page.DialogOpenError
	var quiet *page.NotAnsweringError
	switch {
	case errors.As(err, &open):
		return dialogOpenError(w, open.Dialog)
	case errors.As(err, &quiet):
		id := strconv.FormatUint(w.ID, 10)
		return Fail(fmt.Sprintf("the Page of window %d did not answer within %s: it most likely shows a JavaScript dialog (alert, confirm or prompt) that winuse did not see open, or a script keeps it busy", w.ID, quiet.After),
			dialogHint(id)+"; if it shows no dialog, retry in a moment")
	}
	return nil
}

// pagePrelude runs before any Page Element Action (pageFresh) and any
// input aimed at a Page (runPageInput): a Page that shows a dialog fails
// at once (page.Ready: within seconds when the watch missed the dialog),
// and a launched or cloned browser's downloads are tracked from here on.
// Callers add "nothing was sent".
func (s Services) pagePrelude(ctx context.Context, w win.WindowInfo, o *page.Origin) *Error {
	if rerr := pageNotReady(w, page.Ready(ctx, o.Client, o.TopSession())); rerr != nil {
		return rerr
	}
	if conn := s.originConn(ctx, w, o); conn != nil {
		s.registerAgent(ctx, conn)
		s.pageDownloads(ctx, conn)
	}
	return nil
}

// originConn is the Browser Connection a Page Element was read over, while
// it is still w's connection; nil otherwise (or for a helper without
// Browser Connections).
func (s Services) originConn(ctx context.Context, w win.WindowInfo, o *page.Origin) *browser.Connection {
	lp := s.live()
	if lp == nil || o.Browser == "" {
		return nil
	}
	conn, err := lp.connection(ctx, w, o.Browser)
	if err != nil || conn.Client != o.Client {
		return nil
	}
	return conn
}

// pageDownloadDir is where launched and cloned browsers save downloads:
// a winuse folder in the user's own Downloads folder, so the user finds
// what the agent downloaded where they look for downloads, kept apart from
// their own files (and the renames never touch them). Tests replace it.
var pageDownloadDir = liveDownloadDir

// downloadDirLog logs a download folder that cannot be found once, not on
// every page Action.
var downloadDirLog sync.Once

func liveDownloadDir() (string, error) {
	if err := win.LiveDesktopGuard(); err != nil {
		return "", err
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil || dir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", fmt.Errorf("finding the Downloads folder: %v", err)
		}
		dir = filepath.Join(home, "Downloads")
	}
	return filepath.Join(dir, "winuse"), nil
}

func (s Services) pageDownloads(ctx context.Context, conn *browser.Connection) *page.Downloads {
	if conn.Mode == browser.ModeExtension {
		return page.FollowDownloads(conn.Client)
	}
	if conn.Mode != browser.ModeLaunch && conn.Mode != browser.ModeClone {
		return nil
	}
	dir, err := pageDownloadDir()
	if err != nil {
		downloadDirLog.Do(func() { log.Printf("downloads are not tracked: %v", err) })
		return nil
	}
	if d := page.DownloadsOf(conn.Client); d != nil && d.Dir == dir {
		return d
	}
	d, err := page.EnableDownloads(ctx, conn.Client, dir)
	if err != nil {
		log.Printf("turning on download tracking in %s: %v", conn.Browser, err)
		return nil
	}
	return d
}

// pageWindowRun is one page-only Action's own part of runPageWindow.
type pageWindowRun struct {
	// acts says the command acts on the Page (all but wait): a locked
	// desktop refuses it, like every Action.
	acts bool
	// dialogOK lets the command run while a dialog is open (dialog itself).
	dialogOK bool
	// browserPage decides about a Tab that shows a browser page, which is
	// not attached: nil there lets act run (it sees pw.session "" and
	// handles it), an *Error refuses. Without it the command is refused
	// there with browserPageError. Either refusal comes before the Agent
	// Cursor moves and says nothing was sent.
	browserPage func(pw pageWin) *Error
	// target is where the Agent Cursor goes (none: no cursor), and label
	// what it says.
	target func(ctx context.Context, pw pageWin) (win.Rect, bool)
	label  string
	// act does the Action. delivered says something reached the Page (the
	// ripple, and which Esc stop applies).
	act func(ctx context.Context, pw pageWin, stopped func() bool) (out string, delivered bool, e *Error)
}

// runPageWindow is the pipeline of the page-only Actions: refuse a locked
// desktop, resolve the Window's Tab, fail at once on an open dialog, then
// in a passive Esc scope glide the Agent Cursor, act, and ripple once
// something was delivered. Every refusal before the act says "nothing was
// sent".
func (s Services) runPageWindow(ctx context.Context, ref string, run pageWindowRun) (string, *Error) {
	if run.acts {
		if locked, desktop := s.Locked(); locked {
			return "", nothingSent(lockedDesktopFailure(desktop))
		}
	}
	pw, rerr := s.pageWindow(ctx, ref)
	if rerr != nil {
		return "", nothingSent(rerr)
	}
	noteRoute(ctx, pw.w, protocol.RouteCDP) // trace.go
	if pw.tab.Internal {
		rerr := browserPageError(pw.w, pw.tab)
		if run.browserPage != nil {
			rerr = run.browserPage(pw)
		}
		if rerr != nil {
			return "", nothingSent(rerr)
		}
	}
	if !run.dialogOK && !pw.tab.Internal {
		if rerr := pageNotReady(pw.w, page.Ready(ctx, pw.conn.Client, pw.session)); rerr != nil {
			return "", nothingSent(rerr)
		}
	}
	esc := s.Esc
	if esc == nil {
		esc = noopEscWatch{}
	}
	defer armPassive(esc)()
	ctx = withCursorTrace(ctx, run.label) // cursortrace.go
	var rect win.Rect
	shown := false
	if bt := tabTargetOf(ctx); run.target != nil && (bt == nil || bt.active) {
		target, _ := run.target(ctx, pw)
		rect, shown = s.cursorTravelRect(ctx, pw.w, target, run.label)
	}
	if stoppedBeforeAct(ctx, esc) {
		return "", escStopBeforeActError()
	}
	rippled := false
	ripple := func() {
		if shown && !rippled {
			rippled = true
			cursorTrace(ctx, "delivered")
			s.cursorClick(ctx, pw.w, rect, 1)
		}
	}
	if run.acts {
		markPageLogs(ctx, pw.conn.Client, pw.session, pw.tab.TargetID, pw.w.ID) // logs.go: a load's failed requests are noted
	}
	// An act marks the moment the browser accepted its request
	// (markDelivered), so a navigation's ripple plays then and not after
	// the new page loaded (browser-ux 03).
	out, delivered, e := run.act(withDelivered(ctx, ripple), pw, esc.Stopped)
	cursorTrace(ctx, "acted")
	if delivered {
		ripple()
	}
	if esc.Stopped() {
		if delivered {
			return "", escStopError()
		}
		return "", escStopBeforeActError()
	}
	if e != nil {
		return "", e
	}
	return out, nil
}

type deliveredKey struct{}

// withDelivered gives a page-only Action's act the hook it calls the
// moment the browser accepted its request (markDelivered).
func withDelivered(ctx context.Context, f func()) context.Context {
	return context.WithValue(ctx, deliveredKey{}, f)
}

// markDelivered says the act's request reached the browser: the Agent
// Cursor ripples now, while the act goes on to wait for its result.
func markDelivered(ctx context.Context) {
	if f, ok := ctx.Value(deliveredKey{}).(func()); ok {
		f()
	}
}

// frameElementRect is the live bounds of the first Element of the Window's
// latest Window State that is a UIA Element of the frame (not of the Page)
// and passes match.
func (s Services) frameElementRect(ctx context.Context, w win.WindowInfo, match func(role, name string) bool) (win.Rect, bool) {
	st, ok := s.Actions.(storedElements)
	if !ok {
		return win.Rect{}, false
	}
	els, ok := st.StoredElements(ctx, w.ID)
	if !ok {
		return win.Rect{}, false
	}
	splicer, _ := s.Actions.(PageSplicer)
	b, ok := s.Actions.(elementBounder)
	if !ok {
		return win.Rect{}, false
	}
	for i, el := range els {
		if !match(el.Role, el.Name) {
			continue
		}
		if splicer != nil {
			if o, err := splicer.ElementOrigin(ctx, w.ID, i); err != nil || o != nil {
				continue
			}
		}
		l, t, r, bt, _, err := b.ElementBounds(ctx, w.ID, i)
		if err != nil {
			continue
		}
		return win.Rect{Left: l, Top: t, Right: r, Bottom: bt}, true
	}
	return win.Rect{}, false
}

// pageDocRect is the Page on the screen: the web content area through
// Win32, else the UIA document Element (browser-ux 04).
func (s Services) pageDocRect(ctx context.Context, pw pageWin) (win.Rect, bool) {
	if r, ok := s.pageContent(pw.w); ok {
		return r, true
	}
	return s.frameElementRect(ctx, pw.w, func(role, name string) bool { return role == "document" })
}

// addressBarRect is the browser's address bar, else the Page's document.
func (s Services) addressBarRect(ctx context.Context, pw pageWin) (win.Rect, bool) {
	if r, ok := s.frameElementRect(ctx, pw.w, func(role, name string) bool {
		return role == "edit" && strings.Contains(strings.ToLower(name), "address")
	}); ok {
		return r, true
	}
	return s.pageDocRect(ctx, pw)
}

// pageNav runs navigate, back, forward and reload.
func pageNav(s Services, cmd string) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		hint := protocol.PageUsage(cmd)
		var a protocol.NavigateArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail(cmd+": "+err.Error(), hint)
		}
		if strings.TrimSpace(a.Window) == "" {
			return "", Fail(cmd+": a window reference is required", hint)
		}
		state, nerr := navInput(cmd, a)
		if nerr != nil {
			return "", nerr
		}
		var block []string // --block (assets.go): checked before anything is sent
		if a.Block != "" {
			var rerr *Error
			if block, rerr = s.checkNavBlock(ctx, cmd, a); rerr != nil {
				return "", rerr
			}
		}
		target := page.NavURL(a.URL)
		label := cmd
		if cmd == "navigate" {
			label = cursorLabel("go to", hostOf(target))
		}
		return s.runPageWindow(ctx, a.Window, pageWindowRun{
			acts: true, target: s.addressBarRect, label: label,
			browserPage: func(pw pageWin) *Error {
				// The extension cannot attach to a browser page: only the
				// bridge's navigateTab leaves it (navigateFromBrowserPage).
				if pw.conn.Mode == browser.ModeExtension && cmd != "navigate" {
					return Fail(fmt.Sprintf("the active Tab of window %d shows a browser page (%s), and through the winuse extension only navigate can leave it", pw.w.ID, pw.tab.URL),
						"run winuse navigate "+pw.id()+" <url> to open a site")
				}
				return nil
			},
			act: func(ctx context.Context, pw pageWin, stopped func() bool) (string, bool, *Error) {
				if a.Block != "" {
					// The new document loads under the block.
					if rerr := s.blockBeforeNavigate(ctx, &pw, block); rerr != nil {
						return "", false, rerr
					}
				}
				return s.navigate(ctx, pw, cmd, target, state, stopped)
			},
		})
	}
}

// navInput checks navigate's, back's, forward's and reload's arguments
// alone, before anything resolves: a URL for navigate and none for the
// others, and --wait's load state, returned. A Batch runs it on such a
// step while it prepares (batchcheck.go).
func navInput(cmd string, a protocol.NavigateArgs) (string, *Error) {
	hint := protocol.PageUsage(cmd)
	switch {
	case cmd == "navigate" && strings.TrimSpace(a.URL) == "":
		return "", Fail("navigate: a URL is required", hint)
	case cmd != "navigate" && a.URL != "":
		return "", Fail(cmd+" takes no URL; to open one, run winuse navigate "+a.Window+" <url>", hint)
	}
	state, err := page.ParseLoadState(a.Wait)
	if err != nil {
		return "", Fail(cmd+": "+err.Error(), hint)
	}
	return state, nil
}

// hostOf is a URL's host for the Agent Cursor's label.
func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

// navigate sends the navigation, then waits for the new document to commit
// and load (state) within the request's budget, and prints the Tab's URL.
//
// A Tab that shows a browser page (chrome://newtab/) arrives unattached.
// A launched or cloned browser attaches to it, and Page.navigate leaves it
// as it leaves any page. The extension cannot attach there, so navigate
// goes through the bridge instead (navigateFromBrowserPage); back, forward
// and reload were refused before the cursor moved.
func (s Services) navigate(ctx context.Context, pw pageWin, cmd, target, state string, stopped func() bool) (string, bool, *Error) {
	if pw.tab.Internal {
		if pw.conn.Mode == browser.ModeExtension {
			return s.navigateFromBrowserPage(ctx, pw, target, state, stopped)
		}
		if rerr := pw.attach(ctx); rerr != nil {
			return "", false, nothingSent(rerr)
		}
	}
	c, sess, id := pw.conn.Client, pw.session, pw.id()
	var committed func(ctx context.Context) bool
	var emptyHTTP *page.NavigateError
	switch cmd {
	case "navigate":
		if stopped() {
			return "", false, escStopBeforeActError()
		}
		loader, err := page.Navigate(ctx, c, sess, target)
		// A 4xx/5xx with an empty body: Chrome shows its own error page,
		// so the navigation was delivered and landed there (bladebro-ideas
		// 02); navWait reads the status, or reports the failure as before.
		if errors.As(err, &emptyHTTP) && emptyHTTP.HTTPError() {
			loader, err = emptyHTTP.LoaderID, nil
		} else {
			emptyHTTP = nil
		}
		if err != nil {
			return s.navFailure(err, pw, "navigation")
		}
		markDelivered(ctx)
		if loader != "" {
			committed = func(ctx context.Context) bool {
				l, _, err := page.MainFrame(ctx, c, sess)
				return err == nil && l == loader
			}
		} else if emptyHTTP == nil {
			state = page.LoadNone // a #fragment: the document stays
		}
	case "back", "forward":
		cur, entries, err := page.History(ctx, c, sess)
		if err != nil {
			return "", false, nothingSent(Fail(fmt.Sprintf("reading the history of window %d's Tab failed: %v", pw.w.ID, err), "retry; run winuse browser status "+pw.name+" if it keeps failing"))
		}
		to := cur - 1
		if cmd == "forward" {
			to = cur + 1
		}
		if to < 0 || to >= len(entries) {
			which := "earlier"
			if cmd == "forward" {
				which = "later"
			}
			return "", false, nothingSent(Fail(fmt.Sprintf("the Tab of window %d has no %s page in its history", pw.w.ID, which),
				"open a page with winuse navigate "+id+" <url>"))
		}
		if stopped() {
			return "", false, escStopBeforeActError()
		}
		if err := page.GoToEntry(ctx, c, sess, entries[to].ID); err != nil {
			return s.navFailure(err, pw, "move "+cmd)
		}
		markDelivered(ctx)
		committed = func(ctx context.Context) bool {
			now, _, err := page.History(ctx, c, sess)
			return err == nil && now == to
		}
	case "reload":
		before, _, _ := page.MainFrame(ctx, c, sess)
		if stopped() {
			return "", false, escStopBeforeActError()
		}
		if err := page.Reload(ctx, c, sess); err != nil {
			return s.navFailure(err, pw, "reload")
		}
		markDelivered(ctx)
		committed = func(ctx context.Context) bool {
			l, _, err := page.MainFrame(ctx, c, sess)
			return err == nil && l != before
		}
	}
	return s.navWait(ctx, pw, cmd, state, committed, stopped, emptyHTTP)
}

// navWait waits for a delivered navigation's document to commit (committed:
// nil to skip) and load (state) within the request's budget, and prints the
// Tab's URL, with a note when the landed document answered 4xx or 5xx
// (bladebro-ideas 02). emptyHTTP is a navigation Page.navigate reported as
// an empty-body HTTP failure: it prints the note, or without a 4xx/5xx to
// read, fails as the browser's error.
func (s Services) navWait(ctx context.Context, pw pageWin, cmd, state string, committed func(ctx context.Context) bool, stopped func() bool, emptyHTTP *page.NavigateError) (string, bool, *Error) {
	c, sess, id := pw.conn.Client, pw.session, pw.id()
	landed := committed == nil
	if committed != nil {
		saw := committed
		committed = func(ctx context.Context) bool {
			ok := saw(ctx)
			landed = landed || ok
			return ok
		}
	}
	lctx, cancel := pageWaitContext(ctx, 0)
	defer cancel()
	err := page.WaitLoad(lctx, c, sess, state, committed, stopped)
	// The status of a document still on its way is the previous one's, so
	// it is read only once the navigation landed; --wait none waits for
	// nothing.
	readStatus := emptyHTTP != nil || landed && state != page.LoadNone
	// The wall check (bladebro-ideas 05) reads the landed document too,
	// after the status; Chrome's own error page is no wall.
	checkWall := landed && state != page.LoadNone && emptyHTTP == nil
	var dialog *page.DialogError
	var slow *page.LoadTimeoutError
	switch {
	case errors.Is(err, page.ErrStopped):
		return "", true, escStopError()
	case errors.As(err, &dialog):
		return "", true, Fail("the "+cmd+" was delivered, and "+dialog.Error(), dialogHint(id)+"; do not repeat the "+cmd)
	case errors.As(err, &slow):
		shown := page.CurrentURL(ctx, c, sess)
		u, note := shown, ""
		if readStatus {
			u, note = httpStatusNote(ctx, pw, u)
		}
		if emptyHTTP != nil && note == "" {
			return s.navFailure(emptyHTTP, pw, "navigation")
		}
		if checkWall && !strings.HasPrefix(shown, chromeErrorPage) {
			note += pageWallNote(ctx, c, sess)
		}
		return fmt.Sprintf("ok %s (%s; winuse wait %s load waits longer)\n%s", u, slow.Error(), id, note), true, nil
	case err != nil:
		return "", true, Fail(fmt.Sprintf("the %s was delivered, and waiting for the page failed: %v", cmd, err),
			"read winuse get-window-state "+id+" before repeating it")
	}
	shown := page.CurrentURL(ctx, c, sess)
	u, note := shown, ""
	if readStatus {
		u, note = httpStatusNote(ctx, pw, u)
	}
	if emptyHTTP != nil && note == "" {
		return s.navFailure(emptyHTTP, pw, "navigation")
	}
	if checkWall && !strings.HasPrefix(shown, chromeErrorPage) {
		note += pageWallNote(ctx, c, sess)
	}
	return "ok " + u + "\n" + note, true, nil
}

// httpStatusRead bounds the status read after a navigation.
const httpStatusRead = 2 * time.Second

// httpStatusNote reads the Tab's main document's HTTP status
// (page.ReadHTTPStatus, no domain turned on). A 4xx/5xx gives its note
// line; on Chrome's own error page the URL printed is the address it could
// not show, not chrome-error://. Anything else, or a status that does not
// read, leaves u and gives no note.
func httpStatusNote(ctx context.Context, pw pageWin, u string) (string, string) {
	sctx, cancel := context.WithTimeout(ctx, httpStatusRead)
	defer cancel()
	st, err := page.ReadHTTPStatus(sctx, pw.conn.Client, pw.session)
	if err != nil || !st.Failed() {
		return u, ""
	}
	if st.ErrorPage && st.URL != "" {
		u = st.URL
	}
	recordHTTPStatus(ctx, st.Code)
	return u, protocol.HTTPStatusNote(st.Code, page.StatusReason(st.Code), st.ErrorPage) + "\n"
}

// wallCheckBound bounds the wall check after a navigation.
const wallCheckBound = 2 * time.Second

// chromeErrorPage is the address of Chrome's own error page, which is no
// wall: the wall check skips it.
const chromeErrorPage = "chrome-error://"

// pageWallNote is the wall note line (bladebro-ideas 05) for the Page a
// navigation landed on: page.WallKind, one isolated-world call, names a
// short challenge or block page. "" for an ordinary Page, or when the check
// fails (the navigation landed; the note only informs). winuse never
// clicks or solves anything there: the note sends the agent to the user. A
// Page Action whose effect navigated (bladebro-ideas 06) adds it the same
// way.
func pageWallNote(ctx context.Context, c page.Caller, session string) string {
	return wallNoteBy(ctx, c, session, page.WallKind)
}

// pageWallNoteOnceLoaded is pageWallNote once the Page's document has its
// body: a Page Action's effect watch sees a navigation at its commit.
func pageWallNoteOnceLoaded(ctx context.Context, c page.Caller, session string) string {
	return wallNoteBy(ctx, c, session, page.WallKindOnceLoaded)
}

func wallNoteBy(ctx context.Context, c page.Caller, session string, check func(context.Context, page.Caller, string) (string, error)) string {
	cctx, cancel := context.WithTimeout(ctx, wallCheckBound)
	defer cancel()
	kind, err := check(cctx, c, session)
	if err != nil || kind == "" {
		return ""
	}
	recordWall(ctx, kind)
	return protocol.WallNote(kind) + "\n"
}

// browserPagePoll is how often navigateFromBrowserPage reads the Tab while
// it leaves a browser page.
const browserPagePoll = 100 * time.Millisecond

// navigateFromBrowserPage is navigate through the extension on a Tab that
// shows a browser page, where chrome.debugger cannot attach and so
// Page.navigate cannot reach. The bridge's Winuse.navigateTab
// (chrome.tabs.update url, which never focuses the window or changes the
// selected Tab) sends it. The Tab's URL in the target list says it was
// taken. Once the Tab shows a site, its session is attached (again until
// the browser lets it, as the browser page may still be the document for
// a moment) and its load waited for as navigate does. A destination that
// is a browser page too is printed as soon as the Tab shows it, unread;
// so is any destination with --wait none.
func (s Services) navigateFromBrowserPage(ctx context.Context, pw pageWin, target, state string, stopped func() bool) (string, bool, *Error) {
	c, id := pw.conn.Client, pw.id()
	if err := page.NavigateTabThroughExtension(ctx, c, pw.tab.TargetID, target); err != nil {
		return s.navFailure(err, pw, "navigation")
	}
	markDelivered(ctx)
	lctx, cancel := pageWaitContext(ctx, 0)
	defer cancel()
	var now page.Tab
	for now.TargetID == "" {
		if stopped() {
			return "", true, escStopError()
		}
		t, err := page.TabNow(lctx, c, pw.tab.TargetID)
		switch {
		case errors.Is(err, page.ErrTabGone):
			return "", true, Fail(fmt.Sprintf("the navigation was delivered, and the Tab of window %d closed", pw.w.ID), "read winuse tab list "+id)
		case err == nil && t.URL != pw.tab.URL:
			now = t
			continue
		}
		select {
		case <-lctx.Done():
			return "", true, Fail(fmt.Sprintf("the navigation was delivered, and the Tab of window %d still showed %s", pw.w.ID, pw.tab.URL),
				"read winuse get-window-state "+id+" before repeating it")
		case <-time.After(browserPagePoll):
		}
	}
	if now.Internal || state == page.LoadNone {
		return "ok " + now.URL + "\n", true, nil
	}
	for {
		rerr := pw.attach(lctx)
		if rerr == nil {
			break
		}
		if stopped() {
			return "", true, escStopError()
		}
		select {
		case <-lctx.Done():
			return "", true, Fail("the navigation was delivered, and reading the new page failed: "+rerr.Msg, "read winuse get-window-state "+id+" before repeating it")
		case <-time.After(browserPagePoll):
		}
	}
	return s.navWait(ctx, pw, "navigate", state, nil, stopped, nil)
}

// navFailure maps a navigation the browser did not start or finish.
func (s Services) navFailure(err error, pw pageWin, what string) (string, bool, *Error) {
	id := pw.id()
	var dialog *page.DialogError
	var nav *page.NavigateError
	var ce *cdp.Error
	switch {
	case errors.As(err, &dialog):
		return "", true, Fail("the "+what+" was delivered, and "+dialog.Error(),
			"the Page asks before it leaves: run winuse dialog "+id+" accept to leave it, or winuse dialog "+id+" dismiss to stay")
	case errors.Is(err, page.ErrDownloadStarted):
		if page.DownloadsOf(pw.conn.Client) == nil {
			return fmt.Sprintf("ok\nNote: %s; it goes to the browser's own download folder, which winuse does not track for this browser\n", err.Error()), true, nil
		}
		return fmt.Sprintf("ok\nNote: %s; winuse wait %s download prints its path when it is done\n", err.Error(), id), true, nil
	case errors.As(err, &nav):
		return "", true, Fail(nav.Error(), "check the address; the Tab shows the browser's error page now (winuse get-window-state "+id+")")
	case errors.As(err, &ce):
		if p, ok := browser.AsProblem(err, pw.name); ok {
			return "", false, nothingSent(Fail(p.Sentence(), p.Next()))
		}
		return "", false, nothingSent(Fail("the browser refused the "+what+": "+ce.Message, "read winuse get-window-state "+id))
	}
	return "", true, Fail(fmt.Sprintf("the browser did not answer the %s: %v", what, err),
		"it may still load; read winuse get-window-state "+id+" before repeating it")
}

// pageWaitContext bounds a page wait: want (0: the request's budget) and
// never past the request's deadline less pageWaitMargin.
func pageWaitContext(ctx context.Context, want time.Duration) (context.Context, context.CancelFunc) {
	d := want
	if dl, ok := ctx.Deadline(); ok {
		left := time.Until(dl) - pageWaitMargin
		if left < 100*time.Millisecond {
			left = 100 * time.Millisecond
		}
		if d <= 0 || left < d {
			d = left
		}
	}
	if d <= 0 {
		d = protocol.BrowserTimeout - pageWaitMargin
	}
	return context.WithTimeout(ctx, d)
}

// dialogInput checks dialog's arguments alone, before anything resolves:
// accept or dismiss, returned lower-case, and text only with accept.
// Whether a prompt is open is read live. A Batch runs it on a dialog step
// while it prepares (batchcheck.go).
func dialogInput(a protocol.DialogArgs) (string, *Error) {
	action := strings.ToLower(strings.TrimSpace(a.Action))
	if action != "accept" && action != "dismiss" {
		return "", Fail(fmt.Sprintf("dialog: the answer must be accept or dismiss, got %q", a.Action), dialogUsageHint)
	}
	if a.Text != nil && action != "accept" {
		return "", Fail("dialog: text answers a prompt, so it goes with accept", dialogUsageHint)
	}
	return action, nil
}

// pageDialog runs `winuse dialog <window> accept|dismiss [text]`.
func pageDialog(s Services) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a protocol.DialogArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail("dialog: "+err.Error(), dialogUsageHint)
		}
		if strings.TrimSpace(a.Window) == "" {
			return "", Fail("dialog: a window reference is required", dialogUsageHint)
		}
		action, derr := dialogInput(a)
		if derr != nil {
			return "", derr
		}
		return s.runPageWindow(ctx, a.Window, pageWindowRun{
			acts: true, dialogOK: true, target: s.pageDocRect, label: action + " dialog",
			act: func(ctx context.Context, pw pageWin, stopped func() bool) (string, bool, *Error) {
				id := pw.id()
				d := pw.watch.Dialog()
				if d != nil && a.Text != nil && d.Type != "prompt" {
					return "", false, nothingSent(Fail(fmt.Sprintf("window %d shows %s, and only a prompt takes text", pw.w.ID, d.Describe()),
						"run winuse dialog "+id+" "+action+" without text"))
				}
				params := map[string]any{"accept": action == "accept"}
				if a.Text != nil {
					params["promptText"] = *a.Text
				}
				changed := pw.watch.Changed()
				if _, err := pw.conn.Client.CallSession(ctx, pw.session, "Page.handleJavaScriptDialog", params); err != nil {
					var ce *cdp.Error
					if errors.As(err, &ce) && strings.Contains(strings.ToLower(ce.Message), "no dialog") {
						return "", false, nothingSent(Fail(fmt.Sprintf("window %d shows no JavaScript dialog", pw.w.ID), "read winuse get-window-state "+id))
					}
					if errors.As(err, &ce) {
						return "", false, nothingSent(Fail("the browser refused the answer: "+ce.Message, "read winuse get-window-state "+id))
					}
					return "", true, Fail(fmt.Sprintf("answering the dialog of window %d failed: %v", pw.w.ID, err),
						"it may have been answered; read winuse get-window-state "+id+" before repeating it")
				}
				// The browser reports the dialog closed right after; wait for
				// it, so the next Action does not still see it open.
				if pw.watch.Dialog() != nil {
					select {
					case <-changed:
					case <-time.After(dialogClosedWait):
					case <-ctx.Done():
					}
				}
				return okOutput, true, nil
			},
		})
	}
}

// waitInput checks wait's arguments alone, before anything resolves, for
// every kind, the Page's and the desktop's: the timeout (0 to 300 s), the
// kind, and its value, state, Element Reference and --gone. A pause's
// length is checked here; whether it is an open Window's ID is read at
// the wait. A Batch runs it on a wait step while it prepares
// (batchcheck.go).
func waitInput(a protocol.WaitArgs) *Error {
	if a.TimeoutMS < 0 {
		return Fail("wait: the timeout must be positive", waitUsageHint)
	}
	if a.TimeoutMS > int(protocol.MaxWaitTimeout/time.Millisecond) {
		return Fail(fmt.Sprintf("wait: --timeout takes up to %d seconds", int(protocol.MaxWaitTimeout/time.Second)), waitUsageHint)
	}
	switch kind := strings.ToLower(strings.TrimSpace(a.For)); kind {
	case protocol.WaitChange:
		if a.QuietMS < 0 || a.QuietMS > int(protocol.MaxWaitTimeout/time.Millisecond) || a.Gone {
			return Fail("wait change takes --quiet <milliseconds> and --until", waitUsageHint)
		}
		switch a.Until {
		case "":
		case "text":
			if strings.TrimSpace(a.Value) == "" {
				return Fail("wait change: --until text needs text", waitUsageHint)
			}
		case "gone":
			if _, _, err := wstate.ParseElementRef(a.Ref); err != nil {
				return Fail(err.Error(), waitUsageHint)
			}
		default:
			return Fail("wait change: --until takes text <text> or name:<name> or id:<id> followed by gone", waitUsageHint)
		}
	case protocol.WaitMS:
		if limit := int(protocol.MaxWaitTimeout / time.Millisecond); a.MS <= 0 || a.MS > limit {
			return Fail(fmt.Sprintf("wait: a pause is a number of milliseconds above 0 and at most %d, got %d", limit, a.MS), waitUsageHint)
		}
	case protocol.WaitWindow:
		if strings.TrimSpace(a.Value) == "" {
			return Fail("wait window: an App name or a title is required", waitUsageHint)
		}
	case protocol.WaitNotification:
	case protocol.WaitElement:
		state := strings.ToLower(strings.TrimSpace(a.State))
		if !slices.Contains(protocol.WaitStates, state) {
			return Fail(fmt.Sprintf("wait: an element waits for one of %s, not %q", strings.Join(protocol.WaitStates, ", "), a.State), waitUsageHint)
		}
		if a.Value != "" && state != "value" {
			return Fail("wait: only value takes a value", waitUsageHint)
		}
		if _, perr := parseElementTarget("wait", a.ElementIndex, a.Ref, nil, waitUsageHint); perr != nil {
			return perr
		}
	case page.WaitDownload:
	case page.WaitIdle:
		if strings.TrimSpace(a.Value) != "" {
			return Fail("wait: wait idle takes no value", waitUsageHint)
		}
		if a.Gone {
			return Fail("wait: --gone goes with wait selector and wait text, not wait idle", waitUsageHint)
		}
	default:
		// The Page's predicates, wait text's on the desktop too: both
		// routes refuse it without text.
		if _, err := page.WaitExpr(kind, a.Value, a.Gone); err != nil {
			return Fail("wait: "+err.Error(), waitUsageHint)
		}
	}
	return nil
}

// pageWait runs `winuse wait <window> <for> [value] [--timeout s]`. The
// desktop waits (waits.go, desktop-parity ticket 03) leave here first.
// waitInput checks every wait's arguments before either route.
func pageWait(s Services) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a protocol.WaitArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail("wait: "+err.Error(), waitUsageHint)
		}
		if werr := waitInput(a); werr != nil {
			return "", werr
		}
		if s.desktopWait(a) {
			return s.runDesktopWait(ctx, a)
		}
		if strings.TrimSpace(a.Window) == "" {
			return "", Fail("wait: a window reference is required", waitUsageHint)
		}
		kind := strings.ToLower(strings.TrimSpace(a.For))
		var expr string
		switch kind {
		case page.WaitDownload, page.WaitIdle:
		default:
			var err error
			if expr, err = page.WaitExpr(kind, a.Value, a.Gone); err != nil {
				return "", Fail("wait: "+err.Error(), waitUsageHint)
			}
		}
		want := pageWaitDefault
		if a.TimeoutMS > 0 {
			want = time.Duration(a.TimeoutMS) * time.Millisecond
		}
		return s.runPageWindow(ctx, a.Window, pageWindowRun{
			// A download is the browser's, not the Page's: it is waited for
			// on a browser page too (a navigate to a file leaves the Tab
			// there).
			dialogOK: kind == page.WaitDownload, browserPage: waitBrowserPage(kind),
			act: func(ctx context.Context, pw pageWin, stopped func() bool) (string, bool, *Error) {
				wctx, cancel := pageWaitContext(ctx, want)
				defer cancel()
				switch kind {
				case page.WaitDownload:
					return s.waitDownload(wctx, pw, stopped)
				case page.WaitIdle:
					return waitIdle(wctx, pw, want, stopped)
				}
				id := pw.id()
				err := page.Poll(wctx, pw.conn.Client, pw.session, expr, stopped)
				var timeout *page.WaitTimeoutError
				var bad *page.EvalError
				var dialog *page.DialogOpenError
				switch {
				case err == nil:
					return okOutput, false, nil
				case errors.Is(err, page.ErrStopped):
					return "", false, escStopBeforeActError()
				case errors.As(err, &timeout):
					return "", false, Fail(fmt.Sprintf("waiting for %s in window %d: %s", waitWhat(kind, a.Value, a.Gone), pw.w.ID, timeout.Error()),
						"the page may need another Action first; read winuse get-window-state "+id+" (wait takes --timeout <seconds>, up to 300)")
				case errors.As(err, &bad):
					return "", false, Fail(fmt.Sprintf("wait: the %s cannot be checked: %s", kind, bad.Msg), waitUsageHint)
				case errors.As(err, &dialog):
					return "", false, nothingSent(dialogOpenError(pw.w, dialog.Dialog))
				}
				return "", false, Fail(fmt.Sprintf("waiting in window %d failed: %v", pw.w.ID, err), "run winuse browser status "+pw.name)
			},
		})
	}
}

// waitIdle is `wait <window> idle`: the settle --observe runs
// (page.Settle), bounded by the wait.
func waitIdle(ctx context.Context, pw pageWin, want time.Duration, stopped func() bool) (string, bool, *Error) {
	id := pw.id()
	r, err := page.Settle(ctx, pw.conn.Client, pw.session, want, stopped)
	var dialog *page.DialogOpenError
	switch {
	case err == nil && r.Settled:
		return okOutput, false, nil
	case err == nil:
		return "", false, Fail(fmt.Sprintf("waiting for the page to settle in window %d: it did not within %s: %s", pw.w.ID, r.After.Round(100*time.Millisecond), r.Busy),
			"read it now with winuse get-window-state "+id+", or wait for what you need: winuse wait "+id+" selector <css> or text <text> (wait takes --timeout <seconds>, up to 300)")
	case errors.Is(err, page.ErrStopped):
		return "", false, escStopBeforeActError()
	case errors.As(err, &dialog):
		return "", false, nothingSent(dialogOpenError(pw.w, dialog.Dialog))
	}
	return "", false, Fail(fmt.Sprintf("waiting in window %d failed: %v", pw.w.ID, err), "run winuse browser status "+pw.name)
}

// waitBrowserPage lets wait download run on a browser page; every other
// wait is refused there (nil: browserPageError).
func waitBrowserPage(kind string) func(pageWin) *Error {
	if kind != page.WaitDownload {
		return nil
	}
	return func(pageWin) *Error { return nil }
}

// waitWhat names what a wait waited for.
func waitWhat(kind, value string, gone bool) string {
	switch {
	case gone:
		return fmt.Sprintf("%s %q to be gone", kind, value)
	case kind == page.WaitJS:
		return fmt.Sprintf("%q to be true", value)
	}
	switch kind {
	case page.WaitLoadKind:
		if value == "" {
			return "the page to load"
		}
		return "the page to reach " + value
	case page.WaitURL:
		return fmt.Sprintf("a URL matching %q", value)
	}
	return fmt.Sprintf("%s %q", kind, value)
}

// waitDownload is `wait <window> download`: the oldest download winuse has
// not reported yet, followed to its end, printed as its file's path.
func (s Services) waitDownload(ctx context.Context, pw pageWin, stopped func() bool) (string, bool, *Error) {
	id := pw.id()
	switch pw.conn.Mode {
	case browser.ModeExtension, browser.ModeLaunch, browser.ModeClone:
	default:
		return "", false, nothingSent(Fail(fmt.Sprintf("winuse tracks downloads only in a browser it launched or cloned; this %s is your own, so its downloads go to its own download folder", browser.DisplayName(pw.name)),
			"run winuse browser launch "+pw.name+" or winuse browser clone "+pw.name+" to have winuse report downloaded files"))
	}
	d := page.DownloadsOf(pw.conn.Client)
	if d == nil {
		return "", false, nothingSent(Fail("winuse could not turn on download tracking in this browser (see the helper log)", "run winuse browser status "+pw.name))
	}
	got, err := d.Wait(ctx, stopped)
	var timeout *page.DownloadTimeoutError
	switch {
	case err == nil && got.Err != "":
		return fmt.Sprintf("ok %s (it keeps the browser's temporary name: %s)\n", got.Path, got.Err), false, nil
	case err == nil:
		return "ok " + got.Path + "\n", false, nil
	case errors.Is(err, page.ErrStopped):
		return "", false, escStopBeforeActError()
	case errors.Is(err, page.ErrDownloadCanceled):
		return "", false, Fail(fmt.Sprintf("the download of %q was canceled", got.Name), "start it again, then run winuse wait "+id+" download")
	case errors.As(err, &timeout) && !timeout.Started:
		return "", false, Fail(fmt.Sprintf("window %d: %s", pw.w.ID, timeout.Error()),
			"start the download first (click its link or button), then run winuse wait "+id+" download")
	case errors.As(err, &timeout):
		return "", false, Fail(fmt.Sprintf("window %d: %s", pw.w.ID, timeout.Error()), "run winuse wait "+id+" download again to keep waiting")
	}
	return "", false, Fail(err.Error(), "run winuse wait "+id+" download again; run winuse browser status "+pw.name+" if it keeps failing")
}

// evalInput checks eval's arguments alone, before anything resolves: an
// expression, and --max within 1 to page.EvalMaxLimit, returned as the
// result's cut (page.EvalLimit when not given). A Batch runs it on an eval
// step while it prepares (batchcheck.go).
func evalInput(a protocol.EvalArgs) (int, *Error) {
	if strings.TrimSpace(a.Expression) == "" {
		return 0, Fail("eval: an expression is required", evalUsageHint)
	}
	if a.Max < 0 || a.Max > page.EvalMaxLimit {
		return 0, Fail(fmt.Sprintf("eval: --max takes 1 to %d characters", page.EvalMaxLimit), evalUsageHint)
	}
	if a.Max == 0 {
		return page.EvalLimit, nil
	}
	return a.Max, nil
}

const maxSessionValue = protocol.MaxLine / 2

// pageEval runs `winuse eval <window> <expression>`. It is a page Action
// with no Agent Cursor (it has no target); winuse keeps no history of
// Window States to list it in.
func pageEval(s Services) Command {
	return func(ctx context.Context, args json.RawMessage) (string, *Error) {
		var a protocol.EvalArgs
		if err := parseArgs(args, &a); err != nil {
			return "", Fail("eval: "+err.Error(), evalUsageHint)
		}
		if strings.TrimSpace(a.Window) == "" {
			return "", Fail("eval: a window reference is required", evalUsageHint)
		}
		limit, eerr := evalInput(a)
		if eerr != nil {
			return "", eerr
		}
		return s.runPageWindow(ctx, a.Window, pageWindowRun{
			acts: true,
			act: func(ctx context.Context, pw pageWin, stopped func() bool) (string, bool, *Error) {
				id := pw.id()
				res, err := page.EvalUpTo(ctx, pw.conn.Client, pw.session, a.Expression, stopped, limit)
				var thrown *page.EvalError
				var dialog *page.DialogError
				var ce *cdp.Error
				switch {
				case err == nil:
					if inSession(ctx) {
						if len(res.UncutJSON) > maxSessionValue {
							return "", true, Fail(fmt.Sprintf("the expression ran, and its result has %d bytes, more than the %d a session answer carries", len(res.UncutJSON), maxSessionValue),
								"run it again with an expression that returns less")
						}
						record(ctx, func(f *responseFields) { f.Value = res.UncutJSON })
					}
					out := res.Text + "\n"
					if res.Cut() {
						out += fmt.Sprintf("note: the result has %d characters, and winuse printed the first %d; return less, for example with .slice(0, 1000), or raise the cut with --max (up to %d)\n", res.Total, limit, page.EvalMaxLimit)
					}
					return out, true, nil
				case errors.Is(err, page.ErrStopped):
					return "", true, escStopError()
				case errors.As(err, &thrown):
					return "", true, Fail("the expression threw: "+thrown.Msg,
						"fix the expression; it ran in the Page of window "+id+", so anything it did before throwing took effect")
				case errors.As(err, &dialog):
					return "", true, Fail("the expression ran, and "+dialog.Error(), dialogHint(id))
				case errors.Is(err, page.ErrNotJSON):
					return "", true, Fail(err.Error(), "the expression ran; run winuse eval "+id+" again with an expression that returns a plain value")
				case errors.As(err, &ce):
					return "", false, nothingSent(Fail("the browser refused the expression: "+ce.Message, "fix the expression; run winuse browser status "+pw.name+" if the browser refuses every expression"))
				}
				return "", true, Fail(fmt.Sprintf("running the expression in window %d failed: %v", pw.w.ID, err),
					"it may have run; read winuse get-window-state "+id+" before repeating it")
			},
		})
	}
}
