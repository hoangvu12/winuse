# Installing winuse

Read when: `winuse version` fails (winuse is missing), SmartScreen blocks the first run, a command or flag from the skill does not exist (upgrade), you need to build winuse or install the skill, or to end a task with `winuse done` (a Claude Code `Stop` hook).

This is one topic of the winuse skill. `winuse skill setup` prints it, and `winuse skill` prints the core, SKILL.md, which holds the safety rules, the Esc stop and recovery.

## If winuse is missing

Run `winuse version`. If the command is not found, install the release
binary with PowerShell. It needs no Go toolchain.

```powershell
irm https://raw.githubusercontent.com/hoangvu12/winuse/main/install.ps1 | iex
```

The installer puts `winuse.exe` in `%LOCALAPPDATA%\winuse` and adds that
folder to the user PATH. The current shell does not see the new PATH, so
restart the terminal and run `winuse version`, or call
`$env:LOCALAPPDATA\winuse\winuse.exe` by its full path in this session.

The binary is unsigned, so Windows Defender SmartScreen may show "Windows
protected your PC" on the first run. That is a false positive. Tell the
user to click More info, then Run anyway, or to unblock the file once with
`Unblock-File "$env:LOCALAPPDATA\winuse\winuse.exe"`. Leave Defender and
antivirus settings to the user. To build from source instead, clone
`https://github.com/hoangvu12/winuse` and run
`$env:CGO_ENABLED=0; go build -o winuse.exe ./cmd/winuse` with Go 1.27 or
newer.

## Upgrading

Upgrade only when the user asks, or when a command or flag from this skill
does not exist in the installed winuse (`winuse version` shows which you
have). `winuse update` installs the latest release, and
`winuse update --to 0.4.0` installs a given one. It never stops a running
helper: the helper finishes the requests in flight, other agents' too, and
restarts at the next command. A failed download leaves winuse as it was.
It rewrites the skill copies in `~\.agents\skills` and `~\.claude\skills`.
A copy that links elsewhere is left alone (Fleet keeps
`~\.agents\skills\winuse` as a link into its repo, and `fleet sync`
installs the version Fleet pins). After an upgrade, read the skill again
with `winuse skill`.

## End of a task: winuse done

`winuse done` ends an agent's turn: it releases the keys and mouse buttons
winuse still holds, and puts the real pointer back where the user had it
before a `--headed` hover left it elsewhere, unless the user has moved it
since. It prints what it did, or `done: nothing to clean up`. An agent
that sends nothing for the helper's idle period (5 minutes) gets the same
cleanup.

To run it every time Claude Code finishes answering, add a `Stop` hook to
`~\.claude\settings.json` (or the project's `.claude\settings.json`):

```json
{
  "hooks": {
    "Stop": [
      { "hooks": [ { "type": "command", "command": "winuse done" } ] }
    ]
  }
}
```

Claude Code runs the hook as its own child, so winuse files it under the
same agent as the session's commands. Sub-agents named with `WINUSE_AGENT`
each run `winuse done` themselves with their name set. When winuse holds
nothing and no hover moved the pointer, `done` changes nothing, so the
hook is safe after a turn that never used winuse.

## The skill

`winuse skill` prints the skill's core, SKILL.md, as the installed binary
has it, `winuse skill <topic>` one topic, `winuse skill list` the topics
and `winuse skill all` everything. After an upgrade, read it again with
`winuse skill`. `winuse skill install <dir>` writes the skill's folder
(SKILL.md and `references\`) to `<dir>\winuse` for a skills folder:
`~\.claude\skills` for Claude Code, `~\.agents\skills` for Codex, Copilot,
Cursor, Gemini CLI and most others. The installer writes both.
