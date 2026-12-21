# ADR 0025: A presence overlay for every Action, with a pointer guard

## Status

Accepted (2026-12-21, codex-parity visualization lane). It replaces the
frame and banner of ADR 0006 Decisions 2 and 3, narrows ADR 0006 Decision 4
to the screen region method, and amends ADR 0014 (the banner names the
agent) and ADR 0018 (the cursor's stacking, clock, motion timings, rest
float and halo). The target was first parity with Codex's overlay; the user
then chose ChatGPT Skydive's look instead, as studied in the codex-parity
work's `skydive\study.md` (the package's templates) and
`video2\motion-study.md` (frames tracked from public videos). Nothing of
either product's code, strings, shaders or assets is used; the shapes and
code are our own, and every value lives in
`internal/win/presence_look.go`.

## Context

The old indicator framed the target Window and showed a banner only while
a Headed Action ran. Headless work, winuse's default, showed nothing but
the Agent Cursor; the frame tracked one Window and lagged it; the banner
blinked off between commands and around every capture; and the real
pointer stayed visible while winuse drove it. Skydive shows one calm
indicator for the whole run: a small lobed orb at the top centre with a
frosted label under it, no screen-edge effect, and a cursor that hops,
stretches into a needle in flight and lands as a dot.

## Decision

1. **Presence, not a frame.** `win.Overlay` draws, at the top centre of
   the work area of the monitor of the Window acted on, a turning lobed
   orb and a frosted label under it. With one agent at work the label is
   only how to stop: an outlined "Esc" key-cap and a quieter "to stop".
   While several work, a second group comes before it, set apart by a
   wider gap: per agent a dot in its cursor colour and its name, semibold,
   a shimmer walking across the names; past three agents the first two and
   a quiet "+N". The row is set by its letters, not the font's line box:
   the x-height is centred on the label's centre line, the dots and the
   key-cap are centred on that line, and all text, the key's included,
   stands on one baseline. *Amended (badge lane, the user's
   review of the first build, by the `polish-ui` rules):* the label used
   to read "claude · working [Esc] to stop" in one weight at 12.5 px, the
   orb overlapping it. "working" is gone because the orb's motion and the
   shimmer say it, the "·" chain is split into the two groups, the names
   lead and the hint is quiet, the text is 14 px in a 32 px label, and the
   orb sits 6 px clear of it. `status` and `statusMany` in `overlay.json`
   are no longer read. There is no
   edge glow. It is shown for
   Headless and Headed Actions alike: the helper touches it on every
   Action that shows an Agent Cursor (`Services.cursorFor`) as well as in
   the Headed bracket.
2. **It lingers.** Each touch keeps it for `presenceLinger` (12 s,
   `lingerSeconds` in `%LOCALAPPDATA%\winuse\overlay.json`), so a run of
   CLI commands shows as one presence; it fades in and out rather than
   blinking: the orb springs in, the label pops in after it, and both
   collapse to a dot when it ends. The label follows the Windows light or
   dark setting. Esc dismisses it at once.
3. **DirectComposition.** The window is layered, click-through, topmost
   and `WS_EX_NOREDIRECTIONBITMAP`; its content is a DirectComposition
   visual tree driven by raw vtable calls. The entrance, the orb's turn,
   the shimmer and the collapse run as composition animations, so the
   helper draws nothing per frame. The label is a tinted translucent fill,
   not a real backdrop blur, which would need a window of its own. Float arguments reach the API only on amd64; arm64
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
6. **The Agent Cursor** is drawn just above the Window it acts in, never
   topmost, so an App covering that Window covers the cursor too. It reads
   the Window's live bounds on every Action and follows the Window when it
   moves, and hides while the Window is minimized or cloaked. There is no
   box around the target. Its frames are paced by `DwmFlush`.
7. **The cursor's look and motion** follow Skydive's: a rounded
   arrowhead with a white rim and a soft shadow, no halo; a straight hop
   in a fixed 90 ms eased in and out (`cursorSpeed` in `overlay.json`:
   `deliberate` takes 250–400 ms by the log of the distance, `fastest`
   50 ms); at speed a needle along the hop up to about 100 px; a dot on
   landing held 160 ms, then the arrow springing back out of the tip about
   12 % past its size; a thin ring in the agent's colour on a click; a
   drag is the dot the whole way. *Amended (badge lane, the user could
   not feel the click):* winuse clicks without real input, so the App
   never draws its pressed state and the cursor has to say it. On a click
   the dot is pressed to 80 % of its size in 32 ms and springs back in
   96 ms; the ring is 2 px wide with a white rim, starts at 90 % opacity
   and grows from 6 to 26 px over 350 ms; six short strokes flick outward
   ahead of it and are gone in 200 ms; a tag that shows dips toward the
   tip with the press. Each click of a double or triple click plays this
   in turn, 140 ms apart, a new press replacing the last one's ring. With
   animation effects off a click shows a still ring for 150 ms and
   nothing else. The values are the `cursorPress*`, `cursorRing*`,
   `cursorBurst*` and `cursorTagDip` constants. With Windows' animation effects off a
   hop is a plain short move. *Amended (badge lane, the user's review):*
   the black arrow was hard to follow, so the arrow, the needle and the
   dot are filled in the agent's colour. A named agent's tag (ADR 0018
   Decision 8: flat in that colour, white rim) shows only while several
   agents work. The tag moves as part of the cursor:
   in flight it stretches along the hop and thins across it with its
   leading end held, by `cursorTagSmear` and `cursorTagThin` of what the
   needle does; on landing it shrinks toward the tip by `cursorTagSquash`
   of the arrow's own shrink and springs back on the arrow's spring; at
   rest, and with animation effects off, it is drawn as it is. `WINUSE_CURSOR_FLOAT` and `WINUSE_CURSOR_TRAIL`
   are gone.
8. **No in-page cursor.** Page Actions show the desktop Agent Cursor
   only (ADR 0016). `pagekit.js` drew a second arrow inside the Page
   beside it, left behind at its last point, so it is gone; the Tab's
   badge and the hand-over bar stay.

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
