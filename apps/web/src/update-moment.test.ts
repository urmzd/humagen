import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// When a waiting version is taken (updateMoment.ts), against a DOM.
GlobalRegistrator.register({ url: "http://localhost:5173/conversations/t-1" });
await loadTests(["/src/update-moment.dom.test.tsx"]);
