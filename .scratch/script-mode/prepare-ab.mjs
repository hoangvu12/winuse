// node .scratch/script-mode/prepare-ab.mjs, from the repo root.
// Exports arm A (HEAD's code with origin/main's skill) to a temp folder,
// builds it to check that it compiles, and prints the run commands. It never starts a run.
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const git = (...args) => execFileSync("git", args, { maxBuffer: 1 << 28 });
if (git("status", "--porcelain", "--", "skills", "cmd", "internal", "tasksuite").length) {
  throw new Error("commit first: arm A is HEAD, arm B is the working tree");
}
const armA = mkdtempSync(join(tmpdir(), "winuse-arm-a-"));
const unpack = (ref, ...paths) =>
  execFileSync("tar", ["-xf", "-"], { cwd: armA, input: git("archive", ref, ...paths) });
unpack("HEAD");
rmSync(join(armA, "skills", "winuse"), { recursive: true });
unpack("origin/main", "skills/winuse");
execFileSync("go", ["build", "-o", join(armA, "check.exe"), "./cmd/winuse"], { cwd: armA, stdio: "inherit" });

for (const model of ["claude-haiku-5-5", "claude-sonnet-5-6", "claude-opus-5-6"]) {
  console.log(`go run ./cmd/winusetasks run --i-am-the-user --model ${model} --repeats 2 ` +
    `--winuse "${armA}" --skill "${armA}" --label old --b-winuse . --b-skill . --b-label scripts ` +
    `price-list expense-claims stock-sync weekly-summary`);
}
