import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// Day one tells the truth (RFC 0019): Home's readiness, Get Started, its tip, and the
// spend limit it fills in, in a DOM process of their own.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
await loadTests(["/src/get-started.dom.test.tsx"]);
