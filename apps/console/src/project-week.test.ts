import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// RFC 0019 slice 5 in the console, in a process of its own: Weekly Update in
// a project's Scheduled sheet, the Weekly Brief example on Automations, and the
// schedule form's zone, runs a day and quick picks.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
await loadTests(["/src/project-week.dom.test.tsx"]);
