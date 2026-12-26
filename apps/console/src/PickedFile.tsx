import { defaultCopy } from "@humagen/components";
import { XIcon } from "@humagen/renderweb";
import type { Attached } from "./attachments.ts";
import { FileName, FilePicture } from "./FilePicture.tsx";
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

/** A file that will go with the message: what it looks like, its name, and a way to take it off. */
export function PickedFile({ file, onRemove }: { file: Attached; onRemove: () => void }) {
  const mime = mimeOf(file);
  return (
    <div className="flex min-w-0 flex-col overflow-hidden rounded-aui border border-aui-border bg-aui-bg">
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
      <span className="flex min-w-0 items-center justify-between gap-1 border-aui-border border-t pl-2.5 text-aui-fg text-aui-xs">
        <FileName title={file.name} />
        <button
          type="button"
          aria-label={`Remove ${file.name}`}
          onClick={onRemove}
          className="inline-flex size-8 pointer-coarse:size-11 shrink-0 items-center justify-center text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent"
        >
          <XIcon size={12} />
        </button>
      </span>
    </div>
  );
}
