import { existsSync, readdirSync, readFileSync } from "node:fs";
import { basename, join } from "node:path";
import type { Plugin } from "vite";

/** Where the console serves what a PDF may need, by the version of pdf.js that reads it. */
const at = (version: string) => `assets/pdfjs-${version}/`;

/**
 * What pdf.js fetches only when a PDF calls for it, by the name it asks for:
 * the decoders for scanned pages, the maps for Chinese, Japanese and Korean
 * text, and the fonts a PDF may name without carrying them. Without these a
 * scan is a blank page. The decoders are pdf.js's plain scripts, since the
 * server's content policy allows no WebAssembly.
 */
export function pdfParts(root: string): Map<string, string> {
  const dir = join(root, "node_modules/pdfjs-dist");
  const { version } = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
  const parts = new Map<string, string>();
  for (const [from, wanted] of [
    ["wasm", /_nowasm_fallback\.js$|^LICENSE_(?:PDFJS_)?(?:JBIG2|OPENJPEG)$/],
    ["cmaps", /\.bcmap$|^LICENSE/],
    ["standard_fonts", /\.(?:pfb|ttf)$|^LICENSE/],
  ] as const)
    for (const name of readdirSync(join(dir, from)))
      if (wanted.test(name)) parts.set(`${at(version)}${from}/${name}`, join(dir, from, name));
  return parts;
}

/** Puts them beside the build, and serves them while developing. */
export function servePdfParts(root: string): Plugin {
  return {
    name: "humagen-pdf-parts",
    generateBundle() {
      for (const [fileName, path] of pdfParts(root))
        this.emitFile({ type: "asset", fileName, source: readFileSync(path) });
    },
    configureServer(server) {
      const parts = pdfParts(root);
      server.middlewares.use((req, res, next) => {
        const path = parts.get(new URL(req.url ?? "/", "http://localhost").pathname.slice(1));
        if (!path || !existsSync(path)) return next();
        if (basename(path).endsWith(".js")) res.setHeader("Content-Type", "text/javascript");
        res.end(readFileSync(path));
      });
    },
  };
}
