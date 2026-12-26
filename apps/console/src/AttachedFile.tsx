import { defaultCopy } from "@humagen/components";
import { Modal } from "@humagen/web";
import { useState } from "react";
import { FileName } from "./FileName.tsx";
import { FilePicture } from "./FilePicture.tsx";
import { shownAs } from "./filePreview.ts";
import { LazyFrame } from "./lazy.tsx";
import { FileBodyView } from "./pages.ts";
import { button, SkeletonRows } from "./ui.tsx";

/** What the card reads of a file posted with a message. */
export interface Attachment {
  name?: string;
  alt?: string;
  media_type: string;
  /** Its bytes' hash. One without it was not kept. */
  digest?: string;
  size?: number;
  /** Why it could not be read. */
  unread?: string;
}

const words = defaultCopy.attachedDocument;

const contentPath = (session: string, message: string, index: number) =>
  `/api/v1/sessions/${encodeURIComponent(session)}/messages/${encodeURIComponent(message)}/attachments/${index}/content`;

const card =
  "flex w-full min-w-0 flex-col overflow-hidden rounded-aui-lg border border-aui-border bg-aui-surface text-left text-aui-sm";
const pressed =
  "transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent";

/**
 * A file posted with a message, as a card: what it looks like, over its name.
 * Pressed, it opens in a dialog, or downloads when it cannot be shown here.
 */
export function AttachedFile({
  session,
  message,
  index,
  file,
}: {
  session: string;
  message: string;
  index: number;
  file: Attachment;
}) {
  const [open, setOpen] = useState(false);
  const [slide, setSlide] = useState(0);
  const title = file.name || file.alt || file.media_type;
  const mime = file.media_type;
  const content = contentPath(session, message, index);
  const has = !!file.digest && !file.unread;
  const opens = has && shownAs({ title, mime }) !== "download";
  const body = (
    <>
      <FilePicture
        // Without its bytes there is nothing to read, so it says its kind or what went wrong.
        file={has ? { title, mime } : { title, mime: "application/octet-stream" }}
        size={file.size}
        src={`${content}?inline=1`}
        id={file.digest ?? content}
        bytes={async () => {
          const { readPreviewBytes } = await import("./artifactPreview.ts");
          return readPreviewBytes(await fetch(content, { credentials: "same-origin" }));
        }}
        label={file.unread || words.kind(mime)}
      />
      <span className="flex min-h-9 min-w-0 items-center border-aui-border border-t px-3 pointer-coarse:min-h-11">
        <FileName title={title} className="font-medium text-aui-fg" />
      </span>
    </>
  );
  if (!has) return <span className={card}>{body}</span>;
  if (!opens)
    return (
      <a
        href={content}
        download={title}
        aria-label={words.downloadFile(title)}
        className={`${card} ${pressed}`}
      >
        {body}
      </a>
    );
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label={words.open(title)}
        className={`${card} ${pressed}`}
      >
        {body}
      </button>
      {open && (
        <Modal title={title} onClose={() => setOpen(false)}>
          <div className="flex items-center justify-between gap-3 border-aui-border border-b px-5 py-3">
            <span className="min-w-0 truncate font-medium text-aui-sm">{title}</span>
            <div className="flex shrink-0 items-center gap-2">
              <a className={button} href={content} download={title}>
                {words.download}
              </a>
              <button type="button" className={button} onClick={() => setOpen(false)}>
                {words.close}
              </button>
            </div>
          </div>
          <div className="flex max-h-[70vh] flex-col gap-3 overflow-y-auto p-5 text-aui-sm">
            <LazyFrame bare fallback={<SkeletonRows count={4} />}>
              <FileBodyView
                file={{
                  title,
                  mime,
                  description: file.alt,
                  content,
                  inline: `${content}?inline=1`,
                  failed: words.unavailable,
                }}
                slide={slide}
                onSlide={setSlide}
              />
            </LazyFrame>
          </div>
        </Modal>
      )}
    </>
  );
}
