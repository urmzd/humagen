import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// A project's guide (DES-200): one question a screen, in a DOM process of its own.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
await loadTests(["/src/project-setup.dom.test.tsx"]);
