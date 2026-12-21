# Ballot (opus)

## Scores

| Proposal | 1 Coverage | 2 User keeps control | 3 User's machine and data | 4 Evidence | 5 Cost and risk | Total |
|---|---|---|---|---|---|---|
| A | 8 | 9 | 8 | 8 | 6 | **39** |
| B | 9 | 7 | 7 | 4 | 4 | **31** |
| C | 5 | 8 | 8 | 6 | 8 | **35** |

**A**
1. Coverage 8: The in-process layer closes hover, drag, `@x,y`, double/right/middle clicks, keys and WPF menus for Win32, WinForms, WPF, Qt and Java. It is honest that UWP/CoreWindow, games, the shell, minimized Store apps and TSF-only IME stay open. WinUI3 is not addressed.
2. Control 9: It is the only design that prevents a target from activating itself (WH_CBT returns 1 on HCBT_ACTIVATE/SETFOCUS, measured). It ends the session when the user touches the app and swallows the app's reactions to the real input state. It touches no global input state.
3. Machine/data 8: It works on the user's running apps, needs consent per app, hooks per thread and unhooks after each Action. A crash inside the DLL still takes down the user's app.
4. Evidence 8: The WPF gate and the Qt citations check out against source. The probes measure what they claim, and the hidden-desktop CBT result is correctly tagged [I] for the input desktop. Two weak spots: the Detours "Store apps" citation is misread, and the proposal ignores its own measured non-activating maximize.
5. Cost 6: It needs a three-architecture Detours DLL, a test suite per framework, EDR friction, and UIAccess signing plus a Program Files install. Loading through per-thread `SetWindowsHookEx` is documented and looks less like malware than `CreateRemoteThread`.

**B**
1. Coverage 9: It is the broadest design. It covers everything A does, plus the WebView2 child-HWND Chromium route, shell capability APIs (notifications, audio, radios, brightness), OLE `IDropTarget` and IME. Several "Closed" rows are overclaimed: games through WM_INPUT, WPF typing, OLE.
2. Control 7: Transactions bounded by a watchdog are good. But nothing stops an app from activating itself, nothing ends the session on user input, and the `WS_MAXIMIZE` style hack can leave the app's own window state inconsistent.
3. Machine/data 7: It works on running apps, but injects once per process for the process lifetime with `CreateRemoteThread`. It also trusts a local root certificate in LocalMachine, which weakens the whole machine.
4. Evidence 4: Every shim result was measured with the DLL loaded through `DllImport` into the probe's own process, not injected. Two of its headline "successes" failed in its own output. The hook list it cites is not in its own `shim.c` (details below).
5. Cost 4: The shipped shim patches user32 stubs by matching their bytes, which breaks across Windows builds. It also needs remote-thread injection (high EDR risk), a self-signed root certificate, and UIAccess against Microsoft guidance.

**C**
1. Coverage 5: Every gap is "Partial". In-process checks such as cursor, capture and focus are declared unreachable without measuring that. Real additions: Java Access Bridge, CDP `Input.imeSetComposition`, system APIs for shell settings.
2. Control 8: The strict contract of no desktop-input fallback and refusal by default is clean. But it only detects self-activation after the fact and cannot prevent it (it says so).
3. Machine/data 8: It injects nothing into the user's apps. The "cooperative adapters" (Qt `sendEvent`, Electron's main-process debugger, the WebView2 host) are mostly unreachable on apps already running, which it admits.
4. Evidence 6: The source citations are precise and check out. There is no measurement at all, and its maximize conclusion is contradicted by A's and B's measurements on this PC.
5. Cost 8: It extends existing code, with no drivers, injection or signing. The real cost is per-app adapter upkeep.

## Ranking

1. **A**: it has the best evidence for the core mechanism, the only prevention of self-activation, and documented loading scoped to one thread.
2. **C**: its safety contract and certification method are right, but it gives up most of the gaps without testing them.
3. **B**: its scope is closest to "everything", but its measurements do not show what it says they show.

## Best idea in each proposal that the others lack

- **A**: The WH_CBT activation guard, loaded per thread with `SetWindowsHookEx` for the length of one Action. It blocks HCBT_ACTIVATE/HCBT_SETFOCUS, so the target cannot take the foreground even when its own code tries (`cbt-out.txt`: maximized, `active=False`, `activations blocked=1`). It turns C's "detection, not prevention" into prevention. Runner-up: swallowing WM_MOUSELEAVE in the GetMsgProc, measured to make WinForms hover stick.
- **B**: Extending the Chromium message route to WebView2 child HWNDs. winuse's own `internal/win/chromium.go:39-41` says "WebView2 hosts are child windows of another class: not covered". This is a cheap out-of-process gain. Runner-up: an eligibility check before injecting (`GetProcessMitigationPolicy(ProcessSignaturePolicy)`, IL/AppContainer, deny-list that includes `explorer.exe`).
- **C**: Certifying routes, not API names. Each route gets a capability contract keyed by app × framework × control × Action × window state, tested against owned fixtures while another fixture holds the foreground. A delivery whose effect is ambiguous never triggers a second mutating route. Runner-up: Java Access Bridge `doAccessibleActions`/`setTextContents` for Java.

## Pen/touch, judged against trycua/cua

cua found that pen/touch works for visible WPF targets (WPF's stylus stack consumes it) and steals the foreground on WinUI3 (8 of 8). The input can only reach the window that is visible at that point.
- **A**: Its account matches cua. It hits only what is drawn at the point, and through WM_POINTERACTIVATE the app decides whether to activate. It rejects pen/touch outright, so it misses cua's narrow niche: a visible WPF window.
- **B**: It overgeneralizes. "Steals keyboard focus/foreground on contact" and "activates background windows by default" hold for WinUI3. cua's WPF result contradicts them.
- **C**: It is accurate and hedged ("a primary pointer *can* activate an inactive window").

## Factual claims checked and found wrong or unsupported

**B**
1. B says the shim turned "every previously dead WPF input path" into working events, including "double/triple click (ClickCount=2, 3)" and "TextBox typing (Text='Hi!')" [M: probe_wpf_shim.out.txt:2-8]. In fact `probe_wpf_shim.out.txt` shows `2. DoubleClick: []` and `5. TextBox Click+Type: [] FinalText=''`, both failures.
   - The typing success in `probe_wpf_shim2` only happened after the probe called WPF's `$tb.Focus()` in-process (`probe_wpf_shim2.ps1:180`) and sent WM_ACTIVATE/WM_SETFOCUS itself (lines 142-144).
   - `cnt=2, cnt=3` came from one posted double-click sequence, so it is a click miscount, not a triple click.
   - The shim is 292 lines, not 150.
2. B says the shim hooks "~16 APIs incl. `ChildWindowFromPointEx`, `GetKeyboardState`, `GetRawInputData`, imm32/ole32" [M: shim.c:219-261]. `shim.c` hooks 13 user32 functions; none of the named ones are there. The IME, OLE and raw-input rows therefore rest on hooks that were never built.
3. B labels its shim results [M] for the user's running apps. In fact `shim.dll` was loaded with `[DllImport]` into the probe's own PowerShell process (`probe_wpf_shim.ps1:22-28`), so no cross-process injection was measured.
4. B cites IME as measured [M: probe_max_bg.out.txt:2]. That shows `ImmSetCompositionStringW` on the probe's own window in its own process, so it says nothing about another app's editor. Likewise, OLE [M: probe_wpf_bg.out.txt:7] only shows that the `OleDropTargetInterface` property exists.
5. B claims "uiAccess does not grant OpenProcess(PROCESS_VM_WRITE) on High-IL targets" and tags it [D] to uiauto-securityoverview. That page does not say this. It says a UIAccess app "launched by an admin user starts as 'high' IL and can access elevated UI".
6. B claims pen/touch "steals keyboard focus/foreground on contact". The WM_POINTERACTIVATE docs say the app chooses PA_ACTIVATE or PA_NOACTIVATE, and cua measured WPF consuming it without being brought to the front.
7. B's mitigation says to "use Microsoft Detours ... rather than hand-rolled byte patches". The measured shim does exactly that kind of hand-rolled patching: `shim.c:224` matches `0xBA … 0x48 0xFF 0x25` stub bytes. The evidence does not test the design it proposes.
8. B marks games "Closed" through synthetic WM_INPUT plus a `GetRawInputData` hook. That hook does not exist in the shim and nothing was measured (no [M], only an [I] note).

**A**
1. A says Store/AppContainer apps and shell hosts are out because Detours "does not work for Windows Store apps". The Detours README says Store apps cannot *use* Detours because of API restrictions; it says nothing about a DLL detouring inside a packaged process. AppContainer ACLs or CIG are the real reason.
2. A says the shell hosts "are Microsoft packaged Apps". The tray is hosted by `explorer.exe`, which is not packaged.
3. This one is an omission, not a false claim. A's own `probe/out.txt` row D measured a real maximize without activation: `SW_SHOWMINNOACTIVE` + `WPF_RESTORETOMAXIMIZED` + `SW_SHOWNOACTIVATE` gave `zoomed=true, W2active=false`. The proposal still sends `maximize-window` through the in-process CBT guard.
4. A's WPF hover [M] used a real in-process `SetCapture`, not the proposed `GetCapture` detour. It proves the gate, not the hook.

**C**
1. C says maximize can only be offered as "fit-work-area" ("Do not report maximized state: `SW_SHOWMAXIMIZED` activates"). The ShowWindow fact is right, but the conclusion is contradicted on this PC by A (`probe/out.txt` row D) and B (`probe_max_bg.out.txt` line 1, `probe_wpf_shim2.out.txt` line 1). winuse's own `internal/win/placement.go:64-66` ("Windows has no non-activating maximize") rests on the same unchecked assumption.
2. C says "Post-action detection is evidence, not prevention". CBTProc returning 1 for HCBT_ACTIVATE prevents activation [D], and A measured it doing so (`cbt-out.txt`).

**Both A and B** propose a `uiAccess="true"` helper without mentioning Microsoft's guidance: "UIAccess should not be used: By applications that are not assistive technologies" (uiauto-securityoverview). Only C raises this.

**Checked and correct:**
- A's WPF gate (`HwndMouseInputProvider.cs:1285-1320`: GetCapture, else WindowFromPoint(GetCursorPos)).
- A's Qt citation (`qwindowspointerhandler.cpp`: `mouseButtonsFromKeyState(wParam)` for client events, `GetAsyncKeyState` only for non-client).
- A's UIAccess "high IL" quote.
- B's `SetThreadDesktop` and read-only `IUIAutomationDragPattern` claims, and its `chromium.go` WebView2 gap.
- C's Chromium claim (`render_widget_host_impl.cc:1648-1658`, `Focus()` → `SetPageFocus(true)`; `input_handler.cc:1429,1488`).
- C's `WindowsButton.cs` claim (`Invoke()` calls `Misc.SetFocus(_hwnd)`).
- C's SetCapture "visible portion" remark.
- C's `postchord.go` AttachThreadInput/SetKeyboardState claim.

**Lead's context vs the user's words:** No conflict found. The lead's reading that a separate session or desktop is allowed only as a side part, with the core on the user's running apps, is consistent with "all must happen in the same machine".
