# ADR 0025: A presence overlay for every Action, with a pointer guard

## Status

Accepted (2026-12-21, codex-parity visualization lane). It replaces the
frame and banner of ADR 0006 Decisions 2 and 3, narrows ADR 0006 Decision 4
to the screen region method, and amends ADR 0014 (the banner names the
agent) and ADR 0018 (the cursor's stacking, clock, motion timings, rest
float and halo). The target is behavioural parity with Codex's overlay as
analysed in `analysis\C-native-helpers.md` §7 and
`analysis\H-winuse-vs-codex.md` of the codex-parity work. Nothing of
Codex's code, strings or assets is used; every value is our own and lives
in `internal/win/presence_look.go`.

## Context

The old indicator framed the target Window and showed a banner only while
a Headed Action ran. Headless work, winuse's default, showed nothing but
the Agent Cursor; the frame tracked one Window and lagged it; the banner
blinked off between commands and around every capture; and the real
pointer stayed visible while winuse drove it. Codex shows one calm
indicator for the whole run: a glow around the screen's edges, a pill at
the top centre, a cursor that is on top while it acts, and the real
pointer hidden while it injects input.

## Decision

1. **Presence, not a frame.** `win.Overlay` draws a soft edge glow on the
   monitor of the Window acted on and a pill at its top centre naming the
   agents ("claude is using your computer · Esc to stop"). It is shown for
   Headless and Headed Actions alike: the helper touches it on every
   Action that shows an Agent Cursor (`Services.cursorFor`) as well as in
   the Headed bracket.
2. **It lingers.** Each touch keeps it for `presenceLinger` (12 s,
   `lingerSeconds` in `%LOCALAPPDATA%\winuse\overlay.json`), so a run of
   CLI commands shows as one presence; it fades in and out rather than
   blinking. One agent's presence takes that agent's cursor colour; several
   take the configured accent. Esc dismisses it at once.
3. **DirectComposition.** The window is layered, click-through, topmost
   and `WS_EX_NOREDIRECTIONBITMAP`; its content is a DirectComposition
   visual tree driven by raw vtable calls. The fade, the glow's breathing
   and the pill's sheen run as composition animations, so the helper draws
   nothing per frame. Float arguments reach the API only on amd64; arm64
   shows the same overlay without animations.
4. **Excluded, not hidden.** `WDA_EXCLUDEFROMCAPTURE` is applied and read
   back. When the readback confirms it, `HideWhile` is a no-op; only the
   screen region capture, which copies whatever is on top, is wrapped in
   it. Window-only captures (Windows Graphics Capture of a Window,
   PrintWindow) are never wrapped, so nothing blinks.
5. **The pointer guard.** While the Headed bracket is open the real
   pointer is hidden by replacing the system cursors with a blank one in a
   watchdog process (`winuse __pointer-guard`). It restores them when told,
   when the helper exits or dies, and after 2 minutes hidden whatever
   happens. A marker file in `%LOCALAPPDATA%\winuse` names the watchdog
   while the pointer is hidden; a helper that starts and finds a marker
   whose watchdog is gone restores the cursors first.
6. **The Agent Cursor** is topmost while it glides or presses and for a
   short dwell after, then rests just above its Window; its frames are
   paced by `DwmFlush`; travel is shorter (350–880 ms) and the resting
   float is opt-in (`WINUSE_CURSOR_FLOAT=1`); the arrow gains a faint
   halo in its own colour.

## Consequences

- The user sees winuse at work in headless mode too, without the pointer
  moving or the foreground changing.
- Hidden system cursors are the one effect that outlives a crash; the
  watchdog, its time limit and the startup repair bound it.
- The overlay's correctness depends on vtable slot numbers. An offline
  test builds the visual tree on a WARP device and checks every overload
  pair it uses.
- The e2e overlay test, which expected a frame over the fixture Window,
  needs rewriting against the presence overlay.
