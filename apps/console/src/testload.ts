import { after } from "node:test";
import { createServer } from "vite";
// A failing assert or a log of a DOM node prints a few words, never the DOM.
import "./test-assert.ts";
import "./dom-print.ts";

/**
 * Makes findBy* and waitFor return only once React has run the effects of what
 * they found. React queues effects with setImmediate, and the library waits one
 * setTimeout(0) before it returns. On a busy machine the timer comes first: the
 * test then presses a button before the page's effects have run, and a late
 * effect undoes what the press did. React's turn was queued before this one, so
 * waiting for a turn of the same queue puts the effects first every time.
 */
async function waitForEffects(): Promise<void> {
  // A static render has no DOM, and the library reads the document as it loads.
  if (typeof document === "undefined") return;
  const { configure, getConfig } = await import("@testing-library/react");
  const { asyncWrapper } = getConfig();
  // Kept now: a test may stand in for the timers.
  const turn = globalThis.setImmediate;
  configure({
    asyncWrapper: async (wait) => {
      const found = await asyncWrapper(wait);
      await new Promise<void>((done) => turn(() => done()));
      return found;
    },
  });
}

/**
 * Loads test files through Vite, so they may use JSX and the linked humagen
 * packages. The runner is plain node, which reads .ts but not JSX. Each
 * file's tests register with the node:test run of the file that called this.
 */
export async function loadTests(files: string[]): Promise<void> {
  const server = await createServer({
    configFile: false,
    root: new URL("..", import.meta.url).pathname,
    logLevel: "error",
    appType: "custom",
    resolve: { dedupe: ["react", "react-dom"] },
    // Node reads xterm's CommonJS build, which has no named exports. Vite
    // reads its ES module, as the console's own build does.
    ssr: { noExternal: [/^@xterm\//] },
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true, include: [] },
  });
  try {
    await waitForEffects();
    for (const file of files) await server.ssrLoadModule(file);
  } catch (error) {
    await server.close();
    throw error;
  }
  // Lazy preview modules are imported while tests run, after registration.
  after(() => server.close());
}
