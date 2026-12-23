import { launch, run, window, windows, WinuseError } from "winuse";

async function attempt(call) {
  try {
    console.log(String(await call()));
  } catch (e) {
    if (!(e instanceof WinuseError)) throw e;
    console.log([e.code, e.message, e.hint.replaceAll("\n", "/"), e.delivery, e.retry, e.exit, e.out].join("|"));
  }
}

const w = await window({ app: "Notepad", title: "TWO" });
console.log(w.ref, w.app, w.title);
console.log((await window({ id: 7 })).title, String(await launch("notepad.exe", "--minimized")), (await windows()).length);
await attempt(() => window("Notepad"));
await attempt(() => window({ title: "nothing" }));
const [e] = await w.find({ role: "edit", name: "Tên", limit: 2 });
console.log(e.index, e.role, e.name, e.id, e.value, e.states[0]);
await attempt(() => w.click(e, "--button", "right"));
await attempt(() => w.setValue(e, "--observe", "--headed"));
await attempt(() => w.typeText("xin chào", "--into", "name:Tên"));
await attempt(() => w.pressKey("Return"));
await attempt(() => w.scroll(e, "down", 3));
await attempt(() => w.secondaryAction("id:ten", "Expand", "--observe"));
await attempt(() => w.invokeMenu("File", "Save"));
await attempt(() => w.wait("text", "xong"));
await attempt(() => w.state("--interactive"));
await attempt(() => w.read());
await attempt(() => w.navigate("https://x.test/", "--wait", "none"));
console.log((await w.eval("x")).n[2], await w.screenshot());
const tab = await w.newTab("https://x.test/");
await attempt(() => tab.click(5));
await attempt(() => tab.screenshot());
await attempt(() => tab.close());
await attempt(() => w.close());
await attempt(() => run("fail"));
await attempt(() => run("die"));
await attempt(() => run("version"));
