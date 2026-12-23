import { run, Stopped, WinuseError } from "winuse";

for (const command of ["press-esc", "version"]) {
  await run(command).catch((e) => e instanceof Stopped && !(e instanceof WinuseError) && console.log(e.code, e.exit));
}
await run("version");
console.log("not reached");
