# Scripts

Read when: you write a script for `winuse run`, because steps repeat over many items or depend on what the last one showed.

This is one topic of the winuse skill. `winuse skill scripts` prints it, and `winuse skill` prints the core, SKILL.md, which holds the safety rules, the Esc stop and recovery.

`winuse run task.py` (or `task.mjs`) runs a script with your own Python or
Node and winuse's library, so a loop, a branch or a retry is one call
instead of one per step.

Read the Window first, do one item, and check that the App did what you
meant. Then loop over the rest: an Action can say `ok` while the App
ignores it, and a loop repeats that on every item.

```python
import csv, winuse

w = winuse.window(title="Contacts")
for row in csv.DictReader(open("new.csv", encoding="utf-8")):
    w.click("name:Add")
    dialog = winuse.window(title="New contact")
    dialog.set_value("id:name", row["name"])
    dialog.set_value("id:phone", row["phone"])
    dialog.click("name:OK")
    w.wait("text", row["name"])
    print("added", row["name"])
```

- `winuse.window(app=, title=)` returns the one Window that matches,
  `winuse.window(id=)` the one with that Window ID,
  `winuse.windows(app=, title=)` a list, and `winuse.launch(app)` starts an
  App and returns its Window.
- A Window has `state`, `find`, `click`, `set_value`, `type_text`,
  `press_key`, `scroll`, `secondary_action`, `invoke_menu`, `wait`, `read`,
  `eval`, `navigate`, `screenshot`, `new_tab` and `close`. They take the
  command's arguments without the Window, flags last:
  `w.wait("text", "Saved", "--timeout", 60)`. `invoke_menu` takes only the
  menu path: `w.invoke_menu("File", "Save As...")`.
- `w.find(role=, name=, text=, state=, limit=)` returns Elements with
  `index`, `role`, `name`, `id`, `value` and `states`. Pass one wherever an
  Element Reference goes: `w.click(found[0])`.
- `winuse.run("list-apps")` runs any other command and returns its text.
- An Action returns what the command prints: `ok`, usually with `Note:`
  lines after it. Test for a phrase (`"a new Window opened" in out`), not
  for `ok` alone.
- A failed command raises `winuse.WinuseError`, and so does a `find` that
  matches nothing: catch it and check `e.code == "NOT_FOUND"` where "none"
  is a normal answer.
- The user's Esc raises `winuse.Stopped` instead, and so does every later
  call: let it end the script. A Node `catch` gets it too, so rethrow it.
- A script that fails halfway has already done the items before. Print each
  one as it is done, and have the next run skip them.

Node has the same names in camelCase. Every call returns a promise, and
filters go in one object:

```js
import { window } from "winuse";

const w = await window({ title: "Contacts" });
const [phone] = await w.find({ role: "edit", name: "Phone" });
if (!phone.value) await w.setValue(phone, "+84 24 3825 1234");
```
