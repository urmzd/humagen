import type {
  ActionId,
  ActionPayload,
  ArtifactKind,
  ArtifactPhase,
  Citation,
  TaskStatus,
  Tone,
} from "@humagen/core";
import type { ComponentType, ReactNode } from "react";

/**
 * The primitive contract: the intersection of what every surface can draw.
 * Shared components are built only from these; each renderer implements all
 * of them. Props are data, not DOM: no className, no style, no event handlers.
 * Interaction goes through `action` and the renderer's ActionHandler.
 */

export interface ActionRef {
  id: ActionId;
  payload: ActionPayload;
}

export interface HeaderProps {
  text: string;
  /**
   * Where it sits in the page outline. 1 is the screen's one title, 2 a section,
   * 3 (the default) a heading inside a message or card. The web draws the
   * matching heading element; Slack has one header block for all of them.
   */
  level?: 1 | 2 | 3;
}

/**
 * Short formatted text. Standard markdown subset: bold, italic, strike, code,
 * links, and `{{time:ISO}}` tokens (see core `timeToken`) that each surface localizes.
 */
export interface TextProps {
  text: string;
}

/** Long-form model output in standard markdown. */
export interface MarkdownProps {
  text: string;
  /** Still arriving. The web shows a caret; Slack streams it with chat.appendStream instead. */
  streaming?: boolean;
}

export interface FieldsProps {
  items: {
    label: string;
    value: string;
    /**
     * A value too long for a field, shown whole under its label as a block of
     * its own: words that wrap, or JSON. A surface may fold a long one, and
     * says where it cut.
     */
    block?: "text" | "json";
  }[];
  /** Where every value can be read whole, for a surface that cuts a long one. */
  url?: string;
}

/** Small, muted secondary line(s). */
export interface ContextProps {
  items: string[];
}

export type DividerProps = Record<string, never>;

export interface CodeProps {
  text: string;
  language?: string;
  /** File path or label shown above the code. */
  title?: string;
}

/** A shell command and its output. Surfaces keep the tail and say how much was cut. */
export interface TerminalProps {
  command: string;
  cwd?: string;
  status: TaskStatus;
  exitCode?: number;
  durationMs?: number;
  output?: string;
}

/** Severity-framed note. Slack messages have no alert block; renderers degrade. */
export interface CalloutProps {
  tone: Tone;
  title?: string;
  text: string;
  /**
   * Raw words behind the plain ones (a runtime error), folded under a
   * control. The web opens them in place; Slack has nowhere to fold text,
   * so it leaves them out.
   */
  details?: { text: string; show: string; hide: string };
}

export interface ConfirmSpec {
  title: string;
  text: string;
  confirm: string;
  deny: string;
}

export interface ButtonProps {
  label: string;
  /** Supporting text for a choice shown as a row. */
  description?: string;
  action?: ActionRef;
  url?: string;
  style?: "primary" | "danger";
  confirm?: ConfirmSpec;
  /** Read aloud instead of the label; required when the label is ambiguous out of context. */
  accessibilityLabel?: string;
  /** Name of a Checkboxes group whose selection is sent with this action. */
  collects?: string;
  /** Show the text field in place of this button when the web host owns the reply. */
  textEntry?: string;
  /**
   * A note that may go with the action, such as what an agent should do
   * instead of a declined call: the placeholder of its field. A surface that
   * takes words asks first and sends what was written as `text`, or nothing
   * when it was left empty; one that cannot sends the action alone.
   */
  note?: string;
}

/** A group of checkboxes whose selection rides along with a Button that names it in `collects`. */
export interface CheckboxesProps {
  name: string;
  options: { id: string; label: string; description?: string; disabled?: boolean }[];
  selected: string[];
}

/** A file the agent produced, in any phase. Renderers own icons, previews, and download affordances. */
export interface FileProps {
  id: string;
  artifactId?: string;
  title: string;
  kind: ArtifactKind;
  phase: ArtifactPhase;
  mimeType?: string;
  sizeBytes?: number;
  version?: number;
  url?: string;
  downloadUrl?: string;
  description?: string;
  previewText?: string;
  thumbnailUrl?: string;
  error?: string;
}

/**
 * Secondary choices behind a chevron, attached to the button before it (a split
 * button on the web, an `overflow` menu on Slack). Keep the visible set to 2-3.
 */
export interface MenuProps {
  label: string;
  items: { label: string; action: ActionRef; description?: string; danger?: boolean }[];
}

export interface ActionsProps {
  /** A web choice is selected first and sent only by its explicit submit control. */
  confirmChoice?: { label: string; hint?: string; rows?: boolean };
  children: ReactNode;
  /** Change it when the proposal changes so clicks on an older copy can be told apart. */
  blockId?: string;
}

/** A decision's prompt, evidence and controls. Other surfaces can render the parts in order. */
export interface DecisionPanelProps {
  kind: "approval" | "question";
  state: "pending" | "recorded";
  heading: ReactNode;
  children?: ReactNode;
  controls?: ReactNode;
  meta?: ReactNode;
  detailsLabel?: string;
}

/**
 * The one-line point of the whole layout. Notifications and screen readers read
 * this instead of the blocks. Renders nothing visible on the web.
 */
export interface SummaryProps {
  text: string;
}

export interface TaskProps {
  id: string;
  title: string;
  status: TaskStatus;
  details?: string;
  output?: string;
  sources?: Citation[];
  sourceLabels?: CitationLabels;
  /**
   * Decision controls held by the task itself (a gated tool call). Surfaces that
   * can't put controls in a task row (Slack plans) render the approval card instead.
   */
  decision?: {
    approve: {
      label: string;
      action: ActionRef;
      style?: "primary" | "danger";
      confirm?: ConfirmSpec;
    };
    decline: { label: string; action: ActionRef };
    menu?: MenuProps["items"];
  };
}

/** Groups Tasks under a title. Children must be Task primitives. */
export interface PlanProps {
  title: string;
  children: ReactNode;
}

export interface CitationLabels {
  indexed: string;
  live: string;
  unknown: string;
  freshnessUnknown: string;
  lastGoodCopy: string;
  copyFrom: string;
  queriedLive: string;
}
export interface SourcesProps {
  items: Citation[];
  labels: CitationLabels;
  /** Immutable message/turn identity, never the source URL. */
  scope?: string;
}

/** Words for the optional comment prompt that follows a rating. */
export interface FeedbackPromptLabels {
  askUp: string;
  askDown: string;
  placeholder: string;
  send: string;
  skip: string;
  thanks: string;
  /** Quick reasons offered with a thumbs-down, in order. */
  reasons: { id: string; label: string }[];
}

export interface FeedbackProps {
  up: ActionRef;
  down: ActionRef;
  selected?: "up" | "down";
  /**
   * `rated` is what a surface that can't show a pressed button says once rated
   * (Slack's rating control keeps no selection): "Rated helpful".
   */
  labels?: { up: string; down: string; rated?: { up: string; down: string } };
  /**
   * The comment prompt shown after a rating, or `false` for none. The rating is
   * sent on the click; the prompt only adds a comment (`ActionId.feedbackComment`).
   * The web asks in place. Slack buttons can't, so the host opens `feedbackModal`.
   */
  prompt?: FeedbackPromptLabels | false;
  blockId?: string;
}

/**
 * One choice from a short list, sent the moment it changes. The renderer puts
 * the chosen option's id in the action's `option`. A Slack `static_select`.
 */
export interface SelectProps {
  label: string;
  options: { id: string; label: string }[];
  /** The option shown as chosen. Defaults to the first. */
  selected?: string;
  action: ActionRef;
}

/**
 * One line item: what it is, an optional muted line under it, and at most one
 * control at its end (a Button or a Select child). A Slack section with an accessory.
 */
export interface RowProps {
  /** Short formatted text, like Text. */
  text: string;
  detail?: string;
  /** Shown at the end when there is no control: "Connected to acme-corp". */
  status?: { tone: Tone; text: string };
  children?: ReactNode;
  /** Unique within the layout, for hosts that update one row. */
  blockId?: string;
}

/**
 * A free-text question with its send button. The web sends the typed words as
 * the action's `text`. Slack has nowhere to type outside a modal, so it shows
 * the button and the host collects the words in a form. Children (a Select, a
 * Button) sit under the field.
 */
export interface PromptProps {
  label: string;
  placeholder?: string;
  submit: { label: string; action: ActionRef };
  /**
   * Lines under the field, read out when they change: what went wrong with the
   * last question (tone "bad"), the files that go with the next one.
   */
  notices?: { tone: Tone; text: string }[];
  children?: ReactNode;
}

/** A small grid of places to go, each with a line saying what it is for. */
export interface TilesProps {
  label?: string;
  items: {
    id: string;
    label: string;
    description?: string;
    /** A count beside the label. */
    badge?: number;
    action?: ActionRef;
    url?: string;
  }[];
}

/**
 * A number the reader types, sent with its button as the action's `option`
 * (the number in `unit`, as a plain decimal string). The web draws a number
 * field beside the button. Slack has no number field in messages: it shows
 * the button only when the host says it opens `amountModal` on the click
 * (`renderToSlack(…, { amountForm: true })`), and nothing otherwise, so no
 * button leads nowhere.
 */
export interface AmountProps {
  label: string;
  /** "usd" takes dollars and cents and shows a dollar sign; anything else is a whole number. */
  unit: string;
  /** The amount must be more than this, such as the limit in force. */
  above?: number;
  /** The amount may be at most this. */
  max?: number;
  /** A muted line under the field. */
  hint?: string;
  submit: { label: string; action: ActionRef; style?: "primary" | "danger" };
}

/**
 * What a person asked, in their own words. The web draws who asked over their
 * bubble; Slack posts "who: words" as the message a thread hangs from.
 *
 * `by` is the person's name, or a mention such as `<@U123>`. `text` is raw:
 * what they typed, not Slack's entity-encoded form, so decode `&lt;`, `&gt;`
 * and `&amp;` from a Slack event first. In both, user mentions (`<@U…>`) and
 * channel links (`<#C…>`) are kept (the web shows them as "@name"); anything
 * else, including `<!channel>` and links, is shown as text and never pings.
 */
export interface RequestProps {
  by: string;
  text: string;
}

/**
 * A structured code review an agent returned: who reviewed what, the point, how
 * many findings of each severity, the findings with their evidence, notes and
 * related links. All words are given; the renderer lays them out. The web draws
 * a card; Slack a header, sections and context lines, with each follow-up as
 * words to copy, since its composer is Slack's own.
 */
export interface ReviewProps {
  title: string;
  /** The reviewer's verdict, worded ("Changes requested"), drawn as a status beside the title. */
  verdict?: { label: string; tone: Tone };
  /** The commit the review read, short, with a link when known. */
  commit?: { label: string; url?: string };
  pullRequest?: { label: string; url: string };
  /** Opens the console review pane. Renderers without a pane omit it. */
  openReview?: Pick<ButtonProps, "label" | "action">;
  summary?: string;
  /** Still arriving: only the summary is known. Drawn still, with `pendingLabel`. */
  pending?: boolean;
  pendingLabel?: string;
  /** One per severity, in order, with its label ("2 warnings") and tone. */
  counts: { id: string; label: string; count: number; tone: Tone }[];
  groups: {
    id: string;
    label: string;
    tone: Tone;
    findings: {
      title: string;
      /** Who found it, worded: "Found by security-reviewer". */
      foundBy?: string;
      location?: { label: string; url?: string };
      change?: string;
      feedback?: FeedbackProps;
      /**
       * What is wrong and why. A finding with a body shows its suggestion
       * under it with a visible label; one without leads with the suggestion.
       */
      body?: string;
      suggestion?: string;
      evidence?: {
        observation: string;
        source: {
          label: string;
          action?: ActionRef;
          url?: string;
          /**
           * Lines at a full commit SHA. A renderer whose host can read them
           * (the web's SourceContext) shows the code in place.
           */
          code?: { repo: string; sha: string; path: string; start: number; end: number };
        };
      }[];
      /** The words of the follow-up, shown where there is no button. */
      prompt?: string;
      followUp?: { label: string; action: ActionRef; accessibilityLabel?: string };
    }[];
  }[];
  labels: {
    severity: string;
    suggestion: string;
    evidence: string;
    followUpPrompt: string;
    noFindings: string;
    /** Words for shown code: the link to GitHub, and while or if it cannot be read. */
    /** `show` is read aloud before the place: "Show the code at" a/b.go:3. */
    source?: { open: string; loading: string; failed: string; show: string };
  };
  comments?: { label: string; items: string[] };
  related?: { label: string; items: { title: string; url: string }[] };
  /**
   * The whole review as Markdown, for a renderer that can copy it. The web
   * copies it to the clipboard in place; Slack leaves it out.
   */
  copyMarkdown?: { label: string; done: string; text: string };
}

export interface TableProps {
  columns: { key: string; label: string; align?: "left" | "center" | "right" }[];
  rows: Record<string, string | number>[];
}

export interface PrimitiveProps {
  Header: HeaderProps;
  Text: TextProps;
  Markdown: MarkdownProps;
  Fields: FieldsProps;
  Context: ContextProps;
  Divider: DividerProps;
  Code: CodeProps;
  Callout: CalloutProps;
  Button: ButtonProps;
  Actions: ActionsProps;
  Task: TaskProps;
  Plan: PlanProps;
  Sources: SourcesProps;
  Feedback: FeedbackProps;
  Table: TableProps;
  Summary: SummaryProps;
  Terminal: TerminalProps;
  Checkboxes: CheckboxesProps;
  File: FileProps;
  Menu: MenuProps;
  Select: SelectProps;
  Row: RowProps;
  Prompt: PromptProps;
  Tiles: TilesProps;
  Amount: AmountProps;
  Request: RequestProps;
  Review: ReviewProps;
}

export type PrimitiveName = keyof PrimitiveProps;

/** What a renderer supplies: one component per primitive. */
export type PrimitiveImpls = { [K in PrimitiveName]: ComponentType<PrimitiveProps[K]> };

export type SurfaceKind = "web" | "slack";

/**
 * A surface's own drawing of a shared component, by the component's name
 * (see `overridable`). It takes the component's props and `base`, the
 * shared drawing, which it renders whenever its own cannot hold the content.
 */
export type Override<P> = ComponentType<P & { base: ComponentType<P> }>;

export interface Renderer {
  surface: SurfaceKind;
  /** Narrower placement within a surface, e.g. Slack "message" vs "modal". */
  placement?: string;
  impls: PrimitiveImpls;
  /** Shared components this renderer draws its own way. Any other is drawn from primitives. */
  // biome-ignore lint/suspicious/noExplicitAny: each override is typed where it is written.
  overrides?: Partial<Record<string, Override<any>>>;
}
