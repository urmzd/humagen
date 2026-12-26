import { useState } from "react";
import { FileIcon } from "./icons";

/**
 * What a file looks like before it is opened, the same wherever a file is
 * shown: the picture itself, its first lines, or else a file and what kind it
 * is. The lines start where its name does, with no page drawn round them. It
 * repeats what is said in words beside it, so it is hidden from assistive
 * technology.
 */
export function FileThumb({
  src,
  text,
  code = false,
  label,
  whole = false,
  edge = "px-3",
  className = "h-28",
}: {
  /** A picture the browser may show. */
  src?: string;
  /** Its first lines. Empty while they are being read, so nothing else is drawn first. */
  text?: string;
  /** Read by its columns, so its lines keep a fixed-width face and are cut, not wrapped. */
  code?: boolean;
  /** What to say when there is nothing to draw: its kind, or why it could not be read. */
  label?: string;
  /** Shows all of a picture, as where it is the answer. Otherwise it fills the frame from its top. */
  whole?: boolean;
  /** The space at its lines' sides, which puts them under or over the name. */
  edge?: string;
  className?: string;
}) {
  const [broken, setBroken] = useState<string>();
  const frame = `relative block shrink-0 overflow-hidden bg-aui-hover ${className}`;
  if (src && broken !== src)
    return (
      <span className={frame} aria-hidden="true" data-thumb="image">
        {/* biome-ignore lint/a11y/noNoninteractiveElementInteractions: onError is a load failure, not an interaction */}
        <img
          src={src}
          alt=""
          loading="lazy"
          decoding="async"
          onError={() => setBroken(src)}
          className={`size-full ${whole ? "object-contain" : "object-cover object-top"}`}
        />
      </span>
    );
  if (text !== undefined)
    return (
      <span className={`${frame} bg-aui-bg!`} aria-hidden="true" data-thumb="text">
        <span
          className={`${code ? "font-aui-mono " : ""}${edge} block h-full overflow-hidden ${code ? "whitespace-pre" : "whitespace-pre-wrap break-words"} pt-2.5 text-left text-aui-muted text-aui-xs [mask-image:linear-gradient(to_bottom,black_65%,transparent)]`}
        >
          {text}
        </span>
      </span>
    );
  return (
    <span
      className={`${frame} flex! flex-col items-center justify-center gap-2 px-4 text-center text-aui-muted`}
      aria-hidden="true"
      data-thumb="kind"
    >
      <FileIcon size={24} />
      {label && <span className="line-clamp-2 text-aui-xs">{label}</span>}
    </span>
  );
}
