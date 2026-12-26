import type { QueuedUpload } from "@humagen/core";

export interface Attached {
  id: string;
  name: string;
  text: string;
  data?: string;
  /** What the browser says it is. */
  type?: string;
  saved?: QueuedUpload["saved"];
  kind?: string;
  bytes?: number;
}

export async function readAttached(picked: FileList | File[], already: Attached[]) {
  // The input is cleared when the picker closes, so keep its files before loading the reader.
  const files = Array.from(picked);
  const reader = await import("./readAttached.ts");
  return reader.readAttached(files, already);
}

export function withAttached(text: string, files: Attached[]): string {
  return [
    text.trim(),
    ...files
      .filter((f) => f.data === undefined && f.saved === undefined)
      .map((f) => `Attached file: ${f.name}\n\`\`\`\n${f.text}\n\`\`\``),
  ]
    .filter(Boolean)
    .join("\n\n");
}
export function uploadsOf(files: Attached[]): QueuedUpload[] {
  return files.flatMap<QueuedUpload>((file) => {
    if (file.saved) return [{ name: file.name, saved: file.saved }];
    return file.data === undefined ? [] : [{ name: file.name, data: file.data }];
  });
}
