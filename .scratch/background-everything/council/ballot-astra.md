# Ballot: Background Actions for winuse

## Scores

| Proposal | Coverage | User keeps control | Own machine and data | Evidence | Cost and risk to ship | Total / 50 |
|---|---:|---:|---:|---:|---:|---:|
| A | 7 | 7 | 10 | 8 | 4 | **36** |
| B | 8 | 5 | 10 | 6 | 3 | **32** |
| C | 6 | 9 | 10 | 8 | 9 | **42** |

### A — Per-App input virtualizer

- **Coverage — 7/10.** Credible progress on WinForms and WPF hover, native clicks and virtual input state, but Java, drag, context menus and IME remain largely hypotheses. Games, Store apps and shell surfaces remain open.
- **User keeps control — 7/10.** The only proposal with a concrete preventive activation guard and user-takeover mechanism. Neither is proven against concurrent use and asynchronous activation on the input desktop.
- **Own machine and data — 10/10.** Operates on existing processes and windows without replacing the user's environment.
- **Evidence — 8/10.** Good framework-source analysis and controlled comparisons, with most untested extensions honestly labelled. Some conclusions exceed the measurements.
- **Cost and risk — 4/10.** Per-Action DLL loading, process-wide API interception, multiple architectures and framework-specific behavior introduce substantial stability and maintenance risks.

### B — Three-tier background automation

- **Coverage — 8/10.** The strongest demonstrated expansion of WPF capabilities, plus useful shell and WebView2 ideas. The claimed closure of games, OLE, TSF and multiple untested frameworks is not credible yet.
- **User keeps control — 5/10.** Successful foreground and cursor endpoint checks are encouraging, but there is no equivalent to A's preventive activation guard or C's route-certification policy.
- **Own machine and data — 10/10.** Targets already-running applications and their existing state directly.
- **Evidence — 6/10.** Contains the most ambitious working prototype, but repeatedly treats partial fixture results as proof of general support and capabilities absent from the prototype.
- **Cost and risk — 3/10.** Persistent process instrumentation, undocumented interfaces, signing, packaging and security-software friction make this the most expensive and fragile proposal.

### C — Target-local action broker

- **Coverage — 6/10.** Broad, practical expansion through accessibility, renderer and application APIs, including Java. Leaves substantial generic desktop interaction gaps, especially WPF and custom canvases.
- **User keeps control — 9/10.** Best treatment of recipient self-activation, ambiguous delivery, keyboard-state sharing and delayed side effects. Correctly distinguishes detection from prevention.
- **Own machine and data — 10/10.** Explicitly prioritizes live applications, existing browser sessions and authorized integrations without requiring replacement instances.
- **Evidence — 8/10.** Strong primary-source grounding and appropriately limited conclusions. Lacks new local execution measurements of its proposed adapters.
- **Cost and risk — 9/10.** Closest fit to winuse's existing architecture, with incremental deployment, no mandatory injection or driver, and failures generally contained outside the user's applications.

## Ranking

1. **C — Adopt as the product architecture.** Make background operation a contract enforced by route eligibility, not a promise that every arbitrary application can be controlled. Preserve explicit refusal when there is no qualified route.
2. **A — Best experimental extension.** Investigate narrowly scoped, explicitly authorized framework adapters where C cannot deliver the desired interaction. Its activation guard deserves particular attention.
3. **B — Best prototype, weakest production case.** Preserve its WPF measurements and investigate its independent, non-injecting improvements. Do not adopt its coverage claims or persistent instrumentation as the default architecture.

**Recommendation:** Choose C's broker, incorporate A's preventive activation research, and use B's successful WPF fixtures as benchmarks for closing the remaining gaps. None of the three establishes universal background automation without interference on the user's existing Windows desktop.

## Single best idea unique to each proposal

| Proposal | Best idea |
|---|---|
| **A** | **Prevent activation rather than merely detect it.** Its thread-specific CBT guard is the only proposal with an experimental comparison showing an activation request being vetoed while a window still becomes maximized. |
| **B** | **Demonstrate framework-local virtual input with real WPF outcomes.** Its prototype reaches an actual WPF context menu and capture-dependent canvas drag, rather than stopping at successful message delivery or hover. |
| **C** | **Certify individual routes against a non-interference contract.** Eligibility depends on application, framework, control, Action and window state; ambiguous delivery never triggers a second mutation. This directly addresses both accidental foreground theft and duplicate actions. |

## Wrong or unsupported claims

Evidence paths below are relative to `evidence\`, unless otherwise specified.

### Pen and touch — all three proposals

The outside reference changes the assessment, but does not establish a universal solution.

- **A:** The conclusion that synthetic pen/touch fails the goal *by design* is too categorical. CUA ships a conditional route for visible, unobstructed targets and identifies WPF's stylus stack as a recipient. A is correct that this cannot generally target covered windows or guarantee isolation.
- **B:** The assertion that contact necessarily steals keyboard focus and foreground is **wrong as a universal statement**. Windows explicitly allows `PA_NOACTIVATE`. CUA reports a framework-specific distinction: WPF consumes the input, while WinUI3 regressed to **8/8 foreground thefts**.
- **C:** Its wording that a primary pointer **can** activate an inactive window is accurate. However, it misses a potentially useful, tightly restricted WPF pixel-click route.

**Sources:** `%TEMP%\cua-peek\WINDOWS.md:35–36`; `%TEMP%\cua-peek\delivery.rs:110–137,245–253`; Microsoft [WM_POINTERACTIVATE](https://learn.microsoft.com/en-us/windows/win32/inputmsg/wm-pointeractivate).

CUA's implementation is evidence of a candidate route, not proof of universal safety. Its own documentation still puts WPF drag and other difficult interactions in foreground mode. Visibility checks also do not eliminate the possibility that the desktop changes between checking and delivery.

### A — Per-App virtualizer

| Claim | Finding and source |
|---|---|
| Swallowing `WM_MOUSELEAVE` makes WinForms `MouseHover` fire. | **Incomplete attribution.** The probe explicitly posts `WM_MOUSEHOVER` as well. It establishes retained hover state and acceptance of a synthetic hover event, not that suppressing leave alone produces hover. `A/HoverProbe.cs:67–75`; `A/winforms-out.txt:6–9`. |
| WPF hover was demonstrated using virtual capture. | **Not demonstrated.** The fixture calls the real in-process `SetCapture`. It establishes the importance of WPF's capture gate, not the proposed virtual replacement. `A/wpf-out.txt:6–12`; `A/HwndMouseInputProvider.cs:1271–1329`. |
| WPF drops mouse movement unless the capture or real-cursor test passes. | **Overgeneralized.** The cited checks are inside `if (!_active)`, not an unconditional test of every mouse movement. `A/HwndMouseInputProvider.cs:1271–1329`. |
| A `WH_GETMESSAGE` filter can swallow `WM_CAPTURECHANGED` and `WM_ACTIVATEAPP` generally. | **Unsupported.** The hook processes messages retrieved through `GetMessage` or `PeekMessage`; it does not generally intercept directly sent notifications. Microsoft [GetMsgProc](https://learn.microsoft.com/en-us/windows/win32/winmsg/getmsgproc), [WM_CAPTURECHANGED](https://learn.microsoft.com/en-us/windows/win32/inputdev/wm-capturechanged), [WM_ACTIVATEAPP](https://learn.microsoft.com/en-us/windows/win32/winmsg/wm-activateapp). |
| An entirely off-screen `rcNormalPosition` can park an application using `SetWindowPlacement`. | **Contradicted by documentation.** Windows automatically corrects placement that would leave a window completely off-screen. Microsoft [SetWindowPlacement](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setwindowplacement); `C/nf-winuser-setwindowplacement:48`. |
| Nonactivating Z-order promotion closes Raise. | **Wrong semantics.** winuse defines Raise as foreground activation. Z-order-only promotion is a different Action and may still obscure the user's work. `D:\src\winuse\internal\uia\value.go:69–74`, `headless.go:147–162`. |
| Qt's message parsing is sufficient to qualify posted clicks on custom-drawn views. | **Unsupported generalization.** The source confirms client-coordinate and button extraction, not successful delivery through every application's hit-testing, capture and event handlers. `A/qwindowspointerhandler.cpp:816,847–893`. |
| The CBT guard establishes safe foreground prevention on the user's desktop. | **Not established**, although A correctly labels the extension as inference. The measured result concerns active-window state on an isolated desktop, not foreground isolation during concurrent desktop use. `A/CbtProbe.cs:26–52`; `A/cbt-out.txt`. |

### B — Three-tier automation

| Claim | Finding and source |
|---|---|
| The tested shim implements the listed approximately 16 API hooks. | **Incorrect.** The supplied implementation does not contain the claimed hooks for `GetKeyboardState`, `GetRawInputData` or `ChildWindowFromPointEx`. `B/shim.c:219–261`. |
| The shim closes raw-input games, Qt, Java, WinForms and WebView2 input. | **Unsupported.** Its successful framework measurements are WPF fixtures. There is no corresponding result for those other frameworks or raw-input games. `B/probe_wpf_shim.out.txt`; `B/probe_wpf_shim2.out.txt`; `B/shim.c`. |
| Every formerly dead WPF input path worked through the shim. | **Overstated.** The first fixture records `DoubleClick: []` and `FinalText=''`. The second obtains click counts on a canvas and explicitly invokes `$tb.Focus()` before posting characters. These are valuable narrower successes, not generic click-to-focus and typing. `B/probe_wpf_shim.out.txt:3,6`; `B/probe_wpf_shim2.ps1:161–187`. |
| The WPF double-click test proves a standalone double-click interaction. | **Incomplete.** The canvas reports counts `2,3` immediately after a prior drag press. It proves multiple-click recognition, but not a clean isolated two-click sequence or the intended application command. `B/probe_wpf_shim2.out.txt:2–3`; `B/probe_wpf_shim2.ps1:146–170`. |
| The measurements establish zero user interference. | **Unsupported.** Foreground and cursor are sampled before and after the operation. Transient changes, keyboard focus, capture, keyboard state, delayed dialogs and concurrent user input are not monitored. `B/probe_wpf_shim.ps1:33–35,178–185`; `B/probe_wpf_shim2.ps1:36–38,193–200`. |
| OLE drag-and-drop is closed. | **Unsupported.** Finding an `OleDropTargetInterface` property is not a successful OLE drop. The measured canvas drag is an application-local capture gesture. `B/probe_wpf_bg.out.txt:7`; `B/probe_wpf_shim2.out.txt:2`; Microsoft [DoDragDrop](https://learn.microsoft.com/en-us/windows/win32/api/ole2/nf-ole2-dodragdrop). |
| IMM32 and TSF composition are closed. | **Unsupported.** The Win32 fixture records a successful `ImmSetCompositionStringW` return value. It does not verify committed editor content, candidate interaction or TSF operation. One failed cross-process context lookup also does not establish the asserted universal failure. `B/probe_max_bg.c:54–68`; `B/probe_max_bg.out.txt:2`; `B/probe_wpf_bg.out.txt:4–5`. |
| Setting `WS_MAXIMIZE` closes maximize for Win32, WPF and WinForms. | **Partially supported.** The probes establish `IsZoomed=True` and unchanged foreground at sampling time. The WPF test sets an arbitrary `800×600` rectangle. Neither proves full maximize semantics, correct restoration, framework state synchronization or WinForms coverage. `B/probe_wpf_shim2.ps1:101–112`; `B/probe_max_bg.out.txt:1`. |
| A signed UIAccess helper unlocks all Tier-1 routes against administrator windows. | **Incorrect as a general guarantee.** Microsoft distinguishes administrator and non-administrator launches; a non-administrator's UIAccess process cannot access high-integrity UI. The documentation also restricts UIAccess to assistive technology applications. Microsoft [UIAccess security considerations](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-securityoverview); `C/uiauto-securityoverview:32–37,44–53`. A acknowledges the administrator-launch distinction but also needs to address the assistive-technology restriction. |
| `SW_SHOWNOACTIVATE` closes minimized Chromium/Electron automation without foreground changes. | **Unsupported beyond the requested show behavior.** Existing source exposes nonactivating restore, but explicitly notes that previously maximized windows return at normal size. It does not prove recipient nonactivation or preservation of application state. `D:\src\winuse\internal\win\placement.go:63–69,207–209`. |
| Windows has exactly one keyboard focus, capture and IME context per interactive desktop. | **Oversimplified.** The foreground is shared, but focus, active-window and related input information are associated with GUI threads/input queues. Microsoft's `GetGUIThreadInfo` exposes these distinctions. [GetGUIThreadInfo](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getguithreadinfo), [GUITHREADINFO](https://learn.microsoft.com/en-us/windows/win32/api/winuser/ns-winuser-guithreadinfo). |

### C — Target-local action broker

| Claim | Finding and source |
|---|---|
| Add CDP `Input.insertText`. | **Already implemented.** The new capability is composition support, not ordinary CDP text insertion. `D:\src\winuse\internal\helper\pageactions.go:973`; `internal\page\input_test.go:431–444`. |
| The attached-keyboard-state chord route shares focus and input state. | **Correct but needs qualification.** The implementation attaches a disposable winuse thread to the target, not necessarily to the user's foreground thread. Existing policy explicitly forbids attachment to the foreground thread. Excluding it from a stricter contract is defensible, but it is not evidence that the route always interferes with the user's active application. `D:\src\winuse\internal\win\postchord.go:9–11,234–247`; `docs\adr\0013-headless-by-readback-posted-by-opt-in.md:52–56`. |
| The proposed broker's new adapters will deliver the listed partial coverage safely. | **Not locally demonstrated.** The Java Access Bridge methods and cooperative framework APIs exist, but recipient-specific functionality and non-interference remain to be measured. `C/java-access-bridge-api.html:74,106`; C's evidence directory contains source and documentation rather than execution results. C appropriately labels most of these extensions as inference. |

## Brief consistency

No material conflict between the user's words and the lead's context. All three proposals correctly prioritize the user's existing machine, applications and logged-in state. The user did not explicitly approve separate desktops or sessions, and none is necessary for the recommended architecture.
