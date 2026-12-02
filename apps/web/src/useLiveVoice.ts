import { useEffect, useState } from "react";
import { api } from "./api.ts";

// Read once a page load. Null: the person may not use voice.
let settings: Promise<boolean | null> | undefined;

/**
 * Live voice, for someone who may use voice: whether this server has a realtime provider.
 * Undefined until known, and for someone who may not use voice at all. Only a session's
 * room reads it, so it is not part of what Home loads.
 */
export function useLiveVoice(): boolean | undefined {
  const [live, setLive] = useState<boolean>();
  useEffect(() => {
    let mounted = true;
    settings ??= api
      .voice()
      .then((s) => s.live === true)
      .catch(() => null);
    void settings.then((v) => {
      if (mounted && v !== null) setLive(v);
    });
    return () => {
      mounted = false;
    };
  }, []);
  return live;
}
