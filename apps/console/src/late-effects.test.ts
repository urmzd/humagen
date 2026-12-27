import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// A process of its own: React's effects run 20 ms late in it, as they do on a
// busy machine. React takes setImmediate as it loads, so this comes first.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
globalThis.setImmediate = ((run: () => void) =>
  setTimeout(run, 20)) as unknown as typeof setImmediate;
await loadTests(["/src/late-effects.dom.test.tsx"]);
