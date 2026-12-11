import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import type { AgentSpec } from "./api.ts";
import { Label, Section } from "./ui.tsx";

type Review = NonNullable<AgentSpec["review"]>;
export type ReviewApprove = NonNullable<Review["approve"]>;
export type ReviewBlockOn = NonNullable<Review["block_on"]>;

/** What an agent's spec says when it says nothing: never approve, and block on errors. */
export const REVIEW_DEFAULTS = { approve: "never", block_on: "error" } as const satisfies Review;
const APPROVALS: readonly ReviewApprove[] = ["never", "when_clean"];
const BLOCKS: readonly ReviewBlockOn[] = ["error", "warning", "info"];

/** The review policy the spec holds, with its defaults filled in. */
export function reviewOf(spec: AgentSpec): { approve: ReviewApprove; block_on: ReviewBlockOn } {
  return {
    approve: spec.review?.approve ?? REVIEW_DEFAULTS.approve,
    block_on: spec.review?.block_on ?? REVIEW_DEFAULTS.block_on,
  };
}

/**
 * `obj` with `key` set to `value`, in the place the key already holds, so a
 * draft compared with what was saved differs only where it changed. Undefined
 * takes the key out.
 */
function put<T extends object, K extends keyof T>(obj: T, key: K, value: T[K] | undefined): T {
  if (value === undefined) {
    const { [key]: _, ...rest } = obj;
    return rest as T;
  }
  if (!(key in obj)) return { ...obj, [key]: value };
  return Object.fromEntries(Object.entries(obj).map(([k, v]) => [k, k === key ? value : v])) as T;
}

/**
 * The spec's review policy with `patch` applied. A field the patch does not
 * name is kept exactly as the spec holds it, written or left out. A patched
 * value that matches what was saved goes back to its saved form, so changing
 * a choice and changing it back leaves nothing unsaved. Every other field of
 * the spec is kept, in its place.
 */
export function withReview(spec: AgentSpec, patch: Partial<Review>, saved?: AgentSpec): AgentSpec {
  let review: Review = spec.review ?? {};
  for (const key of ["approve", "block_on"] as const) {
    if (!(key in patch)) continue;
    const value = patch[key];
    const back = saved && reviewOf(saved)[key] === value;
    review = put(review, key, (back ? saved?.review?.[key] : value) as never);
  }
  const unchanged = saved && JSON.stringify(review) === JSON.stringify(saved.review ?? {});
  return put(spec, "review", unchanged ? saved.review : review);
}

/**
 * The spec with its loadable skills set, in their place. The names that were
 * saved go back to their saved form; none leaves `skills` out. Every other
 * field is kept.
 */
export function withLoadable(spec: AgentSpec, names: string[], saved?: AgentSpec): AgentSpec {
  if (saved && JSON.stringify(names) === JSON.stringify(saved.skills?.loadable ?? []))
    return put(spec, "skills", saved.skills);
  return put(spec, "skills", names.length ? put(spec.skills ?? {}, "loadable", names) : undefined);
}

/**
 * How the agent's pull request reviews decide: whether the host may approve a
 * clean one, and the least severity that requests changes. Saved with the
 * agent's next revision.
 */
export function ReviewSettings({
  spec,
  saved,
  editable,
  onChange,
}: {
  spec: AgentSpec;
  /** The spec as saved, which a choice changed back returns to. */
  saved?: AgentSpec;
  editable: boolean;
  onChange: (next: AgentSpec) => void;
}) {
  const words = defaultCopy.agentReview;
  const review = reviewOf(spec);
  return (
    <Section title={words.title} hint={words.hint}>
      <div className="grid min-w-0 gap-4 sm:grid-cols-2">
        <Label text={words.approve} hint={words.approveHint[review.approve]}>
          <NativeSelect
            aria-label={words.approve}
            value={review.approve}
            disabled={!editable}
            onChange={(e) =>
              onChange(withReview(spec, { approve: e.target.value as ReviewApprove }, saved))
            }
          >
            {APPROVALS.map((a) => (
              <NativeSelectOption key={a} value={a}>
                {words.approves[a]}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Label>
        <Label text={words.blockOn} hint={words.blockOnHint}>
          <NativeSelect
            aria-label={words.blockOn}
            value={review.block_on}
            disabled={!editable}
            onChange={(e) =>
              onChange(withReview(spec, { block_on: e.target.value as ReviewBlockOn }, saved))
            }
          >
            {BLOCKS.map((b) => (
              <NativeSelectOption key={b} value={b}>
                {words.severities[b]}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Label>
      </div>
    </Section>
  );
}
