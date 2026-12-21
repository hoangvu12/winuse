Status: research, decision note. Written 2026-12-21. Since then, the non-activating maximize has shipped (ADR 0011 amendment) and the WebView2 child-window route was measured and rejected.

# How winuse can run every Action in the background

The question was: which design lets winuse run every Action without taking the user's pointer, keyboard or foreground, on the user's own machine and running apps? VMs, Sandbox and anything like them were ruled out by the user.

This note is the result of a council of three models: opus, astra and neon. Each one proposed a design independently, then scored all three blind. The user asked for fresh research, so it does not build on `.scratch/headless-gaps/` or the earlier headless specs.

Evidence tags: **[M]** measured on this PC, **[C]** source read, **[D]** docs, **[I]** inference.

## The user's decisions (2026-12-21, after the council)

- **No DLL injection.** Grafts 1 and 2 below are dropped. Both load winuse code into the user's apps, and games and security software may ban or block that. They stay in this note only as a record of what was found.
- **Pen/touch was measured and rejected.** See "Pen/touch measured" below.
- What remains is C's broker contract plus Graft 3 without pen/touch.

## Results since (2026-12-21)

- **Non-activating maximize: shipped.** `maximize-window` is Headless. A normal Window gets B's `WS_MAXIMIZE` style and the work-area rectangle; a minimized one gets A's maximized placement, then the non-activating restore. A's sequence was not used for normal Windows because minimizing an app that minimizes to the tray hides it. Measured on WPF and WinForms fixtures, Notepad, Calculator and Chrome with no foreground change (`maximize-probe/`, ADR 0011's amendment). The resize must be synchronous: on the e2e runner an asynchronous one landed after a quick `restore-window` and became the Window's normal size.
- **WebView2 child windows: rejected.** See "WebView2 measured" below.

## WebView2 measured

[M] `webview2-probe/`, run on this PC. A WinForms fixture hosted WebView2 (runtime 159, its own profile in temp) and opened without activating. A driver sent winuse's Chromium-route sequences to one child window at a time while the user's window held the foreground, and recorded every foreground change.

The fixture's window tree: the host's `WindowsForms10.Window` → `Chrome_WidgetWin_0` (the host's process) → `Chrome_WidgetWin_1` (msedgewebview2) → `Chrome_RenderWidgetHostHWND` and `Intermediate D3D Window`.

| Target | Typing (activation pair + VK_PACKET) | Click, right click (mouse messages only) | Foreground |
|---|---|---|---|
| `Chrome_WidgetWin_0` | nothing typed | nothing | **taken by the host** (`run-all-targets.txt`) |
| `Chrome_WidgetWin_1` | trusted keydown and input | trusted click and contextmenu | **taken by the host**, with keys and with clicks alone (3 of 3) |
| `Chrome_RenderWidgetHostHWND` | nothing typed | trusted click and contextmenu | **taken by the host**, with clicks alone |

The foreground stayed the user's for 1.5 s after the page loaded and moved to the host about 30 ms after the first message, every run. Chromium asks its WebView2 host for focus on a mousedown or an activation, and the host activates its top-level window. Unlike a top-level Chrome or Electron Window, no message route into WebView2 keeps the foreground. The fixture was started from the foreground app's process tree, so it had the right to take the foreground; a host the user started may be refused by the foreground lock and flash its taskbar button instead, which is still interference.

So WebView2 Pages are reached only through a Browser Connection: `launch-app --cdp` starts a WebView2 App with a debugging port. `internal/win/chromium.go` keeps WebView2 out of the message route.

## Pen/touch measured

[M] `pen-touch-probe/`, run on this PC. A probe opened its own WPF and WinForms windows, not activated and topmost, so nothing covered the tap point. It injected through `InjectSyntheticPointerInput` with `POINTER_FEEDBACK_NONE`, and recorded every foreground change with a `SetWinEventHook(EVENT_SYSTEM_FOREGROUND)` hook during each tap. The user was using Brave at the time.

| Target | Pen hover | Pen tap | Touch tap |
|---|---|---|---|
| WPF, default WISP stack (`run-default.txt`) | Nothing reached the window (`IsMouseOver=False`, `IsStylusOver=False`); **it moved the real cursor** | **Took the foreground**; no Click; **moved the real cursor** | **Took the foreground**; no Click |
| WPF, WM_POINTER stack (`run-pointer.txt`) | not run | not run | **Took the foreground**; Click fired **twice** (touch, then the mouse promoted from it) |
| WinForms | MouseEnter; **moved the real cursor** | Click; **took the foreground** | Click; **took the foreground** |

So, on this PC:
- A synthetic pen moves the system cursor: it is promoted to the mouse.
- Every tap activated the target window, because these apps leave `WM_POINTERACTIVATE` to `DefWindowProc`, which activates.
- The user's own apps can't be changed to answer `PA_NOACTIVATE`.

This contradicts trycua/cua's note that WPF consumes the input without fronting, at least for top-level WPF windows on Windows 11 26200. Pen/touch is not a background route.

Probe artifact: on startup, the probe's own topmost WinForms window briefly took the foreground. After each tap the probe gave the foreground back with `SetForegroundWindow`, which succeeded every time.

## Short answer

There is no single technique that makes everything background. Windows has one cursor, one foreground and one keyboard per desktop. Many apps check that real state before they accept input. They ask where the cursor is, whether they hold capture, whether a key is down, and whether they are active. A posted message on its own fails those checks.

What does work:

1. **A wider set of routes that run outside the app.** Some gaps close without touching the app's process: non-activating maximize (shipped), Java Access Bridge, CDP IME, and system APIs for shell settings.
2. **An opt-in "input virtualizer" inside the app.** This is the only route found to hover, drag, WPF clicks and context menus on the user's *already-running* apps. A small DLL loaded into one app answers those state checks with virtual values while winuse sends it messages. The user's real cursor and foreground stay put. It worked in probes on WPF and WinForms windows, but only when the DLL was loaded into the probe's own process. **Loading it into another process has not been measured yet.** The price is running winuse code inside the user's apps.
3. **A strict contract.** Each Action takes one route that has been certified for that app, framework, control, Action and window state. The route runs once and its result is read back. When no certified route exists, winuse refuses and sends nothing. A delivery whose effect is unclear never triggers a second route.

Even with all three, some things stay open. These are listed under "What stays open" below.

## Rubric and vote

The rubric came from the user's words:
1. Coverage of "everything".
2. The user keeps control.
3. It works on the user's own machine and data.
4. Evidence.
5. Cost and risk to ship.

Each criterion was scored 1 to 10.

| Label | Proposal (one line) | Author | opus | astra | neon | Total | Ranks (opus, astra, neon) |
|---|---|---|---|---|---|---|---|
| A | Per-App input virtualizer (in-process hooks), loaded per thread with `SetWindowsHookEx`, plus a WH_CBT activation guard | opus | 39 | 36 | 34 | 109 | 1, 2, 2 |
| B | Three tiers: out-of-process extras, UIAccess, then an injected shim DLL | neon | 31 | 32 | 32 | 95 | 3, 3, 3 |
| C | Target-local action broker: certified routes only, never fall back to desktop input | astra | 35 | 42 | 36 | 113 | 2, 1, 1 |

**C wins**: it was ranked first by two of the three voters. The full proposals, ballots and probe files are in `council/`. Each ballot lists the claims it checked and found wrong.

## The chosen design: C's broker, with grafts

### Base (from C): a route broker with a background contract

- Every Action resolves its target against the latest read and picks one eligible route. It runs that route once and verifies an observable effect. The answer is `verified`, `delivered/unverified` or `unsupported`. After an ambiguous delivery, winuse never tries a second route that changes something. (C §1)
- A route is certified, not an API family. Each route is tested on fixture apps while another fixture holds the foreground and keyboard focus. The test records foreground, focus, cursor, capture and key state during the Action (with `SetWinEventHook` and `GetGUIThreadInfo`), not just before and after. A route that interferes is disabled. (C §3; the voters named this C's best idea.)
- Why certification matters: even plain UIA Invoke can move focus. Win32 buttons go through Microsoft's managed UIA proxy, which calls `Misc.SetFocus` in `Invoke` [C] (dotnet/wpf `WindowsButton.cs:457-470`, checked by two voters).

### Graft 1 (from A): prevent self-activation instead of detecting it

- A WH_CBT hook on the target's UI thread returns 1 for `HCBT_ACTIVATE` and `HCBT_SETFOCUS` while an Action runs. Per the docs, returning 1 "prevents" the operation [D] (CBTProc).
- [M] On a hidden desktop, `ShowWindow(SW_MAXIMIZE)` with the guard left the window maximized and not active. Without the guard, it was active (`council/evidence/A/cbt-out.txt`).
- Not yet measured on the input desktop, or against an app that is already active.
- A WH_CBT hook on another process's thread loads a DLL into that process, so this graft shares Graft 2's trust question.

### Graft 2 (from A, with B's measurements): the opt-in in-process input virtualizer

This is the only route the panel found to hover, drag, double, right and middle clicks, WPF context menus and canvas points on the user's running apps.

- **Why posted messages alone fail.** [M] A background WPF window ignored every posted mouse message: move, double, right, middle and `WM_CONTEXTMENU` (`evidence/B/probe_wpf_bg.out.txt`). [C] WPF checks `GetCapture()` or `WindowFromPoint(GetCursorPos())` before it accepts a move (dotnet/wpf `HwndMouseInputProvider.cs:1271-1329`).
- **What the hooks achieved.** These measurements were in the probe's own process, with the user's foreground and cursor unchanged:
  - WPF: hover (`IsMouseOver=True`), middle click, right click that opened a real `ContextMenu` (`CtxIsOpen=True`), and a canvas drag with `CaptureMouse` [M] (`evidence/B/probe_wpf_shim.out.txt`, `probe_wpf_shim2.out.txt`).
  - WinForms: hover stuck once a `WH_GETMESSAGE` hook swallowed `WM_MOUSELEAVE` [M] (`evidence/A/winforms-out.txt`).
- **What did not work, or proves less than it looks.** The voters checked these:
  - A WPF double click on a button failed.
  - WPF TextBox click-and-type failed. It only worked after the probe called `TextBox.Focus()` itself.
  - The shim hooks 13 user32 functions, not the 16 its proposal claimed. There are no imm32, ole32 or raw-input hooks.
  - The DLL was loaded with `DllImport` into the probe's own process, so **no cross-process load was measured**.
  - In A's WPF hover probe, the probe called a real `SetCapture` in-process. That proves WPF's gate, not the virtual hook.
- **How to load it.** Use A's way: `SetWindowsHookEx(WH_GETMESSAGE, …, tid)` per thread. It is documented, and it looks less like malware than B's `CreateRemoteThread`. Hook with Microsoft Detours, not hand-rolled byte patches.
  - The hooks are process-wide once installed, so they pass through unchanged outside an Action.
  - A 32-bit target needs a 32-bit caller process [D] (SetWindowsHookEx).
  - `UnhookWindowsHookEx` does not unload the DLL at once (neon ballot).
- **Trust and limits.**
  - Opt-in per app, with the user's consent, like ADR 0013's running-Electron attach.
  - Real input on that thread ends the session with exit 130, the same as Esc.
  - Never used on elevated, protected (PPL), AppContainer or Store apps, the shell, anti-cheat titles, or Chromium browsers (they keep CDP).
  - Check eligibility first with `GetProcessMitigationPolicy(ProcessSignaturePolicy)`, the integrity level and AppContainer state, and a deny-list (B).

### Graft 3: out-of-process wins that need no injection

- **Non-activating maximize.** winuse's `internal/win/placement.go:64-66` says Windows has none. Two members measured otherwise:
  - A: minimize with `SW_SHOWMINNOACTIVE` and `WPF_RESTORETOMAXIMIZED`, then `ShowWindow(SW_SHOWNOACTIVATE)`. The window ended `zoomed=true` and the other window stayed active [M] (`evidence/A/out.txt` row D, hidden desktop). Cost: a brief minimize flicker.
  - B: set the `WS_MAXIMIZE` style, then `SetWindowPos(SWP_NOACTIVATE|SWP_FRAMECHANGED)`. The window reported `zoomed=1` and the foreground was unchanged, on Win32 and WPF [M] (`evidence/B/probe_max_bg.out.txt`). One voter warned that the style hack can leave the app's own window state inconsistent.
  - Prefer A's sequence, because it uses the system's real maximized state. Measure both on real apps before choosing.
- ~~**WebView2 child windows** (B). `internal/win/chromium.go:39-41` limits the Chromium message route to top-level `Chrome_WidgetWin_1`. Embedded WebView2 hosts are child windows and are not covered. Not measured yet [I].~~ **Measured and rejected:** see "WebView2 measured" above.
- **Java Access Bridge** `doAccessibleActions` and `setTextContents` for Java controls (C) [D].
- **CDP `Input.imeSetComposition`** for IME composition on pages (C) [D]. `Input.insertText` is already implemented (`internal/helper/pageactions.go:973`).
- **System APIs instead of shell flyouts.** `IAudioEndpointVolume` for volume and `Windows.Devices.Radios` for radios (B and C). `UserNotificationListener` can read and dismiss notifications, but it needs package identity, which means a sparse MSIX (B) [D].
- **Pen and touch, as a narrow route** (from the outside reference trycua/cua, `libs/cua-driver/rust/`).
  - cua uses synthetic pen/touch for a pixel click only when the target is the visible window at that point.
  - Its code says WPF's stylus stack consumes the input. On WinUI3 the route took the foreground in 8 of 8 tests (`platform-windows/src/input/delivery.rs:110-137`).
  - `WM_POINTERACTIVATE` lets the app choose `PA_NOACTIVATE` [D]. B's claim that pen/touch always steals the foreground is wrong.
  - ~~This is a candidate for visible WPF windows only, and it needs certification.~~ **Measured and rejected:** see "Pen/touch measured" above.

## Claims the panel found wrong

- **Parking a window off-screen with `SetWindowPlacement` (A) does not work.** The docs say Windows moves a fully off-screen placement back into view [D] (SetWindowPlacement).
- **UIAccess for administrator windows (A and B) is a weak fit.**
  - Microsoft says UIAccess should not be used by apps that are not assistive technology.
  - A UIAccess process started by a non-admin user cannot reach elevated UI.
  - It needs a trusted signature and an install under Program Files [D] (uiauto-securityoverview).
  - Treat it as an open decision for the user, not part of the design.
- **B's "Closed" rows for games (raw input), OLE drag and drop, TSF IME and WPF typing are not supported by its own probes.** See the ballots.
- **C's claim that maximize can only be a "fit to work area"** is contradicted by the measurements above.

## What stays open even with this design

- Windows covered by another window, for any screen-coordinate route (pen/touch).
- Games that read raw input, or that run anti-cheat.
- UWP and WinUI3 (CoreWindow) apps, for anything beyond UIA, because the in-process tier can't load into AppContainer apps.
- Start, the tray and quick-settings flyouts as UI. Their system APIs cover some of the settings.
- Minimized Store apps: they have no UI tree, and a restore takes the foreground.
- Raise, which by definition means taking the foreground. A z-order-only raise would be a different Action.
- OLE drag and drop between two apps: not shown.
- TSF-only IME outside pages.
- Administrator windows, unless the user accepts UIAccess.

## Experiments, in order

1. ~~**Cheap, no injection.**~~ Done on 2026-12-21: the non-activating maximize shipped, and the WebView2 child-window route was rejected (see "Results since").
2. ~~**The deciding experiment for the in-process tier.**~~ Dropped: the user decided against DLL injection. Load the hook DLL with `SetWindowsHookEx` into a separate fixture WPF app and a separate fixture WinForms app, never the user's apps. Then:
   - Measure hover, right click with its context menu, a drag and typing, while another fixture holds the foreground.
   - Record foreground, focus, cursor and capture *during* the Action.
   - Repeat with the WH_CBT guard against an app that activates itself.
3. ~~**Pen/touch on a visible fixture WPF window.**~~ Done on 2026-12-21 and rejected (see "Pen/touch measured").
4. **Write an ADR** that amends ADR 0010, 0011 and 0013 with the certified-route contract and the opt-in in-process tier, then turn the results of 1-3 into tickets.
