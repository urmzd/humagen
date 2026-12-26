import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// The guide that makes a knowledge base (DES-200), in a DOM process of its own.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
await loadTests(["/src/corpus-setup.dom.test.tsx"]);
