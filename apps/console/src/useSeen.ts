import { useEffect, useRef, useState } from "react";

/** Seen: in view once (IntersectionObserver), or at once when `eager`. */
export function useSeen<T extends HTMLElement = HTMLDivElement>(eager = false) {
  const at = useRef<T>(null);
  const [seen, setSeen] = useState(eager);
  useEffect(() => {
    if (seen || !at.current || typeof IntersectionObserver === "undefined") return;
    const watch = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) {
        setSeen(true);
        watch.disconnect();
      }
    });
    watch.observe(at.current);
    return () => watch.disconnect();
  }, [seen]);
  return { at, seen };
}
