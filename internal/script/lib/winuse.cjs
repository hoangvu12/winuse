"use strict";

const { spawn } = require("node:child_process");
const { createInterface } = require("node:readline");

function describe(target, error, exit, out) {
  const { code = "", hint = "", delivery = "", retry = "" } = error;
  Object.assign(target, { name: target.constructor.name, code, hint, delivery, retry, exit, out });
}

/** A winuse command failed: code, message, hint, delivery, retry, exit and out. */
class WinuseError extends Error {
  constructor(error, exit = 1, out = "") {
    super(error.message);
    describe(this, error, exit, out);
  }
}

/** The user pressed Esc. Every later call rejects with it too; let the script end. */
class Stopped extends Error {
  constructor(error, exit = 130, out = "") {
    super(error.message);
    describe(this, error, exit, out);
  }
}

process.on("uncaughtExceptionMonitor", (error) => {
  if (!(error instanceof Stopped)) return;
  process.once("uncaughtException", () => {
    process.stderr.write(`winuse: ${error.message} [${error.code}]\nhint: ${error.hint}\n`, () => {
      process.stdout.write("", () => process.exit(130));
    });
  });
});

const waiting = [];
let session;

function start() {
  session = spawn(process.env.WINUSE_EXE || "winuse", ["session"], { stdio: ["pipe", "pipe", "inherit"] });
  session.stdin.on("error", () => {});
  session.on("error", (error) => end(error.message));
  session.on("close", (code) => end(`exit code ${code}`));
  createInterface({ input: session.stdout }).on("line", (line) => {
    waiting.shift()(JSON.parse(line));
    if (waiting.length === 0) holdOpen(false);
  });
}

function holdOpen(open) {
  for (const handle of [session, session.stdin, session.stdout]) open ? handle.ref() : handle.unref();
}

let ended;

function end(why) {
  ended ??= why;
  for (const answer of waiting.splice(0)) answer(null);
}

/** Run one winuse command line and resolve to its whole JSON answer. */
async function request(...args) {
  if (!session) start();
  const answer = ended ? null : await new Promise((resolve) => {
    if (waiting.push(resolve) === 1) holdOpen(true);
    session.stdin.write(JSON.stringify({ id: null, args: args.map(String) }) + "\n");
  });
  if (!answer) {
    throw new WinuseError({
      code: "SESSION_ENDED",
      message: `the winuse session ended with ${ended} before it answered ${args[0] ?? "the request"}`,
      hint: "what it printed on stderr says why; the command may have run, so read the Window before repeating it in a new script run",
      delivery: "delivery_uncertain",
      retry: "unsafe",
    });
  }
  if (!answer.ok) throw new (answer.exit === 130 ? Stopped : WinuseError)(answer.error, answer.exit, answer.out);
  return answer;
}

/** Run one winuse command line and resolve to the text it prints. */
async function run(...args) {
  return (await request(...args)).out;
}

/** One Element find returned. Pass it wherever an Element Index goes. */
class Element {
  constructor(found) {
    Object.assign(this, found);
  }
  toString() {
    return String(this.index);
  }
}

/** A Window, or one Tab of a browser Window (tab is then set). */
class Window {
  constructor(id, app, title, tab) {
    Object.assign(this, { id, app, title, tab, ref: tab ? `${id}:${tab}` : id });
  }
  toString() {
    return this.ref;
  }
  run(command, ...args) {
    return run(command, this, ...args);
  }
  state(...flags) {
    return this.run("get-window-state", ...flags);
  }
  async find(filters = {}, ...flags) {
    const given = Object.entries(filters).flatMap(([key, value]) => (value == null ? [] : [`--${key}`, value]));
    const { elements = [] } = await request("find", this, ...given, ...flags);
    return elements.map((found) => new Element(found));
  }
  click(target, ...flags) {
    return this.run("click", target, ...flags);
  }
  setValue(target, value, ...flags) {
    return this.run("set-value", ...flags, target, "--", value);
  }
  typeText(text, ...flags) {
    return this.run("type-text", ...flags, text);
  }
  pressKey(key, ...flags) {
    return this.run("press-key", key, ...flags);
  }
  scroll(target, ...args) {
    return this.run("scroll", target, ...args);
  }
  secondaryAction(target, action, ...flags) {
    return this.run("perform-secondary-action", target, action, ...flags);
  }
  invokeMenu(...path) {
    return this.run("invoke-menu", path.join(" > "));
  }
  wait(...args) {
    return this.run("wait", ...args);
  }
  read(...flags) {
    return this.run("read", ...flags);
  }
  async eval(expression, ...flags) {
    return (await request("eval", this, expression, ...flags)).value;
  }
  navigate(url, ...flags) {
    return this.run("navigate", url, ...flags);
  }
  /** Take a screenshot and resolve to the path of its file. */
  async screenshot(...flags) {
    const out = await this.state("--screenshot", ...flags);
    const path = [...out.matchAll(/^Screenshot: (.+) \(\d+x\d+ px/gm)].at(-1)?.[1];
    if (path) return path;
    throw new WinuseError({
      code: "NO_SCREENSHOT",
      message: [...out.matchAll(/^Note: (no screenshot .+)/gm)].at(-1)[1],
      hint: "a hidden Tab sometimes gives none: try again, or go on without it",
      delivery: "not_delivered",
      retry: "safe",
    }, 1, out);
  }
  /** Open a Tab of your own in this browser Window and resolve to it. */
  async newTab(url, ...flags) {
    const out = await run("tab", "new", this.id, url, ...flags);
    return new Window(this.id, this.app, "", out.split(/\s+/)[1]);
  }
  /** Close the Tab, or ask the Window to close. */
  close() {
    return this.tab ? run("tab", "close", this.id, this.tab) : this.run("close-window");
  }
}

function windowsIn(out) {
  return [...out.matchAll(/^(\d+)\t([^\t\n]*)\t(.*)$/gm)].map(([, id, app, title]) => new Window(id, app, title));
}

function asQuery(query) {
  return typeof query === "object" ? query : { app: query };
}

/** List the visible Windows, of one App and with title in their title when given. */
async function windows(query = {}) {
  const { app, title } = asQuery(query);
  const listed = windowsIn(await run("list-windows", ...(app == null ? [] : ["--app", app])));
  return listed.filter((w) => title == null || w.title.toLowerCase().includes(title.toLowerCase()));
}

/** Resolve to the one Window that matches; several matches, or none, reject with a WinuseError. */
async function window(query = {}) {
  const { app, title, id } = asQuery(query);
  if (id != null) return windowsIn(await run("get-window", id))[0];
  const found = await windows({ app, title });
  if (found.length === 1) return found[0];
  const given = Object.entries({ app, title }).filter(([, value]) => value != null);
  const listed = (found.length ? found : await windows()).map((w) => `${w.id}\t${w.app}\t${w.title}`);
  throw new WinuseError({
    code: found.length ? "AMBIGUOUS_TARGET" : "NOT_FOUND",
    message: `${found.length || "no"} Windows match ${given.map(([key, value]) => `${key} "${value}"`).join(" and ") || "no filter"}`,
    hint: `pass the id of one of these:\n${listed.join("\n")}`,
    delivery: "not_delivered",
    retry: "safe",
  });
}

/** Start an App and resolve to the Window it opened. */
async function launch(app, ...flags) {
  return windowsIn(await run("launch-app", app, ...flags))[0];
}

module.exports = { run, request, windows, window, launch, Window, Element, WinuseError, Stopped };
