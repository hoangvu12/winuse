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
5. **A session does not outlive its helper.** Nothing watches the keyboard
   while no helper runs, so a new helper refuses the old mark, with exit 1 and
   nothing sent, and the script must start a new session. For the same reason a
   session's request is not sent again when its connection drops: the new helper
   would refuse it as never sent, although the first try may have acted.

## Consequences

- Esc pressed for the user's own app, between two requests, also ends every
  running session. That is the price of a stop that cannot fall into a gap.
- A script that sends nothing for the helper's idle period (5 minutes) has to
  start a new session, unless something else kept the helper running.
- The user's own mouse or keys during a Headed Action stop that Action (ADR
  0014), not the session.
- A request that already passed the check when Esc is pressed is stopped by its
  own checkpoints (ADR 0007), as outside a session.
- The Agent is found by walking up the parent processes, so a script is an Agent
  of its own, apart from the Harness that started it. `WINUSE_AGENT` joins them.
