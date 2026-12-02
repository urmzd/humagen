import { GlobalRegistrator } from "@happy-dom/global-registrator";
import { loadTests } from "./testload.ts";

// Send on Home and the conversation it opens, in a process of their own:
// they replace the conversation's code reader and the connection's data saving.
GlobalRegistrator.register({ url: "http://localhost:5173/" });
await loadTests(["/src/send-opens-chat.dom.test.tsx"]);
