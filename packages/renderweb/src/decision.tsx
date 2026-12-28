import type { DecisionPanelProps } from "@humagen/primitives";
import { type ReactNode, useId } from "react";
import { SummaryMark } from "./eye";
import { CheckIcon, HandIcon } from "./icons";

/**
 * Something that waits for a person, laid out as a failure's line is: a shape
 * and the words from the left edge, what to press at the right end. What it is
 * about sits under the words, on their edge, and the buttons then follow it.
 * Once settled it is one line, and its eye shows what was decided on.
 */
export function DecisionPanel({
  kind,
  state,
  heading,
  children,
  controls,
  meta,
  detailsLabel,
}: DecisionPanelProps) {
  const title = useId();
  const settled = state === "recorded";
  const mark = (
    <span className="aui-decision-mark" aria-hidden="true">
      {settled ? <CheckIcon size={16} /> : <HandIcon size={16} />}
    </span>
  );
  const words = (
    // biome-ignore lint/a11y/useSemanticElements: Shared Text renders a paragraph and cannot sit inside a native heading.
    <div id={title} role="heading" aria-level={3} className="aui-decision-heading">
      {heading}
    </div>
  );
  const content = children && <div className="aui-decision-content">{children}</div>;
  return (
    <section
      aria-labelledby={title}
      className="aui-decision"
      data-aui-decision={kind}
      data-state={state}
    >
      {settled && content && detailsLabel ? (
        <details className="aui-decision-details">
          <summary>
            {mark}
            {/* One cell beside the mark, so a record that wraps starts where the words do. */}
            <div className="aui-decision-line">
              {words}
              <div className="aui-decision-record">
                {meta && <div className="aui-decision-meta">{meta}</div>}
                <span className="aui-decision-more" title={detailsLabel}>
                  <SummaryMark className="" />
                  <span className="sr-only">{detailsLabel}</span>
                </span>
              </div>
            </div>
          </summary>
          {content}
        </details>
      ) : (
        <>
          {mark}
          {words}
          {content}
          {(controls || meta) && (
            <div className="aui-decision-footer">
              {meta && <div className="aui-decision-meta">{meta}</div>}
              {controls}
            </div>
          )}
        </>
      )}
    </section>
  );
}

export function DecisionOption({
  name,
  label,
  description,
  selected,
  disabled,
  onSelect,
}: {
  name: string;
  label: ReactNode;
  description?: ReactNode;
  selected: boolean;
  disabled?: boolean;
  onSelect: () => void;
}) {
  const hint = useId();
  return (
    <label className="aui-decision-option">
      <input
        type="radio"
        name={name}
        checked={selected}
        disabled={disabled}
        onChange={onSelect}
        aria-describedby={description ? hint : undefined}
      />
      <span className="aui-decision-option-mark" aria-hidden="true">
        <CheckIcon size={10} />
      </span>
      <span className="min-w-0">
        <span className="block">{label}</span>
        {description && (
          <span id={hint} className="aui-decision-option-description" aria-hidden="true">
            {description}
          </span>
        )}
      </span>
    </label>
  );
}
