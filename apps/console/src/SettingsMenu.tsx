import { defaultCopy } from "@humagen/components";
import {
  BookmarkIcon,
  GitBranchIcon,
  LayersIcon,
  MessageSquareIcon,
  ProjectIcon,
  SettingsIcon,
} from "@humagen/renderweb";
import type { ProjectView } from "./api.ts";
import type { Attached } from "./attachments.ts";
import type { Starter } from "./Chat.tsx";
import { agentPickerRow, SetupChoices } from "./ComposerChoices.tsx";
import { MAX_SKILLS, skillsIn } from "./commands.ts";
import type { HelpSuggestion } from "./FindHelp.tsx";
import { FindHelp } from "./FindHelp.tsx";
import { attachmentRow, ComposerPaneMenu, type PaneMenuRow, paneMenuRow } from "./PaneMenu.tsx";
import { ProjectChoices, projectLabel } from "./ProjectPicker.tsx";
import { href } from "./route.ts";
import { savedFilePickerRow } from "./SavedFilePicker.tsx";
import type { SessionImage, SessionOptions, SessionSetup } from "./sessionOptions.ts";
import { AgentMark } from "./ui.tsx";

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

const link =
  "inline-flex min-h-9 items-center rounded-aui text-aui-sm text-aui-fg underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-aui-accent";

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
  return img.ref;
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
  skills,
  initialPane,
  settings = [],
  onAttach,
  onAttachSaved,
  onLeave,
  onClose,
}: SessionSettingsProps & {
  initialPane?: string;
  settings?: PaneMenuRow[];
  prompts?: { items: Starter[]; choose: (item: Starter) => void };
  skills?: {
    items: { name: string; description?: string }[] | null;
    failed: boolean;
    draft: string;
    choose: (name: string) => void;
  };
  onAttach: () => void;
  onAttachSaved?: (file: Attached) => void;
  onLeave?: () => void;
  onClose: () => void;
}) {
  const c = defaultCopy.chat;
  const images = options?.images ?? [];
  const image = images.find((i) => i.id === chosen.image) ?? images.find((i) => i.default);
  const repos = options?.repos ?? null;
  const repoNote = [
    options?.isolated && repos?.length ? setup.repoDownload : undefined,
    repos && repos.length > maxRepos ? setup.reposMax(maxRepos) : undefined,
  ]
    .join(" ")
    .trim();
  // A setting that cannot change keeps its row, which says why.
  const reposFixed = fixed ?? (options === null ? setup.unreadable : undefined);
  const imageFixed = fixed ?? (options === null ? setup.unreadable : undefined);
  // An image is chosen only where runs are sandboxed: elsewhere, and while that
  // is still being read, the row is left out rather than say there is none.
  const noImages = options !== null && !options?.isolated;

  const rows: PaneMenuRow[] = [
    attachmentRow(onAttach),
    ...(onAttachSaved
      ? [
          savedFilePickerRow(
            onAttachSaved,
            project.value === project.personalProject ? undefined : (project.value ?? undefined),
          ),
        ]
      : []),
    agentPickerRow({
      ...agents,
      showDefault: true,
      finder: agents.finder && (
        <FindHelp
          initialDescription={agents.finder.draft()}
          onSearch={agents.finder.onSearch}
          onChoose={(match, description) => {
            agents.finder?.onChoose(match, description);
            onClose();
          }}
        />
      ),
    }),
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
                  note={repoNote}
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
  ];
  if (!noImages)
    rows.push({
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
                      const defaults = images.find((image) => image.id === id)?.repos;
                      onSetup({
                        image: id,
                        repos: defaults?.length ? [...defaults] : chosen.repos,
                      });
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
    });

  if (skills) {
    const selected = skillsIn(skills.draft, skills.items?.map(({ name }) => name) ?? []);
    rows.splice(onAttachSaved ? 2 : 1, 0, {
      id: "skills",
      label: c.picker.skills,
      icon: <BookmarkIcon size={16} className="shrink-0 text-aui-muted" />,
      pane: {
        title: c.picker.skills,
        body: (
          <SetupChoices
            name={c.picker.skills}
            actions
            search={{ label: c.picker.findSkill, none: c.picker.noSkillMatch }}
            loading={c.picker.skillsLoading}
            empty={skills.failed ? c.picker.skillsFailed : c.picker.noSkills}
            choices={
              skills.items?.map(({ name, description }) => {
                const why = selected.includes(name)
                  ? defaultCopy.threads.commandNamed
                  : selected.length >= MAX_SKILLS
                    ? defaultCopy.threads.commandLimit(MAX_SKILLS)
                    : undefined;
                return { id: name, label: `/${name}`, hint: why ?? description, disabled: !!why };
              }) ?? null
            }
            onPick={(name) => {
              skills.choose(name);
              onClose();
            }}
          />
        ),
      },
    });
  }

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
    <ComposerPaneMenu
      initialPane={initialPane}
      rows={[...rows, ...settings]}
      onClose={onClose}
      onLeave={onLeave}
      data-session-settings-menu
    />
  );
}
