// node .scratch/script-mode/used-scripts.mjs <run folder>
// For each task run: how often the agent ran `winuse run`, and whether it read the scripts topic.
import { globSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";

for (const file of globSync("**/harness-stdout.txt", { cwd: process.argv[2] })) {
  const uses = readFileSync(join(process.argv[2], file), "utf8").split("\n")
    .filter((line) => line.startsWith("{")).map((line) => JSON.parse(line))
    .filter((event) => event.type === "assistant")
    .flatMap((event) => event.message.content).filter((block) => block.type === "tool_use")
    .map((block) => block.input);
  const runs = uses.filter((i) => /winuse(\.exe)?["']?\s+run\s/.test(i.command ?? "")).length;
  const read = uses.some((i) => /skill\s+scripts|scripts\.md/.test(`${i.command ?? ""} ${i.file_path ?? ""}`));
  console.log(`${dirname(file)}: ${runs} winuse run, scripts topic ${read ? "read" : "not read"}`);
}
