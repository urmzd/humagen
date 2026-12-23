import { type ActionHandler, ActionId, type ActionPayload, type UiAction } from "@humagen/core";
import type { ButtonProps, ConfirmSpec, PrimitiveProps } from "@humagen/primitives";
import { Button as ButtonPrimitive, Menu as MenuPrimitive } from "@humagen/primitives";
import {
  Children,
  createContext,
  isValidElement,
  type ReactNode,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { DecisionOption } from "./decision";
import { useGroup } from "./form";
import { AlertTriangleIcon, ChevronDownIcon, EllipsisVerticalIcon, RefreshIcon } from "./icons";
import { cn } from "./lib/utils.ts";
import { ActionsExtraContext, SuppressContext } from "./meta";
import { buttonVariants } from "./ui/button.tsx";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "./ui/dropdown-menu.tsx";

export const ActionContext = createContext<ActionHandler>(() => {});

export const buttonVariant = {
  primary: "default",
  danger: "destructive",
  default: "outline",
  ghost: "ghost",
} as const;

export function buttonClass(variant: keyof typeof buttonVariant = "default") {
  return buttonVariants({ variant: buttonVariant[variant] });
}

/**
 * A confirm step takes over the whole Actions row rather than swapping one
 * button in place, so "Edit" and "Cancel" can't sit next to "Yes, continue".
 */
const ConfirmContext = createContext<((spec: ConfirmSpec, run: () => void) => void) | null>(null);
const ChoiceContext = createContext<{
  selected: UiAction | null;
  select: (action: UiAction | null) => void;
  name?: string;
  composing: boolean;
  compose: (open: boolean) => void;
} | null>(null);

/** Actions that need words, not a click: the web asks for them inline. */
const TEXT_ACTIONS: Partial<Record<string, string>> = {
  [ActionId.ask]: "Ask a question about this action",
  [ActionId.clarifyOther]: "Tell me what you need",
  [ActionId.reply]: "Type your reply",
};

/** How tall the reply box grows before it scrolls: about five lines. */
const MAX_REPLY_HEIGHT = 112;

/**
 * Free text that sends with the action; Enter sends, Shift+Enter starts a
 * new line, Escape backs out. It grows with what is typed, up to a few
 * lines, then scrolls. The words are the caller's (`value`), so they stay
 * when the box closes: an answer the host could not record is still there
 * to send again.
 */
function InlineText({
  placeholder,
  label,
  focus = true,
  value,
  onChange,
  onSend,
  onCancel,
  optional = false,
  send = "Send",
}: {
  placeholder: string;
  label: string;
  focus?: boolean;
  value: string;
  onChange: (text: string) => void;
  onSend: (text: string) => void;
  onCancel?: () => void;
  /** The words may be left out: it sends with none. */
  optional?: boolean;
  /** What its button says: the action it sends, for a note that goes with one. */
  send?: string;
}) {
  const ref = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (focus) ref.current?.focus();
  }, [focus]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: re-measure whenever the text changes
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, MAX_REPLY_HEIGHT)}px`;
    el.style.overflowY = el.scrollHeight > MAX_REPLY_HEIGHT ? "auto" : "hidden";
  }, [value]);
  return (
    <span className="aui-inline-reply flex basis-full items-end gap-2 rounded-aui border border-aui-border bg-aui-bg p-1.5 pl-3 focus-within:border-aui-ring">
      <textarea
        ref={ref}
        rows={1}
        value={value}
        aria-label={label}
        placeholder={placeholder}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
            e.preventDefault();
            if (optional || value.trim()) onSend(value.trim());
          } else if (e.key === "Escape" && onCancel) {
            e.preventDefault();
            e.stopPropagation();
            onCancel();
          }
        }}
        className="min-h-8 min-w-0 flex-1 resize-none bg-transparent py-1.5 text-aui-sm leading-5 outline-none placeholder:text-aui-muted"
      />
      <button
        type="button"
        disabled={!optional && !value.trim()}
        onClick={() => onSend(value.trim())}
        className={`${buttonClass(optional ? "default" : "primary")} min-h-8 px-3 pointer-coarse:min-h-11`}
      >
        {send}
      </button>
    </span>
  );
}

export function Button({
  label,
  description,
  action,
  url,
  style,
  confirm,
  accessibilityLabel,
  collects,
  textEntry,
  note,
}: ButtonProps) {
  const onAction = useContext(ActionContext);
  const askConfirm = useContext(ConfirmContext);
  const choice = useContext(ChoiceContext);
  const [inlineConfirm, setInlineConfirm] = useState(false);
  const [typing, setTyping] = useState(false);
  // What was typed for an action that takes words, kept while the box is closed.
  const [draft, setDraft] = useState("");
  const group = useGroup(collects);
  const dense = useContext(DenseContext);
  const failureRow = useContext(FailureRowContext);
  const small = useContext(SmallRowContext);
  // Reporting is the lesser of a failure's two actions, so it is text beside Retry, not a second box.
  const quiet = !style && action?.id === ActionId.report;
  const cls = cn(
    buttonClass(quiet ? "ghost" : failureRow ? "default" : (style ?? "default")),
    quiet && "text-aui-muted",
    dense &&
      "h-6 px-2 py-0 text-aui-xs pointer-coarse:h-8 pointer-coarse:min-h-0 pointer-coarse:min-w-0",
    small && smallButton,
    "aria-pressed:border-aui-accent aria-pressed:bg-aui-accent/10",
  );

  if (url) {
    return (
      <a
        className={cls}
        href={url}
        aria-label={accessibilityLabel}
        target="_blank"
        rel="noreferrer"
      >
        {label}
      </a>
    );
  }
  const fire = (extra?: Partial<ActionPayload>) => {
    if (!action) return;
    const payload: ActionPayload = { ...action.payload, ...extra };
    // Read the group at click time, the way Slack sends state.values with the click.
    if (collects) payload.selection = group?.selected ?? [];
    onAction({ id: action.id, payload });
  };

  // Outside an Actions row there is no row to take over; confirm in place.
  if (inlineConfirm && confirm) {
    return (
      <ConfirmPanel
        spec={confirm}
        onConfirm={() => fire()}
        onCancel={() => setInlineConfirm(false)}
      />
    );
  }

  if (textEntry) {
    return (
      <InlineText
        placeholder={textEntry}
        label={textEntry}
        focus={false}
        value={draft}
        onChange={setDraft}
        onSend={(text) => fire({ option: text, text })}
      />
    );
  }

  // A note that may go with the action asks for it first, and sends without one when left empty.
  const prompt = note ?? (action ? TEXT_ACTIONS[action.id] : undefined);
  const composeChoice = !!choice?.name && action?.id === ActionId.clarifyOther;
  const replyOpen = composeChoice ? (choice?.composing ?? false) : typing;
  const toggleReply = (open: boolean) => {
    if (composeChoice) choice?.compose(open);
    else setTyping(open);
  };
  if (choice?.name && action?.id === ActionId.clarify) {
    return (
      <DecisionOption
        name={choice.name}
        label={label}
        description={description}
        selected={choice.selected?.payload.option === action.payload.option}
        onSelect={() => choice.select(action)}
      />
    );
  }
  // "Approve Selected" becomes "Approve 2 of 3" so the count is in the verb.
  const shown =
    group && / Selected$/.test(label)
      ? `${label.replace(/ Selected$/, "")} ${group.selected.length} of ${group.ids.length}`
      : label;

  return (
    <>
      <button
        type="button"
        data-aui="button"
        data-aui-action={action?.id}
        data-style={style ?? "default"}
        className={cls}
        aria-label={accessibilityLabel ?? (shown !== label ? shown : undefined)}
        aria-haspopup={confirm ? "dialog" : undefined}
        aria-expanded={prompt ? replyOpen : undefined}
        aria-pressed={
          choice && action?.id === ActionId.clarify
            ? choice.selected?.payload.option === action.payload.option
            : undefined
        }
        disabled={group ? group.selected.length === 0 : undefined}
        onClick={() => {
          if (choice && action?.id === ActionId.clarify) return choice.select(action);
          if (prompt) {
            choice?.select(null);
            return toggleReply(!replyOpen);
          }
          if (!confirm) return fire();
          if (askConfirm) askConfirm(confirm, () => fire());
          else setInlineConfirm(true);
        }}
      >
        {action?.id === ActionId.retry && <RefreshIcon size={14} />}
        {shown}
      </button>
      {prompt && replyOpen && (
        <InlineText
          placeholder={prompt}
          label={prompt}
          value={draft}
          onChange={setDraft}
          onCancel={() => toggleReply(false)}
          optional={note !== undefined}
          send={note !== undefined ? shown : undefined}
          onSend={(text) => {
            // The words stay with the button. An answer that is recorded
            // settles the card, which takes the button away; one the host
            // could not record is there to send again.
            setTyping(false);
            // A note goes as `text` alone, and only when one was written.
            if (note !== undefined) fire(text ? { text } : {});
            // `text` is the field; `option` stays for handlers written before it existed.
            else fire({ option: text, text });
          }}
        />
      )}
    </>
  );
}

function ConfirmPanel({
  spec,
  onConfirm,
  onCancel,
}: {
  spec: ConfirmSpec;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const titleId = useId();
  const textId = useId();
  const back = useRef<HTMLButtonElement>(null);
  // Land on the safe choice; Escape backs out.
  useEffect(() => back.current?.focus(), []);
  return (
    <div
      role="alertdialog"
      aria-labelledby={titleId}
      aria-describedby={textId}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          onCancel();
        }
      }}
      className="aui-pop-in flex w-full flex-wrap items-center gap-x-3 gap-y-1.5 rounded-aui border border-aui-bad/30 bg-aui-bad/5 py-1.5 pr-1.5 pl-2.5"
    >
      <AlertTriangleIcon size={16} className="text-aui-bad" />
      <p className="min-w-0 flex-1 text-aui-sm">
        <span id={titleId} className="font-semibold text-aui-fg">
          {spec.title}
        </span>{" "}
        <span id={textId} className="text-aui-muted">
          {spec.text}
        </span>
      </p>
      <span className="flex gap-2">
        <button ref={back} type="button" className={buttonClass("default")} onClick={onCancel}>
          {spec.deny}
        </button>
        <button type="button" className={buttonClass("danger")} onClick={onConfirm}>
          {spec.confirm}
        </button>
      </span>
    </div>
  );
}

/**
 * A Button followed by a Menu is one split button. They are kept in one box
 * that never wraps apart, so the chevron half can't land on the next line,
 * pulled out past the row's edge by the margin that joins it to its button.
 */
function keepSplitsTogether(children: ReactNode): ReactNode[] {
  const list = Children.toArray(children);
  const out: ReactNode[] = [];
  for (let i = 0; i < list.length; i++) {
    const here = list[i];
    const next = list[i + 1];
    if (
      isValidElement(here) &&
      here.type === ButtonPrimitive &&
      isValidElement(next) &&
      next.type === MenuPrimitive
    ) {
      out.push(
        <span
          key={`split:${here.key ?? i}`}
          data-aui-split-group=""
          // The halves share one height and one seam: the button's right corners are
          // squared here, as a utility, since the button's own rounding is one too.
          className="inline-flex items-stretch [&>[data-aui=button]]:rounded-r-none [&>[data-aui=menu]>button]:h-auto [&>[data-aui=menu]]:ml-0"
        >
          {here}
          {next}
        </span>,
      );
      i++;
    } else {
      out.push(here);
    }
  }
  return out;
}

export function Actions({ children, blockId, confirmChoice }: PrimitiveProps["Actions"]) {
  const onAction = useContext(ActionContext);
  const [selected, setSelected] = useState<UiAction | null>(null);
  const [composing, setComposing] = useState(false);
  const choiceName = useId();
  const suppressed = useContext(SuppressContext);
  const [pending, setPending] = useState<{ spec: ConfirmSpec; run: () => void } | null>(null);
  const row = useRef<HTMLFieldSetElement>(null);
  const kind = blockId?.split(":")[0];
  const extra = useContext(ActionsExtraContext)?.(blockId ?? "") ?? null;

  const cancel = () => {
    setPending(null);
    // Give focus back to the row instead of dropping it on <body>.
    requestAnimationFrame(() =>
      row.current?.querySelector<HTMLElement>("button[aria-haspopup]")?.focus(),
    );
  };

  if (kind && suppressed.has(`block:${kind}`)) return null;
  // Same as Slack: a row with nothing in it is left out.
  if (Children.toArray(children).length === 0 && !extra) return null;
  return (
    <fieldset
      ref={row}
      data-aui="actions"
      data-aui-block={kind}
      data-aui-block-id={blockId}
      aria-label={kind ? `${kind[0]?.toUpperCase()}${kind.slice(1)} actions` : "Actions"}
      className="flex min-w-0 flex-wrap items-center gap-1.5"
    >
      {pending ? (
        <ConfirmPanel
          spec={pending.spec}
          onCancel={cancel}
          onConfirm={() => {
            setPending(null);
            pending.run();
          }}
        />
      ) : (
        <ConfirmContext.Provider value={(spec, run) => setPending({ spec, run })}>
          <ChoiceContext.Provider
            value={
              confirmChoice
                ? {
                    selected,
                    select: (action) => {
                      setSelected(action);
                      if (action) setComposing(false);
                    },
                    name: confirmChoice.rows ? choiceName : undefined,
                    composing,
                    compose: setComposing,
                  }
                : null
            }
          >
            <FailureRowContext.Provider value={kind === "failure"}>
              <SmallRowContext.Provider value={!!kind && SMALL_ROWS.has(kind)}>
                {keepSplitsTogether(children)}
                {extra}
              </SmallRowContext.Provider>
            </FailureRowContext.Provider>
          </ChoiceContext.Provider>
          {confirmChoice && !composing && (
            <div
              className={
                confirmChoice.rows
                  ? "aui-decision-submit"
                  : "flex basis-full min-w-0 flex-wrap items-center justify-between gap-3 border-aui-border border-t pt-3"
              }
            >
              {confirmChoice.hint && (
                <p className="min-w-0 flex-1 text-aui-2xs text-aui-muted">{confirmChoice.hint}</p>
              )}
              <button
                type="button"
                className={cn(buttonClass("primary"), smallButton)}
                disabled={!selected}
                onClick={() => {
                  if (selected) onAction(selected);
                }}
              >
                {confirmChoice.label}
              </button>
            </div>
          )}
        </ConfirmContext.Provider>
      )}
    </fieldset>
  );
}

/** Buttons inside a dense row (a task row) shrink to 24px. */
export const DenseContext = createContext(false);

/**
 * Buttons in a failure's recovery row are plain, so a failed answer reads as
 * one quiet line and its Retry does not outweigh the thread.
 */
const FailureRowContext = createContext(false);

/** Buttons at the end of a line of an answer: a failure's and a decision's. */
const SmallRowContext = createContext(false);
const SMALL_ROWS = new Set(["failure", "approval", "batch", "clarification"]);

/**
 * In a line of text a button is 28px to a mouse and 32px to a finger, whose
 * touch area still reaches 44px past the drawn edge.
 */
export const smallButton =
  "h-7 px-2.5 py-0 text-aui-xs pointer-coarse:h-8 pointer-coarse:min-h-0 pointer-coarse:min-w-0";

/**
 * Secondary choices. Right after a Button it attaches to it as a split button
 * (the chevron half); on its own it is a vertical "⋮" overflow menu. It is
 * the same menu every other row opens, so keys, focus and staying inside the
 * window are its own.
 */
export function Menu({ label, items }: PrimitiveProps["Menu"]) {
  const onAction = useContext(ActionContext);
  const dense = useContext(DenseContext);
  const small = useContext(SmallRowContext);
  const [split, setSplit] = useState<keyof typeof buttonVariant | null>(null);
  const root = useRef<HTMLSpanElement>(null);

  useLayoutEffect(() => {
    const prev = root.current?.previousElementSibling;
    setSplit(
      prev?.getAttribute("data-aui") === "button"
        ? ((prev.getAttribute("data-style") as keyof typeof buttonVariant | null) ?? "default")
        : null,
    );
  }, []);

  const size = small ? smallButton : dense ? "h-6 py-0" : "h-7 py-0";
  return (
    <span
      ref={root}
      data-aui="menu"
      data-split={split ? "" : undefined}
      className={`relative inline-flex ${split ? "-ml-1.5" : ""}`}
    >
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={label}
            title={label}
            className={
              split
                ? cn(
                    buttonClass(split),
                    size,
                    "w-7 min-w-0 rounded-l-none border-l border-l-[color-mix(in_oklab,currentColor_25%,transparent)] px-0",
                  )
                : cn(buttonClass("ghost"), size, "w-7 px-0")
            }
          >
            {split ? (
              <ChevronDownIcon
                size={14}
                className="transition-transform duration-(--aui-dur-row) in-aria-expanded:rotate-180 motion-reduce:transition-none"
              />
            ) : (
              <EllipsisVerticalIcon size={16} />
            )}
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          align="end"
          collisionPadding={12}
          className="max-w-[min(20rem,calc(100vw-1.5rem))]"
        >
          {items.map((item) => (
            <DropdownMenuItem
              key={item.label}
              onSelect={() => onAction({ id: item.action.id, payload: item.action.payload })}
              className={item.danger ? "text-aui-bad focus:text-aui-bad" : undefined}
            >
              <span className="flex min-w-0 flex-col">
                <span>{item.label}</span>
                {item.description && (
                  <span className="text-aui-muted text-aui-xs">{item.description}</span>
                )}
              </span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  );
}
