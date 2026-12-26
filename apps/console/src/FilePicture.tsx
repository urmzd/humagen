import { FileThumb } from "@humagen/renderweb";
import { useEffect, useState } from "react";
import { type Described, excerptOf, inColumns, shownAs } from "./filePreview.ts";
import { useSeen } from "./useSeen.ts";

/** Past this, a look at a file is not worth its download. It still opens. */
const MAX_AHEAD = 4 * 1024 * 1024;
/** What a file was seen to be: its first lines, or its first page as a picture. */
type Look = { text?: string; src?: string };
/** Looks already read, by where they came from: a message drawn again does not read its file again. */
const kept = new Map<string, Promise<Look>>();
const KEEP = 100;

async function read(file: Described, bytes: () => Promise<Uint8Array>): Promise<Look> {
  if (shownAs(file) === "pages") {
    const [body, { firstPage }] = await Promise.all([bytes(), import("./pdf.ts")]);
    return { src: await firstPage(body) };
  }
  const [body, { previewOf }] = await Promise.all([bytes(), import("./artifactPreview.ts")]);
  return { text: excerptOf(previewOf(body, file.title, file.mime), file) };
}

function lookAt(key: string, file: Described, bytes: () => Promise<Uint8Array>) {
  const known = kept.get(key);
  if (known) return known;
  const reading = read(file, bytes);
  kept.set(key, reading);
  // One that failed is tried again the next time it is drawn.
  reading.catch(() => kept.delete(key));
  const oldest = kept.keys().next().value;
  if (kept.size > KEEP && oldest !== undefined) kept.delete(oldest);
  return reading;
}

/**
 * A file's preview, read from the file itself once it is in view: a picture
 * is shown, a PDF by its first page, and a text, Word, sheet or slides file by
 * its first lines.
 */
export function FilePicture({
  file,
  size,
  src,
  id,
  bytes,
  label,
  edge,
  className,
}: {
  file: Described;
  size?: number;
  /** Where a picture is shown from. */
  src?: string;
  /** Names the bytes, which never change. */
  id: string;
  bytes: () => Promise<Uint8Array>;
  /** Its kind, for a file that cannot be drawn. */
  label: string;
  /** The space at its lines' sides (`FileThumb`). */
  edge?: string;
  className?: string;
}) {
  const { at, seen } = useSeen<HTMLSpanElement>();
  const as = shownAs(file);
  const reads = (as === "lines" || as === "pages") && (size === undefined || size <= MAX_AHEAD);
  const [look, setLook] = useState<Look>(reads ? { text: "" } : {});
  // biome-ignore lint/correctness/useExhaustiveDependencies: `id` names the file and its bytes.
  useEffect(() => {
    if (!reads || !seen) return;
    let live = true;
    lookAt(id, file, bytes).then(
      (found) => live && setLook(found),
      () => live && setLook({}),
    );
    return () => {
      live = false;
    };
  }, [id, reads, seen]);
  return (
    <span ref={at} className="block">
      <FileThumb
        src={as === "image" ? src : look.src}
        text={look.text}
        code={inColumns(file.title)}
        label={label}
        edge={edge}
        className={className}
      />
    </span>
  );
}
