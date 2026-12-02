import { defaultCopy } from "@humagen/components";
import {
  BotIcon,
  CheckIcon,
  GitBranchIcon,
  LayersIcon,
  MessageSquareIcon,
  ProjectIcon,
  SettingsIcon,
} from "@humagen/render-web";
import { type KeyboardEvent, type ReactNode, useState } from "react";
import type { ProjectView } from "./api.ts";
import { AUTO } from "./availability.ts";
import type { Starter } from "./Chat.tsx";
import type { HelpSuggestion } from "./FindHelp.tsx";
import { FindHelp } from "./FindHelp.tsx";
import { attachmentRow, ComposerPaneMenu, type PaneMenuRow, paneMenuRow } from "./PaneMenu.tsx";
import { ProjectChoices, projectLabel } from "./ProjectPicker.tsx";
import { href } from "./route.ts";
import type { SessionImage, SessionOptions, SessionSetup } from "./sessionOptions.ts";
import { AgentMark, SearchField } from "./ui.tsx";

const words = defaultCopy.sessionSetup;
const setup = defaultCopy.chat.setup;

/** What the settings menu sets up for a new session. */
export interface SessionSettingsProps {
  project: {
    projects: ProjectView[] | null;
    value: string | null;
    personalProject?: string;
    channel?: string;
    onChange: (name: string) => void;
    onCreated: (project: ProjectView) => void;
  };
  agents: {
    /** The agents that may answer where the session starts. Null while they load. */
    available: { name: string; description?: string }[] | null;
    mentioned: readonly string[];
    /** Who answers a message that mentions nobody, when the project names one. */
    defaultAgent?: string;
    /** Mentions an agent in the draft, or takes its mention out. */
    onMention: (name: string) => void;
    /** Describe the work to find an agent: another way to choose. */
    finder?: {
      onSearch: (description: string) => Promise<HelpSuggestion[]>;
      onChoose: (suggestion: HelpSuggestion, description: string) => void;
      draft: () => string;
    };
  };
  /** What the deployment offers a new session: undefined while it is read, null when it cannot be. */
  options: SessionOptions | null | undefined;
  setup: SessionSetup;
  onSetup: (next: SessionSetup) => void;
  /** Why the image and repositories cannot be chosen here, as for a thread in a channel. */
  fixed?: string;
  /** Where to connect GitHub when no repository is connected. */
  connectHref?: string;
  maxRepos?: number;
}

/** The words a row says for the agents: those mentioned, else who answers. */
export function agentsValue(mentioned: readonly string[], defaultAgent?: string): string {
  // Auto is no agent: each available one decides whether it answers.
  const named = defaultAgent && defaultAgent !== AUTO ? defaultAgent : undefined;
  return mentioned.length === 0 ? (named ?? setup.anyAgent) : mentioned.join(", ");
}

/** A choice in a picker: its label, a line of detail, and whether it is picked. */
export interface SetupChoice {
  id: string;
  label: string;
  hint?: string;
  /** A mark ahead of the label, such as an agent's. */
  mark?: ReactNode;
  checked: boolean;
  /** It is listed but cannot be picked now. */
  disabled?: boolean;
}

const quiet = "px-2.5 py-3 text-aui-xs text-aui-muted";
const link =
  "inline-flex min-h-9 items-center rounded-aui text-aui-sm text-aui-fg underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-aui-accent";

/** The label with what was searched for marked in it. */
function Highlight({ text, query }: { text: string; query: string }) {
  const at = query ? text.toLowerCase().indexOf(query) : -1;
  if (at < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, at)}
      <mark className="rounded-sm bg-aui-accent-soft text-aui-accent">
        {text.slice(at, at + query.length)}
      </mark>
      {text.slice(at + query.length)}
    </>
  );
}

/**
 * One setting's picker, inside the settings menu: a search field that has
 * focus when it opens (for a list that can be long), then the choices, with
 * what was searched for marked. Enter in the field picks the first match.
 * The menu's own keys move between them and step back.
 */
export function SetupChoices({
  name,
  choices,
  multi = false,
  search,
  loading,
  empty,
  note,
  onPick,
}: {
  name: string;
  /** Null while they load. */
  choices: SetupChoice[] | null;
  multi?: boolean;
  search?: { label: string; none: string };
  loading?: string;
  /** What the picker says when there is nothing to choose. */
  empty?: ReactNode;
  /** A line over the choices, such as who answers with no mention. */
  note?: ReactNode;
  onPick: (id: string) => void;
}) {
  const [query, setQuery] = useState("");
  const q = query.trim().toLowerCase();
  const shown = (choices ?? []).filter(
    (c) => !q || c.label.toLowerCase().includes(q) || (c.hint ?? "").toLowerCase().includes(q),
  );
  const first = shown.find((c) => !c.disabled);
  return (
    <div className="flex min-w-0 flex-col" data-setup-picker={name}>
      {search && choices !== null && choices.length > 0 && (
        // biome-ignore lint/a11y/noNoninteractiveElementInteractions: Enter in the field inside picks
        <div
          className="p-1"
          onKeyDown={(e: KeyboardEvent<HTMLDivElement>) => {
            // Enter picks the first match and never sends the message the menu sits in.
            if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
            e.preventDefault();
            if (first) onPick(first.id);
          }}
        >
          <SearchField label={search.label} value={query} onChange={setQuery} />
        </div>
      )}
      {note && <p className="px-2.5 pt-1 pb-1.5 text-aui-xs text-aui-muted">{note}</p>}
      {choices === null ? (
        <p role="status" className={quiet}>
          {loading}
        </p>
      ) : choices.length === 0 ? (
        <div className={quiet}>{empty}</div>
      ) : shown.length === 0 ? (
        <p role="status" className={quiet}>
          {search?.none}
        </p>
      ) : (
        <div role={multi ? "group" : "radiogroup"} aria-label={name} className="flex flex-col">
          {shown.map((c) => (
            <button
              key={c.id}
              type="button"
              role={multi ? "checkbox" : "radio"}
              aria-checked={c.checked}
              aria-disabled={c.disabled || undefined}
              data-pane-item="choice"
              data-setup-choice={c.id}
              className={`${paneMenuRow} aria-disabled:cursor-not-allowed aria-disabled:opacity-60 aria-disabled:hover:bg-transparent`}
              onClick={() => {
                if (!c.disabled) onPick(c.id);
              }}
            >
              {c.mark}
              <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                <span className="truncate">
                  <Highlight text={c.label} query={q} />
                </span>
                {c.hint && <span className="truncate text-aui-xs text-aui-muted">{c.hint}</span>}
              </span>
              <CheckIcon
                size={16}
                aria-hidden
                className={`shrink-0 text-aui-fg ${c.checked ? "" : "invisible"}`}
              />
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/** An image's name as a person reads it. */
export function imageName(img: SessionImage): string {
  return img.default ? words.defaultImage : img.name;
}

/** What an image offers now, in a few words. */
export function imageHint(img: SessionImage): string {
  if (img.default) return words.defaultHint(img.ref);
  if (img.status === "checking") return words.checking;
  if (img.status === "failed")
    return img.problem ? `${words.failed}: ${img.problem}` : words.failed;
  return `${img.ref} · ${img.warm ? words.warm : words.cold}`;
}

export function SettingsMenu({
  project,
  agents,
  options,
  setup: chosen,
  onSetup,
  fixed,
  connectHref,
  maxRepos = 10,
  prompts,
  onAttach,
  onLeave,
  onClose,
}: SessionSettingsProps & {
  prompts?: { items: Starter[]; choose: (item: Starter) => void };
  onAttach: () => void;
  onLeave?: () => void;
  onClose: () => void;
}) {
  const c = defaultCopy.chat;
  const images = options?.images ?? [];
  const image = images.find((i) => i.id === chosen.image) ?? images.find((i) => i.default);
  const repos = options?.repos ?? null;
  // A setting that cannot change keeps its row, which says why.
  const reposFixed = fixed ?? (options === null ? setup.unreadable : undefined);
  const imageFixed =
    fixed ??
    (options === null
      ? setup.unreadable
      : options && !options.isolated
        ? setup.notSandboxed
        : undefined);

  const rows: PaneMenuRow[] = [
    attachmentRow(onAttach),
    {
      id: "agents",
      icon: <BotIcon size={16} className="shrink-0 text-aui-muted" />,
      label: c.agents,
      value: agentsValue(agents.mentioned, agents.defaultAgent),
      pane: {
        title: c.agents,
        body: (
          <SetupChoices
            name={c.agents}
            multi
            search={{ label: c.findAgent, none: c.noAgentMatch }}
            loading={c.agentsLoading}
            empty={c.noAgents}
            note={
              agents.mentioned.length === 0
                ? agents.defaultAgent && agents.defaultAgent !== AUTO
                  ? setup.defaultAnswers(agents.defaultAgent)
                  : setup.bestAnswers
                : undefined
            }
            choices={
              agents.available?.map((a) => ({
                id: a.name,
                label: a.name,
                hint: a.description,
                mark: <AgentMark name={a.name} size={16} />,
                checked: agents.mentioned.includes(a.name),
              })) ?? null
            }
            onPick={agents.onMention}
          />
        ),
        rows: agents.finder
          ? [
              {
                id: "finder",
                label: defaultCopy.home.findHelp.title,
                pane: {
                  ownKeys: true,
                  body: (
                    <FindHelp
                      initialDescription={agents.finder.draft()}
                      onSearch={agents.finder.onSearch}
                      onChoose={(match, description) => {
                        agents.finder?.onChoose(match, description);
                        onClose();
                      }}
                    />
                  ),
                },
              },
            ]
          : undefined,
      },
    },
    {
      id: "project",
      icon: <ProjectIcon size={16} className="shrink-0 text-aui-muted" />,
      label: c.project,
      value: projectLabel(
        project.value,
        project.projects,
        project.personalProject,
        project.channel,
      ),
      pane: {
        title: c.project,
        ownKeys: true,
        body: (
          <ProjectChoices
            projects={project.projects}
            value={project.value}
            personalProject={project.personalProject}
            onChange={project.onChange}
            onCreated={project.onCreated}
            close={onClose}
          />
        ),
      },
    },
    {
      id: "repos",
      icon: <GitBranchIcon size={16} className="shrink-0 text-aui-muted" />,
      label: c.picker.repos,
      value: chosen.repos.length === 0 ? setup.noRepos : setup.repos(chosen.repos.length),
      ...(reposFixed
        ? { note: reposFixed, chevron: false }
        : {
            pane: {
              title: c.picker.repos,
              body: (
                <SetupChoices
                  name={c.picker.repos}
                  multi
                  search={{ label: setup.findRepo, none: setup.noRepoMatch }}
                  loading={c.picker.reposLoading}
                  note={repos && repos.length > maxRepos ? setup.reposMax(maxRepos) : undefined}
                  empty={
                    <div className="flex flex-col items-start gap-2">
                      <p>{c.picker.noRepos}</p>
                      {connectHref && (
                        <a href={connectHref} data-pane-item="action" className={link}>
                          {c.picker.connectGitHub}
                        </a>
                      )}
                    </div>
                  }
                  choices={
                    repos === null
                      ? null
                      : repos.map((r) => {
                          const on = chosen.repos.includes(r);
                          return {
                            id: r,
                            label: r,
                            checked: on,
                            disabled: !on && chosen.repos.length >= maxRepos,
                          };
                        })
                  }
                  onPick={(r) =>
                    onSetup({
                      ...chosen,
                      repos: chosen.repos.includes(r)
                        ? chosen.repos.filter((x) => x !== r)
                        : [...chosen.repos, r],
                    })
                  }
                />
              ),
            },
          }),
    },
    {
      id: "image",
      icon: <LayersIcon size={16} className="shrink-0 text-aui-muted" />,
      label: words.image,
      value: !image || image.default ? words.defaultImage : image.name,
      ...(imageFixed
        ? { note: imageFixed, chevron: false }
        : {
            pane: {
              title: words.image,
              body: (
                <>
                  <SetupChoices
                    name={words.image}
                    search={
                      images.length > 7
                        ? { label: setup.findImage, none: setup.noImageMatch }
                        : undefined
                    }
                    loading={setup.imagesLoading}
                    choices={
                      options === undefined
                        ? null
                        : images.map((img) => ({
                            id: img.id,
                            label: imageName(img),
                            hint: imageHint(img),
                            checked: img.id === (image?.id ?? "default"),
                            disabled: img.status !== "ready",
                          }))
                    }
                    onPick={(id) => {
                      onSetup({ ...chosen, image: id });
                      onClose();
                    }}
                  />
                  {(options?.imageRegistries ?? []).length > 0 && (
                    <a
                      href={href({ page: "settings", section: "images" })}
                      data-pane-item="action"
                      className={`${paneMenuRow} mt-1 border-aui-border border-t text-aui-muted`}
                    >
                      <SettingsIcon size={16} className="shrink-0" />
                      {words.manage}
                    </a>
                  )}
                </>
              ),
            },
          }),
    },
  ];

  if (prompts) {
    rows.push({
      id: "prompts",
      label: c.suggestions,
      icon: <MessageSquareIcon size={16} className="shrink-0 text-aui-muted" />,
      pane: {
        title: c.suggestions,
        body: (
          <ul aria-label={c.suggestions}>
            {prompts.items.map((item) => (
              <li key={`${item.agent}:${item.label}`}>
                <button
                  type="button"
                  data-pane-item="action"
                  className={paneMenuRow}
                  onClick={() => {
                    prompts.choose(item);
                    onClose();
                  }}
                >
                  <AgentMark name={item.agent} size={16} />
                  {item.label}
                </button>
              </li>
            ))}
          </ul>
        ),
      },
    });
  }
  return (
    <ComposerPaneMenu rows={rows} onClose={onClose} onLeave={onLeave} data-session-settings-menu />
  );
}
