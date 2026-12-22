package browser

// One case per failure state: the exact sentence the agent relays and
// the exact next command. A new Kind without a case here fails
// TestEveryKindHasASentence.

import (
	"strings"
	"testing"
)

var problemCases = []struct {
	name     string
	p        Problem
	sentence string
	next     string
}{
	{"no browser", Problem{Kind: NoBrowser},
		"no Chromium browser is installed (winuse looked for Chrome, Brave, Edge, Chromium, Vivaldi, Opera and Ask)",
		"install Chrome or Edge, then run winuse browser launch"},
	{"unknown browser", Problem{Kind: UnknownBrowser, Browser: "firefox"},
		`"firefox" is not a browser winuse knows; use chrome, brave, edge, chromium, vivaldi, opera or ask`,
		"run winuse browser use to list the installed browsers"},
	{"not installed", Problem{Kind: NotInstalled, Browser: "opera", Detail: "chrome, edge"},
		"Opera is not installed (installed: chrome, edge)",
		"run winuse browser use to list the installed browsers"},
	{"pinned not installed", Problem{Kind: NotInstalled, Browser: "vivaldi", Pinned: true, Detail: "chrome"},
		"the pinned browser, Vivaldi, is not installed (installed: chrome)",
		"run winuse browser use auto, or pin an installed browser with winuse browser use <browser>"},
	{"ambiguous, two", Problem{Kind: Ambiguous, Others: []string{"chrome", "edge"}},
		"Chrome and Edge both accept a debugging connection and no browser is pinned, so winuse will not guess",
		"run winuse browser use chrome to pin one (the pin persists)"},
	{"ambiguous, three", Problem{Kind: Ambiguous, Others: []string{"chrome", "brave", "edge"}},
		"Chrome, Brave and Edge all accept a debugging connection and no browser is pinned, so winuse will not guess",
		"run winuse browser use chrome to pin one (the pin persists)"},
	{"not running", Problem{Kind: NotRunning, Browser: "chrome"},
		"Chrome is not running with a debugging connection winuse can use",
		"to work in the user's own profile, run winuse browser ext install chrome --load (it starts Chrome and loads the winuse extension; tell the user afterwards); only if they want a separate browser, winuse browser launch chrome for a winuse profile, or winuse browser clone chrome for a copy with their logins"},
	{"running without debugging", Problem{Kind: NoDebugging, Browser: "edge"},
		"Edge is running, but without a debugging connection winuse can use",
		"for the user's own browser with their logins and tabs, run winuse browser ext install edge --load (winuse loads the extension itself; tell the user afterwards); otherwise winuse browser clone edge for a copy with your logins (--close-source moves your open tabs into it), winuse browser launch edge for a winuse profile, or winuse browser connect edge to use the running browser through its inspect toggle"},
	{"native CLI down", Problem{Kind: NativeDown, Browser: "ask", Running: true, Detail: "timed out"},
		"Ask's own CLI is not usable (timed out)",
		"fall back to the winuse extension with winuse browser ext install ask --load, and tell the user why"},
	{"native only", Problem{Kind: NativeOnly, Browser: "ask"},
		"Ask has its own CLI, so winuse does not do this there",
		"read winuse skill browser-ask, or name another browser; if its CLI fails, winuse browser ext install ask --load sets up the extension there"},
	{"wrong owner", Problem{Kind: WrongOwner, Browser: "chrome", Owner: "brave.exe", Port: 9222},
		"port 9222 answers as Chrome's debugging connection, but it belongs to brave.exe, so winuse will not use it",
		"run winuse browser launch chrome for a browser winuse starts itself"},
	{"owner not a browser", Problem{Kind: WrongOwner, Owner: "node.exe", Port: 9222},
		"port 9222 answers as a browser's debugging connection, but it belongs to node.exe, which is not a browser winuse knows, so winuse will not use it",
		"run winuse browser launch for a browser winuse starts itself"},
	{"unknown owner", Problem{Kind: UnknownOwner, Port: 9223},
		"winuse could not tell which process owns port 9223, so it will not use it",
		"run winuse browser launch for a browser winuse starts itself"},
	{"not loopback", Problem{Kind: NotLoopback, Browser: "chrome", URL: "ws://10.0.0.7:9222/devtools/browser/x"},
		"Chrome's debugging connection ws://10.0.0.7:9222/devtools/browser/x is not on this machine's loopback address, so winuse will not use it",
		"run winuse browser launch chrome for a browser winuse starts itself"},
	{"awaiting approval", Problem{Kind: AwaitingApproval, Browser: "chrome"},
		`Chrome is waiting for the user to approve remote debugging in its "Allow remote debugging?" prompt`,
		`click Allow in Chrome's "Allow remote debugging?" prompt (find its Window with winuse list-windows --app chrome, then winuse click <window> name:Allow; --headed if that is refused), then run winuse browser status chrome`},
	{"refused", Problem{Kind: Refused, Browser: "chrome", Detail: "403 Forbidden"},
		"Chrome refused the debugging connection (403 Forbidden); its approval prompt was probably declined",
		"run winuse browser connect chrome again and click Allow in the prompt (winuse click <window> name:Allow); if it cannot be allowed, tell the user and offer winuse browser clone chrome for a copy that never asks"},
	{"unreachable", Problem{Kind: Unreachable, Browser: "edge", Port: 9301, Detail: "connection refused"},
		"Edge stopped answering on port 9301 (connection refused)",
		"run winuse browser status edge again; if the browser closed, winuse browser launch edge"},
	{"toggle off", Problem{Kind: ToggleOff, Browser: "edge"},
		"remote debugging is still off in Edge",
		`turn on "Allow remote debugging for this browser instance" at edge://inspect/#remote-debugging, then run winuse browser connect edge`},
	{"inspect page closed", Problem{Kind: InspectClosed, Browser: "brave", Running: true, Detail: `C:\b\brave.exe`},
		"remote debugging is off in Brave, and no Brave window shows brave://inspect/#remote-debugging; winuse cannot open it for you, since Brave ignores its own pages on the command line (it opens an empty New Tab window instead), so nothing was opened",
		`open brave://inspect/#remote-debugging in a Brave window of your own, never in one of the user's tabs: winuse launch-app "C:\b\brave.exe" opens a new window; set-value its address bar to brave://inspect/#remote-debugging and press-key Return; then turn on "Allow remote debugging for this browser instance" (winuse perform-secondary-action <window> id:remote-debugging-enabled Toggle) and run winuse browser connect brave`},
	{"inspect page closed, browser closed", Problem{Kind: InspectClosed, Browser: "chrome"},
		"Chrome is not running, so its remote debugging is off",
		"ask the user to open Chrome, then run winuse browser connect chrome again"},
	{"profile busy", Problem{Kind: ProfileBusy, Browser: "chrome", Mode: ModeLaunch, Dir: `C:\w\profile-chrome`},
		`a Chrome is already using winuse's launch profile at C:\w\profile-chrome but does not answer as a debugging connection`,
		"close that Chrome window, then run winuse browser launch chrome again"},
	{"no user data", Problem{Kind: NoUserData, Browser: "brave", Dir: `C:\u\Brave-Browser\User Data`},
		`no Brave profile was found at C:\u\Brave-Browser\User Data (has Brave ever been run?)`,
		"open Brave once so it creates a profile, or run winuse browser launch brave"},
	{"no such profile", Problem{Kind: NoSuchProfile, Browser: "chrome", Profile: "Work", Detail: "Default, Profile 1"},
		`Chrome has no profile folder "Work"; it has Default, Profile 1`,
		"run winuse browser clone chrome --profile <one of those folders>"},
	{"not started", Problem{Kind: NotStarted, Browser: "chrome", Mode: ModeClone, PID: 4242, Port: 9301},
		"Chrome started (pid 4242) but never answered as a debugging connection on port 9301",
		"close any Chrome window using winuse's profile, then run winuse browser clone chrome again"},
	{"close failed", Problem{Kind: CloseFailed, Browser: "chrome"},
		"Chrome still holds its cookie database after winuse asked it to close",
		"close Chrome yourself, then run winuse browser clone chrome again"},
	{"several owned", Problem{Kind: SeveralOwned, Browser: "edge"},
		"more than one Edge started by winuse is running",
		"close the extra Edge window, then run winuse browser stop edge again"},

	// The winuse extension (ticket 02).
	{"ext not installed", Problem{Kind: ExtNotInstalled, Browser: "chrome"},
		"the winuse extension is not installed",
		"run winuse browser ext install chrome"},
	{"ext host binary gone", Problem{Kind: ExtNotInstalled, Browser: "chrome", Detail: `C:\old\winuse.exe`},
		`the winuse native host points at C:\old\winuse.exe, which no longer exists`,
		"run winuse browser ext install chrome"},
	{"ext not registered", Problem{Kind: ExtNotRegistered, Browser: "edge"},
		"the winuse native host is not registered for Edge, so Edge cannot start it",
		"run winuse browser ext install edge"},
	{"ext not loaded", Problem{Kind: ExtNotLoaded, Browser: "brave"},
		"the winuse extension is not loaded in Brave yet",
		"run winuse browser ext install brave --load (winuse loads it itself; tell the user afterwards)"},
	{"ext disabled", Problem{Kind: ExtDisabled, Browser: "chrome", Detail: "Default, Profile 1"},
		"the winuse extension is loaded in Chrome (Default, Profile 1) but switched off",
		`tell the user: in Chrome, open chrome://extensions and turn on "winuse"; then run winuse browser ext status chrome`},
	{"ext browser closed", Problem{Kind: ExtBrowserClosed, Browser: "chrome"},
		"the winuse extension is set up in Chrome, but Chrome is not running",
		"run winuse browser ext install chrome --load (it starts Chrome, and the extension connects when it starts)"},
	{"ext not connected", Problem{Kind: ExtNotConnected, Browser: "edge", Detail: "no hello from the extension: EOF"},
		"the winuse extension is loaded in Edge but has not connected to winuse (last host log: no hello from the extension: EOF)",
		`run winuse browser ext install edge (it registers the native host under every registry key Edge may read), then reload the extension: in Edge, open edge://extensions and click the reload icon on "winuse"; if its toolbar icon shows a red "!", hovering it shows why`},
	{"ext outdated", Problem{Kind: ExtOutdated, Browser: "chrome", Detail: "it did not reconnect within 15s after reloading"},
		"the winuse extension in Chrome is out of date and did not reload itself (it did not reconnect within 15s after reloading)",
		`tell the user: in Chrome, open chrome://extensions and click the reload icon on "winuse"; then run winuse browser ext status chrome`},
	{"ext stray host", Problem{Kind: ExtStrayHost, Browser: "chrome", Detail: `pid 77, C:\w\winuse.old.exe`},
		`the winuse extension in Chrome was held by a native host of an older winuse that no winuse could reach (pid 77, C:\w\winuse.old.exe); winuse ended it, and the extension has not connected again yet`,
		`the extension starts this winuse's host within 30 seconds: run winuse browser ext status chrome --wait 60; if it still does not connect, tell the user: in Chrome, open chrome://extensions and click the reload icon on "winuse"`},
	{"ext paused", Problem{Kind: ExtPaused, Browser: "chrome"},
		"the user turned winuse off in Chrome with the winuse toolbar icon",
		"do not work around it; if the user wants winuse back, they click the winuse icon in Chrome's toolbar (under the puzzle-piece Extensions button), or use winuse browser launch chrome for a winuse profile"},
	{"ext unreachable", Problem{Kind: ExtUnreachable, Browser: "chrome", Detail: "i/o timeout"},
		"the winuse extension in Chrome is running but did not answer (i/o timeout)",
		`tell the user: in Chrome, open chrome://extensions and click the reload icon on "winuse"; then run winuse browser ext status chrome`},
	{"ext reconnecting", Problem{Kind: ExtReconnecting, Browser: "brave", PID: 6624},
		"the winuse extension in Brave disconnected moments ago and has not connected again yet",
		"it connects again by itself within seconds: run winuse browser ext status brave --wait 30, then the command again"},
	{"ext several profiles", Problem{Kind: ExtSeveralProfiles, Browser: "chrome", Others: []string{"ab12cd34", "ef56ab78"}},
		"the winuse extension runs in 2 Chrome profiles at once, so winuse will not guess which one to drive",
		"ask the user to turn winuse off in all but one Chrome profile (click its toolbar icon), then run winuse browser status chrome"},
	{"ext cannot", Problem{Kind: ExtCannot, Detail: "Browser.setDownloadBehavior"},
		"Browser.setDownloadBehavior needs a launched or cloned browser; the winuse extension cannot do it",
		"run winuse browser launch or winuse browser clone, which take browser-level commands"},
	{"ext policy blocked", Problem{Kind: ExtPolicyBlocked, Browser: "edge", Detail: "ExtensionDeveloperModeSettings is 1, which keeps Developer mode off"},
		"a policy on this computer stops Edge from loading the winuse extension (ExtensionDeveloperModeSettings is 1, which keeps Developer mode off)",
		"tell the user their administrator's policy blocks it; to work in their own Edge anyway, run winuse browser connect edge (its inspect toggle), or winuse browser launch edge for a winuse profile"},

	{"ext stopped", Problem{Kind: ExtStopped, Browser: "chrome"},
		"the user pressed Cancel on Chrome's debugging bar, which stopped your browser work",
		"stop and tell the user you stopped because they pressed Cancel; go on only if they ask you to, and then first run winuse tab list <window> and winuse tab claim <window> <tab> on the Tab to work in"},
	{"ext tab owned", Problem{Kind: ExtTabOwned, Browser: "chrome", Detail: "codex"},
		"another agent (codex) is working in this Chrome tab, so winuse did not act in it",
		"work in a Tab of your own: winuse tab new <window> [url]; winuse tab list <window> shows who holds each Tab"},
	{"ext other debugger", Problem{Kind: ExtOtherDebugger, Browser: "edge"},
		"another debugger (DevTools, most likely) is open on this Edge tab, and a tab takes one debugger at a time",
		"ask the user to close DevTools on that tab, or work in another Tab: winuse tab new <window> [url]"},
	{"ext policy page", Problem{Kind: ExtPolicyPage, Browser: "chrome", Detail: "This page cannot be scripted due to an ExtensionsSettings policy"},
		"a policy on this computer keeps extensions off this page in Chrome (This page cannot be scripted due to an ExtensionsSettings policy)",
		"tell the user their administrator's policy blocks it; winuse browser launch chrome opens a winuse profile, which the policy may still cover"},
	{"ext shot policy", Problem{Kind: ExtShotPolicy, Browser: "chrome", Detail: "screenshots are disabled"},
		"a policy on this computer forbids screenshots in Chrome (screenshots are disabled)",
		"tell the user their administrator's policy blocks it; winuse browser launch chrome opens a winuse profile, which the policy may still cover"},
	{"ext handed over", Problem{Kind: ExtHandedOver, Browser: "chrome", Detail: "claude"},
		"this Chrome tab is handed over to the user, who has not handed it back yet",
		"wait until the user hands it back (winuse tab handover waits for that), or work in another Tab"},

	// A Window's own browser process.
	{"no endpoint for the window", Problem{Kind: NoWindowEndpoint, Browser: "chrome", PID: 5151},
		"this Chrome window belongs to Chrome process 5151, which has no debugging connection winuse can use",
		"if it is the user's own Chrome, run winuse browser ext install chrome to reach it through the winuse extension; otherwise run winuse browser launch chrome and work in its windows"},
	{"no endpoint for the window, others reachable", Problem{Kind: NoWindowEndpoint, Browser: "chrome", PID: 5151, Others: []string{"4242", "6000"}},
		"this Chrome window belongs to Chrome process 5151, which has no debugging connection winuse can use (winuse can reach Chrome processes 4242 and 6000)",
		"if it is the user's own Chrome, run winuse browser ext install chrome to reach it through the winuse extension; otherwise work in a window of Chrome processes 4242 and 6000"},
	{"several endpoints for one process", Problem{Kind: SeveralEndpoints, Browser: "edge", PID: 4242, Others: []string{"port 9301 (winuse's own profile)", "port 9222 (a debugging port on this machine)"}},
		"Edge process 4242 answers on port 9301 (winuse's own profile) and port 9222 (a debugging port on this machine), so winuse will not guess which one to use",
		"restart that Edge with one debugging port; if winuse launched it, run winuse browser stop edge, then winuse browser launch edge"},
}

func TestProblemSentences(t *testing.T) {
	for _, tc := range problemCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.p.Sentence(); got != tc.sentence {
				t.Errorf("sentence = %q\n            want %q", got, tc.sentence)
			}
			if got := tc.p.Next(); got != tc.next {
				t.Errorf("next = %q\n        want %q", got, tc.next)
			}
			if tc.p.Error() != tc.sentence {
				t.Error("Error() is not the sentence")
			}
			for _, s := range []string{tc.sentence, tc.next} {
				if strings.ContainsAny(s, "\u2013\u2014\u2018\u2019\u201c\u201d\n") {
					t.Errorf("%q has a dash, curly quote or line break", s)
				}
			}
			// winuse's message style: no full stop, a lower-case start but
			// for a browser's name, and the glossary's words (CONTEXT.md).
			if strings.HasSuffix(tc.sentence, ".") || strings.Contains(tc.sentence, "endpoint") {
				t.Errorf("sentence %q ends in a full stop or says endpoint", tc.sentence)
			}
			if first := strings.Fields(tc.sentence)[0]; first != strings.ToLower(first) && !strings.HasPrefix(first, DisplayName(tc.p.Browser)) && first != "Browser.setDownloadBehavior" {
				t.Errorf("sentence %q starts with a capital", tc.sentence)
			}
		})
	}
}

func TestEveryKindHasASentence(t *testing.T) {
	covered := map[Kind]bool{}
	for _, tc := range problemCases {
		covered[tc.p.Kind] = true
	}
	for k := NoBrowser; k < kindEnd; k++ {
		if !covered[k] {
			t.Errorf("kind %d has no sentence case", k)
		}
		if p := (&Problem{Kind: k, Browser: "chrome", Others: []string{"chrome", "edge"}}); p.Sentence() == "the Browser Connection failed" {
			t.Errorf("kind %d falls through to the generic sentence", k)
		}
	}
}
