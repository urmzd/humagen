import type { ActionHandler } from "@humagen/core";
import { RendererProvider } from "@humagen/primitives";
import { type ReactNode, useState } from "react";
import { ActionContext } from "./buttons";
import { CitationContext, CitationRegistry } from "./citations";
import { DecisionPanel } from "./decision";
import { FormContext, FormStore } from "./form";
import { webImpls } from "./impls";

export { Amount } from "./amount";
export { ActionContext, buttonClass, DenseContext, Menu, smallButton } from "./buttons";
export { CodeText, type Mark } from "./CodeText";
export {
  CitationChip,
  CitationProvenance,
  CitationRegistry,
  Favicon,
  hostOf,
  SourceMark,
} from "./citations";
export { CodeBlock, CopyButton, Terminal } from "./code";
export { DecisionOption, DecisionPanel } from "./decision";
export { DocumentExcerpt, DocumentText, documentSet } from "./document";
export { fileExcerpt, isCode } from "./excerpt";
export { OpenMark, SummaryMark } from "./eye";
export { Feedback, FeedbackPromptContext, Rating, RatingSelectionContext } from "./feedback";
export { ArtifactIcon, FILE_TILE_EDGE, FileTile, phaseLabel } from "./file";
export { Checkboxes, FormContext, FormStore, useGroup } from "./form";
export {
  chipRefOf,
  type GitHubRef,
  GitHubRefKindsContext,
  GitHubRefLink,
  type GitHubRefWords,
  GitHubRefWordsContext,
  githubRefKinds,
  githubRefOf,
  refKey,
  remarkGitHubRefs,
} from "./github-refs";
export { type Highlighted, languageOf, lineTokens, type Token, useHighlight } from "./highlight";
export * from "./icons";
export { Fields, localizeTimes, MarkdownHeadingContext, webImpls } from "./impls";
export { MentionContext, remarkMentions, splitMentions } from "./mentions";
export {
  type ActionsExtra,
  ActionsExtraContext,
  ArtifactOpenContext,
  FileLookContext,
  type ItemActions,
  ItemActionsContext,
  type ItemStop,
  type ItemStops,
  ItemStopsContext,
  type ItemStopWords,
  NowContext,
  SuppressContext,
  type TurnItem,
  TurnMetaContext,
  timeLeft,
  useNow,
  useTurnMeta,
} from "./meta";
export {
  Collapse,
  Disclosure,
  Shimmer,
  ShimmerVerb,
  THINKING_VERBS,
  useDisclosure,
  useVerbSequence,
} from "./motion";
export { RequestBubble, readableMentions } from "./request";
export { SourceContext, type SourceExcerpt, type SourceLoader } from "./review";
export { ItemStopControl } from "./stop";
export * from "./Tooltip";
export { StatusIcon, statusLabel } from "./task";
export { FileThumb } from "./thumb";

/**
 * Render humagen components to the DOM. Clicks surface as the same
 * `UiAction` a Slack interaction decodes to, so one handler serves both.
 *
 * Holds one form store, so a Button's `collects` reads the Checkboxes group
 * rendered in the same surface.
 *
 * Children are laid out as one `.aui-stack`: shared components emit flat runs
 * of primitives, and the stack's sibling rules group them into cards.
 */
export function WebSurface({
  onAction = () => {},
  children,
  className,
}: {
  onAction?: ActionHandler;
  children: ReactNode;
  className?: string;
}) {
  const [citations] = useState(() => new CitationRegistry());
  const [form] = useState(() => new FormStore());
  return (
    <ActionContext.Provider value={onAction}>
      <CitationContext.Provider value={citations}>
        <FormContext.Provider value={form}>
          <RendererProvider
            renderer={{ surface: "web", impls: webImpls, overrides: { DecisionPanel } }}
          >
            <div className={`aui-stack font-aui-sans text-aui-fg ${className ?? ""}`}>
              {children}
            </div>
          </RendererProvider>
        </FormContext.Provider>
      </CitationContext.Provider>
    </ActionContext.Provider>
  );
}

export * from "./brand-icons.tsx";
