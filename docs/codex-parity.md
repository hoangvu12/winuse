# Codex parity checklist

winuse's promise is Codex Computer Use's Windows quality from any
Harness. This checklist walks **every tool and parameter of Codex's
Windows surface** (recovered in `.notes/codex-surface.md` §1, sourced
from OpenAI's `api.md` and the reverse-engineered helper) and marks each
one **matched** by winuse, **intentionally different** (the spec or the
orchestrator decided otherwise — every known Codex Windows bug is fixed
on purpose), or an **extension** (something Codex cannot do).

The winuse side is what `winuse help all` prints; the guard test
(`internal/skill/parity_test.go`) fails when a Codex tool, a parameter
or a cross-cutting behaviour drops off this list, when a row loses its
status, or when the checklist names a command the CLI does not actually
have.

Statuses: **matched** · **intentionally different** · **extension**.

**Headless Actions (ADR 0010).** Codex activates the Window and injects
real input for every Action. winuse does that only for Headed Actions;
`click` on an Element (left, single), `set-value` and
`perform-secondary-action` (except Raise) by Element Index or
`name:`/`id:` reference are Headless by default — UI Automation pattern
calls on a Window that stays where it is, no activation, no pointer, no
keys, no banner. The rows below mark that stance **intentionally
different**; `--headed` restores Codex's behaviour for any Action.

**No Headed Action without `--headed` (ADR 0013 rule 3, headless-max
ticket 21).** Codex's activate-and-inject is winuse's Headed pipeline, and
winuse runs it only when the agent passes `--headed`. An Action with no
Headless or Posted route sent without it — a point with no usable Element,
double/triple and right/middle clicks outside a Page or a Chromium or
Electron Window, drag, hover, Raise,
`press-key` and `type-text` with no Headless route, and a `tab switch`
whose Tab the tab strip cannot select (headless-max 05) — is refused with "nothing was sent" and the exact
`--headed` retry. `activate-window` keeps Codex's behaviour unflagged.
This is the **intentionally different** row behind every "activates the
Window" delivery below.

## Tools: Codex window2 → winuse CLI

### list_windows

| Parameter | Codex | winuse `list-windows` | Status |
|---|---|---|---|
| `—` (no parameters) | returns `Window[] {app, id, title?}` of targetable windows | with no flags, prints `<Window ID>	<App>	<title>` per Window; the opt-in `--details` column, `--app` filter and `--shell` surfaces are winuse extensions (see below) | matched |

Behaviour notes (see cross-cutting rows for the differences that live
here): the window filter is Codex's (visible, not cloaked, not a tool
window) **plus** owned dialogs — the fix for Codex's untargetable-dialog
bug. UWP Windows are attributed to the real app process; the App name is
the executable's FileDescription, falling back to the exe base name.

Without flags the line is exactly Codex's. `--details` adds a column
before the title (so the title stays last): the visible frame `x,y WxH`
(the numbers `move-window` and `resize-window` take), `pid N`, and the
flags `focused`, `minimized`, `maximized` and `admin` when true.
`--app <name>` keeps one App's Windows, matched as the App-name form of
`<window>`. Both follow agent-desktop's `list-windows`; Codex has neither.

### get_window

| Parameter | Codex | winuse | Status |
|---|---|---|---|
| `id` | rehydrate a currently open window by id after losing a binding | `winuse get-window <window>` re-resolves a Window by ID and prints its line; every command's `<window>` argument also resolves Window IDs directly (a stable ID needs no binding) | matched |
| `app` | disambiguate the window by app | the App-name form of `<window>`; several Windows of one App fail listing the candidates | matched |

Codex needs a rehydrate call because its window bindings live in the
JS REPL; winuse's Window ID is stable across CLI calls, so resolution
folds into every command — and `get-window` covers Codex's step
explicitly (re-resolve by ID or App name, print the one line). Ambiguity
is an error in both, never a guess.

### list_apps

| Parameter | Codex | winuse `list-apps` | Status |
|---|---|---|---|
| `—` (no parameters) | `ListAppsApp[] {id, displayName?, isRunning?, lastUsedDate?, useCount?, windows}` | running Apps with their Windows, then recently used Apps (`not running`, UserAssist tracking, most recent first) | matched |

Codex caps the catalog at 40 entries (issue #47299); winuse caps the
recent tail at 30 and never times out building the catalog the same way
(Codex's `list_apps` is the usual timeout victim).

### launch_app

| Parameter | Codex | winuse `launch-app` | Status |
|---|---|---|---|
| `app` | an app id from `list_apps`, or an explicit `.exe` path/identifier | a name (matched case-insensitively against the catalog, Start menu, packaged Apps — several distinct matches are an error listing them), an explicit path, a Start-menu shortcut path, or an AUMID | matched |

Codex's identifier prefixes (`process:`, `path:`, `registry:`,
`app-user-model-id:`, `window-app:`) are not a winuse language: names
resolve through the catalog instead (see cross-cutting "app
identifiers"). The 15 s launch budget and Codex's failure message
`launched app did not expose a targetable window: <app>` are the same.

winuse extensions (headless-max ticket 01): the App starts with a
non-activating show state (`--minimized`: minimized), and a
`Note: the App took the foreground` line follows the Window line when it
took the foreground anyway (a packaged App's activation always can).
`--arg` (repeatable), `--cwd` and `--env KEY=VALUE` (repeatable) come from
agent-desktop and need an executable. `--cdp` (headless-max 15, agent-desktop's
`launch --cdp`) starts an Electron or WebView2 executable with a loopback
debugging port that winuse picks and verifies (its listener must be the
launched process tree), so the App's Windows get a Browser Connection; a
note line says whether one reaches the App. `browser attach <window>`
gives a running Electron App one without a restart (its Node.js
inspector, opt-in, refused when the nodeCliInspect fuse is off) and
`browser detach` closes it again; agent-desktop refuses running Apps.

### get_window_state

| Parameter | Codex | winuse `get-window-state` | Status |
|---|---|---|---|
| `window` | the Window to observe | `<window>` (Window ID or unambiguous App name) | matched |
| `include_screenshot` | optional, **default true**; several `Screenshot` objects with `zIndex`, data URLs | `--screenshot`, **default off** (spec: the tree is the cheap read; image tokens are spent on request); exactly one frame, saved to a file whose path is printed, with size and scale | intentionally different |
| `include_text` | optional, **default false**; adds `selected_text`, `selected_elements`, `document_text` | the tree is always included; the selected/document-text blocks are not implemented (the tree's `Value:` and state columns carry per-Element content) | intentionally different |

Codex's default is screenshot-first (macOS inheritance); the spec flips
it deliberately — a text-first read is cheaper and enough for ordinary
tasks, and a note tells the agent when a Window's tree is too sparse to
trust (canvas apps). A Chromium or Electron Window read through UI
Automation alone (no Browser Connection) whose web content reads thin is
read again for up to 5 s while Chromium builds its lazy tree (once per
Window; a Window that stayed thin gets one short retry on later reads),
and a tree still thin after that carries a note that names the fully
covered Window as the likely cause (ADR 0005). Popups and menus drawn over the Window appear in
the one frame (Codex composites several `zIndex` layers).

### click

| Parameter | Codex | winuse `click` | Status |
|---|---|---|---|
| `window` | the Window to click in | `<window>` | matched |
| `element_index` | the Element Index from the last state | the Element Index, or `name:`/`id:` references resolved against the latest Window State | matched (extended) |
| (delivery) | activates the Window and injects a real pointer click | an Element click (left, single) is **Headless**: the first pattern the Element offers (Invoke → Toggle → SelectionItem.Select → Expand/Collapse → LegacyIAccessible default action), Toggle/Select/Expand/Collapse read back; none offered fails with "nothing was sent" and the `--headed` hint, never a silent switch. with `--headed`, every click is Codex's real click; without it, a left single click at `@x,y` clicks the target Window's own Element under the point Headless and names it in the `ok` (headless-max ticket 11), and double/triple and right/middle clicks outside a Page or a Chromium or Electron Window (window messages there, ticket 20) are refused with nothing sent and the `--headed` retry (ticket 21); `--post` posts any click to the classic control there instead, best effort (ticket 12) | intentionally different |
| `x`, `y` | window-relative **logical** pixels (the 175%-scaling offset bug) | `@x,y` in the latest screenshot's pixel space, mapped back to **physical** pixels, re-anchored to the Window's live bounds at action time | intentionally different |
| `click_count` | 1 (single) or 2 (double); right double click is not supported | `--count 1|2|3`; non-left multi-clicks are refused with Codex's message | matched |
| `mouse_button` | `left`/`right`/`middle`, aliases `l`/`r`/`m`; unknown → `unsupported mouse_button: <v>` | `--button left|middle|right` with the same `l`/`r`/`m` aliases and the same error | matched |
| (modifiers) | none | `--modifiers ctrl,shift,alt` (desktop-parity 06, from agent-desktop): CDP modifiers on a Page; Ctrl or Shift on a multi-select list item through SelectionItem.AddToSelection, read back; MK_CONTROL/MK_SHIFT with `--post`; the real keys held around the click with `--headed`; `scroll @x,y` takes them too | extension |
| `screenshotId` | coordinates are validated against the screenshot they came from | no ids: coordinates bind to the Window's **latest** screenshot; a new screenshot or a helper restart fails with the instruction to take a fresh one instead of guessing | intentionally different |

The Headed element path scrolls the Element into view and uses its
clickable point (or bounds centre) before injecting one SendInput batch,
so double and triple clicks register. The Headless path does neither:
it needs no point, and an Element that answers only a real click is
retried with `--headed`.

### press_key

| Parameter | Codex | winuse `press-key` | Status |
|---|---|---|---|
| `window` | the Window receiving the key | `<window>`; with `--headed` activated first, like every Headed Action. Without it, Return or Escape on a classic dialog, a chord the Window labels as a menu or ribbon shortcut (ticket 06) and Page keys are Headless, keys into a Chromium or Electron Window without a Browser Connection go as window messages (headless-max ticket 20), `--post` posts, and any other key is refused with nothing sent and the `--headed` retry (ticket 21) | intentionally different |
| `key` | X keysym names and `+` chords (`Return`, `Control_L+a`, `Numpad_0`), aliases, whitespace around `+` ignored; unknown → `unsupported key: <name>` | the same names, aliases and chord delivery (all key-downs in order, key-ups in reverse, scan codes filled, extended keys flagged); the same error | matched |

The Windows key differs in enforcement only: Codex's guidance forbids
it and winuse's code refuses it (see cross-cutting).

### type_text

| Parameter | Codex | winuse `type-text` | Status |
|---|---|---|---|
| `window` | the Window with the focused Element | `<window>`; text into a focused classic edit box, `--into` a named field, Page typing, typing into a Chromium or Electron Window without a Browser Connection (window messages, read back where the field has a value, ticket 20) and `--post` need no foreground; anything else types Headed only with `--headed`, and is refused with nothing sent without it (ticket 21) | intentionally different |
| `text` | one string, typed into the current focus as Unicode | every argument after the Window joins into the text (CLI sugar), or `--stdin`/`--file <path>` reads it (UTF-8, one trailing newline dropped, learn-from 06); injected as Unicode key events, one UTF-16 unit per event, newline/tab as real Return/Tab keys | matched |

### scroll

| Parameter | Codex | winuse `scroll` | Status |
|---|---|---|---|
| `window` | the Window scrolled | `<window>` | matched |
| `x`, `y` | window-relative point to scroll at | `@x,y` in the latest screenshot's space, mapped like coordinate clicks; Headless on a Page; elsewhere the target Window's list or page under the point scrolls through UI Automation, three steps per notch up to 16 notches (ticket 11), `--post` posts the wheel to the classic control there (ticket 12), and the real wheel only with `--headed` (ticket 21) | intentionally different |
| `scrollX`, `scrollY` | wheel amounts; positive down/right, one notch is 120; point-based, not element-based (Codex guidance: "do not pass element_index") | the same signs, the same notch size, the same point-based contract; a point over another window is refused, not scrolled | matched |
| `screenshotId` | validated against that screenshot | latest-screenshot binding (as click) | intentionally different |

### set_value

| Parameter | Codex | winuse `set-value` | Status |
|---|---|---|---|
| `window` | the Window holding the Element | `<window>` | matched |
| `element_index` | the Element to write | the Element Index, a `name:`/`id:` reference, or `@x,y` (the target Window's own Element under the point of the latest screenshot, ticket 11) | matched (extended) |
| `value` | the string to set | the value (or `--stdin`/`--file <path>`, learn-from 06); numeric Elements (RangeValue) take it parsed as a number; a combo box or list with no writable value takes an item's name | matched |
| (delivery) | activates the Window, focuses the Element, then writes | by Element Index or reference **Headless**: no activation and no focus (UIA SetFocus moves the desktop foreground), a text write read back live; `--headed` keeps Codex's activate-and-focus order; `@x,y` is Headless on the Element under the point (ticket 11) | intentionally different |

Non-settable Elements fail with Codex's `Cannot set a value for an
element that is not settable` plus the click-and-type-text hint. A
Headed write focuses the Element first — Codex's `set_value` order.

A UIA combo box or list (Selection or ItemContainer pattern) whose Value
is missing or read-only picks the item the value names, a winuse
extension that mirrors agent-desktop's `select`: a bounded descendant
search matching the exact name, then ItemContainer's lookup for a
virtualized list's unbuilt items, then the name ignoring case and
spacing; Realize, SelectionItem.Select, then the selection read back. A
collapsed combo is searched collapsed first, because its drop-down is a
topmost popup over the user's work; it is expanded, searched again and
collapsed afterwards only when the collapsed search finds no item at all.
Several matches or none are refused with the names, with nothing sent
unless the combo had to be opened; the error then says it was opened and
closed. An editable combo keeps the Value write. A classic Win32 combo
(window class ComboBox, including a drop-down list whose proxy reports
a writable Value) is matched the same way through its own messages and
never opened: CB_GETLBTEXT, CB_SETCURSEL, read back with CB_GETCURSEL.
After the read-back, a classic combo's parent (or a LBS_NOTIFY list
box's) gets the CBN_SELCHANGE (LBN_SELCHANGE) a user's choice sends,
which a programmatic selection does not.

### drag

| Parameter | Codex | winuse `drag` | Status |
|---|---|---|---|
| `window` | the Window dragged in | `<window>` | matched |
| `from_x`, `from_y` | window-relative start point | `@x,y` in the latest screenshot's space | intentionally different |
| `to_x`, `to_y` | window-relative end point | `@x,y` in the same space, pinned exactly at button-up | intentionally different |
| `screenshotId` | validated against that screenshot | latest-screenshot binding (as click) | intentionally different |

Left button only, as in Codex. winuse interpolates ~16 absolute moves
~10 ms apart so apps register a drag (menus track, canvases draw, lists
reorder) instead of a teleport — a fidelity extension on the same
contract. The point form drags only with `--headed`; without it, it is
refused with nothing sent (ticket 21). Hover at a point follows the same
rule. As winuse extensions (desktop-parity 13, as agent-desktop's refs),
drag and hover also take an Element: a Page Element Headless, any other
from its clickable point, again only with `--headed`; and
`--drop-delay <ms>` holds a drag at its end before the drop.

### perform_secondary_action

| Parameter | Codex | winuse `perform-secondary-action` | Status |
|---|---|---|---|
| `window` | the Window holding the Element | `<window>` | matched |
| `element_index` | the Element to act on | the Element Index, a `name:`/`id:` reference, or `@x,y` (as set-value's) | matched (extended) |
| `action` | case-insensitive; only `Raise`, `Scroll Up/Down/Left/Right`, `Expand`, `Collapse`; unknown → `unsupported secondary action: {action}; expected …` | the same set and the same error listing the expected names, **plus** the `Toggle`, `Select` and `ContextMenu` extensions (ContextMenu, never listed on an Element, opens its right-click menu Headless and names the menu's Window; headless-max 09) | matched (extended) |
| (delivery) | activates the Window first | by Element Index or reference **Headless** (no activation), Toggle/Select/Expand/Collapse read back; `--headed` is Headed; `@x,y` is Headless on the Element under the point (ticket 11); Raise (a foreground operation) runs only with `--headed` and is refused with nothing sent without it (ticket 21); ContextMenu is Headless where a menu opening reads back (classic, WinForms, WinUI, Chromium) and refused with the `--headed` retry on a WPF Element (ticket 09) | intentionally different |

An action the Element does not offer fails listing the ones it does,
probed live — so a changed Element says so.

### activate_window

| Parameter | Codex | winuse `activate-window` | Status |
|---|---|---|---|
| `window` | the Window to foreground; "an optional escape hatch" because input methods activate automatically | the same: every Headed Action activates and verifies its target first (Headless ones never do); the command is the escape hatch, and restores a minimized Window for what still refuses one (screenshots, keys, a Store App; headless-max 14) | matched |

Activation uses the foreground-lock workarounds and refuses to
un-maximize (Codex's bug); a Window blocked by its own modal fails
naming the dialog. A Headed Action waits while the user is typing, and
afterwards gives back the user's foreground and cursor unless it left a
menu or Window of its App open (multi-agent 08, ADR 0014); Codex leaves
the Window in front.

## Cross-cutting behaviour

### process model

Codex ships a per-turn `codex-computer-use.exe` driven over JSON-RPC by
`@oai/sky` inside a JS REPL; winuse is a CLI plus a persistent
background helper over a named pipe restricted to the user's SID,
version- and build-checked (a stale helper exits so upgrades and
rebuilds never act through an old one, after its requests in flight;
only the read-only `status` is answered across builds, naming both
versions, and both builds of one version: desktop-parity 25), idle-exiting after 5 minutes. The observable contract — one
request at a time, `ok` or a one-line failure, no Window State echoed back
— is preserved. After `click`, `perform-secondary-action` Expand or
Select, `press-key`, `set-value` and a Batch, the `ok` (a Batch's step
lines) may be followed by
`Note:` lines naming a Window the Action opened (a dialog, a menu or a
popup of the same App, with its Window ID) or the target Window closing,
and a Page Action's JavaScript dialog or new Tab (desktop-parity 02,
agent-desktop's `data.surfaces`); Codex finds a new Window only through
the next `list_windows`. A Headless, Window or Page Action whose App took
the foreground by itself ends with `Note: the App took the foreground`
(headless-max 03); a Headed one never does, since it takes the foreground
on purpose, but one that keeps the foreground for a menu or Window it
left open says so in a `Note:` (multi-agent 08). **intentionally different**.
An Action or Batch sent with `--observe` echoes the Window State after it:
whole (`--observe=full`) or the Element Indexes whose line changed since
the Agent's last read (`--observe`, diff), with the whole State past 60%
changed (speed observe, ADR 0021), then the one Window the Action opened,
whole, unless the read above holds it (learn-from 01). It is opt-in:
without it the Action keeps its result and can add a timing note. The
first prompt read by that Agent of that Window or Tab checks for quiet
(about 300 ms, capped at 1.5 s), reusing the Page effect watch. `--json`
reports `settle` with `target`, `status` and `after_ms`; `not measured`
times the Action, not quiet. `get-window-state <window> --diff`
prints the same diff on a plain read, after a `wait` or the user's input
(reliability-council 10); cua's `get_window_state` takes
`since: <snapshot_id>` for that. **extension**.

### timeouts

10 s per request, 15 s for launching an App, message style `winuse
request timed out: <command>` next to Codex's `computer-use request
timed out: <method>`. **matched**. A Batch gets 60 s — an
**intentionally different** bound recorded in decisions.md: one request
runs many Actions in order (Codex has no batch tool, so its 10 s rule
has no batch case), and each Action inside still behaves like a
standalone one within the shared contract. **extension** (desktop-parity
ticket 14): `--timeout <seconds>` on `get-window-state` (up to 60 s, and
the Chromium settle widens with it), `launch-app` (120 s), `batch` (300 s)
and `wait` (300 s) widens that command's budget for slow Electron, Office
and cold Chromium trees; the CLI's pipe deadline and the helper's request
context both follow it, and a value under the default leaves the default.
Codex's budgets are fixed. Actions keep theirs: a slow Action is a bug or
a hung App.

### esc stop

The physical Escape key stops the running Action or Batch: a
low-level keyboard hook ignores injected keys, swallows the physical
press (the app never sees it), and the command exits **130** with the
message that the user stopped winuse and a stop-and-ask hint. The latch
never leaks into the next command (winuse has no turn concept). With
several agents (multi-agent 05, ADR 0014 Decision 5) one press also stops
every command waiting for its turn, with "nothing was sent"; a command
sent after the press runs. The user's own key press, click or wheel turn
during a Headed Action stops it the same way, passing through to their
app (multi-agent 08).
**matched** for Headed Actions and any Batch with a Headed step. In a
Headless Action or an all-Headless Batch the press still stops winuse
(exit 130) but passes through to the user's app — winuse holds neither
the keyboard nor the foreground there, so the user's Esc may be meant
for their own work. **intentionally different**.

### overlay

A border framing the controlled Window and a pill banner
("winuse is in control — press Esc to stop"), click-through, never
focusable, hidden the moment the Action ends, and never in winuse's own
screenshots. **matched** for Headed Actions (Codex's overlay lingering
to turn end is a bug winuse does not copy). Headless Actions show no
banner — the Agent Cursor shows them instead (see extensions).
**intentionally different**.

### error style

Lowercase, specific, one line, with a recovery hint: stale elements
("element N is not available in cached app state for <app>" plus the
read-again instruction), ambiguity with candidates, timeouts, window
gone, app not found. **matched**. The opt-in `--json` (desktop-parity
07) wraps the same lines in agent-desktop's envelope with a code and a
delivery; the text stays the default.

### admin windows

Codex reports limited accessibility but **silently drops** the input
and reports success (issues #45388, #52989); winuse refuses before
sending anything, with the explanation that controlling an elevated
Window needs an elevated winuse. **intentionally different** (fix).

### locked desktop

Detected and refused with the same message shape ("Windows desktop is
locked (input desktop is LockApp); unlock before using winuse"); the
agent is told to stop and ask. The refusal is reported everywhere the
lock can be met — at Action time, at the helper's startup, and at the
CLI's early exit when the input desktop cannot be opened in an
interactive session — so the agent always learns "locked" rather than a
session-0 message. **matched**.

### owned dialogs

Codex drops owned top-level dialogs from `list_windows`, which is the
root of its untargetable-dialog bug; winuse lists them as their own
Window of the same App and an owner resolves to its enabled modal.
**intentionally different** (fix).

### dpi and coordinates

Codex validates in logical pixels but places input in physical pixels
(the 175% offset bug) and misses on multi-monitor setups; winuse is
per-monitor-DPI-aware v2, one coordinate space end to end, virtual
desktop absolute moves with cursor verification. **intentionally different** (fix).

### ui automation reads

Codex's background event monitoring and bulk reads freeze apps
system-wide (issues #36833, #43692); winuse does no event monitoring
ever, scopes cache requests to the target Window one node chunk at a
time, and caps the walk (3000 elements, depth 48, 1000 children, a time
budget) returning the partial tree with a note. A child list too slow to
read as one chunk is read one child at a time up to the cap, and the walk
goes on past it (ADR 0004). **intentionally different** (fix).

### screenshots

Codex: Windows.Graphics.Capture only, "fails loudly", DPI-normalized
logical pixels, JPEG q80 data URLs, no size cap. winuse: WGC first
(same capture stack, hand-written interop), then the screen region
widened with overlapping popups, then PrintWindow — a method chain
that never depends on one method; JPEG q80, sized to the model's image
budget (28 px patches, at most 1,568 of them and 1,568 px a side: ADR
0020), the scale recorded so `@x,y` maps back exactly; the path is
printed instead of a data URL (a CLI carries text, not images).
`zoom` adds a full-resolution PNG crop. **intentionally different**.

### tree format

Codex's grammar, verified byte-for-byte against its helper: the header
(`Window: "<title>", App: <exe>.`), depth-first pre-order Element lines
numbered from 0, one TAB per depth, the states/Description/Value/
toggle/Secondary Actions/ID columns, the focused-Element sentence. Two
deliberate divergences: **English role names** derived from the numeric
ControlType (Codex prints locale-dependent LocalizedControlType — a
bug in every non-English locale), and **bounded, explicit truncation**
with Codex's `(truncated: <limit>, omitted <n> children)` suffix where
Codex's budgets are unknown. Two defaults print less than Codex's text
(speed 13, ADR 0004): an `ID:` two or more Elements share is left out
(Codex prints it, and `id:` refuses it as ambiguous in both), and the
output stops before 28000 characters with a `Note:` naming the first
Element not printed (Codex prints the whole tree, which a Harness's
~30k-character cap on a command's output then cuts in the middle).
A third prints more (learn-from 04, ADR 0004): an unnamed control, or
one whose role and name another shares, ends its line with
` Hint: <icon, image, test id or field name>, in <its row's text>`
where that tells it apart; Codex has no such field. A Page link's line
can end with ` URL: <shortened address>` (bladebro-ideas 01): with
`--urls` on a read, always in `find` and diff lines.
`get-window-state --full` (and `find --full`) prints Codex's text byte
for byte, with no hint and no URL, save two more state words: an Element
whose IsPassword reads true (or, on an Edit, does not read) has its
`Value:` withheld and `password` in its states (reliability-council 07);
Codex prints the Value. Outside `--full`, a Page heading has `level N`
last in its states (bladebro-ideas 01); `--full` prints no level, and a
UIA heading has none. **matched (grammar; byte for byte under `--full`) /
intentionally different (roles, bounds, shared IDs, the default cap,
hints, URLs, the `password` state, and `level N` outside `--full`)**.

### secondary actions

Codex offers Raise, Scroll Up/Down/Left/Right, Expand, Collapse —
winuse offers exactly those plus the Toggle and Select extensions,
rendered in the same style. **matched (extended)**. The ContextMenu
extension is performed but never listed (no UIA property says an
Element has a context menu).

### key names

Codex's keysym names, the alias blob (`Ctrl`, `Alt`, `period`,
`greater`, `Numpad_Add`, …), chords delivered as all-downs-then-ups,
scan codes filled (Codex's zero-scancode Flutter bug), shifted names
mapping to the unshifted key. The Windows key is recognized only to be
**refused in code** — Codex relies on model guidance. Beyond Codex,
`press-key` also refuses Alt+F4, Alt+Tab and Ctrl+Shift+Escape and any
chord holding one of them, with nothing sent, unless `--force` (per step
in a Batch) — agent-desktop's blocked combos, its Windows-key ones already
covered by the refusal above. **matched (extended)**.

### app identifiers

Codex identifies Apps with prefix strings (`process:`,
`app-user-model-id:`, …); winuse resolves names through the catalog
(Start menu, UserAssist, packaged Apps) and accepts explicit paths or
AUMIDs — `launch-app` never guesses between several distinct matches.
**intentionally different**.

### one request at a time

Codex's helper rejects concurrent requests ("already has an active
request"); winuse's helper runs Actions in lanes (multi-agent 06, ADR 0014
Decisions 1, 6 and 7). A Headless or Posted Action takes the lane of its
target Window's UI thread, a Page Action the lane of its browser Window's
Page (one on a Tab target, `<window>:<tab>`, the lane of that Tab: ADR
0017), and a Headed Action (or a command that names no Window, such as the
clipboard's) the one desktop lane plus its Window's thread lane: one
command still controls the real input and the foreground at a time, and
so does one command per UI thread, while Actions on Windows of different
Apps run together. Lanes are taken in one order (desktop, threads, Pages),
so Batches cannot deadlock. A request waits for its lanes up to 12 s,
clamped by its own budget, then fails with nothing sent, naming the agent
that holds the lane. Observation-only commands (list-windows, get-window,
list-apps, the plain tree read, find, record-tree, launch-app, and the
desktop waits) take no lane. UI Automation runs on a pool of workers,
each App bound to one (multi-agent 07, ADR 0009's amendment), so a hung
App stalls only its own calls, and an Action on a hung App is refused with
nothing sent. **matched** for one agent at a time; several agents at once
is an **extension**.

### stale elements

A Window ID that a new Window reused after the old one closed is refused
before any Action, with nothing sent (multi-agent 09, ADR 0014: the
helper records each Window ID's process, process start and class when it
is listed or read, shared by every agent). Codex's Window IDs carry no
such check. **extension**.

An Element Index whose Element went away fails as stale, with the
instruction to read the Window State again; references copied from an
older state go stale the same way. `name:`/`id:` references survive
re-reads better — an extension. `find` and `get-window-state --root`
(desktop-parity 04) add the Elements they print after the Window State's
own indexes instead of renumbering, so the indexes the agent holds keep
working until the next full read. A `name:`/`id:` reference the cached
Window State cannot answer (a helper restart, a gone Element) is resolved
in a fresh bounded read instead of failing (desktop-parity 17), and the
output says so. **matched (extended)**.

### background tabs

Codex acts only in what the screen shows, so an agent in the user's
browser takes over the Tab they look at. winuse's Page commands also take
a Tab target, `<window>:<tab>` in place of `<window>` (background-tabs,
ADR 0017): a Tab of that browser, shown or not, read over CDP alone into a
Window State of its own (Element Indexes per Agent per Tab) and acted on
Headless, in a lane of its own, so several agents work in their own Tabs
of one window while the user keeps theirs. A Tab an agent works in is kept
rendering and unfrozen (focus emulation, an active lifecycle) and, through
the extension, never discarded; a Tab it opens never takes the user's
place. `--headed`, `--post`, `@x,y` and the commands with no Page route are
refused with nothing sent, a click that would open a native popup (a
drop-down list, a date or colour picker) is refused in favour of
`set-value`, a screenshot is bounded and falls back to the tree, and the
Agent Cursor stays off a Tab the user cannot see. **extension**.

### extensions beyond Codex

Codex's surface has no hover, no zoom, no Batch, no `name:`/`id:`
references, no `record-tree`, no `find`, no partial tree reads; winuse has
all of them (`find` with role, name, text and state filters,
`get-window-state --root`, `--depth`, `--interactive` and `--skeleton`,
desktop-parity 04, from agent-desktop, and `--diff`, what changed since
the last read, reliability-council 10), keeping Codex's
parameter names where a parameter exists. A Batch works like
agent-desktop's (desktop-parity 20): each step's output on its own
numbered line (`Action N (<action>): ...`), a failed step does not stop
the rest, and the Batch then fails naming every failed step, the ones
that may have taken effect marked uncertain; `--stop-on-error` stops at
the first failure instead. `winuse batch -` reads the Batch from stdin,
one step per line (agent-desktop's PR #439 reads its JSON there). Like
agent-desktop's steps, each with its own target, a step may name its own
Window (`in <window>`, desktop-parity 24), and `in new` acts in the Window
the step before it opened; the Batch takes every step's lanes up front.
`get-window-state` and `find` are Batch steps too (speed observe), so one
call can act, read and act again. Headless Actions bring two
more: the global `--headed` flag (before or after the command, and on a
Batch) that restores Codex's foreground, real-input behaviour for any
Action, and the Agent Cursor — a presentation-only second cursor that
glides to the Element of each Headless Action with a short label and
presses on the click, click-through, never activated, and hidden from
winuse's own captures. `select-text` selects a span of a field's text, or
all of it, with no keys and no foreground (a classic edit control's
EM_SETSEL, a UI Automation Text pattern, or a Page field through the
Browser Connection), read back; Codex selects text only with real keys
or a drag. `invoke-menu` runs a classic (HMENU) menu bar command by its
path, such as "File > Save As...", with no menu opened and no foreground:
it reads the menu, refuses a greyed item, and posts the item's
WM_COMMAND; Codex opens menus with real clicks. `list-windows --details` and `--app` add a Window's frame,
pid and state flags and an App filter to Codex's plain listing. `status`
prints the winuse and helper versions, the helper's uptime, the desktop's
lock state, the integrity level, DPI awareness, the Browser Connections
and the Windows build; it only reads and never starts the helper. The
notes after an Action's `ok` (see process model) report the Windows and
Tabs it opened. The tab commands (`tab list|new|close|switch`) are
Headless; `tab switch` on a browser winuse launched or cloned selects the
Tab's item in the Window's UIA tab strip and reads IsSelected back
(headless-max 05), and `--headed` switches with real keys in the
foreground instead. Codex switches tabs only with keys. A Tab the Window
does not show is a Tab target (see background tabs).
`clipboard-get`, `clipboard-set` and `clipboard-clear` read, replace and
empty the clipboard (text, an image as PNG, a file list), like
agent-desktop's: Desktop commands that name no Window, need no
foreground and refuse a clipboard owner that does not respond. Codex has
no clipboard tool. `list-displays` lists the displays (rectangle in
physical pixels, effective scale, primary) and `screenshot --display <n>`
captures one without the foreground, like agent-desktop's
`list-displays` and `screenshot --screen` (which winuse also accepts as
an alias of `--display`); the display screenshot binds
no `@x,y` points, which stay per Window. Codex captures Windows only.
The desktop waits (desktop-parity 03) poll, like agent-desktop's `wait`:
`wait window <app|title> [--gone]`, `wait <window> text` in a UI
Automation tree, `wait <window> <ref> enabled|disabled|gone|value|
checked|unchecked|expanded|collapsed` and `wait <ms>`, beside the Page
waits; they only read, and never renumber Element Indexes.
`wait <window> change [--quiet <ms>] [--until text <text> | name:<name> gone | id:<id> gone]`
returns a `--diff` read instead, with its indexes, on a Window or Tab.
A changed timeout carries its last complete diff; no change and closure
leave the earlier read alone. **extension** (ADR 0021).
`maximize-window` (desktop-parity 11) maximizes a Window for real, like
agent-desktop's `maximize`; Windows has no non-activating maximize, so it
is the one Headed Window Action and is refused with nothing sent unless
`--headed`. **extension**.
`close-app` posts WM_CLOSE to every Window of an App and waits for its
processes to exit, and `--force` then ends the ones still running,
refusing agent-desktop's protected Windows processes; it is the only
command that ends a process. Codex has no close tool.
**extension**.
`--trace <file>` (or `WINUSE_TRACE`, desktop-parity 19)
appends one JSON line per command: the time, the command, the Agent, the
Window, the arguments, the routes taken, the outcome, up to 4 KiB of
output and the duration. Screenshots are kept by path, and a Window
State only as its line count. Typed text, values, clipboard content and
eval are redacted unless `--trace-unredacted`. The file rolls over at
32 MiB, and `trace show` summarizes it, like agent-desktop's session
traces without the HTML export. Codex keeps no trace. **extension**.
`--json` before the command (desktop-parity 07) prints one JSON line,
agent-desktop's envelope: `ok`, `command`, `out` (a Window State stays its
text tree), and on a failure `error` with a code (`STALE_REF`,
`NO_HEADLESS_ROUTE`, `TIMEOUT`, ...), the message, the hint, and the
delivery and retry its text states ("nothing was sent" is
`not_delivered`, safe to retry; the failure site sets the delivery where it
knows it, and an Action's failure that says nothing is
`delivery_uncertain`, reliability-council 02). Codes come from the failure's text in one
table (`internal/protocol/codes.go`). Exit codes are unchanged, and
without the flag the output is byte-for-byte the text. Codex has no JSON
output. **extension**.
`list-windows --shell` (desktop-parity 09, ADR 0015) adds the shell
surfaces: the taskbar, and the tray overflow, Start and the Action Center
while open, named by Window ID. The taskbar reads Headless; a click,
set-value or Secondary Action on any shell Element (an App's taskbar
button activates its App, the others open flyouts) needs `--headed`, and
the refusal of an App's button names `activate-window`. Escape closes the
open tray overflow Headless. Like agent-desktop's shell surfaces;
its Windows-key accelerators come as `--headed open-shell
start|notifications|quick-settings|overflow` (desktop-parity 18), like
its command that opens a system surface, refused with nothing sent without `--headed`
(press-key still never sends the Windows key).
Codex lists no shell surface. **extension**.
`list-notifications`, `notification-action <n> <button>`,
`notification-dismiss <n>` and `wait notification [--app] [--text]`
(desktop-parity 18) read the showing toast banners through UI Automation
and press a toast's button Headless, with agent-desktop's identity guard
(the notification read again, refused with nothing sent when its App,
title or text changed); the `ok` says when the press moved the
foreground. agent-desktop reads the Notification Center, which does not
open from UI Automation, so older notifications are read there after
`--headed open-shell notifications`. Codex has no notification tool.
**extension**.
