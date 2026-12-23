# ADR 0027: Scripts drive winuse through `winuse session`

## Status

Accepted (2026-12-24). Amends ADR 0007.

## Context

An agent that must read, decide and act pays one shell call, and often one
model turn, per step. A Batch saves turns only when every step is known in
advance. The user asked for what browser agents have: the agent writes one
script and the tool runs it.

## Decision

1. **The script runs in the user's own Python or Node, not in winuse.** We
   considered embedding goja, Luau or Yaegi and rejected them for the size and
   the upkeep each one adds to winuse; agents already write Python and Node
   well. A script gets no sandbox: it has the power the agent's
   shell already has.
2. **`winuse session` is the bridge.** Each stdin line is one request,
   `{"id":1,"args":["click","4242","name:Save"]}`, where `args` is what follows
   `winuse` on a command line. Each request gets one stdout line, in order: its
   `id`, the command's exit code as `exit`, and the fields `--json` prints. So
   every command and flag works, with no second command surface. stdout carries
   nothing else; diagnostics go to stderr. A command that would read stdin is
   refused, because stdin carries the requests.
3. **One pipe connection per request stays.** On the development laptop,
   100 calls of `list-displays` had a median of 0.7 ms in a session and 24 ms as
   one process per call. The session's own check of the helper is a full
   connection, identity check included, and costs under 1 ms, so a held
   connection would save nothing a user notices.
4. **After a physical Esc the session stays stopped, and the helper enforces
   it.** The hook counts every physical press, whether or not a command is
   armed; the key is swallowed or passed on exactly as before. A session starts
   by asking the helper for a mark: an ID of that helper process and its press
   count. Every request carries the mark, and the helper refuses it with exit
   130 and nothing sent once the count has moved. The session also asks before
   each request, so commands the CLI answers alone (`help`, `version`) and
   usage errors are refused too. Requests without a mark, which is every
   command outside a session, behave as in ADR 0007.

   A press can also land while a request is running but has not acted yet: while
   it waits for its turn, during the checks that follow, or between two tries of
   a brief wait. So every request, in a session or not, remembers the press
   count it arrived with, and each Action compares it right before its first
   write. A request that arrives after the press is not affected.

   A session does not start when the helper has no keyboard hook, because
   nothing could then stop it. Single commands still run without one.
5. **A session does not outlive its helper.** Nothing watches the keyboard
   while no helper runs, so a new helper refuses the old mark, with exit 1 and
   nothing sent, and the script must start a new session. For the same reason a
   session's request is not sent again when its connection drops: the new helper
   would refuse it as never sent, although the first try may have acted.
6. **`winuse run` starts the script and brings the library.** The Python and the
   Node library are embedded in winuse and unpacked to
   `%LOCALAPPDATA%\winuse\lib\<hash of their content>`, so nothing is installed
   and a library always matches its winuse. `PYTHONPATH` makes `import winuse`
   work. Node has no such variable for `import`, so a preload registers a
   resolver with `module.registerHooks`, which covers `import` and `require` and
   needs Node 22.15. Older Node lines are past their end of life, and a second
   mechanism for them was not worth its upkeep. The library opens its session
   with the `winuse.exe` that ran the script, not the one on PATH.
7. **The script acts as the Agent that ran it.** `winuse run` passes the caller's
   identity on in `WINUSE_CALLER`, so an Element Index the agent read before is
   valid in the script. `WINUSE_AGENT` could not carry it: it makes an Agent
   named by its text, which is a different Agent from the caller. It still wins
   when it is set.
8. **The script ends with `winuse run`.** An agent that gives up on a call kills
   `winuse run`, and the script must not keep acting. A job object ends the
   interpreter then. Programs the script started keep running. A request already
   in flight finishes and nothing more is sent, as when an ordinary command is
   killed.
9. **Data for branching goes to sessions only.** `find` adds its Elements (index,
   role, name, ID, value, states) and `eval` its decoded value, from the helper's
   own data. `--json` does not carry them, because its reader is an agent that
   already pays for the text.
10. **The libraries are thin and never retry.** A method builds a command line and
    passes it on, and `run` and `request` take any command. A failure raises
    `WinuseError` with the fields of the JSON error. The Esc stop raises
    `Stopped`, which is not a `WinuseError`; in Python it is a `BaseException`, so
    `except Exception` does not catch it. An uncaught one ends the script with
    exit 130 and the stop message.

## Consequences

- Esc pressed for the user's own app, between two requests, also ends every
  running session. That is the price of a stop that cannot fall into a gap.
- A script that sends nothing for the helper's idle period (5 minutes) has to
  start a new session, unless something else kept the helper running.
- The user's own mouse or keys during a Headed Action stop that Action (ADR
  0014), not the session.
- A press after an Action's first write is caught by that Action's own
  checkpoints (ADR 0007), as outside a session.
- The Agent is found by walking up the parent processes, so a script that opens
  `winuse session` without `winuse run` is an Agent of its own, apart from the
  Harness that started it. `WINUSE_AGENT` joins them.
- The first interpreter on PATH runs the script, so a virtual environment works
  when it is active. The Microsoft Store's Python placeholder is skipped.
- JavaScript has no exception a plain `catch` lets through. A Node script can
  catch `Stopped`; its later calls are refused all the same.
- Each new library content leaves a folder of about 25 KB behind. Nothing removes
  the old ones, because a running script may still read them.
