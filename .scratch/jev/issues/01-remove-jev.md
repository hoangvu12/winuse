# 01: Remove Jev

Status: resolved

The user decided winuse does not need Jev (ADR 0023): across 193 agent
sessions and about 12,800 winuse commands on their PC, `winuse run` and
`winuse pick` were never called, and `winuse jev` was checked twice.

Remove the `pick`, `run` and `jev` commands with their help and examples,
`internal/jev`, the Window State's off-screen mark only `run` read, the
skill's `pick` topic and every mention in the skill. Keep
`get-window-state --visible` and the Page read's off-screen Elements, and
leave the user's `%LOCALAPPDATA%\winuse\jev.json` alone: it holds their
API key, and they decide what happens to it.

## Comments

Done on branch `agent/remove-jev`. ADR 0023 is marked removed.
