import {
  AnnotationMode,
  getDocument,
  type PDFDocumentProxy,
  PDFWorker,
  version,
} from "pdfjs-dist/legacy/build/pdf.mjs";
import PdfWorker from "pdfjs-dist/legacy/build/pdf.worker.mjs?worker";

// pdfParts.ts puts these beside the build.
const parts = `${import.meta.env.BASE_URL}assets/pdfjs-${version}/`;
// One reader for the page's life. A document that ends would otherwise end it
// for the others still being read.
let reader: PDFWorker | undefined;

/** A PDF read in this page. Its pages are drawn as pictures: nothing in it is run, linked or fetched. */
export async function openPdf(bytes: Uint8Array): Promise<PDFDocumentProxy> {
  // Its types leave out the worker this takes.
  reader ??= new PDFWorker({ port: new PdfWorker() as unknown as null });
  return getDocument({
    // The reader takes the bytes for itself, so it is given its own.
    data: bytes.slice(),
    worker: reader,
    enableXfa: false,
    stopAtErrors: false,
    useWasm: false,
    wasmUrl: `${parts}wasm/`,
    cMapUrl: `${parts}cmaps/`,
    standardFontDataUrl: `${parts}standard_fonts/`,
  }).promise;
}

/** Draws a page as wide as `width` CSS pixels, sharp on the screen it is on. */
export async function drawPage(
  doc: PDFDocumentProxy,
  number: number,
  canvas: HTMLCanvasElement,
  width: number,
): Promise<void> {
  const page = await doc.getPage(number);
  const at = page.getViewport({ scale: 1 });
  const viewport = page.getViewport({
    scale: (width * Math.min(window.devicePixelRatio || 1, 2)) / at.width,
  });
  canvas.width = Math.floor(viewport.width);
  canvas.height = Math.floor(viewport.height);
  await page.render({ canvas, viewport, annotationMode: AnnotationMode.DISABLE }).promise;
}

/** The first page as a picture, sharp on the widest card that shows one, the Library's. */
export async function firstPage(bytes: Uint8Array): Promise<string> {
  const doc = await openPdf(bytes);
  try {
    const canvas = document.createElement("canvas");
    await drawPage(doc, 1, canvas, 448);
    return canvas.toDataURL("image/jpeg", 0.85);
  } finally {
    void doc.loadingTask.destroy();
  }
}

/** A page's words, for a reader who cannot see it drawn. */
export async function wordsOf(doc: PDFDocumentProxy, number: number): Promise<string> {
  const { items } = await (await doc.getPage(number)).getTextContent();
  return items
    .map((item) => ("str" in item ? item.str : ""))
    .join(" ")
    .replace(/\s+/g, " ")
    .trim();
}
