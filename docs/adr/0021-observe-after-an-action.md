# ADR 0021: Observe after an Action, diffed by Element Index

## Status

Accepted (speed ticket 10, `.scratch/speed/issues/10-observe-after-action.md`,
2026-11-05), from research recommendation 1 in
`.scratch/research-speed/report.md`. It amends how ADR 0004's Element
Indexes are read after an Action, not what a Window State is. The live
check is still to run. Amended by learn-from 01 (2026-11-15): the Window
the Action opened is read too (see the amendment at the end).

## Context

Time in a computer-use loop goes to model turns, not to observing or
acting (the research: LLM calls are 75–94% of OSWorld task time). winuse
Actions print `ok`, so an agent that checks its step spends a second turn
on `get-window-state`, and a Batch could not read at all. Prior art acts
and observes in one call: cua's `run_steps` (an end-of-batch read that
diffs `since` the latest snapshot and falls back to the full read past 60%
changed), UFO²'s multi-action (up to 51.5% fewer LLM steps), Terminator's
`include_tree_after_action`, chrome-devtools-mcp's `includeSnapshot`,
Anthropic's computer toolset (several actions per turn), agent-browser's
`diff snapshot` and browser-use's `*` marks for new elements. Playwright
shipped incremental snapshots by default and removed them (#39777), so a
diff must be opt-in with a full fallback.

The hard part is Element Indexes. They are positions in a depth-first read
(ADR 0004): any new read renumbers from 0, and an Element inserted in the
middle moves every index after it. A diff that printed only the changed
Elements in new numbering would leave the agent holding old indexes that
silently name other Elements now. agent-browser and chrome-devtools-mcp
avoid that with durable refs keyed on a node identity; winuse's store and
its Page splice assume positional, depth-first indexes, and the full read
reads no RuntimeIds (ADR 0004 addendum: a round trip each).

## Decision

1. **`--observe[=diff|full]` on every Action aimed at one Window or Tab and
   on `batch`** (`protocol.ObservableCommands`). The request carries it
   (`protocol.Request.Observe`), and its budget grows by `ObserveTimeout`
   (10 s, a plain read's); the Action itself keeps its own budget. Default
   output stays `ok`, so Codex parity holds. **Extended to the plain read**
   (reliability-council 10, 2026-11-07): `get-window-state <window> --diff`,
   on a Window or Tab target and as a Batch step, prints the diff of
   Decisions 3–6 with no Action before it (after a `wait`, the user's input
   or a poll), under the same budgets; not with `--root` or `--skeleton`,
   which read part of the Window.
2. **The observation is a full `get-window-state` of the Action's Window**
   (or Tab target), read after the Action and its opened-Window settle,
   once the Action released its lanes (a read takes none). Like any full
   read it replaces the Agent's Window State and renumbers from 0. A Batch
   observes its own Window once, after its last step. A failed Action
   prints no observation; a Batch that ran past failed steps does, since
   the agent must read before repeating an uncertain step anyway. A read
   that fails is a `Note:` after the Action's output, which stands.
3. **The diff baseline is the Agent's latest Window State of that Window**,
   exactly as the helper stores it when the read starts: per Agent (ADR
   0014) and per Window, or per Agent per Tab for a Tab target (ADR 0017),
   including the Elements `find`, `--root` and a live `name:`/`id:`
   resolution added after the full read. That is every index the Agent
   could still use. Whatever made it (`get-window-state`, `--skeleton`, a
   Page `find`, an earlier `--observe`) does not matter.
4. **The diff compares by Element Index, never by a guessed identity**
   (`wstate.Diff`): an index both reads have is `~` changed when its printed
   line or depth differs (the old line follows in `(was: ...)`), an index
   only the new read has is `*` new, and one only the baseline has is `-`
   gone. So the rule the agent relies on holds by construction: **an index
   the diff does not list names an Element whose line is exactly what the
   agent saw before.** A gone index is past the new read's end: an Action on
   it is refused as stale, nothing sent, and its number is reused only by a
   later read that prints it.
5. **The whole Window State prints instead, with a one-line note,** when
   there is no baseline or when the diff is longer than 60% of the whole
   (cua's and dev-browser's threshold). An insertion or removal in the
   middle shows as every later index changed, so it lands here: the agent
   gets the new numbering whole, as from `get-window-state`.
6. **The output budgets and their defaults shape the observation** as they
   shape a full read (`--interactive`, `--depth N`, `--compact`,
   `--max-chars N`, `--out <file>`, `--full`; ADR 0004's speed 13 addendum:
   shared IDs left out and a 28000-character cap unless `--full`, which
   prints Codex's text): a diff prints only the changes the view prints,
   leaves out the shared IDs on both sides of a `(was: ...)`, and says how
   many changes it left out; the 60% test compares against the whole State
   under the same view, uncapped. On an Action they go anywhere outside literal text, as
   `--headed` does; on a Batch before its first step, so a step keeps its
   own.
7. **`get-window-state` and `find` are Batch steps**, with their own flags
   and the Batch's Window (`in <window>` and `in new` too), so a Batch can
   act, read what opened and act on it. A read step takes no lane, except
   the desktop lane a `--screenshot` takes, which the Batch takes up front;
   the screenshot path no longer waits for a lane its own Batch holds.

## Considered

- **Durable indexes** (survivors keep their number, new Elements get fresh
  ones, as agent-browser does): the store, the Page splice
  (`page.Origin.DocIndex`, `holdsPage`'s `index+1`, `storedSubtree`) and
  every view assume a positional, depth-first list, and the read has no
  cheap identity. It would make a middle insertion a small diff. It stays
  the next step if agents are seen re-reading after fallbacks (rec 6).
- **Matching by content (LCS) and printing index moves**: shorter diffs,
  but the agent would have to apply "41–240 are now 42–241" to the indexes
  it holds, and one that does not acts on the wrong Element.
- **Diff by default**: Playwright's experience; no.

## Consequences

- Token cost, measured on 16 Window States (the two recorded fixtures and
  14 distinct real ones from local transcripts, 5 to 341 Elements) with
  simulated Action effects, tiktoken o200k as the proxy, both sides under
  the read's defaults: a local effect (a field's value, a check box, a
  status line, Elements appearing at the end) prints **13.9% of the whole
  State** (4,130 against 29,776 tokens): 46.9% under 30 Elements, 12.5% at
  30–149, 3.6% at 150 or more. No change prints 8.5%. A node expanding in
  the middle falls back to the whole State and costs 3.7% more than
  `full` (the note). Numbers in the ticket.
- The turn saved is the larger win: one model turn per checked step, which
  `--observe=full` gives too.
- The observation reads right after the Action. A Page or App that reacts
  late can show no change yet; the skill says to `wait` then.
- Real transcripts held almost no whole read–act–read pairs: agents piped
  big reads through `Select-String` to save tokens, which the diff and the
  budgets now do inside winuse.

## Amendment: --observe reads the Window the Action opened too (learn-from 01, 2026-11-15)

Ticket `.scratch/learn-from/issues/01-observe-opened-window.md`, from
`.scratch/learn-from/agent-desktop.md` §2.1. Decision 2 read only the
Action's Window, so after `click name:File` the agent got the diff of the
main Window and `Note: a new Window opened: 5678 ...`, then spent a turn on
`get-window-state 5678`. Menus and dialogs are among the most common
effects of an Action. agent-desktop lists the surfaces an Action opened
but does not inline them. Decision 2 now reads:

- **The Window the Action opened is read too**, when the opened-Window
  settle (ADR 0019) found exactly one new Window, a dialog, a menu or a
  popup of the target's App (or a shell surface for a shell target), or a
  Headless ContextMenu opened its menu. It is read after the Action's own
  Window, as `get-window-state <Window ID>` reads it: a full read that
  replaces the Agent's Window State of that Window.
- **It prints whole, never as a diff**, under the line `The Window the
  Action opened, <Window ID>, read whole; its Element Indexes go with window
  <Window ID>:`, in both modes. A new Window has no earlier read worth
  diffing against; a menu's Window ID can be reused, so a stored State of
  it may be of another menu.
- **A Window the read above already holds is not read again.** UI
  Automation lists a dialog its owner owns inside the owner's tree (a
  classic dialog, a WinForms form; the live e2e run showed the fixture's
  Classic Dialog as Element 1 of the main Window's read). When the opened
  Window has an owner and the Action's Window's observation holds a
  `window` Element named as its title, a note names that Element instead
  (`Note: the Window the Action opened, 777 "Save As", is Element 1 of the
  read above, so it is not read again; ...`): the same lines twice would
  only cost tokens. A Tab target's observation and an observation written
  with `--out` are never matched.
- **Several new Windows: none is read.** A note lists their Window IDs
  (`Note: --observe read none of the 2 Windows the Action opened (777,
  778); read the one you need with winuse get-window-state <Window ID>`):
  which one the agent wants is not winuse's guess, and reading every one
  could cost more than the turn it saves.
- **A Batch** follows what its settle around all its steps found: a
  Window open at the end that was not open before the Batch. A Window the
  Batch opened and closed again (an `in new` dialog it filled and
  confirmed) is not read.
- **A Tab target** keeps its observation of the Tab. A native Window its
  browser opened (a Chromium menu popup) is read like any opened Window. A
  new Tab and a JavaScript dialog are notes, as before, never read.
- **Budget and caps.** The two reads share the observation's
  `ObserveTimeout` (10 s), the Action's Window first; the request budget is
  unchanged. Each read takes the observation's view on its own (the
  28000-character cap, `--interactive`, `--depth`, `--compact`, `--full`),
  as two `get-window-state` steps of a Batch would. With `--out <file>`
  the opened Window's State goes to the file's name with `-<Window ID>`
  before its extension (`observed-5678.txt`).
- **Failures are notes.** A read that fails prints `Note: --observe could
  not read <Window ID> after the Action, ...`, and so does a Window that
  closed between the settle and the read. The Action's output and its own
  observation stand. A failed Action and an Esc stop read nothing, as
  before.

Considered: reading the topmost of several new Windows (cheap, but a
dialog and a tooltip-like popup of the same App can open together and the
agent would act on the wrong one); a shared character cap across both
reads (a whole main Window would leave the menu nothing); growing the
request budget by a second `ObserveTimeout` (the client's budget would
grow for every observed Action, for a read that rarely happens and is
usually fast).

## Amendment: --observe settles a Page before it reads (bladebro-ideas 07, 2026-11-24)

Ticket `.scratch/bladebro-ideas/issues/07-page-settle-and-waits.md`. The
observation read right after the Action, so a Page that reacted late (a
client-side route change, a fetch followed by a render) showed `No change`
and cost the agent a `wait` and another read. Real sessions spent 43% of
their calls on fixed `sleep`s and `wait`s (ticket 14).

- **The rule.** On a browser Window or a Tab target, the read first waits
  for the Page to settle (`page.Settle`): no DOM mutation for 110 ms, and
  no request finishing for 280 ms, counted from the settle's start
  (bladebro's two windows, `bb/src/page/perception/wait.rs:89-179`). A
  document still loading, or a navigation that took the probe's world
  away, counts as busy. Every other Window reads as before.
- **The bound.** 1 s (`page.SettleBound`), inside the observation's
  `ObserveTimeout`. Past it the read goes ahead and prints `Note: the Page
  had not settled after 1s (<why>), so this read may miss what it does
  next`, where why is `its DOM kept changing`, `it kept loading
  resources`, `its document was still loading` or `it was navigating`. A
  quiet Page costs one 280 ms window. The bound is fixed: ticket 16 dropped
  learned per-site timing.
- **No Network domain.** Ticket 11 measured `Network.enable` as a
  detectable cost in the user's Tabs, so requests are counted in the Page:
  a PerformanceObserver on resource entries, with a MutationObserver for
  the DOM, both in an isolated world of the main frame (the Page's script
  never sees them) and disconnected when the settle ends. Resource entries
  appear only once a request finishes, so the rule is "no request finished
  for 280 ms", not an in-flight count: a request the Action started gets
  280 ms to finish, and a slower one is not waited for. A websocket or a
  long poll that stays open makes no entry and never holds the settle.
- **A settle that cannot run is skipped**: no Browser Connection, a browser
  page, a dialog, a session gone. The read then says what it finds, as
  before.
- **`wait <window> idle`** runs the same settle explicitly, bounded by the
  wait's timeout (10 s by default), and fails naming what kept changing.
- **One rule, one wait.** A Page click, key or wheel's effect watch
  (bladebro-ideas 06 and 03) waits by the same rule on its own observers
  before it says what changed, so a click that fetches and renders late is
  not "no change seen". Under `--observe` of that single Action the read
  takes the watch's result instead of a second settle (a Batch settles
  itself, as a later step may act after a watch). A watch that saw the Page
  navigate has no result for the new document, which the read settles.

Considered: `Network.enable` for an exact in-flight count (detectable, and
ticket 11's measured cost); wrapping `fetch` and `XMLHttpRequest` in the
main world (the Page's script sees it, and it changes the Page); a settle
on every Window (UI Automation has no cheap equivalent, and a desktop App
mostly reacts within the read's own settle, ADR 0019).

## Amendment: quiet on the first read, change for slow work (2026-12-15)

Of 1,912 pauses, 52% followed Actions and 22% came in polling loops.
Only 1% of commands used `--observe`. A faster early answer can cost a
whole turn: in [cua-speedrun](https://arxiv.org/html/2609.40284v1), tool
time fell from 12.7 to 0.3 s per task but task time rose from 89.5 to 99 s;
one early frame missed a dialog. This motivates waiting before reading,
not claiming the task is done or assuming a timing note prevents sleeps.

- **Wait on the read.** Keep ADR 0019's fast Action (about 74 ms instead
  of 302 ms for its opened-Window check on an idle App). Even if most
  Actions have a read, a chain of writes should not pay 300 ms per step or
  hold a Lane longer. Remember the last successful Action for 1.5 s by
  Agent and Window ID or Browser Connection and Tab ID. The first
  `get-window-state` or `--observe` consumes it. Batch steps record their
  own targets; a later Action supersedes an earlier effect watch. No
  background observer, no extra walk, no wait on unrelated reads.
- **Desktop:** reuse ADR 0019's out-of-context process WinEvent hook.
  Record show, hide, reorder, state, name and value changes except the
  caret. Sample every 50 ms; a UI thread not waiting for messages or a
  pending Window resets quiet too. Ignore unrelated worker activity:
  the whole process need not stop. Wait for 300 ms, at most 1.5 s. A full
  walk takes 170–490 ms; it cannot be a 50 ms probe. No UIA subscription.
  Other Windows in the process can delay the read; providers that emit
  no WinEvents and other processes can change unseen.
- **Page:** both DOM and resource-completion gaps are now 280 ms; the
  automatic bound is 1.5 s. Reuse an effect watch's result, even a cap,
  for the same client and session. A watch lost to navigation supplies no
  result. Neither signal sees future timers or proves all requests ended.
  If a watch cannot run the read still proceeds.
- **Output:** keep `ok` and add a timing note. App thread idle is not
  Window quiet. Without a measurement, time the Action and say the next
  read checks. Preserve `eval`'s machine-readable value. `--json` carries
  `settle.target`, `status` and `after_ms`. A cap gives a note, never a
  reason to repeat a delivered Action.
- **`wait <window> change`** needs a complete earlier read. Compare at
  once, then at most 250 ms apart plus read time, under one timeout. Use
  the same Element lines as `--diff`, not focus or notes. Ignore appended
  indexes for detecting change but include them in the returned diff.
  Require a still-different read repeated after `--quiet <ms>` (300 by
  default). Partial reads and loss of a previously merged Page cannot
  establish quiet. `--until text <text>` uses the Window State's text;
  `--until name:<name> gone` or `id:<id> gone` checks absence each time,
  not a numeric position that may now hold another Element. Use a marker
  for the new work: a pause or an already absent button proves nothing.
- **Publish only the sample printed.** Polls keep private live Elements
  and Page origins. Publish against the original baseline, refusing a
  concurrent replacement. A changed timeout returns its last complete
  diff with failure (still changing or condition unmet). No change,
  closure and Esc leave indexes alone. An observation already advanced
  the baseline: a later `wait change` waits for another change.
