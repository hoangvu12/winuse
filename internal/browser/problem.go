package browser

import (
	"fmt"
	"strings"
)

// Kind is one way a Browser Connection can fail. Each kind has exactly one
// sentence the agent can relay to the user and one next command
// (`browser status` prints both; every other browser command fails with
// the same pair).
type Kind int

const (
	NoBrowser        Kind = iota + 1 // nothing from the browser table is installed
	UnknownBrowser                   // a name that is not in the browser table
	NotInstalled                     // a named or pinned browser is not installed
	Ambiguous                        // two browsers are debuggable and none is pinned
	NotRunning                       // the browser is not running
	NoDebugging                      // the browser runs without a usable debugging endpoint
	WrongOwner                       // the endpoint's port belongs to another process
	UnknownOwner                     // the port's owner could not be read
	NotLoopback                      // the endpoint's WebSocket URL is not loopback
	AwaitingApproval                 // Chrome 144+ holds the handshake for the user's approval
	Refused                          // the browser refused the WebSocket handshake
	Unreachable                      // the endpoint stopped answering
	ToggleOff                        // connect: the inspect toggle never came on
	ProfileBusy                      // a browser holds winuse's profile without serving DevTools
	NoUserData                       // clone: the browser has no user-data-dir
	NoSuchProfile                    // clone: the named profile folder is missing
	NotStarted                       // launch/clone: the started browser never served DevTools
	CloseFailed                      // clone --close-source: the browser kept its cookies locked
	SeveralOwned                     // stop: more than one winuse-started instance runs

	// The winuse extension (extension.go, ticket 02).
	ExtNotInstalled    // the extension folder or the native host manifest is missing
	ExtNotRegistered   // the native host is not registered for this browser
	ExtNotLoaded       // the user has not loaded the extension in this browser yet
	ExtDisabled        // the extension is loaded but switched off
	ExtBrowserClosed   // the extension is set up, but the browser is not running
	ExtNotConnected    // loaded and on, the browser runs, but no bridge came up
	ExtOutdated        // a different build is loaded and it did not reload itself
	ExtStrayHost       // an older winuse's native host held the extension; ended, it did not come back in time
	ExtPaused          // the user turned winuse off (the toolbar icon)
	ExtUnreachable     // a bridge is up but the extension did not answer
	ExtReconnecting    // the extension went away moments ago and has not connected again yet
	ExtSeveralProfiles // the extension runs in several profiles of one browser
	ExtCannot          // a browser-level method the extension cannot run

	// A Window's own browser process (a connection per process).
	NoWindowEndpoint // no endpoint belongs to the process that owns the Window
	SeveralEndpoints // two debugging endpoints belong to that one process

	InspectClosed // connect: the toggle is off and no window shows the inspect page

	ExtPolicyBlocked // ext install --load: a policy keeps Developer mode off or blocks the extension

	// The extension's refusals on a tab (ADR 0026).
	ExtStopped       // the user pressed Cancel on the debugging bar, which stopped the Agent
	ExtTabOwned      // another Agent works in the tab (Detail: its name)
	ExtOtherDebugger // DevTools or another debugger is attached to the tab
	ExtPolicyPage    // a browser policy keeps extensions off the page
	ExtShotPolicy    // a browser policy forbids screenshots
	ExtHandedOver    // the tab is handed over to the user

	// A browser with its own CLI (native.go).
	NativeDown // the CLI cannot be used (Detail: why)
	NativeOnly // launch, clone, connect or an unnamed ext install meant it

	kindEnd // one past the last kind (tests)
)

// Problem is a Browser Connection failure with what the agent needs to
// recover from it.
type Problem struct {
	Kind    Kind
	Browser string   // the browser's short name ("" when unknown)
	Others  []string // Ambiguous: every debuggable browser, in Order; NoWindowEndpoint: the pids winuse can reach; SeveralEndpoints: the endpoints
	Owner   string   // WrongOwner: the image name holding the port
	Port    int
	URL     string
	Dir     string
	Profile string // NoSuchProfile: the profile folder asked for
	Detail  string // NotInstalled: installed browsers; NoSuchProfile: the profiles there; Refused, Unreachable: the error; InspectClosed: the browser's exe
	Pinned  bool   // NotInstalled: the browser came from the pin
	Running bool   // InspectClosed: the browser runs
	Mode    Mode   // ProfileBusy, NotStarted: launch or clone
	PID     int    // NotStarted; NoWindowEndpoint, SeveralEndpoints: the Window's browser process
}

func (p *Problem) Error() string { return p.Sentence() }

// name is the browser's display name for the sentences.
func (p *Problem) name() string {
	if p.Browser == "" {
		return "the browser"
	}
	return DisplayName(p.Browser)
}

// arg is the browser argument for a next command ("" adds nothing).
func (p *Problem) arg() string {
	if p.Browser == "" {
		return ""
	}
	return " " + p.Browser
}

// Sentence is the one sentence that says what is wrong, for the agent to
// relay as is. Like every winuse message it starts in lower case (a
// browser's name keeps its capital) and has no full stop, so a caller can
// add to it ("; nothing was sent").
func (p *Problem) Sentence() string {
	switch p.Kind {
	case NoBrowser:
		return "no Chromium browser is installed (winuse looked for Chrome, Brave, Edge, Chromium, Vivaldi, Opera and Ask)"
	case UnknownBrowser:
		return fmt.Sprintf("%q is not a browser winuse knows; use chrome, brave, edge, chromium, vivaldi, opera or ask", p.Browser)
	case NotInstalled:
		s := p.name() + " is not installed"
		if p.Pinned {
			s = "the pinned browser, " + p.name() + ", is not installed"
		}
		if p.Detail != "" {
			s += " (installed: " + p.Detail + ")"
		}
		return s
	case Ambiguous:
		names := make([]string, len(p.Others))
		for i, n := range p.Others {
			names[i] = DisplayName(n)
		}
		return fmt.Sprintf("%s %s accept a debugging connection and no browser is pinned, so winuse will not guess", joinAnd(names), bothOrAll(len(names)))
	case NotRunning:
		return p.name() + " is not running with a debugging connection winuse can use"
	case NoDebugging:
		return p.name() + " is running, but without a debugging connection winuse can use"
	case WrongOwner:
		if p.Browser == "" {
			return fmt.Sprintf("port %d answers as a browser's debugging connection, but it belongs to %s, which is not a browser winuse knows, so winuse will not use it", p.Port, p.Owner)
		}
		return fmt.Sprintf("port %d answers as %s's debugging connection, but it belongs to %s, so winuse will not use it", p.Port, p.name(), p.Owner)
	case UnknownOwner:
		return fmt.Sprintf("winuse could not tell which process owns port %d, so it will not use it", p.Port)
	case NotLoopback:
		return fmt.Sprintf("%s's debugging connection %s is not on this machine's loopback address, so winuse will not use it", p.name(), p.URL)
	case AwaitingApproval:
		return p.name() + " is waiting for the user to approve remote debugging in its \"Allow remote debugging?\" prompt"
	case Refused:
		return fmt.Sprintf("%s refused the debugging connection (%s); its approval prompt was probably declined", p.name(), p.Detail)
	case Unreachable:
		return fmt.Sprintf("%s stopped answering on port %d (%s)", p.name(), p.Port, p.Detail)
	case ToggleOff:
		return "remote debugging is still off in " + p.name()
	case InspectClosed:
		if !p.Running {
			return p.name() + " is not running, so its remote debugging is off"
		}
		return fmt.Sprintf("remote debugging is off in %s, and no %s window shows %s; winuse cannot open it for you, since %s ignores its own pages on the command line (it opens an empty New Tab window instead), so nothing was opened",
			p.name(), p.name(), InspectURL(p.Browser), p.name())
	case ProfileBusy:
		return fmt.Sprintf("a %s is already using winuse's %s profile at %s but does not answer as a debugging connection", p.name(), p.Mode, p.Dir)
	case NoUserData:
		return fmt.Sprintf("no %s profile was found at %s (has %s ever been run?)", p.name(), p.Dir, p.name())
	case NoSuchProfile:
		return fmt.Sprintf("%s has no profile folder %q; it has %s", p.name(), p.Profile, p.Detail)
	case NotStarted:
		return fmt.Sprintf("%s started (pid %d) but never answered as a debugging connection on port %d", p.name(), p.PID, p.Port)
	case CloseFailed:
		return fmt.Sprintf("%s still holds its cookie database after winuse asked it to close", p.name())
	case SeveralOwned:
		return fmt.Sprintf("more than one %s started by winuse is running", p.name())
	case ExtNotInstalled:
		if p.Detail != "" {
			return fmt.Sprintf("the winuse native host points at %s, which no longer exists", p.Detail)
		}
		return "the winuse extension is not installed"
	case ExtNotRegistered:
		return fmt.Sprintf("the winuse native host is not registered for %s, so %s cannot start it", p.name(), p.name())
	case ExtNotLoaded:
		return fmt.Sprintf("the winuse extension is not loaded in %s yet", p.name())
	case ExtDisabled:
		return fmt.Sprintf("the winuse extension is loaded in %s (%s) but switched off", p.name(), p.Detail)
	case ExtBrowserClosed:
		return fmt.Sprintf("the winuse extension is set up in %s, but %s is not running", p.name(), p.name())
	case ExtNotConnected:
		s := fmt.Sprintf("the winuse extension is loaded in %s but has not connected to winuse", p.name())
		if p.Detail != "" {
			s += " (last host log: " + p.Detail + ")"
		}
		return s
	case ExtOutdated:
		return fmt.Sprintf("the winuse extension in %s is out of date and did not reload itself (%s)", p.name(), p.Detail)
	case ExtStrayHost:
		return fmt.Sprintf("the winuse extension in %s was held by a native host of an older winuse that no winuse could reach (%s); winuse ended it, and the extension has not connected again yet", p.name(), p.Detail)
	case ExtPaused:
		return fmt.Sprintf("the user turned winuse off in %s with the winuse toolbar icon", p.name())
	case ExtUnreachable:
		return fmt.Sprintf("the winuse extension in %s is running but did not answer (%s)", p.name(), p.Detail)
	case ExtReconnecting:
		return fmt.Sprintf("the winuse extension in %s disconnected moments ago and has not connected again yet", p.name())
	case ExtSeveralProfiles:
		return fmt.Sprintf("the winuse extension runs in %d %s profiles at once, so winuse will not guess which one to drive", len(p.Others), p.name())
	case ExtCannot:
		return p.Detail + " needs a launched or cloned browser; the winuse extension cannot do it"
	case ExtPolicyBlocked:
		return fmt.Sprintf("a policy on this computer stops %s from loading the winuse extension (%s)", p.name(), p.Detail)
	case ExtStopped:
		return "the user pressed Cancel on " + p.name() + "'s debugging bar, which stopped your browser work"
	case ExtTabOwned:
		return fmt.Sprintf("%s is working in this %s tab, so winuse did not act in it", p.who(), p.name())
	case ExtOtherDebugger:
		return fmt.Sprintf("another debugger (DevTools, most likely) is open on this %s tab, and a tab takes one debugger at a time", p.name())
	case ExtPolicyPage:
		return fmt.Sprintf("a policy on this computer keeps extensions off this page in %s (%s)", p.name(), p.Detail)
	case ExtShotPolicy:
		return fmt.Sprintf("a policy on this computer forbids screenshots in %s (%s)", p.name(), p.Detail)
	case ExtHandedOver:
		return fmt.Sprintf("this %s tab is handed over to the user, who has not handed it back yet", p.name())
	case NoWindowEndpoint:
		s := fmt.Sprintf("this %s window belongs to %s process %d, which has no debugging connection winuse can use", p.name(), p.name(), p.PID)
		if r := p.Reachable(); r != "" {
			s += " (winuse can reach " + r + ")"
		}
		return s
	case SeveralEndpoints:
		return fmt.Sprintf("%s process %d answers on %s, so winuse will not guess which one to use", p.name(), p.PID, joinAnd(p.Others))
	case NativeDown:
		return fmt.Sprintf("%s's own CLI is not usable (%s)", p.name(), p.Detail)
	case NativeOnly:
		return fmt.Sprintf("%s has its own CLI, so winuse does not do this there", p.name())
	}
	return "the Browser Connection failed"
}

func (p *Problem) who() string {
	if p.Detail == "" {
		return "another agent"
	}
	return "another agent (" + p.Detail + ")"
}

// Reachable names the other processes of a NoWindowEndpoint's browser that
// winuse can reach ("Chrome process 4242", "Chrome processes 4242 and
// 5151"), or "" for none.
func (p *Problem) Reachable() string {
	switch len(p.Others) {
	case 0:
		return ""
	case 1:
		return p.name() + " process " + p.Others[0]
	}
	return p.name() + " processes " + joinAnd(p.Others)
}

// Next is the command (or user step) that recovers, worded as winuse's
// other hints are. In a browser with its own CLI, a hint that would set up
// the extension names that CLI first.
func (p *Problem) Next() string {
	next := p.next()
	n, ok := natives[p.Browser]
	if !ok || p.Kind == NativeDown || p.Kind == NativeOnly || !strings.Contains(next, "browser ext install") {
		return next
	}
	return fmt.Sprintf("use %s's own CLI (winuse skill %s); only if that fails: %s", p.name(), n.playbook, next)
}

func (p *Problem) next() string {
	b := p.arg()
	switch p.Kind {
	case NoBrowser:
		return "install Chrome or Edge, then run winuse browser launch"
	case UnknownBrowser, NotInstalled:
		if p.Pinned {
			return "run winuse browser use auto, or pin an installed browser with winuse browser use <browser>"
		}
		return "run winuse browser use to list the installed browsers"
	case Ambiguous:
		return "run winuse browser use " + p.Others[0] + " to pin one (the pin persists)"
	case NotRunning:
		return "to work in the user's own profile, run winuse browser ext install" + b + " --load (it starts " + p.name() + " and loads the winuse extension; tell the user afterwards); only if they want a separate browser, winuse browser launch" + b + " for a winuse profile, or winuse browser clone" + b + " for a copy with their logins"
	case NoDebugging:
		return "for the user's own browser with their logins and tabs, run winuse browser ext install" + b + " --load (winuse loads the extension itself; tell the user afterwards); otherwise winuse browser clone" + b + " for a copy with your logins (--close-source moves your open tabs into it), winuse browser launch" + b + " for a winuse profile, or winuse browser connect" + b + " to use the running browser through its inspect toggle"
	case WrongOwner, UnknownOwner, NotLoopback:
		return "run winuse browser launch" + b + " for a browser winuse starts itself"
	case AwaitingApproval:
		return "click Allow in " + p.name() + "'s \"Allow remote debugging?\" prompt (find its Window with winuse list-windows --app " + p.Browser + ", then winuse click <window> name:Allow; --headed if that is refused), then run winuse browser status" + b
	case Refused:
		return "run winuse browser connect" + b + " again and click Allow in the prompt (winuse click <window> name:Allow); if it cannot be allowed, tell the user and offer winuse browser clone" + b + " for a copy that never asks"
	case Unreachable:
		return "run winuse browser status" + b + " again; if the browser closed, winuse browser launch" + b
	case ToggleOff:
		return "turn on \"Allow remote debugging for this browser instance\" at " + InspectURL(p.Browser) + ", then run winuse browser connect" + b
	case InspectClosed:
		if !p.Running {
			return "ask the user to open " + p.name() + ", then run winuse browser connect" + b + " again"
		}
		launch := p.Browser
		if p.Detail != "" {
			launch = `"` + p.Detail + `"`
		}
		return "open " + InspectURL(p.Browser) + " in a " + p.name() + " window of your own, never in one of the user's tabs: winuse launch-app " + launch +
			" opens a new window; set-value its address bar to " + InspectURL(p.Browser) + " and press-key Return; then turn on \"Allow remote debugging for this browser instance\" (winuse perform-secondary-action <window> id:remote-debugging-enabled Toggle) and run winuse browser connect" + b
	case ProfileBusy:
		return "close that " + p.name() + " window, then run winuse browser " + string(p.Mode) + b + " again"
	case NoUserData:
		return "open " + p.name() + " once so it creates a profile, or run winuse browser launch" + b
	case NoSuchProfile:
		return "run winuse browser clone" + b + " --profile <one of those folders>"
	case NotStarted:
		return "close any " + p.name() + " window using winuse's profile, then run winuse browser " + string(p.Mode) + b + " again"
	case CloseFailed:
		return "close " + p.name() + " yourself, then run winuse browser clone" + b + " again"
	case SeveralOwned:
		return "close the extra " + p.name() + " window, then run winuse browser stop" + b + " again"
	case ExtNotInstalled, ExtNotRegistered:
		return "run winuse browser ext install" + b
	case ExtNotLoaded:
		return "run winuse browser ext install" + b + " --load (winuse loads it itself; tell the user afterwards)"
	case ExtDisabled:
		return "tell the user: in " + p.name() + ", open " + Scheme(p.Browser) + `://extensions and turn on "winuse"; then run winuse browser ext status` + b
	case ExtBrowserClosed:
		return "run winuse browser ext install" + b + " --load (it starts " + p.name() + ", and the extension connects when it starts)"
	case ExtNotConnected:
		return "run winuse browser ext install" + b + " (it registers the native host under every registry key " + p.name() + " may read), then reload the extension: in " + p.name() + ", open " + Scheme(p.Browser) + `://extensions and click the reload icon on "winuse"; if its toolbar icon shows a red "!", hovering it shows why`
	case ExtStrayHost:
		return "the extension starts this winuse's host within 30 seconds: run winuse browser ext status" + b + " --wait 60; if it still does not connect, tell the user: in " + p.name() + ", open " + Scheme(p.Browser) + `://extensions and click the reload icon on "winuse"`
	case ExtOutdated, ExtUnreachable:
		return "tell the user: in " + p.name() + ", open " + Scheme(p.Browser) + `://extensions and click the reload icon on "winuse"; then run winuse browser ext status` + b
	case ExtReconnecting:
		return "it connects again by itself within seconds: run winuse browser ext status" + b + " --wait 30, then the command again"
	case ExtPaused:
		return "do not work around it; if the user wants winuse back, they click the winuse icon in " + p.name() + "'s toolbar (under the puzzle-piece Extensions button), or use winuse browser launch" + b + " for a winuse profile"
	case ExtSeveralProfiles:
		return "ask the user to turn winuse off in all but one " + p.name() + " profile (click its toolbar icon), then run winuse browser status" + b
	case ExtCannot:
		return "run winuse browser launch" + b + " or winuse browser clone" + b + ", which take browser-level commands"
	case ExtPolicyBlocked:
		return "tell the user their administrator's policy blocks it; to work in their own " + p.name() + " anyway, run winuse browser connect" + b + " (its inspect toggle), or winuse browser launch" + b + " for a winuse profile"
	case ExtStopped:
		return "stop and tell the user you stopped because they pressed Cancel; go on only if they ask you to, and then first run winuse tab list <window> and winuse tab claim <window> <tab> on the Tab to work in"
	case ExtTabOwned:
		return "work in a Tab of your own: winuse tab new <window> [url]; winuse tab list <window> shows who holds each Tab"
	case ExtOtherDebugger:
		return "ask the user to close DevTools on that tab, or work in another Tab: winuse tab new <window> [url]"
	case ExtPolicyPage, ExtShotPolicy:
		return "tell the user their administrator's policy blocks it; winuse browser launch" + b + " opens a winuse profile, which the policy may still cover"
	case ExtHandedOver:
		return "wait until the user hands it back (winuse tab handover waits for that), or work in another Tab"
	case NoWindowEndpoint:
		s := "if it is the user's own " + p.name() + ", run winuse browser ext install" + b + " to reach it through the winuse extension; "
		if r := p.Reachable(); r != "" {
			return s + "otherwise work in a window of " + r
		}
		return s + "otherwise run winuse browser launch" + b + " and work in its windows"
	case SeveralEndpoints:
		return "restart that " + p.name() + " with one debugging port; if winuse launched it, run winuse browser stop" + b + ", then winuse browser launch" + b
	case NativeDown:
		fallback := "fall back to the winuse extension with winuse browser ext install" + b + " --load, and tell the user why"
		if !p.Running {
			return "open it with winuse launch-app " + p.name() + " and run winuse browser status" + b + " again; if it still fails, " + fallback
		}
		return fallback
	case NativeOnly:
		return "read winuse skill " + natives[p.Browser].playbook + ", or name another browser; if its CLI fails, winuse browser ext install" + b + " --load sets up the extension there"
	}
	return "run winuse browser status"
}

// joinAnd joins names as "A and B" or "A, B and C".
func joinAnd(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func bothOrAll(n int) string {
	if n == 2 {
		return "both"
	}
	return "all"
}
