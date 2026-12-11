import { defaultCopy } from "@humagen/components";
import { ArrowDownIcon, ArrowUpIcon, PlusIcon, XIcon } from "@humagen/renderweb";
import {
  AgentInitials,
  AgentStill,
  type BotLook,
  entryAgent,
  type MascotPersona,
  mascotPersonaOf,
  mascotPersonas,
  mascotPicture,
  toRgb,
} from "@humagen/web";
import { type CSSProperties, useEffect, useRef, useState } from "react";
import { agentLook, setAgentHues, setAgentLooks } from "./agentHues.ts";
import { botLook } from "./agentLooks.ts";
import { type AgentLook, type AgentLookView, ApiError, api } from "./api.ts";
import { brandShown } from "./branding.ts";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { boxedRow, button, field, Problem, primary, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.agentLook;

/** The hues a picker offers: the twelve the console has always drawn. */
export const SWATCHES = Array.from({ length: 12 }, (_, i) => i * 30);

/** The most starters an agent offers, as `pkg/agentlooks` bounds them. */
export const MAX_STARTERS = 3;
/** The longest starter title the server keeps; Slack shows a suggested prompt's title in 75. */
const MAX_STARTER_TITLE = 60;

/** A look with every default left out, as the server keeps it, so two ways of writing one look compare equal. */
export function trimLook(look: AgentLook): AgentLook {
  const out: AgentLook = {};
  const name = (look.display_name ?? "").trim().replace(/\s+/g, " ");
  if (name) out.display_name = name;
  if (look.character) out.character = look.character;
  if (look.shape) out.shape = look.shape;
  if (look.face && look.face !== "eyes") out.face = look.face;
  if (look.finish && look.finish !== "fabric") out.finish = look.finish;
  if (look.hat && look.hat !== "none") out.hat = look.hat;
  if (look.glasses && look.glasses !== "none") out.glasses = look.glasses;
  if (look.headphones) out.headphones = true;
  if (look.bow_tie) out.bow_tie = true;
  const greeting = (look.greeting ?? "").trim();
  if (greeting) out.greeting = greeting;
  const starters = (look.starters ?? [])
    .map((st) => ({ title: st.title.trim().replace(/\s+/g, " "), prompt: st.prompt.trim() }))
    .filter((st) => st.title || st.prompt);
  if (starters.length) out.starters = starters;
  return out;
}

export const sameLook = (a: AgentLook, b: AgentLook) =>
  JSON.stringify(trimLook(a)) === JSON.stringify(trimLook(b));

/** A random character and free hue, for Shuffle. `random` is injectable so a test can pin it. */
export function shuffled(
  taken: readonly number[],
  random: () => number = Math.random,
  keep?: AgentLook,
) {
  const pick = <T,>(xs: readonly T[]) => xs[Math.floor(random() * xs.length)] as T;
  const free = SWATCHES.filter((h) => !taken.includes(h));
  const look: AgentLook = {
    display_name: keep?.display_name,
    character: pick(mascotPersonas),
  };
  return { look: trimLook(look), hue: free.length ? pick(free) : undefined };
}

/** A hue drawn as an agent's color, for a mark or a swatch. */
export const tintOf = (hue: number) => ({ "--aui-accent-h": hue }) as CSSProperties;

/**
 * The characters an agent may be drawn as, each in the color being edited and
 * named under it, with the one picked pressed. Profile's Appearance and a new
 * agent's Customize step both pick from it.
 */
export function CharacterPicker({
  base,
  character,
  hue,
  onPick,
  label = words.character,
  hideLabel = false,
  grid = "grid grid-cols-3 gap-2 sm:grid-cols-4",
}: {
  /** The handle the agent's marks are drawn for. */
  base: string;
  /** The one picked; none for the entry agent drawn as the product's mark. */
  character: MascotPersona | undefined;
  hue: number;
  onPick: (character: MascotPersona) => void;
  label?: string;
  /** The row it sits in names it, so its own label is for assistive technology only. */
  hideLabel?: boolean;
  /** The grid's classes, for a wider place than a dialog. */
  grid?: string;
}) {
  return (
    <fieldset className="m-0 flex min-w-0 flex-col gap-2 border-0 p-0">
      <legend className={hideLabel ? "sr-only" : "mb-2 text-aui-xs font-medium text-aui-muted"}>
        {label}
      </legend>
      <div className={grid}>
        {mascotPersonas.map((c) => (
          <button
            key={c}
            type="button"
            aria-pressed={character === c}
            data-character={c}
            onClick={() => onPick(c)}
            className={`flex min-w-0 flex-col items-center gap-1.5 rounded-aui border px-2 pt-3 pb-2 ${
              character === c
                ? "border-aui-accent bg-aui-accent-soft"
                : "border-aui-border hover:bg-aui-hover"
            }`}
          >
            <span key={hue} data-accent="agent" style={tintOf(hue)} className="inline-flex">
              <AgentInitials name={base} look={{ character: c }} size={48} />
            </span>
            <span className="max-w-full truncate text-aui-2xs text-aui-fg">
              {words.characters[c]}
            </span>
          </button>
        ))}
      </div>
    </fieldset>
  );
}

/** The colors an agent may take, one swatch each; another agent's is marked and cannot be picked. */
export function HuePicker({
  hues,
  hue,
  taken,
  onPick,
  label = words.color,
  hideLabel = false,
}: {
  hues: readonly number[];
  hue: number | undefined;
  taken: readonly number[];
  onPick: (hue: number) => void;
  label?: string;
  /** The row it sits in names it, so its own label is for assistive technology only. */
  hideLabel?: boolean;
}) {
  return (
    <fieldset className="m-0 flex min-w-0 flex-col gap-2 border-0 p-0">
      <legend className={hideLabel ? "sr-only" : "mb-2 text-aui-xs font-medium text-aui-muted"}>
        {label}
      </legend>
      <div className="flex flex-wrap gap-2">
        {hues.map((h) => {
          const held = taken.includes(h);
          return (
            <button
              key={h}
              type="button"
              aria-pressed={hue === h}
              aria-label={`Hue ${h}`}
              title={held ? words.colorTaken : `Hue ${h}`}
              disabled={held}
              data-hue={h}
              onClick={() => onPick(h)}
              data-accent="agent"
              className={`size-8 rounded-full border-2 bg-[var(--aui-accent)] disabled:cursor-not-allowed disabled:opacity-40 disabled:[background-image:linear-gradient(135deg,transparent_45%,var(--aui-fg)_45%,var(--aui-fg)_55%,transparent_55%)] ${
                hue === h ? "border-aui-fg" : "border-transparent"
              }`}
              style={tintOf(h)}
            />
          );
        })}
      </div>
    </fieldset>
  );
}

/**
 * Read an agent's look once, for an editor of part of it. What is read is
 * kept for every mark too, so a save starts from it and not from a look read
 * with the agent list, before another person changed it.
 */
function useLookView(name: string, seed: AgentLookView | undefined) {
  const [view, setView] = useState<AgentLookView | null>(seed ?? null);
  const [failed, setFailed] = useState<string | null>(null);
  useEffect(() => {
    if (seed) return;
    let live = true;
    api
      .agentLook(name)
      .then((v) => {
        if (!live) return;
        setAgentLooks(Object.keys(v.look).length ? { [name]: v.look } : {}, [name]);
        setView(v);
      })
      .catch((e) => live && setFailed(e instanceof ApiError ? e.message : words.failed));
    return () => {
      live = false;
    };
  }, [name, seed]);
  return { view, setView, failed };
}

/**
 * The look a save starts from: the one kept for every mark, which the
 * editor's own read and each part's save update, so saving one part (the
 * name, the appearance, the starters) keeps what another part saved since.
 */
const latest = (name: string, view: AgentLookView): AgentLook =>
  (agentLook(name) as AgentLook | undefined) ?? view.look;

/**
 * How an agent looks and greets people: Profile's Appearance group, with its
 * character, its color and its greeting. Its name is Profile's Name and its
 * starters are Behavior's Starters, and saving here keeps both as they are.
 * Every choice starts at the agent's default, so an agent nobody styled keeps
 * the bot it always had until someone picks another.
 */
export function AgentLookEditor({
  name,
  canWrite,
  seed,
}: {
  /** The agent's handle. */
  name: string;
  canWrite: boolean;
  /** The view to start from, for tests and the gallery; read from the API otherwise. */
  seed?: AgentLookView;
}) {
  const { view, setView, failed } = useLookView(name, seed);
  const [character, setCharacter] = useState<AgentLook["character"]>();
  const [greeting, setGreeting] = useState("");
  const [hue, setHue] = useState<number | undefined>();
  const [problem, setProblem] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  // The draft starts at what was read, and again at what a save kept. It is
  // set while drawing, so no frame offers Save before anything changed.
  const [readFrom, setReadFrom] = useState<AgentLookView | null>(null);
  if (view && view !== readFrom) {
    setReadFrom(view);
    setCharacter(view.look.character);
    setGreeting(view.look.greeting ?? "");
    setHue(view.hue);
  }

  // A still of the bot, drawn off screen in the look being edited, is what a
  // save sends as the agent's picture. Its color is read from the page, as a
  // mark's is.
  const tinted = useRef<HTMLSpanElement>(null);
  const still = useRef<HTMLSpanElement>(null);
  const [ink, setInk] = useState<string>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: read again when the color changes
  useEffect(() => {
    if (tinted.current) setInk(toRgb(getComputedStyle(tinted.current).color));
  }, [hue, view]);

  if (!view) return failed ? <Problem message={failed} /> : <SkeletonRows count={3} />;

  const base = brandShown(name);
  // The entry agent with no character picked is the product's mark, here as everywhere.
  const plain = entryAgent().agent === name && !character;
  const shownCharacter = (character ?? (plain ? undefined : mascotPersonaOf(name))) as
    | MascotPersona
    | undefined;
  const dirty =
    (character ?? "") !== (view.look.character ?? "") ||
    greeting.trim() !== (view.look.greeting ?? "") ||
    hue !== view.hue;
  const isDefault = !character && !greeting.trim();
  const touched = () => setNotice(null);
  const drawn: BotLook = {
    ...botLook(trimLook({ ...latest(name, view), character })),
    character: shownCharacter,
  };
  const tint = (h: number | undefined) => ({ "--aui-accent-h": h ?? view.hue }) as CSSProperties;
  const swatches = SWATCHES.includes(view.hue)
    ? SWATCHES
    : [...SWATCHES, view.hue].sort((a, b) => a - b);

  const save = () => {
    setSaving(true);
    setProblem(null);
    const next = trimLook({ ...latest(name, view), character, greeting });
    api
      .setAgentLook(name, next, hue !== view.hue ? hue : undefined)
      .then((v) => {
        setView(v);
        setAgentLooks(Object.keys(v.look).length ? { [name]: v.look } : {}, [name]);
        setAgentHues({ [name]: v.hue });
        setNotice(words.saved);
        return drawPicture();
      })
      .catch((e) => {
        if (e instanceof ApiError && e.status === 409)
          setProblem(/color/i.test(e.message) ? words.colorTakenNow : words.nameTaken);
        else setProblem(e instanceof ApiError ? e.message : words.failed);
      })
      .finally(() => setSaving(false));
  };

  /**
   * Send the still as the agent's picture. It is drawn after the saved look
   * is on it, and a page that cannot draw one (no canvas) sends nothing: the
   * look is saved either way, and Slack falls back to the app's own icon.
   */
  const drawPicture = async () => {
    await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
    const root = still.current;
    if (!root || typeof HTMLCanvasElement.prototype.toBlob !== "function") return;
    const png = await mascotPicture(root).catch(() => null);
    if (!png || png.size === 0) return;
    try {
      const v = await api.setAgentMark(name, png);
      setAgentLooks(Object.keys(v.look).length ? { [name]: v.look } : {}, [name]);
    } catch {
      // The look is saved; only its picture for other surfaces is not.
    }
  };

  return (
    <fieldset disabled={!canWrite} className="m-0 min-w-0 border-0 p-0" data-testid="agent-look">
      <SettingsGroup
        title={words.tab}
        actions={
          canWrite ? (
            <>
              <button
                type="button"
                className={button}
                onClick={() => {
                  const next = shuffled(view.taken);
                  touched();
                  setCharacter(next.look.character);
                  if (next.hue !== undefined) setHue(next.hue);
                }}
              >
                {words.shuffle}
              </button>
              <button
                type="button"
                className={button}
                disabled={isDefault}
                onClick={() => {
                  touched();
                  setCharacter(undefined);
                  setGreeting("");
                }}
              >
                {words.reset}
              </button>
            </>
          ) : undefined
        }
      >
        <SettingRow
          wide
          label={words.character}
          hint={words.characterHint}
          control={
            <CharacterPicker
              hideLabel
              grid="grid grid-cols-3 gap-2 sm:grid-cols-4 xl:grid-cols-7"
              base={base}
              character={shownCharacter}
              hue={hue ?? view.hue}
              onPick={(c) => {
                touched();
                setCharacter(c);
              }}
            />
          }
        />
        <SettingRow
          label={words.color}
          hint={words.colorHint}
          control={
            <HuePicker
              hideLabel
              hues={swatches}
              hue={hue}
              taken={view.taken}
              onPick={(h) => {
                touched();
                setHue(h);
              }}
            />
          }
        />
        <SettingRow
          wide
          label={words.greeting}
          hint={words.greetingHint}
          control={
            <textarea
              id="agent-look-greeting"
              aria-label={words.greeting}
              className={`${field} min-h-16`}
              value={greeting}
              maxLength={280}
              rows={2}
              onChange={(e) => {
                touched();
                setGreeting(e.target.value);
              }}
            />
          }
        />
        {canWrite && (
          <div className={`${boxedRow} justify-end`}>
            {notice && !dirty && <output className="text-aui-xs text-aui-muted">{notice}</output>}
            {dirty && (
              <button
                type="button"
                className={button}
                onClick={() => {
                  setCharacter(view.look.character);
                  setGreeting(view.look.greeting ?? "");
                  setHue(view.hue);
                }}
              >
                {words.discard}
              </button>
            )}
            <button type="button" className={primary} disabled={!dirty || saving} onClick={save}>
              {words.save}
            </button>
          </div>
        )}
      </SettingsGroup>
      <Problem message={problem} />
      <span
        ref={tinted}
        aria-hidden
        data-accent="agent"
        style={{
          ...tint(hue),
          color: "var(--aui-accent)",
          // In view, so its fur is drawn, but never seen or pointed at.
          position: "fixed",
          left: 0,
          top: 0,
          opacity: 0,
          pointerEvents: "none",
          zIndex: -1,
        }}
      >
        {/* The product's mark is no mascot, so it sends no mascot's picture. */}
        {ink && !plain && (
          <AgentStill ref={still} key={`${hue}`} name={base} look={drawn} color={ink} />
        )}
      </span>
    </fieldset>
  );
}

/** A starter's title, from its message: the message itself, cut at a word when it is long. */
export function starterTitle(message: string): string {
  const one = [...message.trim().replace(/\s+/g, " ")];
  if (one.length <= MAX_STARTER_TITLE) return one.join("");
  const cut = one.slice(0, MAX_STARTER_TITLE - 1).join("");
  const space = cut.lastIndexOf(" ");
  return `${(space > 20 ? cut.slice(0, space) : cut).replace(/[\s,.;:]+$/, "")}…`;
}

/** One starter as it is edited, keyed so a moved one keeps its field. */
interface Draft {
  key: number;
  title: string;
  prompt: string;
}

const quietIcon =
  "inline-flex size-8 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:pointer-events-none disabled:opacity-30 pointer-coarse:size-11";

/**
 * Behavior's Starters: the messages people can send an agent in one click,
 * on its home and in Slack, as a list to add to, edit, reorder and remove
 * from. A starter is the message it sends; its title, which Slack shows, is
 * the message, cut at a word when it is long.
 */
export function AgentStarters({
  name,
  canWrite,
  seed,
}: {
  /** The agent's handle. */
  name: string;
  canWrite: boolean;
  /** The view to start from, for tests and the gallery; read from the API otherwise. */
  seed?: AgentLookView;
}) {
  const { view, setView, failed } = useLookView(name, seed);
  const next = useRef(0);
  const keyed = (list: AgentLook["starters"]): Draft[] =>
    (list ?? []).map((st) => ({ key: next.current++, title: st.title, prompt: st.prompt }));
  const [draft, setDraft] = useState<Draft[]>([]);
  const [problem, setProblem] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  // The draft starts at what was read, and again at what a save kept. It is
  // set while drawing, so no frame shows an empty list before the saved one.
  const [readFrom, setReadFrom] = useState<AgentLookView | null>(null);
  if (view && view !== readFrom) {
    setReadFrom(view);
    setDraft(keyed(view.look.starters));
  }

  // Focus follows a change: to a new starter's field, to a moved starter's
  // arrow, or to the next field after a remove.
  const controls = useRef(new Map<string, HTMLElement | null>());
  const [focus, setFocus] = useState<string[] | null>(null);
  useEffect(() => {
    if (!focus) return;
    for (const id of focus) {
      const el = controls.current.get(id);
      if (el && !(el as HTMLButtonElement).disabled) {
        el.focus();
        break;
      }
    }
    setFocus(null);
  }, [focus]);
  const ref = (id: string) => (el: HTMLElement | null) => {
    controls.current.set(id, el);
  };

  if (!view) return failed ? <Problem message={failed} /> : <SkeletonRows count={3} />;

  const kept = (list: readonly { title: string; prompt: string }[]) =>
    list
      .map((st) => ({ title: st.title.trim(), prompt: st.prompt.trim() }))
      .filter((st) => st.prompt);
  const dirty = JSON.stringify(kept(draft)) !== JSON.stringify(kept(view.look.starters ?? []));
  const change = (update: (list: Draft[]) => Draft[], then?: string[]) => {
    setNotice(null);
    setDraft(update);
    if (then) setFocus(then);
  };
  const move = (i: number, by: -1 | 1) => {
    const at = draft[i];
    if (!at) return;
    change(
      (list) => {
        const out = [...list];
        const [it] = out.splice(i, 1);
        if (it) out.splice(i + by, 0, it);
        return out;
      },
      by < 0 ? [`${at.key}-up`, `${at.key}-down`] : [`${at.key}-down`, `${at.key}-up`],
    );
  };

  const save = () => {
    setSaving(true);
    setProblem(null);
    api
      .setAgentLook(name, trimLook({ ...latest(name, view), starters: kept(draft) }))
      .then((v) => {
        setView(v);
        setAgentLooks(Object.keys(v.look).length ? { [name]: v.look } : {}, [name]);
        setNotice(words.startersSaved);
      })
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.startersFailed))
      .finally(() => setSaving(false));
  };

  return (
    <fieldset
      disabled={!canWrite}
      className="m-0 min-w-0 border-0 p-0"
      data-testid="agent-starters"
    >
      <SettingsGroup
        title={words.starters}
        hint={words.startersHint(MAX_STARTERS)}
        count={kept(draft).length}
        list
      >
        {draft.length === 0 && (
          <li className={boxedRow}>
            <span className="text-aui-sm text-aui-muted">{words.noStarters}</span>
          </li>
        )}
        {draft.map((st, i) => (
          <li key={st.key} className={`${boxedRow} flex-nowrap items-start gap-x-2`}>
            <textarea
              ref={ref(`${st.key}-field`)}
              aria-label={words.starter(i + 1)}
              className={`${field} !h-auto min-h-9 flex-1 resize-y [field-sizing:content]`}
              rows={1}
              maxLength={500}
              placeholder={words.starterPlaceholder}
              value={st.prompt}
              onChange={(e) => {
                const prompt = e.target.value;
                change((list) =>
                  list.map((d) =>
                    d.key === st.key ? { ...d, prompt, title: starterTitle(prompt) } : d,
                  ),
                );
              }}
            />
            {canWrite && (
              <span className="flex shrink-0 items-center pt-0.5">
                <button
                  ref={ref(`${st.key}-up`)}
                  type="button"
                  className={quietIcon}
                  aria-label={words.moveUp(i + 1)}
                  title={words.moveUp(i + 1)}
                  disabled={i === 0}
                  onClick={() => move(i, -1)}
                >
                  <ArrowUpIcon size={14} />
                </button>
                <button
                  ref={ref(`${st.key}-down`)}
                  type="button"
                  className={quietIcon}
                  aria-label={words.moveDown(i + 1)}
                  title={words.moveDown(i + 1)}
                  disabled={i === draft.length - 1}
                  onClick={() => move(i, 1)}
                >
                  <ArrowDownIcon size={14} />
                </button>
                <button
                  type="button"
                  className={quietIcon}
                  aria-label={words.removeStarter(i + 1)}
                  title={words.removeStarter(i + 1)}
                  onClick={() => {
                    const after = draft[i + 1] ?? draft[i - 1];
                    change(
                      (list) => list.filter((d) => d.key !== st.key),
                      [after ? `${after.key}-field` : "add"],
                    );
                  }}
                >
                  <XIcon size={14} />
                </button>
              </span>
            )}
          </li>
        ))}
        {canWrite && (
          <li className={boxedRow}>
            <button
              ref={ref("add")}
              type="button"
              className={button}
              disabled={draft.length >= MAX_STARTERS}
              onClick={() => {
                const key = next.current++;
                change((list) => [...list, { key, title: "", prompt: "" }], [`${key}-field`]);
              }}
            >
              <PlusIcon size={14} />
              {words.addStarter}
            </button>
            <span className="flex flex-wrap items-center gap-2">
              {notice && !dirty && <output className="text-aui-xs text-aui-muted">{notice}</output>}
              {dirty && (
                <button
                  type="button"
                  className={button}
                  onClick={() => change(() => keyed(view.look.starters))}
                >
                  {words.discard}
                </button>
              )}
              <button type="button" className={primary} disabled={!dirty || saving} onClick={save}>
                {words.saveStarters}
              </button>
            </span>
          </li>
        )}
      </SettingsGroup>
      <Problem message={problem} />
    </fieldset>
  );
}
