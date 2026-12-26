import { fileExcerpt } from "@humagen/renderweb/excerpt";
import type { Stored } from "./storage.ts";

/** The first lines of a saved artifact, as plain words. */
export const previewText = (file: Stored): string => fileExcerpt(file.preview, file);
