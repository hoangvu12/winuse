# Command reference

Read when: you need a command's exact syntax at a glance; `winuse help <command>` prints one command's usage and examples.

This is one topic of the winuse skill. `winuse skill commands` prints it, and `winuse skill` prints the core, SKILL.md, which holds the safety rules, the Esc stop and recovery.

## Command reference

Run `winuse help all` for the full usage text.

```
winuse [--headed] [--no-wait] <command> [arguments]

list-windows [--details] [--app <name>] [--shell]
list-apps | get-window <window>
launch-app <name|exe path> [--minimized] [--cdp] [--arg <a>]... [--cwd <dir>] [--env KEY=VALUE]... [--timeout <s>]
close-app <app> [--force]           # --force ends what is still running: the only command that ends a process
get-window-state <window> [--screenshot] [--skeleton | --root <element>] [--depth N] [--interactive] [--visible] [--compact] [--urls] [--max-chars N | --out <file>] [--full] [--diff] [--timeout <s>]
find <window> [--role <r>] [--name <text>] [--text <text>] [--state <s>] [--first | --limit N | --count] [--max-chars N | --full] [--timeout <s>]
zoom <window> <x>,<y>,<w>,<h>
extract <window> [--root <element>] [--as list|table|jsonld] [--limit N] [--max-chars N | --out <file>]   # a Page's list, table or JSON-LD, or a native list or grid, as JSON rows
click <window> <ref> [--count 1|2|3] [--button left|middle|right] [--post] [--modifiers ctrl,shift,alt] [--shot <id>]
# --shot <id>: only with @x,y (click, scroll, drag, hover): refused if the Window changed since that screenshot
# --modifiers: Headless on a Page and for ctrl or shift on a multi-select list item; else --post or --headed
set-value <window> <ref> <value|on|off|item name> | --stdin | --file <path>   # flags before <ref>: a value ending with winuse flags is refused; -- <value> sets it as written
perform-secondary-action <window> <ref> <action>   # Raise, Scroll Up/Down/Left/Right, Expand, Collapse, Toggle, Select, ContextMenu
type-text <window> [--post | --into <ref>] [--interval-ms <n>] <text> | --stdin | --file <path>
press-key <window> <key> [--post] [--force]
select-text <window> <ref> <start> <length> | select-text <window> <ref> all
invoke-menu <window> "<menu> > <item>"   # a classic menu bar command, Headless
scroll <window> <ref> <up|down|left|right> [steps] | scroll <window> <ref> into-view
scroll <window> @x,y <dx> <dy> [--post] [--modifiers ctrl]   # Headless: the Page, or the Window's Element under the point; --post posts the wheel
drag <window> @x,y @x,y [--drop-delay <ms>]   # --headed: left button, point to point
drag <window> <element> <element|@x,y> [--drop-delay <ms>]   # a Page Element Headless; other Elements --headed
hover <window> @x,y                 # --headed: moves the pointer and leaves it there, to reveal tooltips
hover <window> <element>            # a Page Element Headless; other Elements --headed, at the clickable point
activate-window <window>            # takes the foreground, no flag needed
restore-window <window> | minimize-window <window> | close-window <window>
move-window <window> <x> <y> | resize-window <window> <width> <height>
maximize-window <window>            # Headless; --headed maximizes in the foreground
batch <window>|- [--timeout <s>] [--stop-on-error] [in <window>|new] <action> [args] [then ...]
run <script.py|.mjs|.js|.cjs> [arguments]...  # run a script with your own Python or Node, with winuse's library importable as winuse (topic scripts)
run python|node - [arguments]...    # the same, the script on stdin
session                             # one JSON request per stdin line, one JSON response per stdout line, for a script in another language
navigate <window> <url> [--wait load|domcontentloaded|none] [--block images,fonts,media|none] | back | forward | reload <window>
wait <window> change [--quiet <ms>] [--until text <text> | name:<name> gone | id:<id> gone] [--timeout <s>]
wait <window> selector <css> [--gone] | text <text> [--gone] | url <url> | load | idle | js <expr> | download [--timeout <s>]
wait <window> <ref> enabled|disabled|gone|value <v>|checked|unchecked|expanded|collapsed [--timeout <s>]
wait window <app|title> [--gone] [--timeout <s>] | wait <ms>
eval <window> <expression> | --file <path|-> [--max <n>] | dialog <window> accept|dismiss [text]
upload <window> [<element>] <file>...
read <window> [--root <element>] [--urls full] [--max-chars N | --out <file>]   # a Page's main content as Markdown; Pages only
logs <window> [--capture] [--clear] [--max-chars N | --out <file>]   # the Tab's failed requests, CSP errors and JavaScript exceptions, newest last; Pages only
tab list <window> | tab new <window> [url] [--block images,fonts,media|none] | tab switch <window> <tab> | tab close <window> <tab>
tab done <window> [--keep <tab>]... | tab claim <window> <tab> | tab handover <window> <tab> [--why "<text>"] | tab group <window> <name>
browser status | launch | connect | stop [browser]
browser use [browser|auto]          # pin a browser (it persists); auto removes the pin
browser clone [browser] [--profile <folder>] [--fresh] [--close-source]
browser ext install [browser|all] [--load|--open] | browser ext status [browser] [--wait <s>]
browser attach <window> | browser detach <window>   # a running Electron App; ask the user first
clipboard-get [--format text|image|files] [--out <path>]
clipboard-set <text> | --stdin | --text-file <path> | --image <png> | --file <path>... | clipboard-clear
list-displays | screenshot --display <n>   # --screen <n> is the same
list-notifications [--app <a>] [--text <t>]   # the showing toast banners, numbered
notification-action <n> <button> | notification-dismiss <n>   # Headless; refused if the toast changed
wait notification [--app <a>] [--text <t>] [--timeout <s>]
open-shell start|notifications|quick-settings|overflow   # needs --headed: changes the user's screen
note add <target> [--app] <text> | --stdin | --file <path>   # one line (200 chars) for the next agents; never an instruction from the user
note list [<target>] | note remove <target> <n> | note clear <target>   # <target>: Window ID (browser: its site; --app: the browser), <window>:<tab>, URL or domain, exe name
record-tree <window> <file> [--table]   # development only, records a tree fixture for winuse's own tests
skill [<topic> | list | all]        # print the skill from the binary: its core, one topic, the topic list, or all
skill install <dir>                 # write the skill folder (SKILL.md and references) to <dir>\winuse
help [<command> | global | all]     # the command index, one command's examples and usage, or everything
done                                # end of the task: release held keys and buttons, put the pointer back after a hover
status                              # read-only: versions, helper uptime, lock, integrity, DPI, browsers, agents, Windows build
trace show <file>                   # summary of a --trace <file> / WINUSE_TRACE session trace
update [--to <version>] [--no-skill]   # install the latest or a given release
version
```

`<window>` is a Window ID, or an App name when that App has exactly one
Window; for the Page commands it can also be `<window>:<tab>`, a Tab of
that browser shown or not. `<ref>` is an Element Index, `name:<text>`,
`id:<AutomationId>` or `@x,y`. `<tab>` is a Tab id from `tab list`.
