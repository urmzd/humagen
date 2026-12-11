import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { DrawerFooter } from "@humagen/web";
import { type FormEvent, type ReactNode, useEffect, useId, useState } from "react";
import {
  ApiError,
  api,
  type ProjectKind,
  type ProjectKindSpec,
  type ProjectTemplate,
  type ProjectView,
} from "./api.ts";
import { kindsUnder, kindWord, nameFrom, validName, WORKSPACE } from "./projects.ts";
import { button, field, Label, Problem, primary, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.projects;
/** Start from nothing: the first choice, and the one made until another is. */
const BLANK = "";

/**
 * The templates a new project may start from, read when the form opens: null
 * while they are read, and empty when the server has none or they cannot be
 * read, so the form still makes a blank project.
 */
function useTemplates(): ProjectTemplate[] | null {
  const [templates, setTemplates] = useState<ProjectTemplate[] | null>(null);
  useEffect(() => {
    let live = true;
    api.projectTemplates().then(
      (list) => live && setTemplates(list),
      () => live && setTemplates([]),
    );
    return () => {
      live = false;
    };
  }, []);
  return templates;
}

/** One card of a choice: its words, and a muted line on what it does. */
interface Choice<T extends string> {
  id: T;
  label: string;
  hint?: string;
}

/** A choice made once on a form, as cards: each a radio with its words, the chosen one ringed in the accent. */
function RadioCards<T extends string>({
  legend,
  name,
  value,
  choices,
  disabled,
  onChange,
  children,
}: {
  legend: string;
  /** The radios' group, unique on the page: the form may sit inside another one. */
  name: string;
  value: T;
  choices: Choice<T>[];
  disabled: boolean;
  onChange: (next: T) => void;
  /** After the cards, such as rows that stand in for cards still being read. */
  children?: ReactNode;
}) {
  return (
    <fieldset disabled={disabled} className="flex min-w-0 flex-col gap-2">
      <legend className="pb-1 text-aui-xs font-medium text-aui-muted">{legend}</legend>
      {choices.map((c) => (
        <label
          key={c.id || "-"}
          className="flex min-h-11 cursor-pointer items-start gap-3 rounded-aui border border-aui-border px-3 py-2.5 has-[:checked]:border-aui-accent has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-aui-accent"
        >
          <input
            type="radio"
            name={name}
            value={c.id}
            checked={value === c.id}
            onChange={() => onChange(c.id)}
            className="mt-0.5 size-4 shrink-0 accent-[var(--aui-accent)] outline-none"
          />
          <span className="min-w-0">
            <span className="block text-aui-sm text-aui-fg">{c.label}</span>
            {c.hint && <span className="block text-aui-xs text-aui-muted">{c.hint}</span>}
          </span>
        </label>
      ))}
      {children}
    </fieldset>
  );
}

/**
 * The one New Project form, at the top level: what it starts from (Blank
 * first, then the server's templates), a name, a description and who reads
 * it. Private, offered first and chosen until another is, makes the person
 * creating it its one owner; Workspace leaves its members to the platform's
 * default. A kind is asked for only when the workspace defines kinds of its
 * own, and not for a template, whose kind is its own. The Projects page draws
 * it in a sheet; the composer's project picker draws it `inline`, inside the
 * message's own form, where it has no form of its own and Enter in a field
 * creates the project without sending the message.
 */
export function NewProjectForm({
  inline = false,
  canPrivate = true,
  kinds = [],
  canGovern = false,
  initialTitle = "",
  cancelLabel = words.cancel,
  onCreated,
  onCancel,
}: {
  inline?: boolean;
  /** Private may be chosen: there is a signed-in person to own it. */
  canPrivate?: boolean;
  /** The workspace's own kinds. */
  kinds?: ProjectKindSpec[];
  /** May make company-wide projects, offered only among the workspace's kinds. */
  canGovern?: boolean;
  /** What the name starts as, such as what was searched for. */
  initialTitle?: string;
  cancelLabel?: string;
  onCreated: (project: ProjectView) => void;
  onCancel: () => void;
}) {
  const [title, setTitle] = useState(initialTitle);
  const [description, setDescription] = useState("");
  const [access, setAccess] = useState<"private" | "workspace">(
    canPrivate ? "private" : "workspace",
  );
  const [template, setTemplate] = useState(BLANK);
  const offered = kinds.length > 0 ? kindsUnder(WORKSPACE, canGovern, kinds) : [];
  const [kind, setKind] = useState<ProjectKind>("team");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const templates = useTemplates();
  const group = useId();

  const create = () => {
    if (saving) return;
    const shown = title.trim();
    const name = nameFrom(shown);
    if (!validName(name)) {
      setProblem(words.form.nameNeeded);
      return;
    }
    setSaving(true);
    setProblem(null);
    api
      .createProject({
        name,
        ...(shown !== name ? { title: shown } : {}),
        ...(description.trim() ? { description: description.trim() } : {}),
        // A template carries its own kind.
        ...(template ? { template } : offered.includes(kind) && kind !== "team" ? { kind } : {}),
        ...(access === "private" ? { visibility: "private" as const } : {}),
      })
      .then(onCreated)
      .catch((err: unknown) =>
        setProblem(
          err instanceof ApiError
            ? err.status === 409
              ? words.form.taken(shown)
              : err.message
            : words.failed.create,
        ),
      )
      .finally(() => setSaving(false));
  };

  const accessChoices: Choice<"private" | "workspace">[] = [
    ...(canPrivate
      ? [
          {
            id: "private" as const,
            label: words.form.accessPrivate,
            hint: words.form.accessPrivateHint,
          },
        ]
      : []),
    { id: "workspace", label: words.form.accessWorkspace, hint: words.form.accessWorkspaceHint },
  ];

  const fields = (
    <>
      {/* While the templates are read, rows hold their place, so the fields below stay still. */}
      {(templates === null || templates.length > 0) && (
        <RadioCards
          legend={words.form.startFrom}
          name={`${group}-template`}
          value={template}
          disabled={saving}
          choices={[
            { id: BLANK, label: defaultCopy.projectTemplates.blank },
            ...(templates ?? []).map((t) => ({ id: t.name, label: t.title, hint: t.description })),
          ]}
          onChange={setTemplate}
        >
          {templates === null && <SkeletonRows count={3} height="3.25rem" />}
        </RadioCards>
      )}
      <Label text={words.form.name}>
        <input
          // biome-ignore lint/a11y/noAutofocus: the form opens because the person asked to make a project
          autoFocus
          className={field}
          value={title}
          // Inside the message's form a required field would stop the message being sent.
          required={!inline}
          maxLength={80}
          disabled={saving}
          onChange={(e) => setTitle(e.target.value)}
        />
      </Label>
      <Label text={words.form.description}>
        <textarea
          className={`${field} h-auto min-h-20 py-2`}
          value={description}
          maxLength={500}
          disabled={saving}
          onChange={(e) => setDescription(e.target.value)}
        />
      </Label>
      {offered.length > 0 && !template && (
        <Label text={words.form.kind}>
          <NativeSelect value={kind} disabled={saving} onChange={(e) => setKind(e.target.value)}>
            {offered.map((k) => (
              <NativeSelectOption key={k} value={k}>
                {kindWord(k, kinds)}
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </Label>
      )}
      <RadioCards
        legend={words.form.access}
        name={`${group}-access`}
        value={access}
        disabled={saving}
        choices={accessChoices}
        onChange={setAccess}
      />
      <Problem message={problem} />
      <DrawerFooter>
        <button type="button" className={button} disabled={saving} onClick={onCancel}>
          {cancelLabel}
        </button>
        <button
          type={inline ? "button" : "submit"}
          className={primary}
          disabled={saving || !title.trim()}
          onClick={inline ? create : undefined}
        >
          {saving ? words.creating : words.createProject}
        </button>
      </DrawerFooter>
    </>
  );

  if (inline)
    return (
      // biome-ignore lint/a11y/noNoninteractiveElementInteractions: Enter in a field creates the project, inside the message's own form
      // biome-ignore lint/a11y/noStaticElementInteractions: the same keys, from the fields inside
      <div
        className="flex min-w-0 flex-col gap-4"
        onKeyDown={(e) => {
          // Enter in a field makes the project; the message's own form is left alone.
          if (
            e.key === "Enter" &&
            e.target instanceof HTMLInputElement &&
            !e.nativeEvent.isComposing
          ) {
            e.preventDefault();
            create();
          }
        }}
      >
        {fields}
      </div>
    );
  return (
    <form
      aria-label={words.form.heading}
      className="flex min-w-0 flex-col gap-4"
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        // A sheet's form is drawn elsewhere on the page, but its submit still reaches whatever form holds it.
        e.stopPropagation();
        create();
      }}
    >
      {fields}
    </form>
  );
}
