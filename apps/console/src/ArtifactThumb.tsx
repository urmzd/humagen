import { FileThumb } from "@humagen/renderweb";
import { previewText } from "./artifactThumb.ts";
import { FilePicture } from "./FilePicture.tsx";
import { shownAs } from "./filePreview.ts";
import { contentUrl, kindWord, type Stored, showsInline } from "./storage.ts";

/** What an artifact looks like before it is opened, at the top of its card. */
export function ArtifactThumb({ file }: { file: Stored }) {
  const text = previewText(file);
  const as = shownAs(file);
  // A PDF, and an Office file with no lines kept beside it, is read from the file.
  if (as === "pages" || (as === "lines" && !text))
    return (
      <FilePicture
        className="h-36"
        edge="px-4"
        file={file}
        size={file.size}
        id={file.id}
        bytes={async () => {
          const { readPreviewBytes } = await import("./artifactPreview.ts");
          return readPreviewBytes(await fetch(contentUrl(file.id), { credentials: "same-origin" }));
        }}
        label={kindWord[file.kind]}
      />
    );
  return (
    <FileThumb
      className="h-36"
      edge="px-4"
      src={file.kind === "image" && showsInline(file) ? contentUrl(file.id, true) : undefined}
      text={text || undefined}
      code={file.kind === "code" || file.kind === "data"}
      label={kindWord[file.kind]}
    />
  );
}
