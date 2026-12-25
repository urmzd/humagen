import { defaultCopy } from "@humagen/components/copy";
import {
  ArrowDownIcon,
  ArrowUpIcon,
  CodeText,
  type Highlighted,
  lineTokens,
  MessageSquareIcon,
  useHighlight,
} from "@humagen/renderweb";
import { Fragment, type ReactNode, useEffect, useMemo, useState } from "react";
import {
  CONTEXT_LINES,
  changedWords,
  type DiffGap,
  diffRows,
  type LineRange,
  type ReviewFile,
  type ReviewLine,
  type ReviewPin,
  splitRows,
} from "./code-diff";

const words = defaultCopy.editor;

/** The rows drawn at once. More are drawn on request, so a long file opens at once. */
export const DIFF_PAGE = 300;
/** The lines one press opens at an end of a folded run. */
const STEP = 10;

/** A line of a file as a review names it. */
export interface DiffPlace {
  side: "old" | "new";
  line: number;
}

const placeOf = (line: ReviewLine): DiffPlace | undefined =>
  line.newLine !== undefined
    ? { side: "new", line: line.newLine }
    : line.oldLine !== undefined
      ? { side: "old", line: line.oldLine }
      : undefined;

const stateWord = (line: ReviewLine) =>
  line.kind === "add" ? words.added : line.kind === "remove" ? words.removed : "";

/** The text of one side, and where each line's number sits in it. */
function sideText(file: ReviewFile, side: "old" | "new") {
  const whole = side === "old" ? file.source?.before : file.source?.after;
  if (whole) return { text: whole.join("\n"), at: (n: number) => n - 1 };
  const at = new Map<number, number>();
  const lines: string[] = [];
  for (const line of file.lines) {
    const n = side === "old" ? line.oldLine : line.newLine;
    if (n === undefined) continue;
    at.set(n, lines.length);
    lines.push(line.text);
  }
  return { text: lines.join("\n"), at: (n: number) => at.get(n) };
}

/**
 * One file's changes as a table: the line numbers in one gutter, a bar and a
 * sign beside each changed line, the words that changed set apart, syntax
 * colour, and long lines wrapped so nothing scrolls sideways. Unchanged runs
 * are folded to a row that says how many, and open from either end where the
 * whole text is known. `split` draws the two sides beside each other.
 *
 * With `onPlace`, a line's number is the button that picks the line, and
 * `under` is drawn beneath the line at `place`.
 */
export function DiffTable({
  file,
  label,
  split = false,
  pins = [],
  onPlace,
  place,
  under,
  reveal,
  page = DIFF_PAGE,
}: {
  file: ReviewFile;
  /** What the table is, for a reader who cannot see it. */
  label: string;
  split?: boolean;
  /** Notes on new-side lines of this file. */
  pins?: readonly ReviewPin[];
  onPlace?: (place: DiffPlace) => void;
  place?: DiffPlace;
  under?: ReactNode;
  /** A new-side line that must be drawn, past the page or inside a fold. */
  reveal?: number;
  page?: number;
}) {
  const [opened, setOpened] = useState<readonly LineRange[]>([]);
  const [limit, setLimit] = useState(page);
  // What was opened belongs to the comparison it was opened in.
  useEffect(() => {
    void file;
    setOpened([]);
    setLimit(page);
  }, [file, page]);

  const rows = useMemo(() => {
    const around = (n: number): LineRange => [n - CONTEXT_LINES, n + CONTEXT_LINES];
    return diffRows(file, [
      ...opened,
      ...pins.map((pin) => around(pin.line)),
      ...(reveal ? [around(reveal)] : []),
    ]);
  }, [file, opened, pins, reveal]);
  const marks = useMemo(() => changedWords(file.lines), [file]);
  const before = useMemo(() => sideText(file, "old"), [file]);
  const after = useMemo(() => sideText(file, "new"), [file]);
  const beforeColours = useHighlight(before.text, file.oldPath);
  const afterColours = useHighlight(after.text, file.path);

  const wanted = reveal
    ? rows.findIndex((row) => row.kind === "line" && row.line.newLine === reveal)
    : -1;
  const drawn = Math.max(limit, wanted + STEP);
  const span = split ? 6 : 3;

  const code = (line: ReviewLine) => {
    const old = line.kind === "remove";
    const colours: Highlighted | undefined = old ? beforeColours : afterColours;
    const number = old ? line.oldLine : line.newLine;
    const index = number === undefined ? undefined : (old ? before : after).at(number);
    return (
      <CodeText
        text={line.text}
        tokens={lineTokens(colours, index, line.text)}
        marks={marks.get(line)}
      />
    );
  };
  /** The number, the sign and the text of one line: a unified row, or half of a split one. */
  const cells = (line: ReviewLine, at: DiffPlace | undefined, half: boolean) => {
    const attrs = half ? { "data-line": line.kind } : {};
    const sign = line.kind === "add" ? "+" : line.kind === "remove" ? "−" : "";
    return (
      <>
        <td data-gutter {...attrs} className="w-12 select-none p-0 text-right align-top">
          {onPlace && at ? (
            <button
              type="button"
              aria-label={words.comment(file.path, at.side, at.line)}
              onClick={() => onPlace(at)}
              className="group/number relative block w-full pr-2 pl-2 text-right text-aui-muted hover:text-aui-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent"
            >
              <span className="group-hover/number:invisible group-focus-visible/number:invisible">
                {at.line}
              </span>
              <span className="invisible absolute inset-y-0 right-2 flex items-center group-hover/number:visible group-focus-visible/number:visible">
                <MessageSquareIcon size={14} />
              </span>
            </button>
          ) : (
            <span className="block px-2 text-aui-muted">{at?.line ?? ""}</span>
          )}
        </td>
        <td {...attrs} className="w-5 select-none p-0 text-center align-top text-aui-fg">
          <span aria-hidden>{sign}</span>
          <span className="sr-only">{stateWord(line)}</span>
        </td>
        <td
          {...attrs}
          className="whitespace-pre-wrap py-0 pr-3 pl-1 align-top text-aui-fg [overflow-wrap:anywhere]"
        >
          {code(line)}
        </td>
      </>
    );
  };
  const below = (line: ReviewLine | undefined, other?: ReviewLine) => {
    const here = [line, other].some((l) => {
      if (!l || !place) return false;
      return place.line === (place.side === "new" ? l.newLine : l.oldLine);
    });
    const newLine = line?.newLine ?? other?.newLine;
    return (
      <>
        {newLine !== undefined &&
          pins
            .filter((pin) => pin.line === newLine)
            .map((pin) => <PinRow key={`${pin.line}:${pin.text}`} pin={pin} span={span} />)}
        {here && under && (
          <tr>
            <td colSpan={span} className="p-0 font-aui-sans">
              {under}
            </td>
          </tr>
        )}
      </>
    );
  };

  const body: ReactNode[] = [];
  let run: ReviewLine[] = [];
  const flush = () => {
    for (const { left, right, full } of splitRows(run)) {
      const line = full ?? left ?? right;
      if (!line) continue;
      if (full) {
        body.push(<MetaRow key={`meta:${body.length}`} text={full.text} span={span} />);
        continue;
      }
      // A line both sides keep is commented on from its new side.
      const old: DiffPlace | undefined =
        left?.oldLine === undefined ? undefined : { side: "old", line: left.oldLine };
      body.push(
        <Fragment key={`${left?.oldLine}:${right?.newLine}`}>
          <tr data-review-line={right?.newLine}>
            {left ? cells(left, old, true) : <Blank />}
            {right ? cells(right, placeOf(right), true) : <Blank />}
          </tr>
          {below(right, left)}
        </Fragment>,
      );
    }
    run = [];
  };
  for (const row of rows.slice(0, drawn)) {
    if (row.kind === "gap") {
      flush();
      body.push(
        <GapRow
          key={`gap:${row.gap.newLine}`}
          gap={row.gap}
          span={span}
          onOpen={(range) => setOpened((was) => [...was, range])}
        />,
      );
    } else if (split) run.push(row.line);
    else if (row.line.kind === "meta")
      body.push(<MetaRow key={`meta:${body.length}`} text={row.line.text} span={span} />);
    else {
      const { line } = row;
      body.push(
        <Fragment key={`${line.oldLine}:${line.newLine}`}>
          <tr data-line={line.kind} data-review-line={line.newLine}>
            {cells(line, placeOf(line), false)}
          </tr>
          {below(line)}
        </Fragment>,
      );
    }
  }
  flush();

  const side = (number: string) => (
    <>
      <th>{number}</th>
      <th>{words.change}</th>
      <th>{words.code}</th>
    </>
  );
  return (
    <div data-slot="diff" data-layout={split ? "split" : "unified"} className="min-w-0">
      <table
        aria-label={label}
        className="aui-diff w-full table-fixed border-collapse font-aui-mono text-aui-xs leading-5"
      >
        <colgroup>
          {(split ? ["old", "new"] : ["one"]).map((half) => (
            <Fragment key={half}>
              <col className="w-12" />
              <col className="w-5" />
              <col />
            </Fragment>
          ))}
        </colgroup>
        <thead className="sr-only">
          <tr>
            {split ? (
              <>
                {side(words.oldLine)}
                {side(words.newLine)}
              </>
            ) : (
              side(words.line)
            )}
          </tr>
        </thead>
        <tbody>{body}</tbody>
      </table>
      {rows.length > drawn && (
        <button
          type="button"
          onClick={() => setLimit(drawn + page)}
          className="flex min-h-9 w-full items-center justify-center border-aui-border border-t text-aui-muted text-aui-xs hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
        >
          {words.moreLines}
        </button>
      )}
    </div>
  );
}

/** The empty half beside a line only one side has. */
function Blank() {
  return <td colSpan={3} className="bg-aui-hover" />;
}

/** What git says of the text itself, such as a missing last line break. */
function MetaRow({ text, span }: { text: string; span: number }) {
  return (
    <tr>
      <td colSpan={span} className="px-3 text-aui-muted">
        {text}
      </td>
    </tr>
  );
}

/** Unchanged lines not shown: how many, and where they are known, the ways to open them. */
function GapRow({
  gap,
  span,
  onOpen,
}: {
  gap: DiffGap;
  span: number;
  onOpen: (range: LineRange) => void;
}) {
  const { newLine: from, count, before, after, known, heading } = gap;
  const to = from + count - 1;
  const step = Math.min(STEP, count);
  const open =
    "inline-flex min-h-6 items-center gap-1 rounded-aui-sm px-1.5 hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-9";
  return (
    <tr data-gap={count} className="bg-aui-info/8 text-aui-muted">
      <td colSpan={span} className="px-2 py-0.5 font-aui-sans">
        <span className="flex min-w-0 flex-wrap items-center gap-x-2">
          {known && count > STEP && before && (
            <button
              type="button"
              aria-label={words.showBelow(step)}
              title={words.showBelow(step)}
              className={open}
              onClick={() => onOpen([from, from + step - 1])}
            >
              <ArrowDownIcon size={12} />
              {step}
            </button>
          )}
          {known ? (
            <button type="button" className={open} onClick={() => onOpen([from, to])}>
              {words.showAll(count)}
            </button>
          ) : (
            <span className="px-1.5">{words.unchanged(count)}</span>
          )}
          {known && count > STEP && after && (
            <button
              type="button"
              aria-label={words.showAbove(step)}
              title={words.showAbove(step)}
              className={open}
              onClick={() => onOpen([to - step + 1, to])}
            >
              <ArrowUpIcon size={12} />
              {step}
            </button>
          )}
          {heading && (
            <span className="min-w-0 flex-1 truncate font-aui-mono" title={heading}>
              {heading}
            </span>
          )}
        </span>
      </td>
    </tr>
  );
}

/** A note pinned under the line it cites. */
function PinRow({ pin, span }: { pin: ReviewPin; span: number }) {
  const tone =
    pin.severity === "error"
      ? "border-aui-bad"
      : pin.severity === "warning"
        ? "border-aui-warn"
        : "border-aui-accent";
  return (
    <tr data-slot="review-pin">
      <td colSpan={span} className="px-3 py-1.5 font-aui-sans">
        <p className={`whitespace-pre-wrap border-l-2 ${tone} pl-2 text-aui-xs`}>
          {pin.severity && <span className="mr-1 font-medium">{pin.severity}</span>}
          {pin.text}
        </p>
      </td>
    </tr>
  );
}
