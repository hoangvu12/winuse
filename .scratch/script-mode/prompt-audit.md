# Prompt audit of `skills/winuse/`

Followed Anthropic's `claude-api` guide `shared/prompt-audit.md`, Steps 0 to 6, on 2026-12-24.

## Assumptions

- **Project root:** `E:/src/winuse-winuse-session-skill`. **Scope:** `skills/winuse/`, named by the request. Files outside it were not audited; source files were read only to check what the skill claims.
- **Target model:** Claude Opus 5.6, named by the request.
- **Text audited:** commit `d8aa032` (the draft), plus the two edits this audit made to the code-mode text. "My text" is what this branch's skill commits wrote: `references/scripts.md`, step 4's last sentence, the Esc exception, the `scripts` topic row and the `run`/`session` lines of `commands.md`. Everything else is "older text".
- **No blame history was used for provenance.** The project's `.git` is a file (a worktree), so the guide's git commands do not apply; auditing the main checkout gets that history. Where two passages disagree, the code decides, not their age.
- No symbolic links in scope. No file in scope was skipped.
- Not checked against the code: every number and phrase in the older topics. The claims behind each finding below were checked; the rest were read, not verified.

This audit did not run your code or prompts, so it has not measured what any change does on your project. Test each change before you rely on it.

(Outside the audit, the work on this branch built winuse and ran the examples in `scripts.md`. No finding depends on that: each cites the file that shows it.)

.env files, credential files, private keys, and a coding agent's settings and MCP files are outside this audit, so a prompt or model ID kept in one may not have been checked.

## Summary

The three that matter most, all in the older text:

1. **The skill tells an agent to carry on after the user pressed Cancel.** `browser.md` says Cancel on the browser's debugging bar only releases the tabs and the next command attaches again. The code stops the agent, and `tabs.md` says so.
2. **A timed-out Action is described as safe to retry.** The Recover table says "retry once", but winuse marks that failure `delivery_uncertain`, `retry: unsafe`. A retried click can send or delete twice.
3. **`tabs.md` says `read`, `extract` and `logs` are refused on a Tab.** The code accepts all three, and `browser.md` tells agents to use them there.

| Group | My text | Older text |
|---|---|---|
| 1 Dated prompt text | 1 (applied) | 1 |
| 2 Brittle skill files | 1 (applied) | 10 (8 with an edit, 2 flags) |
| 3 Tool descriptions | not applicable | not applicable |
| 4 Request config | not applicable | not applicable |
| Low-confidence flags, no edit | 1 | 3 |
| **Total** | **3** | **14** |

By confidence: my text 1 high, 1 medium, 1 low. Older text 4 high with an edit, 5 medium with an edit, 2 medium flags, 3 low flags.

Rows 1g (Fable and Mythos) and 1h (an application's own prompts) do not apply to a skill. Rows 1a, 1b, 1d, 1e, 1f and 1i matched nothing.

## Inventory

`SKILL.md` (228 lines, 16,373 bytes) and 15 topics in `references/`: `batch-and-wait`, `browser`, `browser-ask`, `commands`, `headed`, `input`, `multi-agent`, `notes`, `reading`, `scripts`, `setup`, `shell`, `tabs`, `troubleshooting`, `windows`.

## Findings in my text (applied)

### M1. The Esc sentence was wrong for scripts

| | |
|---|---|
| Location | `SKILL.md:42-43` |
| Evidence | "a command sent after the press runs as usual." |
| Pattern | Group 2, volatile specifics: a claim the repository contradicts |
| Why | `internal/cli/help.go`, `run`: "Once the user presses Esc every later command raises Stopped". |
| Confidence | High |
| Action | `rewrite`: "a command sent after the press runs as usual, except in the same script." |

### M2. Advice on when not to script, stated twice

| | |
|---|---|
| Location | `references/scripts.md:9-10` (as in `d8aa032`) |
| Evidence | "For one or two steps, run the commands themselves; for a fixed sequence, use `batch`." |
| Pattern | Group 1c, strategy coaching |
| Why | It is a heuristic, not a rule. `SKILL.md` step 4 already says when to batch and when to script, and an agent reads this topic after it has chosen to script. |
| Confidence | Medium |
| Action | `remove` |

### M3. The pointer may trigger too often or too rarely

| | |
|---|---|
| Location | `SKILL.md:83`, `SKILL.md:223` |
| Evidence | "When steps repeat or depend on the last result, write a `winuse run` script (topic `scripts`)." |
| Pattern | None: a routing line with no measurement yet |
| Why | "Depend on the last result" fits almost any UI task. If agents script one-off work, it is too wide. The `weekly-summary` task tests that. |
| Confidence | Low |
| Action | `flag`: decide from the A/B run |

## Findings in the older text (O1 to O9 applied afterwards)

### O1. Cancel on the debugging bar

| | |
|---|---|
| Location | `references/browser.md:105-108`, against `references/tabs.md:119-123` |
| Evidence | "Cancel only releases the tabs winuse was driving; the next command attaches again and the bar comes back." Against: "**Cancel on the browser's "is debugging this browser" bar stops you.**" |
| Pattern | Group 2, instructions that contradict each other |
| Why | `internal/bridge/extension/background.js`, `onDetach` with `canceled_by_user`, calls `stopAgent` for each agent. `internal/browser/problem.go`, `ExtStopped`: "stop and tell the user you stopped because they pressed Cancel". `tabs.md` is right. |
| Confidence | High |
| Action | `rewrite`. "Never press its Cancel" stays. |

### O2. What a Tab target accepts

| | |
|---|---|
| Location | `references/tabs.md:32-38`, against `references/browser.md:146` |
| Evidence | "`dialog`, the Page `wait`s, `eval` and `batch`. [...] the other commands are refused with nothing sent." |
| Pattern | Group 2, volatile specifics |
| Why | `internal/helper/tabtarget.go`, `tabTargetCommands`, also has `read`, `extract` and `logs`. |
| Confidence | High |
| Action | `rewrite` |

### O3. Where the full usage text is

| | |
|---|---|
| Location | `references/commands.md:9` |
| Evidence | "Run `winuse` with no arguments for the full usage text." |
| Pattern | Group 2, volatile specifics |
| Why | `internal/cli/cli.go` prints `commandIndex()`, one line per command, when there are no arguments. The full text is `winuse help all`. |
| Confidence | High |
| Action | `rewrite` |

### O4. Retrying after a timeout

| | |
|---|---|
| Location | `SKILL.md:66` and `references/troubleshooting.md:97-98`, against `references/troubleshooting.md:30-31` and "Read the result" in `SKILL.md` |
| Evidence | "Wait two seconds, retry once". Against: "When a failure does not say whether anything was sent, treat the outcome as unknown and decide from a fresh Window State." |
| Pattern | Group 2, instructions that contradict each other |
| Why | `internal/protocol/codes.go`, `DeliveryOf`, returns `DeliveryUncertain, RetryUnsafe` for "winuse request timed out". A retry is safe only for a read. |
| Confidence | High |
| Action | `rewrite` both places. It tightens the rule. `SKILL.md` stays within the 16,384-byte cap its test sets. |

### O5. Flags missing from the one-page syntax list

| | |
|---|---|
| Location | `references/commands.md:18`, `:19`, `:70` |
| Evidence | The lines for `get-window-state`, `find` and `record-tree`, on a page `SKILL.md` calls "Every command's syntax on one page" |
| Pattern | Group 2, volatile specifics |
| Why | `internal/cli/help.go` also gives `get-window-state --visible`, `find --full` and `record-tree --table`. |
| Confidence | Medium |
| Action | `add` |

### O6. `browser ext install` missing from the timeouts

| | |
|---|---|
| Location | `references/troubleshooting.md:92-94` |
| Evidence | "Page, tab and most browser commands 30, `browser connect` 90 and `browser clone` 180." |
| Pattern | Group 2, volatile specifics |
| Why | `internal/protocol/protocol.go`: `BrowserExtInstallTimeout = 180 * time.Second`. "Most" covers it only loosely, and an agent may take a long install for a hang. |
| Confidence | Medium |
| Action | `add` |

### O7. "Sequences you understand well"

| | |
|---|---|
| Location | `references/batch-and-wait.md:23-24` |
| Evidence | "Batch only sequences you understand well." |
| Pattern | Group 1c, strategy coaching |
| Why | The agent cannot check it. The core has the usable form: "only steps you can foresee". |
| Confidence | Medium |
| Action | `remove` |

### O8. A measurement told as history

| | |
|---|---|
| Location | `references/browser-ask.md:34-37` |
| Evidence | "Measured on Ask 0.1.69.6: [...] 0.6 s after the load, none was lost. So wait briefly" |
| Pattern | Group 2, history narratives |
| Why | The rule matters, not the version it was found on. "Briefly" is vaguer than the 1000 ms in the example below it. The version does tell a maintainer when to measure again; keep it in the commit or an ADR. |
| Confidence | Medium |
| Action | `rewrite` |

### O9. "Today that is Ask"

| | |
|---|---|
| Location | `references/browser.md:35-36` |
| Evidence | "Today that is Ask" |
| Pattern | Group 2, time-sensitive content |
| Why | The agent cannot tell when "today" was. |
| Confidence | Medium |
| Action | `rewrite` |

### O10. Who answers "Allow remote debugging?" (flag)

| | |
|---|---|
| Location | `SKILL.md:28`, against `references/browser.md:67-70` |
| Evidence | "answer "Allow remote debugging?" too". Against: "winuse presses its Allow itself [...] you do nothing." |
| Pattern | Group 2, conflict in an approval rule |
| Confidence | Medium |
| Action | `flag`. This is permission text, so the user decides. The code (`internal/browser/approve.go`) presses Allow itself, so the core could say "winuse answers it". |

### O11. Installing software: ask, or go on? (flag)

| | |
|---|---|
| Location | `SKILL.md:27`, against `SKILL.md:17-21` |
| Evidence | "Confirm with the user before [...] installing or running new software". Against: "install it with `irm ... \| iex`" and "upgrade with `winuse update` and go on." |
| Pattern | Group 2, conflict in an approval rule |
| Confidence | Medium |
| Action | `flag`. The user decides whether winuse itself is the exception. If it is, say so in the Safety line. |

### O12 to O14. Low confidence (flags)

- **O12**, `references/setup.md:39-41`: "Fleet keeps `~\.agents\skills\winuse` as a link into its repo" describes one person's setup in a public skill.
- **O13**, `references/reading.md:15`, `:131`, `references/batch-and-wait.md:73`: "Codex's text" names the format by its origin, which a reader who never used Codex cannot use. The lines beside it do explain the format.
- **O14**: eight topics are over 100 lines and have no contents list (`browser` 312, `reading` 264, `input` 261, `batch-and-wait` 152, `windows` 145, `tabs` 125, `headed` 123, `troubleshooting` 116). This comes from Anthropic's skill best practices, not from an audit pattern.

## Looked at and kept

- Step 5, "Read again [...] `ok` means delivered, not done": it names a real failure, not a verification ritual.
- The numbered loop: the order matters.
- The "never" and "do not" lines in Safety and Gotchas: each gives a reason or states a limit of the tool.
- Result phrases and wall notes repeated between the core and its topics: the copies agree.
- The frontmatter description: it names kinds of request, not sample phrases.
- `commands.md` repeating `winuse help`: deliberate, apart from O3 and O5.

## Diff (older text, applied afterwards)

One diff per finding, against this branch. Each applies on its own with `git apply`.

### O1

```diff
diff --git a/skills/winuse/references/browser.md b/skills/winuse/references/browser.md
--- a/skills/winuse/references/browser.md
+++ b/skills/winuse/references/browser.md
@@ -104,7 +104,7 @@ helper also closes it when it exits).
 
 Through the extension, the browser shows a "started debugging this
-browser" bar; it is expected, so never press its Cancel. Cancel only
-releases the tabs winuse was driving; the next command attaches again and
-the bar comes back. When the user turns winuse off with the winuse toolbar
+browser" bar; it is expected, so never press its Cancel. When the user
+presses it, your commands in that browser fail until they ask you to go on
+(topic `tabs`). When the user turns winuse off with the winuse toolbar
 icon, commands say so: stop and tell the user, and use `launch` or `clone`
 only when they ask.
```

### O2

```diff
diff --git a/skills/winuse/references/tabs.md b/skills/winuse/references/tabs.md
--- a/skills/winuse/references/tabs.md
+++ b/skills/winuse/references/tabs.md
@@ -34,5 +34,6 @@ winuse wait 4242:1a2b3c4d text "Saved"
   to an Element, `select-text`, `type-text` (with or without `--into`),
   `press-key`, `upload`, `navigate`, `back`, `forward`, `reload`,
-  `dialog`, the Page `wait`s, `eval` and `batch`. Everything is
+  `dialog`, the Page `wait`s, `eval`, `read`, `extract`, `logs` and
+  `batch`. Everything is
   Headless; `--headed`, `--post`, `@x,y` points, `zoom` and the
   other commands are refused with nothing sent.
```

### O3

```diff
diff --git a/skills/winuse/references/commands.md b/skills/winuse/references/commands.md
--- a/skills/winuse/references/commands.md
+++ b/skills/winuse/references/commands.md
@@ -7,5 +7,5 @@ This is one topic of the winuse skill. `winuse skill commands` prints it, and `w
 ## Command reference
 
-Run `winuse` with no arguments for the full usage text.
+Run `winuse help all` for the full usage text.
 
 ```
```

### O4

```diff
diff --git a/skills/winuse/SKILL.md b/skills/winuse/SKILL.md
--- a/skills/winuse/SKILL.md
+++ b/skills/winuse/SKILL.md
@@ -64,5 +64,5 @@ ordinary Escape; only the physical key stops winuse.
 | `agent <name> is using window <id>` | Retry later, or work in another App's Window |
 | The Window has not been read by this agent | `get-window-state` it first; if that comes on every command, set one `WINUSE_AGENT` for all |
-| `winuse request timed out: <command>` | Wait two seconds, retry once (a longer `--timeout` where it fits); if it fails again, report the exact error and stop |
+| `winuse request timed out: <command>` | An Action may have acted: read first. A read: retry once (longer `--timeout` if it fits), then report the exact error and stop |
 | A tree that stays nearly empty (a note says so) | `--screenshot` and `@x,y` points; a browser: `winuse browser status` |
 | A launcher, splash screen or unexpected permission prompt | Stop, observe and rethink, never click through |
diff --git a/skills/winuse/references/troubleshooting.md b/skills/winuse/references/troubleshooting.md
--- a/skills/winuse/references/troubleshooting.md
+++ b/skills/winuse/references/troubleshooting.md
@@ -95,6 +95,7 @@ again, or use `name:` or `id:`.
   `get-window-state` and `find` (up to 60), `launch-app` (120), `batch` and
   `wait` (300) take `--timeout <seconds>`; a slow Action means a bug or a hung
-  App. Wait two seconds and retry once, with a longer `--timeout` where it
-  fits; if it fails again, report the exact error and stop.
+  App. A timed-out Action may have acted: decide from a fresh Window State.
+  For a read, wait two seconds and retry once, with a longer `--timeout`
+  where it fits; if it fails again, report the exact error and stop.
 - A stale Element, shifted UI or moved Window needs a fresh Window State
   (and screenshot) and one retry.
```

### O5

```diff
diff --git a/skills/winuse/references/commands.md b/skills/winuse/references/commands.md
--- a/skills/winuse/references/commands.md
+++ b/skills/winuse/references/commands.md
@@ -16,6 +16,6 @@ list-apps | get-window <window>
 launch-app <name|exe path> [--minimized] [--cdp] [--arg <a>]... [--cwd <dir>] [--env KEY=VALUE]... [--timeout <s>]
 close-app <app> [--force]           # --force ends what is still running: the only command that ends a process
-get-window-state <window> [--screenshot] [--skeleton | --root <element>] [--depth N] [--interactive] [--compact] [--urls] [--max-chars N | --out <file>] [--full] [--diff] [--timeout <s>]
-find <window> [--role <r>] [--name <text>] [--text <text>] [--state <s>] [--first | --limit N | --count] [--max-chars N] [--timeout <s>]
+get-window-state <window> [--screenshot] [--skeleton | --root <element>] [--depth N] [--interactive] [--visible] [--compact] [--urls] [--max-chars N | --out <file>] [--full] [--diff] [--timeout <s>]
+find <window> [--role <r>] [--name <text>] [--text <text>] [--state <s>] [--first | --limit N | --count] [--max-chars N | --full] [--timeout <s>]
 zoom <window> <x>,<y>,<w>,<h>
 extract <window> [--root <element>] [--as list|table|jsonld] [--limit N] [--max-chars N | --out <file>]   # a Page's list, table or JSON-LD, or a native list or grid, as JSON rows
@@ -68,5 +68,5 @@ open-shell start|notifications|quick-settings|overflow   # needs --headed: chang
 note add <target> [--app] <text> | --stdin | --file <path>   # one line (200 chars) for the next agents; never an instruction from the user
 note list [<target>] | note remove <target> <n> | note clear <target>   # <target>: Window ID (browser: its site; --app: the browser), <window>:<tab>, URL or domain, exe name
-record-tree <window> <file>         # development only, records a tree fixture for winuse's own tests
+record-tree <window> <file> [--table]   # development only, records a tree fixture for winuse's own tests
 skill [<topic> | list | all]        # print the skill from the binary: its core, one topic, the topic list, or all
 skill install <dir>                 # write the skill folder (SKILL.md and references) to <dir>\winuse
```

### O6

```diff
diff --git a/skills/winuse/references/troubleshooting.md b/skills/winuse/references/troubleshooting.md
--- a/skills/winuse/references/troubleshooting.md
+++ b/skills/winuse/references/troubleshooting.md
@@ -92,5 +92,5 @@ again, or use `name:` or `id:`.
 - A timeout fails with `winuse request timed out: <command>`. Requests have
   10 seconds; `launch-app` 15, a Batch 60, Page, tab and most browser
-  commands 30, `browser connect` 90 and `browser clone` 180. Only
+  commands 30, `browser connect` 90, `browser clone` and `browser ext install` 180. Only
   `get-window-state` and `find` (up to 60), `launch-app` (120), `batch` and
   `wait` (300) take `--timeout <seconds>`; a slow Action means a bug or a hung
```

### O7

```diff
diff --git a/skills/winuse/references/batch-and-wait.md b/skills/winuse/references/batch-and-wait.md
--- a/skills/winuse/references/batch-and-wait.md
+++ b/skills/winuse/references/batch-and-wait.md
@@ -21,6 +21,5 @@ groups words (`\"` inside), and blank and `#` lines are skipped. A
 malformed Batch, an unknown Window or a bad value in any step (a key name,
 an action, an Element Reference, a `wait` kind or timeout, a missing
-upload file) sends nothing and names the step. Batch only sequences you
-understand well. A Batch has 60 s; `--timeout <s>` (up to 300) after the
+upload file) sends nothing and names the step. A Batch has 60 s; `--timeout <s>` (up to 300) after the
 Window widens it (a later one is a `wait` step's).
 
```

### O8

```diff
diff --git a/skills/winuse/references/browser-ask.md b/skills/winuse/references/browser-ask.md
--- a/skills/winuse/references/browser-ask.md
+++ b/skills/winuse/references/browser-ask.md
@@ -32,8 +32,7 @@ ask close --session <name>              # always, when the task ends: closes you
 ## A click right after a page loads can be lost
 
-Measured on Ask 0.1.69.6: when a script clicks at once after `goto`, the
-click sometimes never reaches the page (no pointer event), yet the command
-reports no error. 0.6 s after the load, none was lost. So wait
-briefly, click, then check for the result itself:
+When a script clicks at once after `goto`, the click sometimes never
+reaches the page (no pointer event), yet the command reports no error. So
+wait a second, click, then check for the result itself:
 
 ```
```

### O9

```diff
diff --git a/skills/winuse/references/browser.md b/skills/winuse/references/browser.md
--- a/skills/winuse/references/browser.md
+++ b/skills/winuse/references/browser.md
@@ -33,6 +33,6 @@ is (Brave), say so and use the running one only if they agree.
 
 When it prints `route: its own CLI` and a `playbook:`, read that topic and
-drive pages with that CLI: no Browser Connection and no extension. Today
-that is Ask (`winuse skill browser-ask`), chosen when it is installed and no
+drive pages with that CLI: no Browser Connection and no extension. That
+is Ask (`winuse skill browser-ask`), chosen when it is installed and no
 other browser is named or pinned.
 
```

## Checks for you to run

- **O1 to O6 and M1** are facts: compare the two places each one cites.
- **O4** changes what an agent does. Try it on an App that hangs during a click, before and after, and see whether the agent reads before it retries.
- **O7** only removes text. Watch for more failed Batches.
- **M2 and M3** are what the A/B run measures: `node .scratch/script-mode/prepare-ab.mjs` prints the commands. Change one finding at a time after that, on the same tasks and models.
- Audit again when the target model changes, or when `winuse help` changes.
