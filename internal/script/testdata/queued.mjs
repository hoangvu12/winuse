import { run } from "winuse";

const order = [];
await Promise.all(["a", "b", "c", "fail", "d"].map((command) => run(command).then((out) => order.push(`${command}=${out}`), () => order.push(`${command} rejected`))));
console.log(order.join());
run("e").then(console.log);
