import { defaultCopy } from "@humagen/components";
import type { Attached } from "./attachments.ts";
import { FilePicture } from "./FilePicture.tsx";
import { imageType } from "./filePreview.ts";
import { savedFileURL, sharedFileURL } from "./savedFiles.ts";

const decode = (data: string) => Uint8Array.from(atob(data), (c) => c.charCodeAt(0));

/** Where a file picked from the Library is read from. */
function savedAt({ saved }: Attached, inline = false) {
  if (saved?.share) return `${sharedFileURL(saved.share)}${inline ? "?inline=1" : ""}`;
  if (!saved?.file || !saved.scope) return undefined;
  return savedFileURL(
    { scope: saved.scope, project: saved.project },
    saved.file,
    saved.version ?? 0,
    inline,
  );
}

/** What it was found to be. The browser calls some code by a film's type, so what read as text is text. */
const mimeOf = (file: Attached) =>
  imageType(file.name, file.type) ??
  (file.text && !file.type?.startsWith("text/") ? "text/plain" : (file.type ?? ""));

/** What a file held in the composer looks like (`PickedFile`). */
export function PickedPicture({ file }: { file: Attached }) {
  const mime = mimeOf(file);
  return (
    <FilePicture
      file={{ title: file.name, mime }}
      size={file.bytes}
      src={file.data ? `data:${mime};base64,${file.data}` : savedAt(file, true)}
      id={file.id}
      bytes={async () => {
        if (file.data !== undefined) return decode(file.data);
        const { readPreviewBytes } = await import("./artifactPreview.ts");
        return readPreviewBytes(await fetch(savedAt(file) ?? "", { credentials: "same-origin" }));
      }}
      label={defaultCopy.attachedDocument.kind(mime)}
      className="h-20"
    />
  );
}
