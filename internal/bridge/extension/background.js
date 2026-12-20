// winuse extension: serves winuse a browser-level CDP endpoint backed by
// chrome.debugger, so winuse can drive the pages of the user's real,
// running browser (logins intact) with no --remote-debugging-port, no
// profile copy and no "Allow remote debugging?" prompt.
//
//   winuse helper --(loopback TCP, token)--> native host (winuse.exe,
//   started by the browser) --(native messaging)--> this service worker
//   --> chrome.debugger / chrome.tabs
//
// Ported from use-browser v0.9.0 (extension/background.js; see
// third_party/use-browser/NOTICE). The Go side mirrors the routing rules
// below in internal/bridge (Refusal) and its tests (bridgetest).
//
// Routing:
//   - A message without sessionId is browser-level. Only the Target.*
//     methods in EMULATED exist here, emulated on chrome.tabs; every other
//     browser-level method is refused with CODE_REFUSED.
//   - A tab session's id is its target id. A child session (an
//     out-of-process iframe auto-attached with flatten:true) keeps the id
//     Chrome gave it and is sent to chrome.debugger as {targetId, sessionId}.
//   - Events go out with the sessionId they belong to: the tab's target id,
//     or the child's own session id.
//
// Agents (ADR 0025): every command carries the Agent it is for ("agent").
// An Agent owns the tabs it opened and the tabs it acted in; another
// Agent's input there is refused. Cancel on the browser's debugging bar
// stops every Agent that worked in the tabs it detached, until that Agent
// claims a tab again. Owned tabs show a badge over their favicon, and the
// Agent's cursor glides to each mouse event inside the page (pagekit.js).
//
// Never take the foreground: agent tabs open in the background, inside
// their Agent's tab group ("winuse" for the default Agent); Page.bringToFront
// and Target.activateTarget are refused; Winuse.activateTab and a hand-over
// switch a tab inside its window and never focus or raise the window;
// Winuse.navigateTab only changes a tab's URL. chrome.windows is read
// (getAll, for Winuse.windows) and updated only to minimize a popup window
// a held tab opened.
//
// Background tabs (ADR 0017): Winuse.holdTab keeps a tab an agent works in
// from being discarded (autoDiscardable:false, restored by
// Winuse.releaseTab or when the debugger detaches). A tab a held tab opens
// (a target=_blank link, window.open) never stays the selected one: the
// user's tab is selected again, the new tab joins its opener's group, and
// a popup window it opened in is minimized.
//
// The user stays in charge: the browser shows its "started debugging" bar
// while a tab is attached; Cancel there stops the Agents, and a click on
// the toolbar icon turns winuse off until the icon is clicked again.

const HOST = "com.hoangvu12.winuse";
const IDLE_DETACH_MS = 5 * 60 * 1000;
const QUICK_RECONNECT_AFTER_MS = 5000;
const GROUP_TITLE = "winuse";
const DEFAULT_AGENT = "default";
const DEFAULT_COLOR = "#1a73e8";

// The heartbeat: a host that stops answering is dropped, and every tab
// with it.
const PING_EVERY_MS = 15000;
const PONG_WAIT_MS = 5000;
// chrome.debugger.attach can hang on a tab whose renderer is stuck.
const DEBUGGER_WAIT_MS = 10000;
// How long a mouse event waits for the in-page cursor to arrive.
const CURSOR_WAIT_MS = 1500;
// Mouse events closer together than this are one gesture (a drag's
// steps): the cursor follows them without gliding.
const GESTURE_MS = 150;
// How often the in-page badge of an owned tab is checked again.
const BADGE_CHECK_MS = 2000;
// A download that starts this soon after an Agent acted in a tab is
// reported to winuse.
const DOWNLOAD_AFTER_ACT_MS = 10000;
const HANDOVER_POLL_MS = 400;
const HANDOVER_MAX_MS = 30 * 60 * 1000;
const KIT_WORLD = "winuse-kit";
const KIT_MISSING = "winuse-kit-missing";

// Error codes the Go side recognizes (internal/bridge/bridge.go).
const CODE_FAILED = -32000;
const CODE_REFUSED = -32010;
const CODE_PAUSED = -32011;
const CODE_FOREGROUND = -32013;
const CODE_STOPPED = -32014;
const CODE_OWNED = -32015;
const CODE_OTHER_DEBUGGER = -32016;
const CODE_POLICY_PAGE = -32017;
const CODE_SHOT_POLICY = -32018;
const CODE_HANDED_OVER = -32019;

const EMULATED = new Set([
  "Target.getTargets",
  "Target.attachToTarget",
  "Target.detachFromTarget",
  "Target.createTarget",
  "Target.closeTarget",
]);
const FOREGROUND = new Set(["Page.bringToFront", "Target.activateTarget"]);
const BROWSER_DOMAINS = new Set(["Browser", "SystemInfo", "Tethering"]);

// The methods a stopped Agent may still call: reading the tab list, and
// cleaning up after itself.
const STOP_EXEMPT = new Set([
  "Winuse.windows",
  "Winuse.agent",
  "Winuse.claimTab",
  "Winuse.done",
  "Target.getTargets",
  "Target.detachFromTarget",
]);

// The tab methods that change what the user sees in the tab, besides
// Input.*: navigation, files and dialogs. They claim the tab for the Agent
// that sends them, and only that Agent may send them there.
const ACTING = new Set([
  "Page.navigate",
  "Page.reload",
  "Page.navigateToHistoryEntry",
  "Page.handleJavaScriptDialog",
  "DOM.setFileInputFiles",
]);
const acting = (method) => method.startsWith("Input.") || ACTING.has(method);

let port = null;
let paused = false;
let lastError = "";
let instance = "";
let pendingReload = false;
const attached = new Map(); // tab target id -> idle timer
const children = new Map(); // child session id -> its tab's target id
const conns = new Map(); // winuse connection id -> Set of tab target ids it attached
const seenConns = new Set(); // every winuse connection that sent a command
const partial = new Map(); // winuse connection id -> a chunked command so far
const held = new Map(); // tab id -> {targetId, discardable}: the tabs agents work in (Winuse.holdTab)
const spawned = new Map(); // tab id -> when a held tab opened it
const selected = new Map(); // window id -> [the tab selected before, the tab selected now]
const usedBy = new Map(); // tab target id -> Set of Agents that sent it commands since it was attached
const lastAct = new Map(); // tab target id -> when an Agent last acted in it
const lastMouse = new Map(); // tab target id -> when its last mouse event went
const badgeChecked = new Map(); // tab target id -> when its badge was last checked
const kitContexts = new Map(); // tab target id -> the kit's execution context id
const kitTabs = new Set(); // tab target ids the kit was injected in

// What survives a restart of this worker (chrome.storage.session): the
// tabs Agents own, the stopped Agents, the Agents' names and colours, and
// their tab groups.
const owners = new Map(); // tab target id -> {tabId, agent, created, implicit, mark}
const stopped = new Map(); // Agent -> when the user stopped it
const agents = new Map(); // Agent -> {name, color, group}
const groups = new Map(); // Agent -> {window id: group id}

// SPAWN_GUARD_MS is how long after a held tab opened a tab that tab is
// kept from becoming the selected one: long enough for the browser's own
// selection, short enough that the user can click it afterwards.
const SPAWN_GUARD_MS = 2000;

// ACTING_MS is how long after winuse held a tab for a command a tab
// created in its window with no opener (a target=_blank link is noopener,
// and the browser may leave openerTabId out) is taken for that tab's.
const ACTING_MS = 10000;
const actingIn = new Map(); // window id -> {tabId, until}: a command on a held tab there is running

class BridgeError extends Error {
  constructor(code, message, data) {
    super(message);
    this.code = code;
    this.data = data;
  }
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function within(promise, ms, what) {
  let timer;
  return Promise.race([
    promise,
    new Promise((_, reject) => {
      timer = setTimeout(() => reject(new Error(`${what} did not answer within ${ms / 1000} s`)), ms);
    }),
  ]).finally(() => clearTimeout(timer));
}

// ---- what survives the worker ----

const restored = restore();

async function restore() {
  try {
    const st = await chrome.storage.session.get(["owners", "stopped", "agents", "groups"]);
    for (const [k, v] of Object.entries(st.owners || {})) owners.set(k, v);
    for (const [k, v] of Object.entries(st.stopped || {})) stopped.set(k, v);
    for (const [k, v] of Object.entries(st.agents || {})) agents.set(k, v);
    for (const [k, v] of Object.entries(st.groups || {})) groups.set(k, v);
  } catch (_) {}
}

let saveTimer = 0;
function save() {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => {
    chrome.storage.session
      .set({
        owners: Object.fromEntries(owners),
        stopped: Object.fromEntries(stopped),
        agents: Object.fromEntries(agents),
        groups: Object.fromEntries(groups),
      })
      .catch(() => {});
  }, 50);
  updateBadge();
}

function style(agent) {
  const a = agents.get(agent) || {};
  return {
    name: a.name || (agent === DEFAULT_AGENT ? "winuse" : "an agent"),
    color: /^#[0-9a-f]{6}$/i.test(a.color || "") ? a.color : DEFAULT_COLOR,
  };
}

// ---- native host connection ----

let pingSent = 0;
let pongGot = 0;
let pongSeen = false;
let pingTimer = 0;

async function connect() {
  if (port) return;
  const st = await chrome.storage.local.get(["paused", "instance"]);
  paused = !!st.paused;
  instance = st.instance;
  if (!instance) {
    instance = crypto.randomUUID().slice(0, 8);
    await chrome.storage.local.set({ instance });
  }
  if (port) return; // another event connected while we awaited
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (e) {
    lastError = String(e.message || e);
    updateBadge();
    return;
  }
  port.onMessage.addListener(onHostMessage);
  const since = Date.now();
  const mine = port;
  port.onDisconnect.addListener(() => {
    if (port !== mine) return; // the heartbeat already dropped it
    hostGone(chrome.runtime.lastError ? chrome.runtime.lastError.message : "the winuse native host exited");
    // A host that ran a while and went away (a newer winuse ended an old
    // one) is started again at once; one that fails to start waits for the
    // reconnect alarm.
    if (Date.now() - since > QUICK_RECONNECT_AFTER_MS) setTimeout(connect, 1000);
  });
  port.postMessage({
    hello: { browser: browserName(), instance, version: chrome.runtime.getManifest().version, build: loadedBuild() },
  });
  lastError = "";
  pingSent = pongGot = 0;
  pongSeen = false;
  clearInterval(pingTimer);
  pingTimer = setInterval(ping, PING_EVERY_MS);
  updateBadge();
}

// ping is the heartbeat. A host that answered once and then stops is hung:
// it is dropped with every tab, so the debugging bar goes away. A host too
// old to answer is never dropped for it.
function ping() {
  if (!port) return;
  const n = ++pingSent;
  const p = port;
  p.postMessage({ ping: n });
  setTimeout(() => {
    if (port !== p || !pongSeen || pongGot >= n) return;
    hostGone("the winuse native host stopped answering");
    try {
      p.disconnect();
    } catch (_) {}
    setTimeout(connect, 1000);
  }, PONG_WAIT_MS);
}

function hostGone(why) {
  lastError = why;
  port = null;
  clearInterval(pingTimer);
  conns.clear();
  seenConns.clear();
  partial.clear();
  detachAll();
  updateBadge();
}

// loadedBuild is the build winuse stamped into the manifest the browser
// loaded ("version_name": "<version> build <hash>"; internal/bridge
// WriteExtension). The browser reads the manifest only when it loads or
// reloads the extension, so this names the code that is running even after
// a newer winuse rewrote the folder (a restarted worker may even run a
// newer background.js under the old manifest). No stamp gives "", which
// winuse treats as outdated and reloads.
function loadedBuild() {
  const name = chrome.runtime.getManifest().version_name || "";
  const i = name.indexOf(" build ");
  return i < 0 ? "" : name.slice(i + " build ".length);
}

function browserName() {
  const brands = ((navigator.userAgentData && navigator.userAgentData.brands) || []).map((b) => b.brand);
  if (brands.includes("Microsoft Edge")) return "edge";
  if (brands.includes("Brave") || navigator.brave) return "brave";
  if (brands.includes("Opera")) return "opera";
  if (brands.includes("Vivaldi")) return "vivaldi";
  if (brands.includes("Google Chrome")) return "chrome";
  return "chromium";
}

function send(c, m) {
  if (port) port.postMessage({ c, m });
}

// broadcast sends a browser-level event to every winuse connection.
function broadcast(m) {
  for (const c of seenConns) send(c, m);
}

// onHostMessage handles one envelope from the host: {c, m} carries a
// command, {c, chunk, last} carries part of one too large for a single
// native message, {c, close} says the winuse connection ended, and
// {pong} answers the heartbeat.
async function onHostMessage(env) {
  if (typeof env.pong === "number") {
    pongSeen = true;
    pongGot = Math.max(pongGot, env.pong);
    return;
  }
  if (env.close) {
    closeConn(env.c);
    return;
  }
  let m = env.m;
  if (typeof env.chunk === "string") {
    const text = (partial.get(env.c) || "") + env.chunk;
    if (!env.last) {
      partial.set(env.c, text);
      return;
    }
    partial.delete(env.c);
    try {
      m = JSON.parse(text);
    } catch (_) {
      return;
    }
  }
  if (!m || typeof m !== "object") return;
  seenConns.add(env.c);
  await restored;
  let reply;
  try {
    const result = await handle(env.c, m);
    reply = { id: m.id, result: result || {} };
  } catch (e) {
    reply = { id: m.id, error: { code: e.code || CODE_FAILED, message: errorText(e) } };
    if (e.data !== undefined) reply.error.data = e.data;
  }
  if (m.sessionId) reply.sessionId = m.sessionId;
  send(env.c, reply);
}

// closeConn forgets a winuse connection, and releases the tabs only it
// had attached: a helper that exited or hung lets go of the user's tabs.
function closeConn(c) {
  const mine = conns.get(c);
  conns.delete(c);
  seenConns.delete(c);
  partial.delete(c);
  if (!mine) return;
  for (const id of mine) {
    if (![...conns.values()].some((s) => s.has(id))) detach(id);
  }
}

async function handle(c, m) {
  const agent = typeof m.agent === "string" && m.agent ? m.agent : DEFAULT_AGENT;
  // Status and reload work while turned off: the off switch survives a
  // reload, and winuse must be able to tell the user why nothing works.
  if (m.method === "Winuse.status") {
    return { browser: browserName(), version: chrome.runtime.getManifest().version, build: loadedBuild(), instance, paused };
  }
  if (m.method === "Winuse.reload") {
    // A new winuse rewrote this folder: reload from it, once no tab is
    // attached, so no command is cut off halfway.
    if (attached.size > 0) {
      pendingReload = true;
      return { deferred: true };
    }
    setTimeout(() => chrome.runtime.reload(), 100);
    return {};
  }
  if (paused) {
    throw new BridgeError(CODE_PAUSED, "winuse is turned off in this browser: the user clicked the winuse icon.");
  }
  const refused = refusal(m.method, m.sessionId);
  if (refused) throw new BridgeError(refused.code, refused.message);
  if (stopped.has(agent) && !STOP_EXEMPT.has(m.method)) throw stoppedError(agent);
  const p = m.params || {};
  switch (m.method) {
    case "Winuse.activateTab":
      return activateTab(p);
    case "Winuse.windows":
      return listWindows();
    case "Winuse.navigateTab":
      await mayAct(p.targetId, agent);
      return navigateTab(p);
    case "Winuse.holdTab":
      return holdTab(p);
    case "Winuse.releaseTab":
      return releaseTab(p);
    case "Winuse.adoptTab":
      return adoptTab(p);
    case "Winuse.agent":
      return registerAgent(agent, p);
    case "Winuse.claimTab":
      return claimTab(agent, p);
    case "Winuse.done":
      return done(agent, p);
    case "Winuse.handover":
      return handover(agent, p);
    case "Winuse.nameGroup":
      return nameGroup(agent, p);
  }
  return m.sessionId ? sessionCall(m, agent) : browserCall(c, m, agent);
}

// refusal mirrors internal/bridge's Refusal: null when the method may
// pass, else the error code and message.
function refusal(method, sessionId) {
  method = String(method || "");
  if (FOREGROUND.has(method)) {
    return { code: CODE_FOREGROUND, message: `${method} would bring the browser window to the front, and winuse never takes the foreground.` };
  }
  const domain = method.split(".")[0];
  if (domain === "Winuse" && !sessionId) return null;
  if (BROWSER_DOMAINS.has(domain) || domain === "Winuse" || (!sessionId && !EMULATED.has(method))) {
    return { code: CODE_REFUSED, message: `${method} needs a launched or cloned browser; the winuse extension cannot do it. Run winuse browser launch or winuse browser clone.` };
  }
  return null;
}

// chrome.debugger rejects with the CDP error object serialized as JSON.
function errorText(e) {
  const s = String((e && e.message) || e);
  try {
    const o = JSON.parse(s);
    if (o && o.message) return o.message;
  } catch (_) {}
  return s;
}

function stoppedError(agent) {
  const { name } = style(agent);
  return new BridgeError(CODE_STOPPED, `the user pressed Cancel on the browser's debugging bar, which stopped ${name}'s browser work`, name);
}

function ownedError(rec) {
  const { name } = style(rec.agent);
  return new BridgeError(CODE_OWNED, `${name} is working in this tab`, name);
}

function handedOverError(rec) {
  const { name } = style(rec.agent);
  return new BridgeError(CODE_HANDED_OVER, `${name} handed this tab to the user, who has not handed it back yet`, name);
}

// debuggerError names the chrome.debugger failures the user can fix.
function debuggerError(e, method) {
  const text = errorText(e);
  if (/another debugger is already attached/i.test(text)) {
    return new BridgeError(CODE_OTHER_DEBUGGER, "DevTools or another debugger is attached to this tab");
  }
  if (method === "Page.captureScreenshot" && /polic|disabled|not allowed/i.test(text)) {
    return new BridgeError(CODE_SHOT_POLICY, `a browser policy forbids screenshots (${text})`);
  }
  if (/polic|cannot be scripted|cannot access contents/i.test(text)) {
    return new BridgeError(CODE_POLICY_PAGE, `a browser policy keeps extensions off this page (${text})`);
  }
  return e;
}

// ---- Agents and their tabs ----

function registerAgent(agent, p) {
  const a = agents.get(agent) || {};
  if (typeof p.name === "string" && p.name.trim()) a.name = p.name.trim().slice(0, 40);
  if (/^#[0-9a-f]{6}$/i.test(p.color || "")) a.color = p.color;
  agents.set(agent, a);
  save();
  return {};
}

function isBrowserPage(url) {
  return /^(chrome|edge|brave|vivaldi|opera|chrome-untrusted|devtools|chrome-extension):/i.test(url || "");
}

// mayAct is the ownership check of a command that acts in a tab: refused
// on another Agent's tab or a tab handed to the user; a tab nobody owns
// becomes the Agent's until it goes idle.
async function mayAct(targetId, agent) {
  const rec = owners.get(targetId);
  if (rec && rec.agent !== agent) throw ownedError(rec);
  if (rec && rec.mark === "handover") throw handedOverError(rec);
  lastAct.set(targetId, Date.now());
  if (rec) return;
  let tab;
  try {
    tab = await tabFor(targetId);
  } catch (_) {
    return; // the command fails on the unknown tab itself
  }
  if (owners.has(targetId)) return mayAct(targetId, agent);
  owners.set(targetId, { tabId: tab.id, agent, created: false, implicit: true, mark: "" });
  save();
}

async function claimTab(agent, p) {
  const tab = await tabFor(p.targetId);
  if (isBrowserPage(tab.url)) throw new BridgeError(CODE_REFUSED, `the tab shows a browser page (${tab.url}), which winuse does not act in`);
  const rec = owners.get(p.targetId);
  if (rec && rec.agent !== agent) throw ownedError(rec);
  if (stopped.has(agent)) {
    if (!p.explicit) throw stoppedError(agent);
    stopped.delete(agent);
  }
  owners.set(p.targetId, {
    tabId: tab.id,
    agent,
    created: !!(rec && rec.created),
    implicit: !p.explicit && !(rec && !rec.implicit),
    mark: rec && rec.mark === "handover" ? "handover" : "",
  });
  save();
  if (p.explicit) {
    await ensureAttached(p.targetId);
    refreshBadge(p.targetId, true);
  }
  return { created: !!(rec && rec.created) };
}

// done ends an Agent's work in the browser: the tabs it opened close, the
// tabs it acted in are released, the kept ones stay open, out of its
// group, with a kept badge. A window's last tab is never closed: it is
// released instead.
async function done(agent, p) {
  const keep = new Set(Array.isArray(p.keep) ? p.keep : []);
  const out = { closed: [], released: [], kept: [] };
  const tabs = await chrome.tabs.query({});
  const windowOf = new Map(tabs.map((t) => [t.id, t.windowId]));
  const left = new Map(); // window id -> tabs still open in it
  for (const t of tabs) left.set(t.windowId, (left.get(t.windowId) || 0) + 1);
  const { color } = style(agent);
  for (const [id, rec] of [...owners]) {
    if (rec.agent !== agent) continue;
    owners.delete(id);
    if (!windowOf.has(rec.tabId)) continue;
    const w = windowOf.get(rec.tabId);
    if (keep.has(id)) {
      out.kept.push(id);
      await within(kit(id, `K.endHandover() && K.badge("kept", ${JSON.stringify(color)})`), 1000, "the page").catch(() => {});
      chrome.tabs.ungroup(rec.tabId).catch(() => {});
    } else if (rec.created && left.get(w) > 1) {
      left.set(w, left.get(w) - 1);
      out.closed.push(id);
      await chrome.tabs.remove(rec.tabId).catch(() => {});
      continue;
    } else {
      out.released.push(id);
      await within(kit(id, "K.clear()"), 1000, "the page").catch(() => {});
    }
    detach(id);
  }
  save();
  return out;
}

async function handover(agent, p) {
  const id = p.targetId;
  const tab = await tabFor(id);
  if (isBrowserPage(tab.url)) throw new BridgeError(CODE_REFUSED, `the tab shows a browser page (${tab.url})`);
  let rec = owners.get(id);
  if (rec && rec.agent !== agent) throw ownedError(rec);
  if (!rec) {
    rec = { tabId: tab.id, agent, created: false, implicit: false, mark: "" };
    owners.set(id, rec);
  }
  rec.mark = "handover";
  rec.implicit = false;
  save();
  const { name, color } = style(agent);
  const why = typeof p.why === "string" ? p.why.slice(0, 300) : "";
  const args = [name, why, color].map((v) => JSON.stringify(v)).join(", ");
  await ensureAttached(id);
  await within(kit(id, `K.badge("handover", ${JSON.stringify(color)}) && K.handover(${args})`), 2000, "the page").catch(() => {});
  // The user needs to see the tab: it becomes the selected one in its
  // window. The window itself is never focused or raised.
  await chrome.tabs.update(tab.id, { active: true }).catch(() => {});
  watchHandover(id, rec, agent, args, color);
  return {};
}

// watchHandover keeps the hand-over bar up, across the user's navigations,
// until they hand the tab back, close it, or HANDOVER_MAX_MS runs out; the
// tab's mark ends then, which winuse tab list shows.
async function watchHandover(id, rec, agent, args, color) {
  const until = Date.now() + HANDOVER_MAX_MS;
  try {
    while (owners.get(id) === rec && !stopped.has(agent) && port && !paused && Date.now() < until) {
      try {
        await ensureAttached(id);
      } catch (_) {
        return;
      }
      const back = await within(kit(id, `K.pollHandover(${args})`), 2000, "the page").catch(() => false);
      if (back === true) return;
      await sleep(HANDOVER_POLL_MS);
    }
  } finally {
    if (owners.get(id) === rec && rec.mark === "handover") {
      rec.mark = "";
      save();
      kit(id, `K.endHandover() && K.badge("active", ${JSON.stringify(color)})`).catch(() => {});
    }
  }
}

async function nameGroup(agent, p) {
  const title = typeof p.title === "string" ? p.title.trim().slice(0, 40) : "";
  if (!title) throw new Error("title is required");
  const a = agents.get(agent) || {};
  a.group = title;
  agents.set(agent, a);
  for (const gid of Object.values(groups.get(agent) || {})) {
    await chrome.tabGroups.update(gid, { title }).catch(() => {});
  }
  save();
  return {};
}

function stopAgent(agent) {
  if (stopped.has(agent)) return;
  stopped.set(agent, Date.now());
  save();
}

// ---- browser-level CDP, emulated ----

async function browserCall(c, m, agent) {
  const p = m.params || {};
  switch (m.method) {
    case "Target.getTargets":
      return { targetInfos: await pageTargets() };
    case "Target.attachToTarget": {
      await ensureAttached(p.targetId);
      noteUse(p.targetId, agent);
      if (!conns.has(c)) conns.set(c, new Set());
      conns.get(c).add(p.targetId);
      return { sessionId: p.targetId };
    }
    case "Target.detachFromTarget": {
      // The tab stays attached for other connections; the idle timer
      // releases it.
      const id = p.sessionId || p.targetId;
      if (conns.has(c)) conns.get(c).delete(id);
      return {};
    }
    case "Target.createTarget": {
      const { id, tabId } = await createTab(p.url || "about:blank", p.windowId, p.winuseGroup, agent);
      owners.set(id, { tabId, agent, created: true, implicit: false, mark: "" });
      save();
      return { targetId: id };
    }
    case "Target.closeTarget": {
      const rec = owners.get(p.targetId);
      if (rec && rec.agent !== agent) throw ownedError(rec);
      const tab = await tabFor(p.targetId);
      await chrome.tabs.remove(tab.id);
      return { success: true };
    }
  }
  throw new BridgeError(CODE_REFUSED, `${m.method} is not available through the winuse extension.`);
}

// pageTargets lists real tabs in tab-strip order (window by window). The
// extra tabId, windowId and active fields let winuse map a browser window
// to its tabs, and owner, ownerName and mark name the Agent that holds a
// tab; CDP clients ignore unknown fields.
async function pageTargets() {
  const [targets, tabs] = await Promise.all([chrome.debugger.getTargets(), chrome.tabs.query({})]);
  const byId = new Map(tabs.map((t) => [t.id, t]));
  return targets
    .filter((t) => t.type === "page" && t.tabId !== undefined && byId.has(t.tabId))
    .sort((a, b) => {
      const ta = byId.get(a.tabId);
      const tb = byId.get(b.tabId);
      return ta.windowId - tb.windowId || ta.index - tb.index;
    })
    .map((t) => {
      const tab = byId.get(t.tabId);
      const info = {
        targetId: t.id,
        type: "page",
        title: t.title,
        url: t.url,
        attached: t.attached,
        tabId: tab.id,
        windowId: tab.windowId,
        active: tab.active,
      };
      const rec = owners.get(t.id);
      if (rec) {
        info.owner = rec.agent;
        info.ownerName = style(rec.agent).name;
        if (rec.mark) info.mark = rec.mark;
      }
      return info;
    });
}

async function tabFor(targetId) {
  const t = (await chrome.debugger.getTargets()).find((x) => x.id === targetId);
  if (!t || t.tabId === undefined) throw new Error(`no tab with target id ${targetId}`);
  return chrome.tabs.get(t.tabId);
}

// targetOfTab is a tab's target id, which appears a moment after the tab.
async function targetOfTab(tabId) {
  for (let i = 0; i < 50; i++) {
    const t = (await chrome.debugger.getTargets()).find((x) => x.tabId === tabId);
    if (t) return t.id;
    await sleep(50);
  }
  return "";
}

// listWindows reports every browser window's bounds (DIPs) and state, so
// winuse can tell which window a desktop Window is: the extension cannot
// use Browser.getWindowForTarget. It only reads chrome.windows.
async function listWindows() {
  const wins = await chrome.windows.getAll({ windowTypes: ["normal", "popup", "app"] });
  return {
    windows: wins.map((w) => ({ windowId: w.id, left: w.left, top: w.top, width: w.width, height: w.height, state: w.state })),
  };
}

// activateTab makes a tab the selected one in its window. It never focuses
// or raises the window: the windows API is never called.
async function activateTab(p) {
  const tab = await tabFor(p.targetId);
  await chrome.tabs.update(tab.id, { active: true });
  return {};
}

// navigateTab opens a URL in a tab. winuse uses it on a tab that shows a
// browser page (chrome://newtab/), where chrome.debugger cannot attach, so
// Page.navigate cannot reach it. Only the url changes: the selected tab,
// the window's focus and its place in the z-order stay as they are.
async function navigateTab(p) {
  if (typeof p.url !== "string" || p.url === "") throw new Error("url is required");
  const tab = await tabFor(p.targetId);
  await chrome.tabs.update(tab.id, { url: p.url });
  return {};
}

// holdTab marks a tab an agent works in while the user looks at another
// one (ADR 0017): the browser must not discard it, and the tabs it opens
// are guarded. The tab's own autoDiscardable is remembered for the release.
async function holdTab(p) {
  const tab = await tabFor(p.targetId);
  if (!held.has(tab.id)) held.set(tab.id, { targetId: p.targetId, discardable: tab.autoDiscardable !== false });
  await chrome.tabs.update(tab.id, { autoDiscardable: false });
  actingIn.set(tab.windowId, { tabId: tab.id, until: Date.now() + ACTING_MS });
  // The service worker may have started after the user's last switch:
  // note the tab selected now, the one a guarded new tab gives way to.
  const [now] = await chrome.tabs.query({ active: true, windowId: tab.windowId });
  const s = selected.get(tab.windowId) || [];
  if (now && s[1] !== now.id) selected.set(tab.windowId, [s[1], now.id]);
  return {};
}

async function releaseTab(p) {
  const tab = await tabFor(p.targetId);
  unhold(tab.id);
  return {};
}

// unhold gives a held tab its own autoDiscardable back.
function unhold(tabId) {
  const h = held.get(tabId);
  if (!h) return;
  held.delete(tabId);
  chrome.tabs.update(tabId, { autoDiscardable: h.discardable }).catch(() => {});
}

// unholdTarget releases the held tab of a target id (its debugger
// detached).
function unholdTarget(targetId) {
  for (const [tabId, h] of [...held]) {
    if (h.targetId === targetId) unhold(tabId);
  }
}

// ownerOfTab is the owner record of a tab id, with its target id.
function ownerOfTab(tabId) {
  for (const [id, rec] of owners) {
    if (rec.tabId === tabId) return { id, rec };
  }
  return null;
}

// A tab opened from an Agent's tab is that Agent's too. A held tab's new
// tab is also kept from taking the user's place: the user's tab is
// selected again, the new tab joins its opener's group, and a popup window
// it opened in is minimized.
chrome.tabs.onCreated.addListener(async (tab) => {
  inherit(tab);
  const openerId = openerOf(tab);
  if (openerId === undefined) return;
  // A tab opened from the tab the user is looking at is theirs to follow,
  // even when an agent held that tab once (the new tab may already be the
  // selected one here).
  const s = selected.get(tab.windowId) || [];
  if (s[1] === openerId || (s[1] === tab.id && s[0] === openerId)) return;
  spawned.set(tab.id, Date.now());
  if (tab.active) keepUsersTab(tab.windowId, tab.id);
  await adopt(tab, openerId);
});

async function inherit(tab) {
  if (tab.openerTabId === undefined) return;
  await restored;
  const from = ownerOfTab(tab.openerTabId);
  if (!from || from.rec.mark) return;
  const id = await targetOfTab(tab.id);
  if (!id || owners.has(id)) return;
  owners.set(id, { tabId: tab.id, agent: from.rec.agent, created: true, implicit: false, mark: "" });
  save();
}

// openerOf is the held tab a new tab came from: its opener when that is
// held, else, for a tab with no opener and a site's URL, the held tab a
// command is running on in its window. A tab the user opens (Ctrl+T shows
// a browser page) or one opened from a tab no agent holds is nobody's.
function openerOf(tab) {
  if (tab.openerTabId !== undefined) return held.has(tab.openerTabId) ? tab.openerTabId : undefined;
  const a = actingIn.get(tab.windowId);
  const url = tab.pendingUrl || tab.url || "";
  if (!a || Date.now() > a.until || !held.has(a.tabId) || !/^(https?|file|data|blob):/i.test(url)) return undefined;
  return a.tabId;
}

// adopt puts a tab a held tab opened in its opener's group, or minimizes
// the popup window it opened in. Best effort: the Action's note names it.
async function adopt(tab, openerId) {
  try {
    const opener = await chrome.tabs.get(openerId);
    if (opener.windowId === tab.windowId && opener.groupId >= 0) {
      await chrome.tabs.group({ tabIds: [tab.id], groupId: opener.groupId });
      return;
    }
    const w = await chrome.windows.get(tab.windowId);
    if (w.type === "popup") await chrome.windows.update(tab.windowId, { state: "minimized" });
  } catch (_) {}
}

// adoptTab is Winuse.adoptTab: winuse found a tab an Action on a held tab
// opened that the guard missed, and selected the user's tab again; the
// new tab joins its opener's group.
async function adoptTab(p) {
  const tab = await tabFor(p.targetId);
  const opener = await tabFor(p.openerId);
  await adopt(tab, opener.id);
  return {};
}

chrome.tabs.onActivated.addListener(({ tabId, windowId }) => {
  const at = spawned.get(tabId);
  if (at !== undefined && Date.now() - at < SPAWN_GUARD_MS) {
    keepUsersTab(windowId, tabId);
    return;
  }
  const s = selected.get(windowId) || [];
  selected.set(windowId, [s[1], tabId]);
});

chrome.tabs.onRemoved.addListener(async (tabId, info) => {
  spawned.delete(tabId);
  held.delete(tabId);
  if (info && info.isWindowClosing) selected.delete(info.windowId);
  await restored;
  const o = ownerOfTab(tabId);
  if (o) {
    owners.delete(o.id);
    lastAct.delete(o.id);
    save();
  }
});

// keepUsersTab selects again the tab the user had selected in a window
// before a held tab's new tab took its place. Only the selection inside
// the window changes; the window is never focused.
function keepUsersTab(windowId, tabId) {
  const s = selected.get(windowId) || [];
  const back = s[1] === tabId ? s[0] : s[1];
  if (back === undefined || back === tabId) return;
  chrome.tabs.update(back, { active: true }).catch(() => {});
}

// The colours chrome.tabGroups accepts.
const GROUP_COLORS = ["grey", "blue", "red", "yellow", "green", "pink", "purple", "cyan", "orange"];

// tabGroupFor is the group an agent tab joins: the one winuse names in
// winuseGroup (its Agent's name and the colour nearest its Agent Cursor's,
// browser-ux 10), or the title winuse tab group gave it, else the default
// blue "winuse" group.
function tabGroupFor(g, agent) {
  const renamed = (agents.get(agent) || {}).group;
  const title = renamed || (g && typeof g.title === "string" && g.title.trim() ? g.title.trim().slice(0, 40) : GROUP_TITLE);
  const color = g && GROUP_COLORS.includes(g.color) ? g.color : "blue";
  return { title, color };
}

// createTab opens agent tabs in the background, in their Agent's tab
// group, so an agent never takes over the tab the user is looking at and
// each Agent's tabs stay together. A windowId (winuse tab new) opens it in
// that window; without one the browser picks its last focused window.
// Neither focuses the window.
async function createTab(url, windowId, winuseGroup, agent) {
  const props = { url, active: false };
  if (Number.isInteger(windowId)) props.windowId = windowId;
  const tab = await chrome.tabs.create(props);
  try {
    await joinGroup(tab, tabGroupFor(winuseGroup, agent), agent);
  } catch (_) {
    // grouping is cosmetic; a browser without tab groups still gets the tab
  }
  const id = await targetOfTab(tab.id);
  if (!id) throw new Error("tab created but its target id never appeared");
  return { id, tabId: tab.id };
}

// joinGroup puts an Agent's new tab in the group its tabs have in that
// window, else in a group with its title and colour, else in a new one.
async function joinGroup(tab, want, agent) {
  const mine = groups.get(agent) || {};
  const known = mine[tab.windowId];
  if (known !== undefined) {
    try {
      await chrome.tabs.group({ tabIds: [tab.id], groupId: known });
      return;
    } catch (_) {
      // the user closed or ungrouped it: a group is found or made below
    }
  }
  const [group] = await chrome.tabGroups.query({ title: want.title, color: want.color, windowId: tab.windowId });
  let gid;
  if (group) {
    gid = group.id;
    await chrome.tabs.group({ tabIds: [tab.id], groupId: gid });
  } else {
    gid = await chrome.tabs.group({ tabIds: [tab.id], createProperties: { windowId: tab.windowId } });
    await chrome.tabGroups.update(gid, want);
  }
  mine[tab.windowId] = gid;
  groups.set(agent, mine);
  save();
}

// ---- page and child sessions ----

function noteUse(targetId, agent) {
  if (!usedBy.has(targetId)) usedBy.set(targetId, new Set());
  usedBy.get(targetId).add(agent);
}

async function sessionCall(m, agent) {
  const parent = children.get(m.sessionId);
  const tab = parent || m.sessionId;
  noteUse(tab, agent);
  if (acting(m.method)) await mayAct(tab, agent);
  if (parent) {
    // A child session lives on its tab's debugger connection (Chrome 125+).
    if (!attached.has(parent)) throw new Error(`the frame session ${m.sessionId} was detached`);
    touch(parent);
    return command({ targetId: parent, sessionId: m.sessionId }, m, agent);
  }
  // winuse may outlive an idle detach, so attach again transparently.
  await ensureAttached(tab);
  if (m.method === "Input.dispatchMouseEvent") await cursorTo(tab, agent, m.params || {});
  if (m.method === "Page.captureScreenshot" && kitTabs.has(tab)) return captureClean(tab, m, agent);
  const result = await command({ targetId: tab }, m, agent);
  refreshBadge(tab, false);
  return result;
}

async function command(target, m, agent) {
  try {
    return await chrome.debugger.sendCommand(target, m.method, m.params || {});
  } catch (e) {
    if (stopped.has(agent)) throw stoppedError(agent);
    throw debuggerError(e, m.method);
  }
}

// captureClean takes a screenshot without winuse's cursor, badge bar or
// hand-over bar in it.
async function captureClean(tab, m, agent) {
  await within(kit(tab, "K.hide(true)"), 500, "the page").catch(() => {});
  try {
    return await command({ targetId: tab }, m, agent);
  } finally {
    kit(tab, "K.hide(false)").catch(() => {});
  }
}

async function ensureAttached(targetId) {
  if (!targetId) throw new Error("targetId is required");
  if (!attached.has(targetId)) {
    try {
      await within(chrome.debugger.attach({ targetId }, "1.3"), DEBUGGER_WAIT_MS, "chrome.debugger.attach");
    } catch (e) {
      // Already attached by us (a previous worker life) is fine.
      const text = errorText(e);
      if (!/already attached/i.test(text) || /another debugger/i.test(text)) throw debuggerError(e, "");
    }
    attached.set(targetId, null);
    updateBadge();
  }
  touch(targetId);
}

// touch restarts the idle timer: a tab nobody has driven for a while is
// released, which also takes the "started debugging" bar away.
function touch(targetId) {
  clearTimeout(attached.get(targetId));
  attached.set(targetId, setTimeout(() => idle(targetId), IDLE_DETACH_MS));
}

// idle releases a tab nobody drove for IDLE_DETACH_MS. An Agent's claim of
// a tab it only acted in ends with it, and its badge goes.
async function idle(targetId) {
  const rec = owners.get(targetId);
  if (rec && rec.implicit && !rec.mark) {
    owners.delete(targetId);
    save();
    await within(kit(targetId, "K.clear()"), 1000, "the page").catch(() => {});
  }
  detach(targetId);
}

function detach(targetId) {
  if (!attached.has(targetId)) return;
  clearTimeout(attached.get(targetId));
  forgetTab(targetId);
  chrome.debugger.detach({ targetId }).catch(() => {});
  updateBadge();
}

function forgetTab(targetId) {
  attached.delete(targetId);
  usedBy.delete(targetId);
  kitContexts.delete(targetId);
  kitTabs.delete(targetId);
  unholdTarget(targetId);
  dropChildren(targetId);
}

function detachAll() {
  for (const id of [...attached.keys()]) detach(id);
}

// dropChildren forgets a tab's child sessions and tells every connection
// on that tab, so their pending calls fail at once.
function dropChildren(tabId) {
  for (const [sid, parent] of [...children]) {
    if (parent !== tabId) continue;
    children.delete(sid);
    forward(tabId, { method: "Target.detachedFromTarget", params: { sessionId: sid }, sessionId: tabId });
  }
}

function forward(tabId, msg) {
  for (const [c, targets] of conns) {
    if (targets.has(tabId)) send(c, msg);
  }
}

chrome.debugger.onEvent.addListener((source, method, params) => {
  const tabId = source.targetId;
  if (!tabId) return;
  // A child's events carry the child's session id; the tab's own carry
  // the tab's target id (which is its session id here).
  const sessionId = source.sessionId || tabId;
  if (method === "Target.attachedToTarget" && params && params.sessionId) {
    children.set(params.sessionId, tabId);
  } else if (method === "Target.detachedFromTarget" && params && params.sessionId) {
    children.delete(params.sessionId);
  }
  forward(tabId, { method, params, sessionId });
});

// The user's Cancel on the debugging bar detaches every tab with the
// reason canceled_by_user: each Agent that worked in one is stopped, and
// winuse does not attach again for it until it claims a tab explicitly.
chrome.debugger.onDetach.addListener(async (source, reason) => {
  const id = source.targetId;
  if (id) {
    const who = new Set(usedBy.get(id) || []);
    clearTimeout(attached.get(id));
    forgetTab(id);
    if (reason === "canceled_by_user") {
      await restored;
      const rec = owners.get(id);
      if (rec) who.add(rec.agent);
      for (const a of who) stopAgent(a);
    }
    forward(id, { method: "Target.detachedFromTarget", params: { sessionId: id, targetId: id, reason } });
  }
  updateBadge();
});

// ---- the page kit: the in-page cursor, the favicon badge, the hand-over bar ----

let kitSource = "";

async function kitCode() {
  if (!kitSource) kitSource = await (await fetch(chrome.runtime.getURL("pagekit.js"))).text();
  return kitSource;
}

// kitContext is the kit's isolated world in the tab's main frame, made
// once per document: the page's scripts cannot see or reach it.
async function kitContext(targetId) {
  const known = kitContexts.get(targetId);
  if (known !== undefined) return known;
  const { frameTree } = await chrome.debugger.sendCommand({ targetId }, "Page.getFrameTree", {});
  const { executionContextId } = await chrome.debugger.sendCommand({ targetId }, "Page.createIsolatedWorld", {
    frameId: frameTree.frame.id,
    worldName: KIT_WORLD,
  });
  kitContexts.set(targetId, executionContextId);
  return executionContextId;
}

// kit runs an expression over the tab's kit (K), injecting the kit first
// when the document has none. It needs the tab attached; it never attaches.
async function kit(targetId, expr) {
  if (!attached.has(targetId)) return undefined;
  for (let attempt = 0; ; attempt++) {
    try {
      const contextId = await kitContext(targetId);
      const run = (source) =>
        chrome.debugger.sendCommand({ targetId }, "Runtime.evaluate", {
          expression: source,
          contextId,
          awaitPromise: true,
          returnByValue: true,
        });
      const call = `(async (K) => (${expr}))(globalThis.__winuseKit)`;
      let r = await run(`globalThis.__winuseKit ? ${call} : ${JSON.stringify(KIT_MISSING)}`);
      if (r.result && r.result.value === KIT_MISSING) {
        await run(await kitCode());
        r = await run(call);
      }
      kitTabs.add(targetId);
      return r.result ? r.result.value : undefined;
    } catch (e) {
      // A navigation took the world with the old document: make it again.
      kitContexts.delete(targetId);
      if (attempt > 0) throw e;
    }
  }
}

// cursorTo shows a mouse event in the page: the Agent's cursor glides to
// it, and the event waits for the cursor to arrive, CURSOR_WAIT_MS at
// most. Events of one gesture follow without gliding.
async function cursorTo(targetId, agent, p) {
  if (p.type !== "mouseMoved" && p.type !== "mousePressed" && p.type !== "mouseWheel") return;
  if (typeof p.x !== "number" || typeof p.y !== "number") return;
  const now = Date.now();
  const quick = now - (lastMouse.get(targetId) || 0) < GESTURE_MS;
  lastMouse.set(targetId, now);
  const { color } = style(agent);
  const call = `K.move(${p.x}, ${p.y}, ${p.type === "mousePressed"}, ${JSON.stringify(color)}, ${quick})`;
  await within(kit(targetId, call), CURSOR_WAIT_MS, "the cursor").catch(() => {});
}

// refreshBadge draws the badge of an owned tab again when its document
// lost it (a navigation), at most every BADGE_CHECK_MS unless now.
function refreshBadge(targetId, now) {
  const rec = owners.get(targetId);
  if (!rec) return;
  const at = Date.now();
  if (!now && at - (badgeChecked.get(targetId) || 0) < BADGE_CHECK_MS) return;
  badgeChecked.set(targetId, at);
  const state = rec.mark === "handover" ? "handover" : "active";
  kit(targetId, `K.badge(${JSON.stringify(state)}, ${JSON.stringify(style(rec.agent).color)})`).catch(() => {});
}

// ---- downloads ----

const downloads = new Set(); // the download ids reported to winuse

// agentDownload reports whether a download comes from an Agent's work: one
// that starts shortly after an Agent acted in a tab. The user's own
// downloads stay theirs.
function agentDownload() {
  if (seenConns.size === 0) return false;
  const now = Date.now();
  for (const at of lastAct.values()) {
    if (now - at < DOWNLOAD_AFTER_ACT_MS) return true;
  }
  return false;
}

function nameFromURL(url) {
  try {
    return decodeURIComponent(new URL(url).pathname.split("/").pop() || "") || "download";
  } catch (_) {
    return "download";
  }
}

chrome.downloads.onCreated.addListener((d) => {
  if (!agentDownload()) return;
  downloads.add(d.id);
  const name = String(d.filename || "").split(/[\\/]/).pop() || nameFromURL(d.finalUrl || d.url);
  broadcast({ method: "Browser.downloadWillBegin", params: { guid: `ext-${d.id}`, url: d.finalUrl || d.url, suggestedFilename: name } });
});

chrome.downloads.onChanged.addListener(async (delta) => {
  if (!downloads.has(delta.id) || !delta.state) return;
  const state = delta.state.current;
  if (state !== "complete" && state !== "interrupted") return;
  downloads.delete(delta.id);
  const [d] = await chrome.downloads.search({ id: delta.id }).catch(() => []);
  const params = {
    guid: `ext-${delta.id}`,
    state: state === "complete" ? "completed" : "canceled",
    receivedBytes: d ? d.bytesReceived : 0,
    totalBytes: d ? d.totalBytes : 0,
  };
  if (state === "complete" && d) params.filePath = d.filename;
  broadcast({ method: "Browser.downloadProgress", params });
});

// ---- on/off switch and badge ----

async function setPaused(on) {
  paused = on;
  await chrome.storage.local.set({ paused: on });
  if (on) detachAll();
  updateBadge();
}

chrome.action.onClicked.addListener(() => setPaused(!paused));

function updateBadge() {
  if (pendingReload && attached.size === 0) {
    pendingReload = false;
    setTimeout(() => chrome.runtime.reload(), 100);
  }
  let text = "";
  let color = "#5f6368";
  let title;
  if (paused) {
    text = "OFF";
    title = "winuse is off. Click to let winuse drive this browser.";
  } else if (!port) {
    text = "!";
    color = "#d93025";
    title = `winuse cannot reach its native host: ${lastError}\nRun: winuse browser ext install`;
  } else if (attached.size > 0) {
    text = String(attached.size);
    color = "#1a73e8";
    title = `winuse is driving ${attached.size} tab(s). Click to turn it off.`;
  } else if (stopped.size > 0) {
    text = "STOP";
    const names = [...stopped.keys()].map((a) => style(a).name).join(", ");
    title = `You stopped ${names} with Cancel. An agent goes on only after it claims a tab again. Click to turn winuse off.`;
  } else {
    title = "winuse is on and idle. Click to turn it off.";
  }
  chrome.action.setBadgeText({ text });
  chrome.action.setBadgeBackgroundColor({ color });
  chrome.action.setTitle({ title });
}

// ---- lifecycle ----

// The open native port keeps this worker alive (Chrome 105+), but the
// browser stops a worker that does not answer it for about 30 s, as when
// its low-priority process is starved of CPU, and only the alarm starts it
// again. An unpacked extension's alarm may fire every 6 s; a packed one's
// is held to 30 s.
chrome.runtime.onStartup.addListener(connect);
chrome.runtime.onInstalled.addListener(connect);
chrome.alarms.create("reconnect", { periodInMinutes: 0.1 });
chrome.alarms.onAlarm.addListener(connect);
connect();
