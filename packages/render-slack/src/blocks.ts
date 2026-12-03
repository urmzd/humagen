import { defaultCopy } from "@humagen/components";
import { type Citation, encodeAction, formatBytes, type Tone } from "@humagen/core";
import type { PrimitiveName, PrimitiveProps, TaskProps } from "@humagen/primitives";
import { escapeSlackText, inertName, isMention, plainName, toMrkdwn, toPlain } from "./mrkdwn";
import type { HostChild, HostNode } from "./reconciler";
import { nextBreak } from "./split";
import { slackTaskNote, slackTaskStatus } from "./status";

/** Block Kit JSON. Kept loose: Slack's schema moves faster than any typing of it. */
export type Block = Record<string, unknown> & { type: string };

export type Placement = "message" | "modal" | "home";

/** Documented Block Kit limits (docs.slack.dev/reference/block-kit). */
export const LIMITS = {
  blocks: { message: 50, modal: 100, home: 100 },
  header: 150,
  sectionText: 3000,
  field: 2000,
  fields: 10,
  contextElements: 10,
  actionsElements: 25,
  buttonText: 75,
  accessibilityLabel: 75,
  actionId: 255,
  markdownTotal: 12000,
  alertText: 200,
  planTasks: 50,
  tableRows: 100,
  tableCols: 20,
  fallbackText: 4000,
  blockId: 255,
  terminalLines: 40,
  terminalChars: 2500,
  taskText: 256,
  selectOptions: 100,
  optionText: 75,
  optionValue: 150,
} as const;

export interface SerializeOptions {
  /**
   * Draw Slack's own blocks (card, carousel, container) where a shared
   * component has them (`native.tsx`). False draws the sections and actions
   * in their place. Default true.
   */
  native?: boolean;
  /**
   * The host opens `amountModal` when an `Amount` button is clicked. Without
   * it an `Amount` renders nothing on Slack, since its button would lead nowhere.
   */
  amountForm?: boolean;
}

export interface SerializeResult {
  /** The first message. Complete on its own unless `pages` has more than one entry. */
  blocks: Block[];
  /**
   * Everything, split into messages Slack accepts. `pages[0]` is `blocks`; post the
   * rest as follow-ups in the same thread, in order. Modals and Home have one page.
   */
  pages: Block[][];
  /** Top-level fallback text: notifications and screen readers read this, not blocks. */
  text: string;
  /** Limits hit and degradations applied. Empty when the output is lossless. */
  warnings: string[];
  /**
   * The same layout drawn with sections and actions in place of Slack's own
   * blocks, when it has any of them. Post it when Slack refuses this one
   * (`invalid_blocks`); `fallbackOf` finds it from one page.
   */
  fallback?: SerializeResult;
}

/** Host type of a shared component drawn as Slack's own blocks (`native.tsx`). */
export const NATIVE = "slack:Native";
/** Under a `NATIVE` node: what is drawn after its blocks, only when they are drawn. */
export const NATIVE_MORE = "slack:NativeMore";

/** Each page that holds native blocks, and the page to post in its place. */
const FALLBACKS = new WeakMap<readonly unknown[], Block[] | null>();

/**
 * The page to post when Slack refuses `page` as `invalid_blocks`: the same
 * page drawn with sections in place of Slack's own blocks. Both layouts
 * split into the same messages (`units`), so there always is one; null only
 * if they ever did not, when the message's text alone stands in for it.
 * Undefined when the page has no native blocks to take back.
 */
export function fallbackOf(page: readonly unknown[]): Block[] | null | undefined {
  return FALLBACKS.get(page);
}

const TONE_PREFIX: Record<Tone, string> = {
  ok: ":white_check_mark:",
  warn: ":warning:",
  bad: ":x:",
  info: ":information_source:",
  neutral: "",
};

const ALERT_LEVEL: Record<Tone, string> = {
  ok: "success",
  warn: "warning",
  bad: "error",
  info: "info",
  neutral: "default",
};

class Serializer {
  blocks: Block[] = [];
  fallback: string[] = [];
  warnings: string[] = [];
  markdownUsed = 0;
  tables = 0;
  summary: string | null = null;
  /** Slack's own blocks drawn in place of a shared component's sections. */
  natives = new Set<Block>();
  /**
   * Blocks that stand for one shared component, by their first index: where
   * they end, and how many blocks its sections are. A message never splits
   * one, and counts its sections whichever way it is drawn, so its native
   * layout and its sections split into the same messages.
   */
  units = new Map<number, { end: number; weight: number }>();
  /** Block indexes where a new message must start (the markdown budget ran out). */
  breaks = new Set<number>();
  /** Accessories each sit in their own block; number them across the layout so no two match. */
  accessories = 0;
  /**
   * A link button carries no action, so its id only has to be unique: links
   * are numbered across the layout, whatever block they sit in.
   */
  links = 0;

  constructor(
    readonly placement: Placement,
    readonly options: SerializeOptions = {},
  ) {}

  clip(text: string, max: number, what: string): string {
    if (text.length <= max) return text;
    this.warnings.push(`${what} clipped from ${text.length} to ${max} chars`);
    return `${text.slice(0, max - 1)}…`;
  }

  plain(text: string, max: number, what: string) {
    return { type: "plain_text", text: this.clip(text, max, what), emoji: true };
  }

  mrkdwn(text: string, max: number, what: string) {
    return { type: "mrkdwn", text: this.clip(toMrkdwn(text), max, what) };
  }

  /** Button action_ids must be unique per block; suffix the shared id with its index. */
  actionId(base: string, index: number) {
    return this.clip(`${base}#${index}`, LIMITS.actionId, "action_id");
  }

  richText(text: string): Block {
    return {
      type: "rich_text",
      elements: [{ type: "rich_text_section", elements: [{ type: "text", text }] }],
    };
  }

  task(t: TaskProps, inPlan = false) {
    const note = slackTaskNote(t.status);
    const output = [note, t.output].filter(Boolean).join(" · ") || undefined;
    return {
      task_id: t.id,
      title: this.clip(t.title, 256, "task title"),
      status: slackTaskStatus(t.status, inPlan),
      ...(t.details
        ? { details: this.richText(this.clip(t.details, LIMITS.taskText, "task details")) }
        : {}),
      ...(output
        ? { output: this.richText(this.clip(output, LIMITS.taskText, "task output")) }
        : {}),
      ...(t.sources?.length
        ? {
            sources: t.sources
              .filter((s) => s.url)
              .map((s) => ({ type: "url", url: s.url, text: s.title })),
          }
        : {}),
    };
  }

  citationLine(c: Citation, n: number): string {
    // Titles and sources come from documents: escaped, so a title can't ping or end the link.
    const name = escapeSlackText(c.title);
    const title = c.url ? `<${escapeSlackText(c.url).replaceAll("|", "%7C")}|${name}>` : name;
    return `[${n}] ${title}${c.source ? ` · ${escapeSlackText(c.source)}` : ""}`;
  }

  /**
   * A shared component Slack draws its own way: its native blocks and what
   * follows them, or, without them, the shared drawing it holds. The
   * message's text is always the shared drawing's.
   */
  native(node: HostNode) {
    const { blocks, warnings = [] } = node.props as { blocks?: Block[]; warnings?: string[] };
    const children = flatten(node.children);
    const base = children.filter((c) => c.type !== NATIVE_MORE);
    this.warnings.push(...warnings);
    const start = this.blocks.length;
    if (!blocks || this.options.native === false) {
      for (const c of base) this.node(c);
      const end = this.blocks.length;
      if (blocks && end > start) this.units.set(start, { end, weight: end - start });
      return;
    }
    const words = new Serializer(this.placement, this.options);
    for (const c of base) words.node(c);
    this.summary ??= words.summary;
    this.fallback.push(...words.fallback);
    for (const b of blocks) {
      this.natives.add(b);
      this.blocks.push(b);
    }
    for (const more of children.filter((c) => c.type === NATIVE_MORE)) {
      for (const c of flatten(more.children)) this.node(c);
    }
    const end = this.blocks.length;
    // Counted as its sections, which are never fewer blocks than Slack's own.
    this.units.set(start, { end, weight: words.blocks.length });
  }

  node(node: HostNode) {
    if (node.type === NATIVE) return this.native(node);
    const name = node.type.replace(/^aui:/, "") as PrimitiveName;
    const p = node.props as never;
    switch (name) {
      case "Header":
        return this.header(p);
      case "Text":
        return this.text(p);
      case "Markdown":
        return this.markdown(p);
      case "Fields":
        return this.fields(p);
      case "Context":
        return this.context(p);
      case "Divider":
        return this.blocks.push({ type: "divider" });
      case "Code":
        return this.code(p);
      case "Callout":
        return this.callout(p);
      case "Actions":
        return this.actions(node);
      case "Menu":
        return this.actions({ ...node, props: {}, children: [node] });
      case "Button":
        return this.actions({ ...node, children: [node] });
      case "Task":
        return this.blocks.push({ type: "task_card", ...this.task(p) });
      case "Plan":
        return this.plan(node);
      case "Sources":
        return this.sources(p);
      case "Feedback":
        return this.feedback(p);
      case "Table":
        return this.table(p);
      case "Terminal":
        return this.terminal(p);
      case "Checkboxes":
        return this.checkboxes(p);
      case "File":
        return this.file(p);
      case "Select":
        return this.blocks.push(this.section((p as PrimitiveProps["Select"]).label, node));
      case "Row":
        return this.row(node);
      case "Prompt":
        return this.prompt(node);
      case "Tiles":
        return this.tiles(p);
      case "Amount":
        return this.amount(p);
      case "Request":
        return this.request(p);
      case "Review":
        return this.review(p);
      case "Summary":
        // First summary wins: the outermost component states the point.
        this.summary ??= toPlain((p as PrimitiveProps["Summary"]).text);
        return;
      default:
        this.warnings.push(`unknown host node ${node.type} dropped`);
    }
  }

  header({ text }: PrimitiveProps["Header"]) {
    this.fallback.push(text);
    this.blocks.push({ type: "header", text: this.plain(text, LIMITS.header, "header") });
  }

  text({ text }: PrimitiveProps["Text"]) {
    this.fallback.push(toPlain(text));
    this.blocks.push({
      type: "section",
      text: this.mrkdwn(text, LIMITS.sectionText, "section text"),
    });
  }

  markdown({ text }: PrimitiveProps["Markdown"]) {
    if (this.placement !== "message") {
      // markdown blocks are message-only; degrade to section mrkdwn elsewhere.
      return this.text({ text });
    }
    this.fallback.push(text);
    // Markdown shares 12k per message: what doesn't fit continues in the next one.
    let rest = text;
    for (;;) {
      const left = LIMITS.markdownTotal - this.markdownUsed;
      // Too little room for more than a fragment: the whole text moves on.
      const cut =
        left < LIMITS.markdownTotal / 4 && rest.length > left
          ? { head: "", tail: rest }
          : nextBreak(rest, left);
      if (!cut) break;
      if (cut.head.trim()) this.blocks.push({ type: "markdown", text: cut.head });
      rest = cut.tail;
      this.breaks.add(this.blocks.length);
      this.markdownUsed = 0;
    }
    this.markdownUsed += rest.length;
    if (rest.trim()) this.blocks.push({ type: "markdown", text: rest });
  }

  fields({ items, url }: PrimitiveProps["Fields"]) {
    // Fields go in sections of ten. A long value is its label, then its
    // words in a block, cut as a code block is cut, with a line that says
    // so and where to read the rest.
    let run: typeof items = [];
    const flush = () => {
      for (let i = 0; i < run.length; i += LIMITS.fields) {
        this.blocks.push({
          type: "section",
          fields: run
            .slice(i, i + LIMITS.fields)
            .map((f) => this.mrkdwn(`**${f.label}**\n${f.value}`, LIMITS.field, "field")),
        });
      }
      run = [];
    };
    for (const f of items) {
      if (!f.block) {
        run.push(f);
        continue;
      }
      flush();
      this.code({ text: f.value, title: f.label });
      if (f.value.length > LIMITS.sectionText) {
        this.blocks.push({
          type: "context",
          elements: [
            this.mrkdwn(
              defaultCopy.slackBlocks.valueCut(f.label, url),
              LIMITS.sectionText,
              "context",
            ),
          ],
        });
      }
    }
    flush();
  }

  context({ items }: PrimitiveProps["Context"]) {
    for (let i = 0; i < items.length; i += LIMITS.contextElements) {
      this.blocks.push({
        type: "context",
        elements: items
          .slice(i, i + LIMITS.contextElements)
          .map((t) => this.mrkdwn(t, LIMITS.sectionText, "context")),
      });
    }
  }

  terminal({ command, cwd, status, exitCode, durationMs, output }: PrimitiveProps["Terminal"]) {
    const state =
      status === "in_progress"
        ? "Running"
        : status === "pending"
          ? "Queued"
          : exitCode === undefined
            ? status === "error"
              ? "Failed"
              : "Done"
            : exitCode === 0
              ? "Passed"
              : "Failed";
    const meta = [
      `*${state}*`,
      // A passed command says so; only a failure needs its code.
      exitCode !== undefined && exitCode !== 0 ? `exit ${exitCode}` : null,
      durationMs !== undefined ? `${(durationMs / 1000).toFixed(1)}s` : null,
      cwd ? `\`${escapeSlackText(cwd)}\`` : null,
    ].filter(Boolean);
    this.fallback.push(`$ ${command} (${state.toLowerCase()})`);
    this.blocks.push({
      type: "context",
      elements: [{ type: "mrkdwn", text: meta.join(" · ") }],
    });
    // Coding agents need the output, but only the end of it: keep the tail and say what was cut.
    const lines = (output ?? "").split("\n");
    let tail = lines.slice(-LIMITS.terminalLines).join("\n");
    if (tail.length > LIMITS.terminalChars) tail = tail.slice(-LIMITS.terminalChars);
    const cut = lines.length - tail.split("\n").length;
    const body = [`$ ${command}`, cut > 0 ? `… ${cut} earlier lines` : null, tail || null]
      .filter((x) => x !== null)
      .join("\n");
    this.blocks.push(this.preformatted(body));
  }

  /** Checkboxes live in an actions block; the host reads state.values when a button is clicked. */
  checkboxes({ name, options, selected }: PrimitiveProps["Checkboxes"]) {
    const option = (o: (typeof options)[number]) => ({
      text: this.mrkdwn(`**${o.label}**`, 150, "checkbox label"),
      ...(o.description
        ? { description: this.plain(o.description, 150, "checkbox description") }
        : {}),
      value: o.id,
    });
    const enabled = options.filter((o) => !o.disabled).slice(0, 10);
    if (options.length > 10) this.warnings.push(`${options.length} checkboxes; Slack shows 10`);
    // Nothing to tick: Slack refuses a checkboxes element with no options.
    if (enabled.length === 0) return;
    const initial = enabled.filter((o) => selected.includes(o.id)).map(option);
    this.blocks.push({
      type: "actions",
      block_id: this.clip(`checkboxes:${name}`, LIMITS.blockId, "block_id"),
      elements: [
        {
          type: "checkboxes",
          action_id: this.clip(`aui.select#${name}`, LIMITS.actionId, "action_id"),
          options: enabled.map(option),
          ...(initial.length ? { initial_options: initial } : {}),
        },
      ],
    });
  }

  /**
   * Ready files become a card (title, type and size, description, Download/Open).
   * Other phases are a single muted line, so a pending file never looks downloadable.
   */
  file(f: PrimitiveProps["File"]) {
    const kind = f.kind.charAt(0).toUpperCase() + f.kind.slice(1);
    const meta = [
      kind,
      f.sizeBytes !== undefined ? formatBytes(f.sizeBytes) : null,
      f.version ? `v${f.version}` : null,
    ]
      .filter(Boolean)
      .join(" · ");
    const name = `\`${f.title}\``;
    const line: Record<Exclude<typeof f.phase, "ready" | "failed">, string> = {
      queued: `Queued: ${name}`,
      generating: `Creating ${name}…`,
      waiting: `Waiting for approval to create ${name}`,
      finalizing: `Finishing ${name}…`,
      denied: `~~${f.title}~~ Not created: approval denied`,
    };
    if (f.phase === "failed") {
      this.fallback.push(`Couldn't create ${f.title}`);
      this.blocks.push({
        type: "section",
        text: this.mrkdwn(
          `:x: **Couldn't create ${f.title}**${f.error ? `\n${f.error}` : ""}`,
          LIMITS.sectionText,
          "file error",
        ),
      });
      return;
    }
    if (f.phase !== "ready") {
      this.blocks.push({
        type: "context",
        elements: [{ type: "mrkdwn", text: toMrkdwn(line[f.phase]) }],
      });
      return;
    }
    this.fallback.push(`${f.title} (${meta})`);
    const actions = [
      f.downloadUrl ? { label: "Download", url: f.downloadUrl } : null,
      f.url ? { label: "Open", url: f.url } : null,
    ].filter((a): a is { label: string; url: string } => a !== null);
    this.blocks.push({
      type: "card",
      title: this.mrkdwn(`**${f.title}**`, 150, "card title"),
      subtitle: this.mrkdwn(meta, 150, "card subtitle"),
      ...(f.description || f.previewText
        ? { body: this.mrkdwn(f.description ?? f.previewText ?? "", 200, "card body") }
        : {}),
      ...(actions.length
        ? {
            actions: actions.map((a, i) => ({
              type: "button",
              text: this.plain(a.label, LIMITS.buttonText, "button label"),
              url: a.url,
              action_id: this.actionId(`aui.file.${a.label.toLowerCase()}`, i),
              accessibility_label: `${a.label} ${f.title}`,
            })),
          }
        : {}),
    });
  }

  preformatted(text: string): Block {
    return {
      type: "rich_text",
      elements: [
        {
          type: "rich_text_preformatted",
          elements: [{ type: "text", text: this.clip(text, LIMITS.sectionText, "code") }],
        },
      ],
    };
  }

  code({ text, title }: PrimitiveProps["Code"]) {
    if (title) {
      this.blocks.push({
        type: "context",
        elements: [{ type: "mrkdwn", text: `\`${escapeSlackText(title)}\`` }],
      });
    }
    this.blocks.push(this.preformatted(text));
  }

  callout({ tone, title: given, text }: PrimitiveProps["Callout"]) {
    // A title is words, and may carry a name a person chose: it formats, links and pings nothing.
    const title = given ? inertName(given) : given;
    const line = title ? `${title}: ${text}` : text;
    this.fallback.push(line);
    // alert blocks exist only in modals; messages and Home get a framed section.
    if (
      this.placement === "modal" &&
      toMrkdwn(title ? `**${title}**: ${text}` : text).length <= LIMITS.alertText
    ) {
      this.blocks.push({
        type: "alert",
        text: this.mrkdwn(title ? `**${title}**: ${text}` : text, LIMITS.alertText, "alert"),
        level: ALERT_LEVEL[tone],
      });
      return;
    }
    const prefix = TONE_PREFIX[tone];
    const head = title ? `**${title}**\n` : "";
    this.blocks.push({
      type: "section",
      text: this.mrkdwn(
        `${prefix ? `${prefix} ` : ""}${head}${text}`,
        LIMITS.sectionText,
        "callout",
      ),
    });
  }

  button(p: PrimitiveProps["Button"], index: number): Block {
    return {
      type: "button",
      text: this.plain(p.label, LIMITS.buttonText, "button label"),
      ...(p.action
        ? { action_id: this.actionId(p.action.id, index), value: encodeAction(p.action.payload) }
        : { action_id: this.actionId("aui.link", this.links++) }),
      ...(p.url ? { url: p.url } : {}),
      ...(p.style ? { style: p.style } : {}),
      ...(p.accessibilityLabel
        ? {
            accessibility_label: this.clip(
              p.accessibilityLabel,
              LIMITS.accessibilityLabel,
              "accessibility label",
            ),
          }
        : {}),
      ...(p.confirm
        ? {
            confirm: {
              title: this.plain(p.confirm.title, 100, "confirm title"),
              text: this.plain(p.confirm.text, 300, "confirm text"),
              confirm: this.plain(p.confirm.confirm, 30, "confirm button"),
              deny: this.plain(p.confirm.deny, 30, "deny button"),
              ...(p.style === "danger" ? { style: "danger" } : {}),
            },
          }
        : {}),
    };
  }

  actions(node: HostNode) {
    const children = flatten(node.children);
    const buttons = children.filter((c) => c.type === "aui:Button");
    const menus = children.filter((c) => c.type === "aui:Menu");
    if (buttons.length > LIMITS.actionsElements) {
      this.warnings.push(
        `${buttons.length} buttons exceed ${LIMITS.actionsElements} per actions block; extras dropped (use a modal with select options)`,
      );
    }
    const { blockId } = node.props as { blockId?: string };
    const elements = [
      ...buttons
        .slice(0, LIMITS.actionsElements - menus.length)
        .map((b, i) => this.button(b.props as unknown as PrimitiveProps["Button"], i)),
      ...menus.map((m, i) => this.overflow(m.props as unknown as PrimitiveProps["Menu"], i)),
    ];
    // Slack refuses an actions block with no elements: a row with nothing to offer is left out.
    if (elements.length === 0) return;
    this.blocks.push({
      type: "actions",
      ...(blockId ? { block_id: this.clip(blockId, LIMITS.blockId, "block_id") } : {}),
      elements,
    });
  }

  /**
   * Slack's `overflow` has one action_id for the whole menu, so each option's
   * value carries its own humagen action. Decode with `decodeSlackAction`.
   */
  overflow({ items }: PrimitiveProps["Menu"], index: number): Block {
    if (items.length > 5)
      this.warnings.push(`menu has ${items.length} items; Slack overflow shows 5`);
    return {
      type: "overflow",
      action_id: this.actionId("aui.menu", index),
      options: items.slice(0, 5).map((item) => {
        let value = JSON.stringify({ id: item.action.id, p: item.action.payload });
        // A list of ids too long for Slack's value goes, rather than being cut
        // into something that cannot be read: the host reads the list from the
        // message itself (a batch's Approve All reads the calls it showed).
        if (value.length > 150 && item.action.payload.selection) {
          const { selection: _, ...rest } = item.action.payload;
          value = JSON.stringify({ id: item.action.id, p: rest });
        }
        if (value.length > 150)
          this.warnings.push(`menu value for "${item.label}" exceeds 150 chars`);
        return {
          text: this.plain(item.label, 75, "menu label"),
          ...(item.description
            ? { description: this.plain(item.description, 75, "menu description") }
            : {}),
          value: value.slice(0, 150),
        };
      }),
    };
  }

  /**
   * Slack's `static_select` has one action_id, so each option's value carries
   * the whole action with `option` filled in, like an overflow menu. Decode
   * with `decodeSlackAction`.
   */
  select({ label, options, selected, action }: PrimitiveProps["Select"]): Block {
    if (options.length > LIMITS.selectOptions) {
      this.warnings.push(
        `select has ${options.length} options; Slack shows ${LIMITS.selectOptions}`,
      );
    }
    const option = (o: (typeof options)[number]) => {
      const value = JSON.stringify({ id: action.id, p: { ...action.payload, option: o.id } });
      if (value.length > LIMITS.optionValue) {
        this.warnings.push(`select value for "${o.label}" exceeds ${LIMITS.optionValue} chars`);
      }
      return {
        text: this.plain(o.label, LIMITS.optionText, "option label"),
        value: value.slice(0, LIMITS.optionValue),
      };
    };
    const shown = options.slice(0, LIMITS.selectOptions);
    const initial = shown.find((o) => o.id === selected) ?? shown[0];
    return {
      type: "static_select",
      action_id: this.actionId(action.id, this.accessories++),
      placeholder: this.plain(label, 150, "select placeholder"),
      options: shown.map(option),
      ...(initial ? { initial_option: option(initial) } : {}),
    };
  }

  /** A section whose accessory is the node's first Button or Select child. */
  section(text: string, node: HostNode, blockId?: string): Block {
    this.fallback.push(toPlain(text));
    const control =
      node.type === "aui:Select"
        ? node
        : flatten(node.children).find((c) => c.type !== "aui:Summary");
    const accessory =
      control?.type === "aui:Select"
        ? this.select(control.props as unknown as PrimitiveProps["Select"])
        : control?.type === "aui:Button"
          ? this.button(control.props as unknown as PrimitiveProps["Button"], this.accessories++)
          : null;
    if (control && !accessory) this.warnings.push(`${control.type} can't be a section accessory`);
    return {
      type: "section",
      ...(blockId ? { block_id: this.clip(blockId, LIMITS.blockId, "block_id") } : {}),
      text: this.mrkdwn(text, LIMITS.sectionText, "section text"),
      ...(accessory ? { accessory } : {}),
    };
  }

  row(node: HostNode) {
    const { text, detail, status, blockId } = node.props as unknown as PrimitiveProps["Row"];
    const controls = flatten(node.children);
    if (controls.length > 1)
      this.warnings.push(`row has ${controls.length} controls; Slack shows 1`);
    // Slack can't put a status beside the text, so it reads as the last line.
    const lines = [text, detail, status?.text].filter(Boolean).join("\n");
    this.blocks.push(this.section(lines, node, blockId));
  }

  /** Slack can't take typed words outside a modal: the button asks the host to open one. */
  prompt(node: HostNode) {
    const { label, submit, notices } = node.props as unknown as PrimitiveProps["Prompt"];
    const button: HostNode = {
      type: "aui:Button",
      props: { label: submit.label, action: submit.action },
      children: [],
    };
    this.blocks.push(this.section(`**${label}**`, { ...node, children: [button] }));
    // No color to lean on: an error says so in words.
    if (notices?.length) {
      this.context({
        items: notices.map((n) => (n.tone === "bad" ? `**Error:** ${n.text}` : n.text)),
      });
    }
    for (const child of flatten(node.children)) this.node(child);
  }

  tiles({ label, items }: PrimitiveProps["Tiles"]) {
    if (label) this.text({ text: `**${label}**` });
    for (const item of items) {
      const head = `**${item.label}**${item.badge !== undefined ? ` (${item.badge})` : ""}`;
      const open: HostNode = {
        type: "aui:Button",
        props: {
          label: "Open",
          accessibilityLabel: `Open ${item.label}`,
          ...(item.action ? { action: item.action } : {}),
          ...(item.url ? { url: item.url } : {}),
        },
        children: [],
      };
      this.blocks.push(
        this.section([head, item.description].filter(Boolean).join("\n"), {
          type: "aui:Tile",
          props: {},
          children: item.action || item.url ? [open] : [],
        }),
      );
    }
  }

  plan(node: HostNode) {
    const { title } = node.props as unknown as Omit<PrimitiveProps["Plan"], "children">;
    const tasks = flatten(node.children)
      .filter((c) => c.type === "aui:Task")
      .map((c) => this.task(c.props as unknown as TaskProps, true));
    if (tasks.length > LIMITS.planTasks) {
      this.warnings.push(`plan has ${tasks.length} tasks; Slack shows ${LIMITS.planTasks}`);
    }
    this.blocks.push({
      type: "plan",
      title: this.clip(title, 256, "plan title"),
      tasks: tasks.slice(0, LIMITS.planTasks),
    });
  }

  sources({ items }: PrimitiveProps["Sources"]) {
    const lines = items.map((c, i) => this.citationLine(c, i + 1));
    for (let i = 0; i < lines.length; i += LIMITS.contextElements) {
      this.blocks.push({
        type: "context",
        elements: lines
          .slice(i, i + LIMITS.contextElements)
          .map((t) => ({ type: "mrkdwn", text: t })),
      });
    }
  }

  /**
   * Slack has no number field in a message: the button asks the host to open
   * `amountModal`, which collects the number and sends the same action.
   */
  amount({ label, hint, submit }: PrimitiveProps["Amount"]) {
    if (!this.options.amountForm) return;
    const button: HostNode = {
      type: "aui:Button",
      props: {
        label: submit.label,
        action: submit.action,
        ...(submit.style ? { style: submit.style } : {}),
      },
      children: [],
    };
    const text = [`**${label}**`, hint].filter(Boolean).join("\n");
    this.blocks.push(this.section(text, { type: "aui:Amount", props: {}, children: [button] }));
  }

  /** What a person asked, as the message a thread hangs from: who, then their words. */
  request({ by, text }: PrimitiveProps["Request"]) {
    // The fallback text is escaped once, with all the rest, in finish().
    const who = isMention(by) ? by : `*${plainName(by)}*`;
    this.fallback.push(`${by}: ${text}`);
    this.blocks.push({
      type: "section",
      text: {
        type: "mrkdwn",
        text: this.clip(`${who}: ${escapeSlackText(text)}`, LIMITS.sectionText, "request"),
      },
    });
  }

  /**
   * A review as a header, the commit and pull request, the summary, the counts,
   * then each finding as a section with its evidence and its follow-up words in
   * context lines. Slack's composer is its own, so a follow-up is words to copy,
   * never a button; nothing is copied to a clipboard.
   */
  review(p: PrimitiveProps["Review"]) {
    this.header({ text: p.title });
    const link = (label: string, url?: string) =>
      url ? `[${label.replace(/[[\]]/g, "")}](${url})` : label;
    const where = [
      ...(p.verdict
        ? [
            `${TONE_PREFIX[p.verdict.tone] ? `${TONE_PREFIX[p.verdict.tone]} ` : ""}**${p.verdict.label}**`,
          ]
        : []),
      ...(p.pullRequest ? [link(p.pullRequest.label, p.pullRequest.url)] : []),
      ...(p.commit ? [link(p.commit.label, p.commit.url)] : []),
    ];
    if (where.length) this.context({ items: where });
    if (p.pending) {
      if (p.pendingLabel) this.context({ items: [p.pendingLabel] });
      if (p.summary) this.text({ text: p.summary });
      return;
    }
    if (p.summary) this.text({ text: p.summary });
    if (p.counts.length) {
      this.context({
        items: [
          p.counts
            .map((c) => `${TONE_PREFIX[c.tone] ? `${TONE_PREFIX[c.tone]} ` : ""}${c.label}`)
            .join("   "),
        ],
      });
    }
    if (p.groups.length === 0) this.text({ text: p.labels.noFindings });
    for (const g of p.groups) {
      this.blocks.push({ type: "divider" });
      for (const f of g.findings) {
        const prefix = TONE_PREFIX[g.tone];
        // A submitted finding says what is wrong (its body), then what to do;
        // a legacy one leads with what to do.
        const words =
          f.body !== undefined
            ? [f.body.trim(), f.suggestion ? `**${p.labels.suggestion}:** ${f.suggestion}` : ""]
            : [f.suggestion ?? ""];
        this.text({
          text: [
            `${prefix ? `${prefix} ` : ""}**${f.title}**${f.foundBy ? `\n_${f.foundBy}_` : ""}`,
            ...words.filter(Boolean),
          ].join("\n"),
        });
        if (f.location) this.context({ items: [link(f.location.label, f.location.url)] });
        if (f.feedback) this.feedback(f.feedback);
        const notes = [
          ...(f.evidence ?? []).map(
            (e) =>
              `${e.observation} (${e.source.url ? link(e.source.label, e.source.url) : `\`${e.source.label}\``})`,
          ),
          ...(f.prompt ? [`${p.labels.followUpPrompt}: \`${f.prompt.replace(/`/g, "'")}\``] : []),
        ];
        if (notes.length) this.context({ items: notes });
      }
    }
    if (p.comments?.items.length) {
      this.blocks.push({ type: "divider" });
      this.text({
        text: `**${p.comments.label}**\n${p.comments.items.map((c) => `• ${c}`).join("\n")}`,
      });
    }
    if (p.related?.items.length) {
      this.context({
        items: [
          `${p.related.label}: ${p.related.items.map((l) => link(l.title, l.url)).join("   ")}`,
        ],
      });
    }
  }

  feedback({ up, down, selected, labels, blockId }: PrimitiveProps["Feedback"]) {
    this.blocks.push({
      type: "context_actions",
      ...(blockId ? { block_id: this.clip(blockId, LIMITS.blockId, "block_id") } : {}),
      elements: [
        {
          type: "feedback_buttons",
          action_id: this.actionId(up.id, 0),
          positive_button: {
            text: this.plain(labels?.up ?? "Helpful", LIMITS.buttonText, "feedback label"),
            value: encodeAction(up.payload),
          },
          negative_button: {
            text: this.plain(labels?.down ?? "Not helpful", LIMITS.buttonText, "feedback label"),
            value: encodeAction(down.payload),
          },
        },
      ],
    });
    // The buttons keep no pressed state, so a rating already given is said in words.
    if (selected) {
      const said = labels?.rated?.[selected] ?? defaultCopy.rated[selected];
      this.blocks.push({ type: "context", elements: [{ type: "mrkdwn", text: toMrkdwn(said) }] });
    }
  }

  table({ columns, rows }: PrimitiveProps["Table"]) {
    this.tables += 1;
    if (this.tables > 1 || this.placement === "modal") {
      // One table per message; extras degrade to preformatted text.
      this.warnings.push("extra table rendered as preformatted text");
      const head = columns.map((c) => c.label).join(" | ");
      const body = rows.map((r) => columns.map((c) => String(r[c.key] ?? "")).join(" | "));
      return this.code({ text: [head, ...body].join("\n") });
    }
    const cols = columns.slice(0, LIMITS.tableCols);
    const cell = (v: string | number) => ({ type: "raw_text", text: String(v) });
    if (rows.length + 1 > LIMITS.tableRows) {
      this.warnings.push(`table has ${rows.length} rows; truncated to ${LIMITS.tableRows - 1}`);
    }
    this.blocks.push({
      type: "table",
      column_settings: cols.map((c) => (c.align ? { align: c.align } : null)),
      rows: [
        cols.map((c) => cell(c.label)),
        ...rows.slice(0, LIMITS.tableRows - 1).map((r) => cols.map((c) => cell(r[c.key] ?? ""))),
      ],
    });
  }

  /** Messages can continue in a follow-up, so nothing is dropped: split, and say so. */
  paginate(): Block[][] {
    const max = LIMITS.blocks.message;
    const pages: Block[][] = [[]];
    let used = 0;
    for (let i = 0; i < this.blocks.length; ) {
      const unit = this.units.get(i) ?? { end: i + 1, weight: 1 };
      const page = pages[pages.length - 1] as Block[];
      const last = unit.end === this.blocks.length;
      // Keep one slot free for the continuation note unless this ends the message.
      const full = used + unit.weight > (last ? max : max - 1);
      if (page.length > 0 && (this.breaks.has(i) || full)) {
        pages.push([]);
        used = 0;
      }
      (pages[pages.length - 1] as Block[]).push(...this.blocks.slice(i, unit.end));
      used += unit.weight;
      i = unit.end;
    }
    if (pages.length > 1) {
      this.warnings.push(
        `${this.blocks.length} blocks${this.breaks.size ? " and over 12k of markdown" : ""} exceed ${max} per message; split into ${pages.length} messages (post pages[1..] as follow-ups)`,
      );
    }
    for (const page of pages.slice(0, -1)) {
      page.push({
        type: "context",
        elements: [{ type: "mrkdwn", text: "_Continues in the next message_" }],
      });
    }
    return pages;
  }

  finish(): SerializeResult {
    const max = LIMITS.blocks[this.placement];
    const pages = this.placement === "message" ? this.paginate() : null;
    let blocks = pages?.[0] ?? this.blocks;
    if (blocks.length > max) {
      const dropped = blocks.length - (max - 1);
      this.warnings.push(
        `${blocks.length} blocks exceed ${max}; last ${dropped} replaced by a note`,
      );
      blocks = [
        ...blocks.slice(0, max - 1),
        {
          type: "context",
          elements: [{ type: "mrkdwn", text: `_${dropped} more blocks not shown_` }],
        },
      ];
    }
    // Slack parses fallback text like mrkdwn: escaped, so nothing in it can ping or link.
    const text = escapeSlackText((this.summary ?? this.fallback.join("\n\n")).trim());
    return {
      blocks,
      pages: pages ?? [blocks],
      text: text.length > LIMITS.fallbackText ? `${text.slice(0, LIMITS.fallbackText - 1)}…` : text,
      warnings: this.warnings,
    };
  }
}

/** Flatten through any non-primitive wrappers so containers find their children. */
function flatten(children: HostChild[]): HostNode[] {
  return children.flatMap((c) => (c.type === "#text" ? [] : [c as HostNode]));
}

export function serialize(
  tree: HostChild[],
  placement: Placement,
  options: SerializeOptions = {},
): SerializeResult {
  const s = new Serializer(placement, options);
  for (const child of tree) {
    if (child.type === "#text") {
      s.warnings.push("bare text outside a primitive dropped; wrap it in <Text>");
      continue;
    }
    s.node(child as HostNode);
  }
  const result = s.finish();
  if (s.natives.size === 0) return result;
  const fallback = serialize(tree, placement, { ...options, native: false });
  const aligned = fallback.pages.length === result.pages.length;
  const pages: [Block[], Block[] | undefined][] = [
    [result.blocks, fallback.blocks],
    ...result.pages.map((p, i): [Block[], Block[] | undefined] => [p, fallback.pages[i]]),
  ];
  for (const [page, other] of pages) {
    if (page.some((b) => s.natives.has(b))) FALLBACKS.set(page, aligned ? (other ?? null) : null);
  }
  return { ...result, fallback };
}
