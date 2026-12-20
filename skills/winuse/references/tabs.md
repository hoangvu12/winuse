# Tabs

Read when: you work in the user's browser (always in a Tab of your own, `<window>:<tab>`), or list, open, switch or close Tabs.

This is one topic of the winuse skill. `winuse skill tabs` prints it, and `winuse skill` prints the core, SKILL.md, which holds the safety rules, the Esc stop and recovery.

### Tabs

```
winuse tab list <window>            # * marks the active Tab, then its id, title and URL
winuse tab new <window> [url]       # open a Tab in the background and print its id (--block: below)
winuse tab switch <window> <tab>
winuse tab close <window> <tab>
```

`<window>` alone means the Tab the Window shows. To work in another Tab,
name it as `<window>:<tab>`: the Window, a colon and the Tab's id. The
user keeps looking at their own Tab while you work in yours, and several
agents can each work in their own Tab of one window at once. In the
user's own browser, always open your own Tab and work there:

```
winuse tab new 4242 https://example.com      # ok 1a2b3c4d
winuse get-window-state 4242:1a2b3c4d         # the Tab's own Window State and Element Indexes
winuse click 4242:1a2b3c4d 7
winuse set-value 4242:1a2b3c4d 9 "Blue"
winuse wait 4242:1a2b3c4d text "Saved"
```

- Never `tab switch` in the user's window to do your work: it changes the
  Tab they are looking at. Use it only to show the user something.
- A Tab target takes `get-window-state` (`--screenshot` too), `click`,
  `set-value`, `scroll` and `hover` on an Element, `drag` from an Element
  to an Element, `select-text`, `type-text` (with or without `--into`),
  `press-key`, `upload`, `navigate`, `back`, `forward`, `reload`,
  `dialog`, the Page `wait`s, `eval` and `batch`. Everything is
  Headless; `--headed`, `--post`, `@x,y` points, `find`, `zoom` and the
  other commands are refused with nothing sent.
- Its Element Indexes are yours for that Tab only; read it with
  `get-window-state <window>:<tab>` before you act, and again after the
  Page changes.
- Keys and text go to the Tab's focused element, so click a field first.
- A click on a drop-down list (`<select>`) or a date, time or colour field
  in a background Tab is refused: its popup would open on the user's
  screen. Use `set-value` (a date as `2026-11-04`, a time as `13:30`, a
  colour as `#ff8800`).
- A link or script that opens a new Tab opens it beside the user's Tab
  without taking its place (through the extension), and the `Note:` line
  names its id.
- A screenshot of a background Tab may not come; the output then says so
  and the tree is still current.
- The Agent Cursor does not show Actions in a background Tab.

### Block images, fonts and media

```
winuse tab new 4242 https://example.com --block images,fonts,media   # ok 1a2b3c4d
winuse navigate 4242:1a2b3c4d https://example.com/2 --block images   # change what it blocks
winuse navigate 4242:1a2b3c4d https://example.com/3 --block none     # stop blocking
```

- Pages load sooner and send less; their text and the images' alt text
  stay, so the Window State and `read` say the same.
- It lasts for the Tab's life, for every agent working in it, until
  `--block none`. Reads (`read` and `extract` too), `--observe` and
  screenshots of the Tab end with
  `Note: images, fonts and media are blocked in this Tab` (naming the
  classes that are on), also through the Window's ID while the Window
  shows it. Check there before you trust how a Page looks.
- It matches file extensions (`.png`, `.woff2`, `.mp4` ...), so images
  whose URLs have no file extension still load.
- Only on Tabs that are yours: a Tab `tab new` opened, or any Tab of a
  browser winuse launched or cloned. On the user's Tabs, or on a Window
  named alone, it is refused with nothing sent: open a Tab with `tab new`.
- Leave it off when the task is about how the Page looks.

Through the extension your new Tabs gather in a tab group named after you
(`WINUSE_AGENT`, else your Harness's name) in your Agent Cursor's colour. These are
Headless. On a browser winuse launched or cloned, `tab switch` selects the
Tab in the tab strip by its title; when two Tabs share a title, or the
strip does not show it, it sends nothing and prints the `--headed` retry.
A tab strip that "did not answer" means the browser's UI Automation
failed; after a download Chrome can stay that way, its Window State
failing too, so use the `--headed` retry or work through the Page.
In the user's own browser, work in Tabs you opened and close only those.
winuse refuses to close a Window's last Tab; use `close-window`.

### Your Tabs in the user's browser

Through the extension every agent has its own Tabs:

```
winuse tab list 4242                      # ... [yours], [codex's], [handed to the user]
winuse tab done 4242 --keep 1a2b3c4d      # when your task ends
winuse tab claim 4242 9f8e7d6c            # take a Tab of the user's, after tab list
winuse tab handover 4242 1a2b3c4d --why "Sign in, then click Hand back"
winuse tab group 4242 "Flight search"     # rename your tab group
```

- A Tab is yours when you opened it (`tab new`, or a link from your Tab)
  or acted in it (a click, keys, `navigate`, `upload`, `dialog`). A Tab
  you only acted in is yours until 5 minutes pass without your Actions.
  Another agent's Actions in your Tab are refused, and yours in theirs:
  the error names the agent. Reading another agent's Tab is allowed.
- Your Tabs show your cursor gliding to each click inside the Page, and a
  dot in your colour over the Tab's icon. Neither appears in screenshots.
- `tab done` ends your work in the browser: it closes the Tabs you
  opened, releases the user's Tabs you acted in, and leaves the Tabs you
  name with `--keep` open (out of your group) for the user to look at.
  Run it when your task is done.
- `tab claim` makes one of the user's Tabs yours ahead of acting in it,
  and only if its title and URL are still what your last `tab list`
  showed. Ask the user before you work in a Tab they had open.
- When a page needs the user (a login, a password, a CAPTCHA, a payment),
  `tab handover` shows them the Tab with a bar that says what to do and a
  Hand back button. Your Actions there are refused until they click it.
  Tell the user, then read `tab list` every few seconds: the Tab's
  `[handed to the user]` mark goes when they hand it back.
- **Cancel on the browser's "is debugging this browser" bar stops you.**
  Every command in that browser then fails with "the user pressed Cancel".
  Stop, tell the user you stopped, and go on only if they ask you to;
  then run `tab list` and `tab claim` on the Tab to work in, which ends
  the stop.
- On a browser winuse launched or cloned every Tab is yours, and these
  commands are refused.
