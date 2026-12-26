import type { FileProps } from "@humagen/primitives";
import { FILE_TILE_EDGE } from "@humagen/renderweb";
import { FilePicture } from "./FilePicture.tsx";
import { shownAs } from "./filePreview.ts";
import { contentUrl, kindWord } from "./storage.ts";

/**
 * What a file an agent handed back looks like where nothing that came with it
 * says: a PDF's first page, a sheet's first rows, read from the file
 * (`FileLookContext`). Nothing for a file that cannot be drawn.
 */
export function fileLook(file: FileProps) {
  const { artifactId } = file;
  const described = { title: file.title, mime: file.mimeType ?? "" };
  const as = shownAs(described);
  if (!artifactId || (as !== "lines" && as !== "pages")) return null;
  return (
    <FilePicture
      file={described}
      size={file.sizeBytes}
      id={`${artifactId} ${file.version ?? 0}`}
      bytes={async () => {
        const { readPreviewBytes } = await import("./artifactPreview.ts");
        return readPreviewBytes(
          await fetch(contentUrl(artifactId), { credentials: "same-origin" }),
        );
      }}
      label={kindWord[file.kind]}
      edge={FILE_TILE_EDGE}
      className="h-36 border-aui-border border-b"
    />
  );
}
