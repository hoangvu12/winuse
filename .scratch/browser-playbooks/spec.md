# Browser playbooks

Status: done

**Request (user).** The extension must not be the only route, nor something
agents always install. With Ask installed, use Ask's CLI, as it ships: no
wrapper, no winuse overlay on its pages. Keep a fallback. Ask only for now.

## Decisions

- A playbook is a skill topic (`skills/winuse/references/browser-<name>.md`).
  The agent calls the browser's CLI itself; winuse wraps none of it. winuse
  keeps the browser's frame, native dialogs and every other App.
- winuse holds one row per such browser (`natives` in
  `internal/browser/native.go`) beside the browser tables. Another browser is
  one row, its table entries and one playbook file.
- Choice in `winuse browser status`: the named browser, else the pin
  (`browser use`), else an installed browser with its own CLI, else discovery
  as before. A pin to Brave therefore keeps Brave; `browser use ask` or
  `browser use auto` moves to Ask. The Windows default browser plays no part.
- A Window always belongs to its own browser: a Brave Window goes through
  Brave whatever the choice above is.
- Health: the CLI's file exists, the browser runs, `ask doctor` reaches it.
- Fallback when that fails: the extension if it is already connected, else
  the hint names `browser ext install ask --load`. Then UI Automation.
- `browser ext install` with no name or `all` skips browsers with their own
  CLI. `launch`, `clone` and `connect` refuse them.
- Page work through the CLI sends winuse no Action, so its overlay and Agent
  Cursor never show. On the fallback they do.

## Found on the way

- The extension had connected in Ask before (host.log, 2026-12-22) but winuse
  filed it under `chromium`: it did not know `ask_browser.exe`. It does now,
  along with Ask's Window class (`Window Class`) and title (`<tab> · Ask`).
- Lost clicks, Ask 0.1.69.6, a local page that logged its pointer events, 59
  scripted link clicks. At once after `goto`: 7 of 16 lost; after 0.3 s: 5 of
  16; after 0.6 s: 0 of 10; after 1 s or more: 0 of 17. A lost click left no
  pointer event in the page and raised no error. So Ask drops input on a page
  that has just loaded; why is inside Ask. The playbook says to wait and check.

## Not verified

- The extension fallback on a live Ask Window; offline tests cover the route.
- `ask doctor`'s answer while AI is off in Ask's settings: if it still reports
  Ask as reachable, `browser status` says ok and `ask repl` gives the error.
