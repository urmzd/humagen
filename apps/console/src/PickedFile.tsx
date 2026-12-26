import { defaultCopy } from "@humagen/components";
import { FileThumb, XIcon } from "@humagen/renderweb";
import type { Attached } from "./attachments.ts";
import { FileName } from "./FileName.tsx";
import { LazyFrame } from "./lazy.tsx";
import { PickedPicture } from "./pages.ts";

/**
 * A file that will go with the message: what it looks like, its name, and a way
 * to take it off. The name and the × are here from the start, whatever becomes
 * of the picture, whose code is read once a file is attached.
 */
export function PickedFile({ file, onRemove }: { file: Attached; onRemove: () => void }) {
  return (
    <div className="flex min-w-0 flex-col overflow-hidden rounded-aui border border-aui-border bg-aui-bg">
      <LazyFrame
        fallback={<span className="aui-skeleton block h-20" />}
        instead={
          <FileThumb label={defaultCopy.attachedDocument.kind(file.type ?? "")} className="h-20" />
        }
      >
        <PickedPicture file={file} />
      </LazyFrame>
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
