# Codex model-facing guidance → winuse skill

Lessons drawn from Codex's computer-use prompts, restated in our words and
mapped to winuse commands. No Codex text is copied. Safety, approval,
confirmation and blocklist material was skipped on purpose; the Esc stop
stays as winuse already documents it.

Sources (under `codex-cu\x\app\resources\`):
P = `plugins\openai-bundled\plugins\computer-use\` (`skills\computer-use\SKILL.md`, `docs\guidance.md`, `docs\api.md`; `docs\confirmations.md` read, skipped: approvals);
R = `cua_node\bin\node_modules\@oai\cua-repl\instructions\` (`windows\description.md`, `windows\computer.md`, `windows\output.md`, `task-completion.md`, `reset.md`, `title.md`);
T = `cua_node\bin\node_modules\@oai\cua\docs\tinysky-alt-core-{cua,node}-repl-windows{,_desktop}.md`.

| Lesson | Codex source | winuse SKILL.md section |
|---|---|---|
| Take an inventory first, then bind to exactly one returned Window; never guess IDs | P `docs\guidance.md` (Initialize target selection), R `windows\description.md`, T "Native apps" | The loop, steps 1-2 |
| Several Windows: choose by title, not the first one | P `docs\guidance.md`, T "Native apps" | The loop, step 2 |
| No Window: launch by the inventory's ID, then list again | P `docs\guidance.md`, T "Native apps", P `docs\api.md` (launch_app) | The loop, step 1; topic `windows` |
| Read state before every state-derived Action | P `docs\guidance.md` (Act and refresh) | The loop, step 3 |
| One Action, then read again at once; indexes and points belong to the read that printed them | P `docs\guidance.md`, T "Workflow" | The loop, steps 4-5; Recover (changed element) |
| Prefer element indexes over coordinates; coordinates when the tree fails | T "Notes", P `docs\guidance.md` (Guidelines) | The loop, step 4; Name an Element |
| Coordinates go with the screenshot that produced them (screenshot IDs) | P `docs\guidance.md` (coordinate path), T "Windows screenshot regions" | The loop, step 4 (`--shot`); Recover (stale screenshot) |
| Tree by default, screenshot only when visual context is missing | P `docs\guidance.md` (Guidelines, Reading screenshots) | The loop, step 3; Read the Window State |
| Transient UI (menus, popups) is captured and targeted separately | T "Windows screenshot regions", P `docs\guidance.md` (modal via list_windows) | The loop, step 2; Read the result (new Window note) |
| Check focus before typing; control keys go through press-key, not typed text | P `docs\guidance.md` (typing cells, Guidelines) | Gotchas; commands table |
| X keysym names (KP_0, period, Control_L+Shift_L+period) | P `docs\guidance.md`, T "Notes" | The commands that matter (keys row) |
| Occluded Windows still read; a covered target needs activation only for real input | P `docs\guidance.md`, P `skills\computer-use\SKILL.md` | Headless first; topic `reading` |
| Minimized Window or lost binding: re-resolve from a fresh list, never reuse old refs | P `docs\guidance.md` (Recovery) | Recover table |
| Lightweight call timed out: short pause, retry once, then report | P `docs\guidance.md` (Recovery) | Recover table (timeout row) |
| Launcher, splash or prompt blocks the work: do not push through | P `docs\guidance.md` (Recovery) | Recover table |
| Locked desktop: stop and ask | P `docs\guidance.md` (Recovery) | Recover table |
| No fixed sleeps; observation already waits for quiet | T "Notes" (internal wait) | The loop, step 5 |
| An unchanged state after an Action means try another route, not the same one | T closing paragraph, T "Workflow" | The loop, step 5 |
| Done means the result is visible; stop exploring once it is | T "Workflow", T closing paragraph | The loop, "Finish" |
| Close out the activity when the work ends | R `task-completion.md` | The loop, "Finish" (`winuse done`, Stop hook in topic `setup`) |
| After a reset or summary, re-read the docs and state before acting | R `windows\output.md`, R `reset.md` | Recover (helper restarted row) |
| Short progress titles | R `title.md` | Not mapped: harness UI, no winuse equivalent |
| Batch known deterministic steps with the read that follows | T "Workflow" | The loop; `winuse batch` with `--observe` |
| Secondary actions only when the tree lists them; never guess names | T "Notes" | Read the Window State; commands table |
