# Proposal: a per-App input virtualizer, plus two out-of-process additions

## 1. The design

**Idea.** Most Headed gaps are not about getting input into the target Window. Posted messages already get there. The problem is that the App checks the real system state and finds that the input is not real. It asks where the cursor is, whether it holds capture, whether a button or key is down, or whether it is active, and the real answer makes it drop or undo the input. So winuse should give the App its own virtual input state, inside that one App, while an Action runs. The user's cursor, keyboard and foreground stay untouched.

Evidence for the idea:
- WPF drops a mouse move unless `GetCapture()==hwnd` or `WindowFromPoint(GetCursorPos())==hwnd` [C] (`HwndMouseInputProvider.cs:1285-1320`, dotnet/wpf main, copy in `evidence\A\`).
- `TrackMouseEvent(TME_LEAVE)` sends WM_MOUSELEAVE straight away when the real mouse is not over the Window [D] (https://learn.microsoft.com/en-us/windows/win32/api/winuser/ns-winuser-trackmouseevent).
- Measured in a probe that started its own off-screen Windows, with the user's foreground unchanged:
  - **WinForms.** A posted WM_MOUSEMOVE gives MouseEnter, then MouseLeave less than 1 ms later. When a thread WH_GETMESSAGE hook swallows WM_MOUSELEAVE, the button stays hovered (`MouseIsOver=True`) and MouseHover fires [M] (`evidence\A\winforms-out.txt`).
  - **WPF.** A posted move alone is ignored (`IsMouseOver=False`). When the capture check passes in-process, MouseEnter and MouseMove arrive at the posted coordinates and `IsMouseOver=True` [M] (`evidence\A\wpf-out.txt`).

**Layer 0 (today, unchanged).** UIA patterns, window messages that winuse reads back, and CDP. ADR 0013's rules stay: a route with a readback is the default, a route without one is opt-in, and when no route exists winuse sends nothing (`D:\src\winuse\docs\adr\0013-headless-by-readback-posted-by-opt-in.md:37-56`).

**Layer 1 (new, out-of-process, nothing injected):**
- **Framework-aware posted pointer routes.** Qt takes client mouse position from `lParam` and buttons from `wParam` (MK_*). It reads `GetAsyncKeyState` only for non-client events [C] (`qtbase/src/plugins/platforms/windows/qwindowspointerhandler.cpp:781,850-852,232-246`). So posted clicks, double clicks and right clicks at `@x,y` on custom-drawn Qt views can join the `--post` allow-list.
- **A UIAccess build of the helper.** It must be Authenticode-signed, installed under Program Files, with `uiAccess="true"` in its manifest. Microsoft's docs say: "An application has UI Access and is launched by an admin user starts as 'high' IL and can access elevated UI" [D] (https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-securityoverview).
- **Parking a minimized browser or Electron Window instead of restoring it.** Call `SetWindowPlacement` with `SW_SHOWNOACTIVATE` and an off-screen `rcNormalPosition`, act through messages or CDP, then put it back with `SW_SHOWMINNOACTIVE` [I]. To measure: run it on a fixture Electron App that has been in the foreground once, and compare the foreground before and after.

**Layer 2 (new, opt-in per App): the in-process virtualizer.**
- **Loading.** A small DLL (x64, x86 and ARM64 builds) is loaded only into the target Window's UI thread by `SetWindowsHookEx(WH_GETMESSAGE, …, tid)`, the documented way to load a DLL into another process. It must match the target's bitness, and it is removed with `UnhookWindowsHookEx` [D] (https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-setwindowshookexw).
- **Hooks.** While a session is open, Microsoft Detours (MIT; "monitoring and instrumenting API calls on Windows") [D] (https://github.com/microsoft/Detours) hooks these functions:
  - `GetCursorPos`, `GetPhysicalCursorPos`, `GetMessagePos`, `WindowFromPoint`, `GetCapture`
  - `GetKeyState`, `GetAsyncKeyState`, `GetKeyboardState`
  - `GetForegroundWindow`, `GetActiveWindow`

  They answer from the session's virtual state on that thread and pass every other call through.
- **Delivery.** The DLL sends `WM_MOUSE*`, `WM_KEY*` and `WM_CHAR` on the target thread, with virtual coordinates and modifier bits. The GetMsgProc filter swallows the side effects of the real state (WM_MOUSELEAVE, WM_CAPTURECHANGED, WM_ACTIVATEAPP(FALSE)) while the session is open. A GetMsgProc may modify the message [D] (SetWindowsHookEx and GetMsgProc docs) [M] (WinForms result above).
- **Activation guard.** A thread WH_CBT hook returns 1 for `HCBT_ACTIVATE` and for `HCBT_SETFOCUS` across top-level Windows during the session. The docs say "return value must be 0 to allow the operation, or 1 to prevent it" [D] (https://learn.microsoft.com/en-us/windows/win32/winmsg/cbtproc). Measured on a hidden desktop that the probe created itself: `ShowWindow(SW_MAXIMIZE)` with the guard left the Window maximized and not active, and without it, maximized and active [M] (`evidence\A\cbt-out.txt`). The user's foreground did not change. The input desktop was not tested, so that part is [I].
- **User takeover.** Thread WH_MOUSE and WH_KEYBOARD hooks see real input reaching that thread. They end the session, and the command exits 130, as Esc does today [I].
- **Readback** stays UIA and WGC. **Consent** follows the running-Electron attach precedent: the agent asks the user first, and winuse remembers the App as trusted (ADR 0013:134-142).
- **Out of scope.** Chromium-family browsers keep CDP and messages. Also out: Store and AppContainer Apps (Detours "does not work for Windows Store apps" [D], same repo), elevated processes, protected processes, and anything with anti-cheat.

### The Headed gaps

| Gap | What closes it | Tag / source |
|---|---|---|
| Hover in desktop Apps | L2: posted moves, WM_MOUSELEAVE swallowed, virtual cursor and capture | [M] WinForms and WPF probes; [C] WPF:1285-1320 |
| Drag in desktop Apps | L2 for drags inside one App (down, moves, up, with virtual capture and buttons). An OLE `DoDragDrop` needs the cursor, key and WindowFromPoint hooks in the source App; a drag between two Apps needs both injected. Otherwise **open** | [I]; measure: a WinForms ListView-to-ListView DoDragDrop in a probe with the hooks on |
| `@x,y` with no Element: canvas, custom Qt, Java | Qt: L1 posted route. WPF and WinForms canvases: L2. Java AWT: L2 [I]. **Games stay open**: WM_INPUT carries a kernel HRAWINPUT, and injecting into anti-cheat titles is not acceptable | [C] Qt; [I] Java and games |
| Double, right and middle clicks outside Chromium | Classic and WinForms: `--post` today, and L2 makes them default for trusted Apps. WPF: L2 (passes the gate above). Qt: L1 | [C], [M] |
| Keys and text with no Headless route | L2: virtual key state, virtual activation (WM_ACTIVATE and WM_SETFOCUS sent inside the thread, real activation blocked by the CBT guard). UWP CoreWindow Apps stay **open** | [D] CBT; [I] delivery |
| `maximize-window` | L2-lite: only the CBT guard, then `SC_MAXIMIZE` on the target thread | [D] + [M] hidden desktop; [I] on the input desktop |
| Raise | `SetWindowPos(HWND_TOP, SWP_NOACTIVATE)` from outside the App, with the CBT guard as backup | [I]; measure: z-order through `GetWindow(GW_HWNDPREV)` on two fixture Windows |
| WPF context menus | L2: virtual capture plus `ContextMenu.IsOpen=true` through the target's Dispatcher | [I]; measure: a fixture WPF App with the guard on, checking the menu Window and the foreground |
| Shell: Start, tray, quick settings | Stays **open** for the in-process route: these hosts are Microsoft packaged Apps, which Detours does not support. Use the API behind each surface (launch by AUMID, `ms-settings:` URIs) and keep `--headed open-shell` | [D] Detours README; [I] |
| Minimized browser and Electron | L1 parking; L2 guard for Electron | [I] |
| Minimized Store Apps | **Open**: their UIA tree is empty while minimized, and a restore takes the foreground | ADR 0013:112-116 |
| IME composition | L2: `ImmSetCompositionStringW` on the target thread's own input context for IMM32 Apps. TSF-only Apps stay **open**. Pages keep CDP | [I] |
| Administrator Windows | L1 UIAccess helper for UIA and messages. L2 is never injected into elevated Apps | [D] |
| (bonus) An App taking the foreground by itself | L2 CBT guard during the Action, for trusted Apps | [D] |

## 2. The two strongest alternatives I rejected

**A. Injecting into the system input stream: pen or touch injection, a virtual HID device, or an input filter driver.**
- `InjectSyntheticPointerInput` supports only PT_TOUCH and PT_PEN, and places contacts "relative to top left of the virtual screen" [D] (https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-injectsyntheticpointerinput, …/nf-winuser-createsyntheticpointerdevice). So it hits whatever is drawn at that point. A covered target loses the input to the user's Window.
- A contact on an inactive Window raises WM_POINTERACTIVATE, and the App decides whether to activate [D] (https://learn.microsoft.com/en-us/windows/win32/inputmsg/wm-pointeractivate).
- A virtual HID or filter driver feeds the same shared stream that routes to the foreground, and needs a signed driver [I].
- None of these can be aimed at one Window, and all share the stream with the user's own input. They fail the goal by design.

**B. Placement: a separate desktop, a separate session, or a virtual display that the user's Windows are moved onto.**
- A `CreateDesktop` desktop or an RDP session cannot hold Windows the user already has open: a thread cannot move its Windows between desktops [I] (SetThreadDesktop fails for a thread that owns windows).
- An IddCx virtual monitor only hides where a Window is drawn. Input there still needs the real cursor, or Layer 2 anyway [I].
- So placement can only help with drawing (the parking idea in Layer 1). It cannot be the core.

## 3. The main risk

Layer 2 runs winuse code inside the user's own Apps, the ones that hold their unsaved data.
- **A crash or deadlock in the DLL is a crash or deadlock of the user's App.** No sandbox can contain it.
- **Endpoint security may flag hook-based DLL loading.** It may block it, or quarantine winuse.
- **Each framework checks something different.** WPF checks capture and cursor [C]. Qt reads `GetAsyncKeyState` for non-client events [C]. So the hook set needs a test per framework and per version.
- **Concurrent use.** If the user uses the same App during a session, the real and virtual states compete.

Mitigations:
- Keep it opt-in per App with the user's consent.
- Load it per thread, install the hooks only for one Action, and unload afterwards.
- Hook as few functions as possible, using Microsoft's own Detours.
- End the session on real input.
- Exclude browsers, Store Apps, elevated Apps and anti-cheat titles.
- Add a fixture-App e2e suite per framework before any App is trusted by default.
