import { defaultCopy } from "@humagen/components";
import { useEffect, useRef, useState } from "react";
import { ApiError, call } from "./api.ts";
import { connection } from "./computer.ts";
import { button, Empty } from "./ui.tsx";

const words = defaultCopy.computers;
type Send = (event: object) => void;

// The image is fitted to the panel by its own aspect ratio. Letterboxing
// belongs to the surrounding panel so clicks never include its margins.
function display(image: HTMLImageElement, send: Send) {
  const events = new AbortController();
  const signal = events.signal;
  let last = 0;
  const pointer = (e: PointerEvent) => {
    if (!e.isPrimary || e.button > 2) return;
    const type = e.type.slice("pointer".length);
    if (type === "move" && e.timeStamp - last < 40) return;
    if (type === "move") last = e.timeStamp;
    if (type === "down") {
      image.focus();
      image.setPointerCapture(e.pointerId);
    }
    const r = image.getBoundingClientRect();
    const x = Math.max(0, Math.min(1279, Math.floor(((e.clientX - r.left) * 1280) / r.width)));
    const y = Math.max(0, Math.min(799, Math.floor(((e.clientY - r.top) * 800) / r.height)));
    send(type === "move" ? { type, x, y } : { type, x, y, button: e.button });
  };
  image.addEventListener("pointermove", pointer, { signal });
  image.addEventListener("pointerdown", pointer, { signal });
  image.addEventListener("pointerup", pointer, { signal });
  image.addEventListener(
    "wheel",
    (e) => {
      e.preventDefault();
      if (e.deltaY) send({ type: "wheel", deltaY: Math.sign(e.deltaY) });
    },
    { signal, passive: false },
  );
  image.addEventListener("contextmenu", (e) => e.preventDefault(), { signal });
  const pressed = new Set<string>();
  const key = (e: KeyboardEvent) => {
    e.stopPropagation();
    e.preventDefault();
    if (e.shiftKey && e.key === "Escape") {
      image.blur();
      return;
    }
    if (e.type === "keydown") pressed.add(e.key);
    else pressed.delete(e.key);
    send({ type: e.type, key: e.key });
  };
  image.addEventListener("keydown", key, { signal });
  image.addEventListener("keyup", key, { signal });
  image.addEventListener(
    "blur",
    () => {
      for (const key of pressed) send({ type: "keyup", key });
      pressed.clear();
    },
    { signal },
  );
  let frame: string | undefined;
  const dispose = () => {
    events.abort();
    image.removeAttribute("src");
    if (frame) URL.revokeObjectURL(frame);
  };
  return {
    receive(data: ArrayBuffer) {
      const previous = frame;
      frame = URL.createObjectURL(new Blob([data], { type: "image/jpeg" }));
      image.src = frame;
      if (previous) URL.revokeObjectURL(previous);
    },
    // A display that is no longer live must not look as if it were.
    end: dispose,
    dispose,
  };
}

// The shell or window ended, and the tab was opened elsewhere. The server
// closes with these; after anything else the same tab is still there.
const closedEnded = 1000;
const closedElsewhere = 4001;
// The computer's image has no display, which asking again does not change.
const closedNoDisplay = 4002;
// A connection this old worked, so the next failure starts counting again.
const settled = 10_000;
// How often the server may let the reader in and the connection still fail
// before it is the environment that cannot do it, not the network.
const maxRefused = 5;
const wait = (tries: number) => Math.min(500 * 2 ** tries, 15_000);

type State =
  | "connecting"
  | "connected"
  | "reconnecting"
  | "ended"
  | "elsewhere"
  | "noDisplay"
  | "disconnected";

/**
 * One connection of a computer. A connection that is lost comes back by
 * itself, to the same shell or window, for as long as the network is away. It
 * does not when that would do harm: a shell that ended would start afresh
 * over its last output, and a tab open elsewhere would be taken back.
 */
export function ComputerStream({
  address,
  tab,
  closeRef,
  onGone,
  onTerminal,
}: {
  address: string;
  tab: string;
  closeRef: { current: (() => void) | null };
  /** The computer no longer takes the reader's connections: it stopped, or their access did. */
  onGone?: () => void;
  /** Opens this computer's terminal, for one that can show nothing else. */
  onTerminal: () => void;
}) {
  // `auto` is a connection that comes back by itself, not one the reader asked for.
  const [attempt, setAttempt] = useState({ n: 0, auto: false });
  const [state, setState] = useState<State>("connecting");
  const consoleRoot = useRef<HTMLDivElement>(null);
  const screen = useRef<HTMLImageElement>(null);
  // Outlives its connection, so a shell's last output can be read after it
  // exits. The next connection replaces it once open: the server replays
  // the shell's recent output, which would otherwise show twice.
  const shown = useRef<ReturnType<typeof display> | null>(null);
  const tries = useRef({ lost: 0, refused: 0 });
  const kind = connection(tab);

  useEffect(() => {
    let closed = false;
    let left = false;
    let openedAt = 0;
    let retry: ReturnType<typeof setTimeout> | undefined;
    let socket: WebSocket | undefined;
    let renderer: ReturnType<typeof display> | undefined;
    const show = (next: () => ReturnType<typeof display>) => {
      shown.current?.dispose();
      shown.current = null;
      renderer = next();
      shown.current = renderer;
    };
    const send: Send = (event) => {
      if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify(event));
    };
    const shutdown = () => {
      if (closed) return false;
      closed = true;
      closeRef.current = null;
      socket?.close();
      renderer?.end();
      return true;
    };
    const stop = (state: State) => {
      if (shutdown()) setState(state);
    };
    // Ask the server before connecting again: a socket that is refused does
    // not say why, and a computer that is gone must not be asked for forever.
    const again = async () => {
      retry = undefined;
      try {
        await call<void>("GET", address.replace(/^ws/, "http"));
        if (left) return;
        if (tries.current.refused >= maxRefused) return setState("disconnected");
        tries.current.refused++;
        setAttempt(({ n }) => ({ n: n + 1, auto: true }));
      } catch (err) {
        if (left) return;
        if (err instanceof ApiError && err.status < 500 && err.status !== 429) {
          setState("disconnected");
          if (err.status === 403 || err.status === 404) onGone?.();
          return;
        }
        // The network or the server is away: keep looking.
        later();
      }
    };
    const later = () => {
      retry = setTimeout(again, wait(tries.current.lost++));
    };
    const lost = () => {
      if (!shutdown()) return;
      if (openedAt && Date.now() - openedAt >= settled) tries.current = { lost: 0, refused: 0 };
      setState("reconnecting");
      later();
    };
    const now = () => {
      if (retry === undefined) return;
      clearTimeout(retry);
      void again();
    };
    // A socket does not notice that its network went away and came back.
    const online = () => (closed ? now() : lost());
    const visible = () => {
      if (document.visibilityState === "visible") now();
    };
    window.addEventListener("online", online);
    document.addEventListener("visibilitychange", visible);
    const connect = async () => {
      const tty = kind === "terminal" ? await import("./computerTerminal.ts") : null;
      if (closed) return;
      const ws = new WebSocket(address);
      socket = ws;
      ws.binaryType = "arraybuffer";
      ws.onopen = () => {
        if (closed) return;
        openedAt = Date.now();
        try {
          const root = consoleRoot.current;
          const image = screen.current;
          if (tty && root) {
            const focus = !attempt.auto || root.contains(document.activeElement);
            show(() => tty.terminal(root, send, focus));
          } else if (image) show(() => display(image, send));
          else return stop("disconnected");
          closeRef.current = () => {
            if (tty) send({ close: true });
            else if (kind === "browser") send({ type: "close" });
          };
          setState("connected");
        } catch {
          stop("disconnected");
        }
      };
      ws.onmessage = (event) => {
        if (!closed && event.data instanceof ArrayBuffer) renderer?.receive(event.data);
      };
      ws.onclose = (event) => {
        if (event.code === closedEnded) stop("ended");
        else if (event.code === closedElsewhere) stop("elsewhere");
        else if (event.code === closedNoDisplay) stop("noDisplay");
        else lost();
      };
      // An error is always followed by a close, which says how it ended.
    };
    if (!attempt.auto) {
      tries.current = { lost: 0, refused: 0 };
      setState("connecting");
    }
    void connect().catch(() => stop("disconnected"));
    return () => {
      left = true;
      clearTimeout(retry);
      window.removeEventListener("online", online);
      document.removeEventListener("visibilitychange", visible);
      shutdown();
    };
  }, [kind, address, attempt, closeRef, onGone]);

  // After the connection's own cleanup, which runs first.
  useEffect(
    () => () => {
      shown.current?.dispose();
      shown.current = null;
    },
    [],
  );

  if (state === "noDisplay")
    return (
      <div className="p-4" role="status">
        <Empty
          title={words.noDisplay}
          action={
            <button type="button" className={button} onClick={onTerminal}>
              {words.openTerminal}
            </button>
          }
        >
          {words.noDisplayHint}
        </Empty>
      </div>
    );
  return (
    <>
      <div className="flex min-h-0 flex-1 items-center justify-center overflow-hidden bg-black">
        {kind === "terminal" ? (
          <div className="h-full w-full p-2" ref={consoleRoot} />
        ) : (
          <img
            tabIndex={state === "connected" ? 0 : undefined}
            alt={words.tab[kind]}
            draggable={false}
            ref={screen}
            className="max-h-full max-w-full touch-none select-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent"
          />
        )}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 p-2 text-aui-base text-aui-muted">
        <output>{words[state]}</output>
        {state === "connecting" || state === "connected" ? (
          <span>{words.release}</span>
        ) : (
          <button
            type="button"
            className={button}
            onClick={() => setAttempt(({ n }) => ({ n: n + 1, auto: false }))}
          >
            {state === "ended"
              ? words.reopen
              : state === "elsewhere"
                ? words.here
                : words.reconnect}
          </button>
        )}
      </div>
    </>
  );
}
