# ADR 0025: Agents own their Tabs in the user's browser

## Status

Accepted (2026-12-21), and built on `agent/browser` (Codex parity, browser
lane). Taken from `analysis/I-browser-vs-codex.md` of the Codex parity
work. The defaults for its taste questions came from the lead's brief.
The per-site allow/deny list in that analysis was dropped after the user
said they want no approvals and no blocklists.

## Context

Through the winuse extension, every Agent on the machine shares one
helper connection to the user's browser. The extension could not tell
Agents apart. So:
- one Agent could click in a Tab another Agent was filling in;
- Cancel on the browser's debugging bar only detached the Tab, and the
  next command attached it again;
- a hung helper kept the user's Tabs attached, so the debugging bar
  stayed up;
- downloads through the extension could not be tracked;
- nothing in the page showed that an agent was at work there.

## Decision

- **Every bridge command carries its Agent.** `cdp.Client` adds a
  top-level `"agent"` field when its transport is a `cdp.AgentCarrier`
  (`bridge.Conn`). A real DevTools endpoint refuses unknown fields, so
  other transports never get it.
- **Ownership is per Tab, in the extension.**
  - An Agent owns the Tabs it opened, and the Tabs opened from them.
  - Acting methods (`Input.*`, navigation, dialogs, file inputs) claim a
    Tab nobody owns until it goes idle (5 minutes).
  - `Winuse.claimTab {explicit}` claims a Tab until the Agent ends its
    work. `winuse tab claim` checks the Tab's title and URL against the
    Agent's last `tab list` first, and refuses when they differ.
  - Another Agent's acting methods are refused (`CodeOwned`). Reads are
    not refused.
  - Owners live in `chrome.storage.session`, so they outlive a restart of
    the service worker.
- **Cancel means stop.** A detach with reason `canceled_by_user` stops
  every Agent that used the Tab. A stopped Agent gets `CodeStopped` on
  everything except listing and cleanup, until it claims a Tab with
  `explicit`. The skill tells the agent to stop and ask the user.
- **`tab done`** closes the Agent's own Tabs (never a window's last),
  releases the rest, and keeps the ones named with `--keep`, ungrouped and
  badged.
- **`tab handover`** marks a Tab handed to the user, shows a bar with a
  Hand back button, and refuses the Agent's actions there until the user
  clicks it (`CodeHandedOver`). It returns at once, and `tab list` shows
  the mark. This avoids a request that blocks for minutes.
- **What the page shows.** `pagekit.js` runs in an isolated world through
  `chrome.debugger`, so it needs no content script and no host permission.
  - The Agent's cursor glides to each mouse event; the event waits up to
    1.5 s for it to arrive.
  - A badge sits over the favicon.
  - The hand-over bar shows while a Tab is handed over.
  - All of these are hidden around `Page.captureScreenshot`. The desktop
    Agent Cursor still draws as before.
- **Liveness.**
  - The extension pings the host every 15 s. A host that answered once and
    then goes silent is dropped, with every Tab.
  - The host pings each helper connection. One that answered before and
    then misses 3 pings is closed, and the extension releases the Tabs only
    that connection had attached.
- **Downloads.** The extension forwards `chrome.downloads` events as
  `Browser.downloadWillBegin` and `Browser.downloadProgress` (with
  `filePath`), but only for downloads that start within 10 s of an Agent
  acting. The new `downloads` permission is required for this.
- **Loading the extension asks first.** `ext install --load` asks the user
  in a Yes/No box, once per browser. A yes is remembered in
  `extension-consent.json`.

## Consequences

- Clear refusals: `ExtStopped`, `ExtTabOwned`, `ExtOtherDebugger`,
  `ExtPolicyPage`, `ExtShotPolicy`, `ExtHandedOver` and `ExtDeclined`.
- After a Cancel the extension cannot clear the badge without attaching
  again, which would bring the bar back. A cancelled Tab keeps its badge
  until it reloads.
- A desktop screenshot taken within 3 s of an action can show the in-page
  cursor.
- A new manifest permission (`downloads`) makes the browser show a
  warning when the user reloads the extension.
