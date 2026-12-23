import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// Push notifications on a device: turning them on and off, saying it is still
// there, the number on the icon and where a pressed one leads, in a DOM
// process of their own.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
await loadTests(["/src/push.dom.test.tsx"]);
