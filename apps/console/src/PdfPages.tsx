import { defaultCopy } from "@humagen/components";
import type { PDFDocumentProxy } from "pdfjs-dist/legacy/build/pdf.mjs";
import { useEffect, useRef, useState } from "react";
import { readPreviewBytes } from "./artifactPreview.ts";
import { drawPage, openPdf, wordsOf } from "./pdf.ts";
import { Problem, SkeletonRows } from "./ui.tsx";
import { useSeen } from "./useSeen.ts";

const words = defaultCopy.pdf;

function Page({ doc, number }: { doc: PDFDocumentProxy; number: number }) {
  const { at, seen } = useSeen<HTMLLIElement>(number === 1);
  const canvas = useRef<HTMLCanvasElement>(null);
  const [text, setText] = useState("");
  const [drawn, setDrawn] = useState(false);
  useEffect(() => {
    if (!seen || !canvas.current || !at.current) return;
    let live = true;
    // A page that cannot be drawn stays blank, and one closed while it is drawn is dropped.
    drawPage(doc, number, canvas.current, at.current.clientWidth).then(
      () => live && setDrawn(true),
      () => {},
    );
    wordsOf(doc, number).then(
      (said) => live && setText(said),
      () => {},
    );
    return () => {
      live = false;
    };
  }, [doc, number, seen, at]);
  return (
    <li
      ref={at}
      aria-label={words.page(number, doc.numPages)}
      className={`overflow-hidden rounded-aui border border-aui-border bg-white ${drawn ? "" : "aspect-[1/1.3]"}`}
    >
      <canvas ref={canvas} aria-hidden="true" className="block h-auto w-full" />
      <p className="sr-only">{text}</p>
    </li>
  );
}

/**
 * A PDF's pages, one under the other, each drawn as it comes into view. They
 * are drawn here because a browser keeps its own reader out of a locked frame,
 * and most phones have none to show inside a page.
 */
export function PdfPages({ src }: { src: string }) {
  const [doc, setDoc] = useState<PDFDocumentProxy>();
  const [problem, setProblem] = useState<string>();
  useEffect(() => {
    const abort = new AbortController();
    let opened: PDFDocumentProxy | undefined;
    setDoc(undefined);
    setProblem(undefined);
    fetch(src, { signal: abort.signal, credentials: "same-origin" })
      .then(readPreviewBytes)
      .then(openPdf)
      .then(
        (read) => {
          opened = read;
          if (abort.signal.aborted) void read.loadingTask.destroy();
          else setDoc(read);
        },
        () => {
          if (!abort.signal.aborted) setProblem(words.failed);
        },
      );
    return () => {
      abort.abort();
      void opened?.loadingTask.destroy();
    };
  }, [src]);
  if (problem) return <Problem message={problem} />;
  if (!doc) return <SkeletonRows count={4} />;
  return (
    <ol className="flex flex-col gap-3">
      {Array.from({ length: doc.numPages }, (_, i) => (
        <Page key={`${i + 1}`} doc={doc} number={i + 1} />
      ))}
    </ol>
  );
}
