# Reading a Window

Read when: you need Element References in full (stale indexes, re-found names, points), the tree's details, screenshots and `zoom`, a Chromium tree that stays thin, a slow or partial read, a big Window (`find`, `--skeleton`, `--root`, `--interactive`, `--compact`, `--max-chars`, `--out`), or a native list or grid as rows (`extract`).

This is one topic of the winuse skill. `winuse skill reading` prints it, and `winuse skill` prints the core, SKILL.md, which holds the safety rules, the Esc stop and recovery.

## Read the Window State

```
winuse get-window-state <window>                # the Element tree
winuse get-window-state <window> --screenshot   # the tree, then a Screenshot: line
winuse zoom <window> <x>,<y>,<w>,<h>            # full-resolution PNG crop of the latest screenshot
```

The tree uses the Codex Computer Use format. A header line comes first,
then one line per Element, depth-first and numbered from 0, with one TAB per
depth level.

```
Window: "Example", App: app.exe.
	0 window Example Secondary Actions: Raise
		1 edit (settable, string) Search ID: searchBox
		2 check box Notify me off Secondary Actions: Toggle
		3 button OK ID: okButton

The focused UI element is 1 edit (settable, string) Search ID: searchBox.
```

Each line gives the Element's role, name and state (`disabled`, `selected`,
`expanded`, `settable`, a toggle's `on` or `off`, its `Value:`, and
`password` for a secret field, whose Value is never printed), its `ID:`,
and the Secondary Actions it offers besides a click. The last line names the
focused Element, where typed text lands. The tree includes the web content
of Electron apps and browser Windows (see `winuse skill browser`).

A control with no name, or whose role and name another control shares,
can end with a `Hint:` that tells it apart:

```
		12 button Hint: icon trash
		14 button Delete Hint: in Blue mug
		19 button Delete Hint: in Red mug
```

On a Page it names the control's icon, image, test id or field name.
`in <text>` is the row, list item or card it sits in, printed where the
lines around it do not show it: in `find`, `--interactive`, `--depth`, an
`--observe` diff and an ambiguous reference's candidates. Pick the control
by its Element Index: a hint is not a name, and `name:` never matches it.
`--full` prints no hint.

On a Page, a heading says its level (`heading (level 2) Install`), so
`find <window> --role heading` lists the Page's outline. A link's address
prints only where asked, after its line and before any hint:

```
		14 link Forgot your password? URL: /reset
		15 link Source URL: github.com/hoangvu12/winuse
```

A link on the Page's own site prints its path (or `#fragment` for a place
on the same Page), one elsewhere its domain and path, cut at 60
characters with `…`; a `javascript:` link prints none and a `data:` link
only `data:…`. `--urls` adds them to a read, `--root` or `--observe`;
`find`, a `--diff` or `--observe` diff and an ambiguous reference's
candidates always print them, and a diff lists a link whose address
changed. `--full` prints none. For a link's whole address, `read
<window> --root <element> --urls full`.

Start with the tree (a few hundred tokens); take a screenshot (image
tokens) for canvas apps, visual layout questions, or a tree that looks
sparse or stale. When a tree stays nearly empty, a note says so; trust it
and switch to `--screenshot` with `@x,y` points.

Chromium builds its accessibility tree lazily. A thin read of a browser
Window without a Browser Connection, an Electron or a WebView2 app waits up
to 5 s for the tree, once per Window; later thin reads take about half a
second. If it stays thin, a note says Chromium may not build it while the
Window is fully covered: connect the browser (`winuse browser status` says
how), ask the user to uncover the Window, take a screenshot, or use
`launch-app --cdp` for an App you start. winuse never uncovers or
activates the Window itself.

The screenshot comes after the tree as
`Screenshot: <path> (WxH px, scale S, window at X,Y WxH, shot s4)`: the
image's size and scale, the Window's frame in physical pixels, and the
screenshot's ID. `@x,y` points and `zoom` regions use the image's pixels;
`zoom` reads dense UI the scaled screenshot makes illegible. A new
screenshot or a helper restart invalidates old points.

Pass the ID with a point, `click 101 @412,88 --shot s4` (also `scroll`,
`drag` and `hover`), and winuse checks the Window against that screenshot
first. If the Window only moved, the point is translated. If it was
resized, minimized, or now shows different content, or the ID is not the
latest screenshot of that Window by this agent, the Action is refused with
nothing sent and asks for a new `--screenshot`. Without `--shot` a point
maps through the latest screenshot as before. `--shot` takes only `@x,y`
targets, and Batch steps do not take it.

Screenshots and `zoom` capture the Window even behind other Windows and
leave the foreground alone. They show the Window alone: a menu or popup
outside its frame is a Window of its own, named by the Action's note or
found in `list-windows`. A minimized Window is refused; run
`restore-window` first. `--headed` activates the Window and captures it the
old way, for an app whose headless capture comes out blank.

A slow app can return a partial tree with a note; that is progress, not a
failure. A list too long to read at once is cut after its first items,
with a note naming it, and the Elements after it are still read. A read
has 10 seconds; pass `--timeout <seconds>` (up to 60) for a slow Electron
or Office tree or a cold Chromium page, which also extends the wait for a
thin Chromium tree.

### Dense Windows

A big Window (Outlook, Excel, an IDE, a long page) can fill the tree with
thousands of lines, or cut it at its caps with a note. Narrow the read
instead:

```
winuse find <window> --role button --name save     # search the whole live tree, past the caps
winuse find <window> --text "invoice" --first      # also --state disabled|enabled|selected|expanded|collapsed|settable|on|off|interactive
winuse find <window> --role "list item" --count    # just how many
winuse find <window> --role "list item" --limit 20 # the first 20, and how many matched
winuse get-window-state <window> --skeleton        # three levels, with "(+N children)" where it stops
winuse get-window-state <window> --root 42 --depth 2 --interactive
winuse get-window-state <window> --interactive --compact   # a full read, printing only what you act on
winuse get-window-state <window> --max-chars 20000 # stop the tree before 20000 characters, with a note
winuse get-window-state <window> --out state.txt   # write it to a file, uncut; prints the path and the notes
winuse get-window-state <window> --urls            # a Page link's line ends with its URL
winuse get-window-state <window> --full            # Codex's text byte for byte: every ID, no cap, no hint, no URL, no heading level
```

By default a read, `find` and `--root` stop before 28000 characters
(under the Harness's 30000-character cap on a command's output) with a
note naming the first Element not printed and counting the rest by role
(`(from Element 412 on: 30 link, 8 button, 3 edit)`), and leave out the
IDs two or more Elements share, which `id:` refuses as ambiguous; a
unique ID always prints. A full read that would pass the cap first folds
its unnamed containers, as `--compact` does, and says so in a note; it
cuts only what still does not fit (on Chromium and Electron Windows, where
a third of the Elements can be such wrappers, that fits far more). A read that fits
prints whole. `--max-chars N` sets the cap, `--max-chars 0` lifts it, and
`--out <file>` writes the whole read to the file.

A Page's landmarks print as `main`, `navigation`, `banner`, `footer` and
`complementary` lines. On a Page with a `main` or `dialog`, a read still
too long once folded folds each `navigation`, `banner`, `footer` and
`complementary` of 3 or more Elements to one line, so the cut drops site
chrome before content:

```
		3 navigation Sections (+42 Elements folded; --root 3 shows them)
```

The folded Elements' indexes still work. One that holds the focus, or an
Element changed since your last read, stays open. A Tab target takes no
`--root`, so its fold line says `--out <file> writes them` instead.

On a full read, `--interactive`, `--depth N` and `--compact` (folds
unnamed containers) print less, but the Window State is kept whole:
every index printed is its own, and the ones left out still work.
`--interactive` keeps a disabled control with its `disabled` state, so a
greyed-out Submit button still prints; `find --state interactive` matches
enabled Elements only.

`--role` takes the role as the tree prints it, and `--name` and `--text` a
part of the name (or the value and description), ignoring case. A role
that matches nothing lists the roles the Window shows. Start a dense
Window with `--skeleton`, then read the part you need with `--root`.

`find` and `--root` number the Elements they print after the Window
State's own (if the tree ended at 240, `find` prints 241, 242...), and the
earlier indexes keep working. The next full read, `--skeleton` and an
Action's `--observe` included, renumbers from 0. In a browser Window with a Browser Connection, `find`
reads the Window State afresh and says so; use its indexes.

### Lists and grids as data

```
winuse extract <window>                  # the Window's table or grid, else its longest list, as JSON rows
winuse extract <window> --root <element> # that list or grid, an ancestor of it, or one of its items
winuse extract <window> --out rows.json  # every row to a file; --limit N (default 500, up to 1000)
```

Use `extract` instead of reading list items off the tree when you want
the rows of Explorer's details view, Services, a grid or a list. The first
line names the control and the count, then a JSON array, one row per line,
keyed by the column headers (`"name"` for a list without columns):

```
table: list "Items View": 22 of 470 rows (partial: virtualized)
[
{"Name":"Documents","Date modified":"11/20/2026 9:14 AM","Type":"File folder","Size":""},
...
```

- `(partial: virtualized)`: the App builds only the rows on screen, and
  `extract` never scrolls it. Scroll the list (`scroll`) and extract
  again for the next rows, or read the folder or data another way.
- `(partial: capped at 500)`: raise `--limit`. `M+` means the App gave no
  total. `stopped at the time limit` means a slow App ran out the read.
- It only reads, prints no Element Indexes and picks the control itself;
  the header names it. If that is the wrong one, pass `--root` from
  `get-window-state`. `no list found` means the Window shows none.

## Name an Element

An Element Reference takes one of four forms.

- The Element Index the tree printed, as in `winuse click 101 3`.
- `name:<text>`, the name exactly as the tree printed it, as in
  `winuse click 101 name:OK`. Quote a name with spaces:
  `winuse click 101 "name:Save As"`.
- `id:<AutomationId>`, the value after `ID:`, as in
  `winuse click 101 id:okButton`.
- `@x,y`, a point in the latest screenshot's pixels, as in
  `winuse click 101 @412,88`. A left click, `set-value`,
  `perform-secondary-action` and `scroll` act Headless on the Element under
  the point, even while another Window covers it, and a note after `ok`
  names it: `Note: clicked element 5 button "Save" at @412,88`. If it is not the
  Element you meant, name the Element instead. Drag, hover and double,
  right or middle clicks aim at the point itself, with `--headed`.

Matching is exact and case-sensitive. A name or ID that matches several
Elements fails and lists the candidates. One pair is a single control: a
`name:` matching just a control and a non-interactive Element inside it
(its label, such as `56 button Open` with `57 text Open` under it) acts on
the control.

An Element Index and an `@x,y` point are valid only for the Window State
and screenshot that printed them; a stale index fails and asks for a fresh
read. Before it acts on an index, winuse checks that the Element is still
the one you read: the same UI Automation identity, the same process, and
about the same place in the Window (a Window that moved is fine). If not,
it refuses with `element 14 changed since the last read (it moved or
resized); read the window again` and nothing sent. After your first Action
on a read, only the identity and process are checked, since your own
Action may move things. A `name:` or `id:` reference outlasts them: when the Window State you
read cannot answer it (the helper restarted, the Window changed, the
Element went away), winuse looks for it in a fresh read and acts on what it
finds, saying
`Note: found name:Save in a fresh read of window 101, as Element Index 245`;
your Window State's indexes still work. Prefer `name:` and `id:` for an
Element you will act on again. A fresh read that finds the name twice
refuses, with the candidates under new indexes.

One match counts only in a read that saw the whole Window. When the Window
State you read is partial (a `this Window State is partial` note, a
`--skeleton` read, a `(truncated: ...)` line), winuse looks in a fresh read
instead; when that one is partial too, it refuses:
`name "Delete": 1 match in the part read; the read was partial (a fresh read of window 101)`,
with the match under a new index in the hint, since another may sit in the
part not read. Narrow the read (`winuse find 101 --role button --name
Delete`, or `get-window-state 101 --root <element>`), or act by that index
if it is the one you mean. A name it does not find in a partial read is
reported as `... in the part read; the read was partial ..., so it may be
in the part not read`, never as absent. An Element Index is never
re-resolved, so this does not touch it.

An Action's `--observe` is a full read too, so it renumbers the same way;
its diff lists every index whose line changed, and an index it does not
list names an Element with the same line as before, so you can keep using
it. An index it lists as gone (`-`) is stale (topic `batch-and-wait`).
