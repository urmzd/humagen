import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// Materials, the one place for files, deliverables and knowledge, in a DOM
// process of its own.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
await loadTests(["/src/materials-page.dom.test.tsx"]);
