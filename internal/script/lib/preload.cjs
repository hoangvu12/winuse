"use strict";

const { registerHooks } = require("node:module");
const { join } = require("node:path");
const { pathToFileURL } = require("node:url");

if (!registerHooks) {
  console.error(`winuse: winuse run needs Node 22.15 or newer, and ${process.execPath} is ${process.version}`);
  process.exit(1);
}

const url = pathToFileURL(join(__dirname, "winuse.cjs")).href;
registerHooks({
  resolve: (specifier, context, next) => (specifier === "winuse" ? { url, format: "commonjs", shortCircuit: true } : next(specifier, context)),
});
