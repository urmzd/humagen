import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";

// Loaded only when a person connects to a shell. Feed the binary stream
// directly to xterm so a UTF-8 character can straddle websocket frames.
// One that comes back by itself takes the keyboard only if the last one had it.
export function terminal(root: HTMLElement, send: (event: object) => void, focus = true) {
  const term = new Terminal({
    fontSize: 14,
    cursorBlink: false,
    scrollback: 1500,
    allowProposedApi: false,
    allowTransparency: false,
  });
  const fit = new FitAddon();
  term.loadAddon(fit);
  term.open(root);
  let ended = false;
  term.attachCustomKeyEventHandler((event) => {
    // An ended shell takes no input: Tab goes on to Reconnect, and only the
    // keys that scroll what it printed are still the terminal's.
    if (ended) return event.shiftKey && (event.key === "PageUp" || event.key === "PageDown");
    if (event.key === "Escape" && event.shiftKey) {
      event.stopPropagation();
      term.blur();
      return false;
    }
    return true;
  });
  // A paste can exceed one websocket frame. JSON can expand a control
  // character to six bytes, and an astral character must stay intact.
  term.onData((text) => {
    let input = "";
    for (const ch of text) {
      input += ch;
      if (input.length >= 4096) {
        send({ input });
        input = "";
      }
    }
    if (input) send({ input });
  });
  fit.fit();
  send({ cols: term.cols, rows: term.rows });
  term.onResize(({ cols, rows }) => send({ cols, rows }));
  let frame = 0;
  const observer = new ResizeObserver(() => {
    cancelAnimationFrame(frame);
    frame = requestAnimationFrame(() => fit.fit());
  });
  observer.observe(root);
  if (focus) term.focus();
  return {
    receive(data: ArrayBuffer) {
      term.write(new Uint8Array(data));
    },
    // The connection is over. What the shell printed stays to be read.
    end() {
      ended = true;
      term.options.disableStdin = true;
    },
    dispose() {
      observer.disconnect();
      cancelAnimationFrame(frame);
      term.dispose();
    },
  };
}
