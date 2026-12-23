# Batches and waits

Read when: you want to see an Action's effect in the same call (`--observe`, reads as Batch steps), send a Batch (`then` steps, `batch -` from stdin, `in <window>` and `in new`, failed steps, its budget), drive winuse from a script (`winuse session`) or wait for an effect (every `wait` form).

This is one topic of the winuse skill. `winuse skill batch-and-wait` prints it, and `winuse skill` prints the core, SKILL.md, which holds the safety rules, the Esc stop and recovery.

## Batches

A Batch runs a routine sequence on a Window in one call, in order, and
prints each step as `Action N (<action>): <output>` (more lines indented),
then any `Note:` lines.

```
winuse --headed batch 101 click id:field then type-text hello world then press-key Return
```

Steps take the standalone arguments without the Window. A separate `then`
starts a new step; quote text containing it. `winuse batch -` reads stdin:
the Window and flags on line 1, then one step per line without `then`; `"`
groups words (`\"` inside), and blank and `#` lines are skipped. A
malformed Batch, an unknown Window or a bad value in any step (a key name,
an action, an Element Reference, a `wait` kind or timeout, a missing
upload file) sends nothing and names the step. Batch only sequences you
understand well. A Batch has 60 s; `--timeout <s>` (up to 300) after the
Window widens it (a later one is a `wait` step's).

A step starting `in <window>` acts in that Window, and `in new` in the one
the step before it opened, printed as `(<action> in <id>)`:
`batch 101 click name:Delete then in new press-key Return`. A new Window
has no Window State: name its Elements by `name:`/`id:`, or send keys.

A failed step prints `failed: <message>` and its hint, and the rest run.
The Batch exits 1 naming them: retry only those, reading the Window State
first for one marked `uncertain` (it may have acted). `--stop-on-error`
after the Window stops at the first failure, as Esc and a spent budget do.

Without `--headed` a step with no Headless route is refused with nothing
sent; `--headed` makes every step Headed under one banner, as the example
needs. Page and tab commands are steps too, and so are the reads:
`get-window-state` and `find` take their own flags and no Window, so one
Batch can act, read what opened and act again:
`batch 101 click name:Open then in new get-window-state --interactive`.

## Drive winuse from a script: winuse session

When the next step depends on what the last one printed, write one Python or
Node script that owns a `winuse session` process, instead of one shell call
per step. A session call takes a few milliseconds. The script runs with your
shell's full access: there is no sandbox.

```python
import json, subprocess

winuse = subprocess.Popen(["winuse", "session"], stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, encoding="utf-8")

def call(*args):
    winuse.stdin.write(json.dumps({"id": 1, "args": args}) + "\n")
    winuse.stdin.flush()
    answer = json.loads(winuse.stdout.readline())
    if not answer["ok"]:
        raise SystemExit(json.dumps(answer))
    return answer["out"]

if "name:Save" not in call("get-window-state", "4242"):
    print(call("get-window-state", "4242", "--interactive"))
winuse.stdin.close()
```

- `args` is what follows `winuse` on a command line, one string per
  argument. Every command and flag works, and a flag applies to its own
  request only.
- Write one line, then read one line. The answer has your `id`, the
  command's exit code as `exit`, and the fields `--json` prints: `ok`,
  `command`, `out`, and on a failure `error` with `code` and `message`, a
  `hint` when there is one, and `delivery` and `retry` when winuse knows them
  (every failed Action has both; a usage error or a failed read may have
  neither). A failure does not end the session. A line that is
  not a valid request gets an error answer too.
- A command cannot read stdin in a session: `batch -`, `--stdin` and
  `--file -` are refused. Put the text in `args`.
- Once the user presses the physical Esc, during a request or between two,
  every later request of the session exits 130 with nothing sent. Let the
  script end, then ask the user. Never start a new session to get past it.
- If the helper restarts (it exits after 5 idle minutes), the session refuses
  every later request too, since it may have missed an Esc. Start a new one
  and read the Window again.
- winuse names the caller after the program that ran it, so a script is an
  agent of its own, without the Window States you read outside it. Read the
  Window in the script, or set the same `WINUSE_AGENT` for both.

## See the effect in the same call: --observe

`--observe` after any Action on a Window or Tab, or after `batch <window>`
(before its first step), reads the Window once the Action is done and
prints its Window State under the output, saving the turn a separate
`get-window-state` costs:

```
winuse --observe set-value 101 id:qty 3
ok
Window: "Order", App: shop.exe.
Changed since this agent's last read of window 101 (~ changed, * new, - gone); Element Indexes not listed are unchanged:
		~12 edit (settable, string) Quantity Value: 3 ID: qty (was: edit (settable, string) Quantity Value: 1 ID: qty)
		~19 text Total: 29.97 (was: text Total: 9.99)
		*41 button Remove ID: remove
```

- `--observe` (diff) compares by Element Index with your last read of that
  Window: an index not listed names an Element with the same line as before,
  `~` one whose line changed (the old line in `(was: ...)`), `*` one past
  your last read's end, `-` one no Element has now (an Action on it fails as
  stale, nothing sent). `No change since ...` means no line changed yet.
- It prints the whole State instead, with a `Note:`, when you had no earlier
  read or when an Element inserted or removed in the middle moved indexes
  (the diff would not be shorter). Use its indexes as printed.
- `--observe=full` always prints the whole State. Both replace your Window
  State as `get-window-state` does, and both take its budgets and defaults:
  shared IDs left out and a 28000-character cap, `--interactive`,
  `--depth N`, `--compact`, `--max-chars N` (0: no cap), `--out <file>`,
  and `--full` for Codex's text, every ID, uncut.
  They go before the command or anywhere after it, but not inside type-text's
  text or set-value's value, where they would be text (as `--headed`).
  `set-value 101 id:qty 3 --observe` is refused with nothing sent: write
  `set-value 101 --observe id:qty 3`.
- When the Action opened one new Window (a menu, a dialog, a popup), it is
  read too and printed whole after the diff, under `The Window the Action
  opened, <Window ID>, read whole; its Element Indexes go with window
  <Window ID>:`. Act on it with that Window ID, not the Action's. A dialog
  the Action's Window already shows inside its own read is not read again:
  a `Note:` names its Element there. Several new Windows are a `Note:`
  listing their IDs: read the one you need. A Batch reads only a Window
  still open after its last step.
- A failed Action prints no observation. A Batch observes after its last
  step, failed steps included. A read that fails is a `Note:`; the Action's
  own result stands.
- Read immediately. `--observe` and the first `get-window-state` within
  1.5 s of your Action check for about 300 ms of quiet, up to 1.5 s.
  A Page Action's own check counts. A busy target gets a note, not a retry.
- To read again after something the user did,
  `winuse get-window-state <window> --diff` prints the same diff, under the
  same rules and budgets (not with `--root` or `--skeleton`, which read part
  of the Window). It is a Batch step too: `... then get-window-state --diff`.

## Wait for a change

Start with a full `get-window-state`. For slow work use `wait 101 change`
or `batch 101 click name:Save then wait change --until text Saved`.
It checks immediately against your latest read (`--observe` counts), then
returns the diff after 300 ms without another line change (`--quiet 600`
sets 600 ms). Use the resulting indexes as for `--diff`.

Quiet can be a pause in a reply. Prefer a new completion marker. If you
saw Stop for this reply, try `wait 101 change --until name:Stop gone
--timeout 90`. Use `name:` or `id:`, not a moving index. `--until text`
looks in Element names, descriptions and values, including on Pages.
A timeout says no change, still changing or condition unmet. A changed
timeout still prints its last complete diff. A closed Window fails.

For a condition alone, without replacing your Window State:

```
winuse wait window "Save As"                   # a Window of that App, or whose title holds the text, shows: prints its line
winuse wait window "Save As" --gone            # no such Window is left
winuse wait <window> text <text>               # the text shows in the Window
winuse wait <window> text <text> --gone        # no Element (or no Page text) holds it any more
winuse wait <window> <ref> enabled             # also disabled, gone, value <v>, checked, unchecked, expanded, collapsed
```

Put an Action and the `wait` that checks it in one Batch, one call
instead of two: `batch 101 click name:Save then wait text Saved`.

- A wait lasts 10 seconds by default (`--timeout <seconds>` up to 300);
  one that runs out fails with what it saw last, such as
  `it reads disabled`.
- `<ref>` comes from your latest Window State and resolves once, when the
  wait starts. `gone` also succeeds when its Window closes; any other wait
  whose Window closes fails with `the Window closed`. A wait for something
  the Element cannot show, such as `value` without `Value:`, fails at once.
- On a native Window, `text` matches the Window State as printed, where
  each Element is one line: a line break or a run of blanks in your text
  matches one space, so `wait 101 text $'Opens at 9:30.\nNo flash'` finds
  a two-line paragraph. On a Page, `text` matches the Page's rendered text
  as it is, its line breaks included: wait for one line of it.
  `value <v>` treats LF, CRLF and CR alike, as `set-value` does (Notepad
  stores CR only); otherwise it compares exactly.
- You need no wait for a short one. An Action refused because its Element
  is disabled, a modal dialog blocks its Window, or its `name:`/`id:`
  matches nothing yet waits up to 1.8 s on its own, without holding up
  other Actions, and then runs once more: `Note: waited 0.4 s for element
  14 to enable`. Past that it fails as before, with a hint that says how long
  it waited. Only a refusal that sent nothing waits, never a write that may
  have acted; `--no-wait` fails at once, and Esc stops it. A Batch's steps
  do not wait (the Batch holds its Window for all its steps): put a
  `wait <ref> enabled` step before one that may find its Element disabled.
- With a Browser Connection, `text` waits in the Page, its open shadow
  roots and same-origin frames included (see "Act on a Page" in `winuse
  skill browser` for the other Page waits: `selector`, `url`, `load`,
  `idle`, `js`, `download`), and an element wait takes the frame's
  Elements, not the Page's.
