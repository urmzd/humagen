import { defaultCopy } from "@humagen/components";
import { ChevronRightIcon, MonitorIcon, MoonIcon, SunIcon } from "@humagen/renderweb";
import { Input } from "@humagen/renderweb/ui/input";
import { Switch as SettingSwitch } from "@humagen/renderweb/ui/switch";
import { type FormEvent, Fragment, type MouseEvent, type ReactNode, useRef, useState } from "react";
import { doing } from "./access.ts";
import {
  ApiError,
  api,
  type Me,
  type Preferences,
  type Revision,
  type Settings as Workspace,
} from "./api.ts";
import { BillingSettings } from "./Billing.tsx";
import { ClientSettings } from "./Clients.tsx";
import { DeletionQueue } from "./DeletionQueue.tsx";
import { ImageSettings } from "./ImageSettings.tsx";
import { ModelProviderSettings } from "./ModelProviders.tsx";
import { settingsGroups } from "./navigationLists.ts";
import { PersonalPreferences } from "./PersonalPreferences.tsx";
import { placeIcon } from "./placeIcons.tsx";
import type { PrefsRead } from "./preferences.ts";
import { href, type Route, type SettingsSection, type SetupStep } from "./route.ts";
import { SettingsFormRow, settingHint, settingName } from "./SettingsFormRow.tsx";
import { Avatar, workspaceSettingsRoute } from "./settingsLinks.tsx";
import {
  button,
  card,
  dropPointerFocus,
  field,
  Problem,
  pageLede,
  pageTitle,
  primary,
  Segmented,
  SkeletonRows,
} from "./ui.tsx";
import { VoiceSettings } from "./VoiceSettings.tsx";
import { WorkspaceAgentSettings } from "./WorkspaceAgentSettings.tsx";
import { WorkspaceSetup } from "./WorkspaceSetup.tsx";

export type Section = SettingsSection;

// Kept here for their callers; the sidebar reads them from settingsLinks.tsx.
export { Avatar, workspaceSettingsRoute };

/** A plain link's click: in place on a plain click, left to the browser on a modified one. */
const follow = (go: () => void) => (e: MouseEvent<HTMLAnchorElement>) => {
  if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
  e.preventDefault();
  dropPointerFocus(e);
  go();
};

export function Settings({
  me,
  prefs,
  prefsRead = "read",
  workspace,
  agents,
  projects,
  canAdmin,
  section,
  onSection,
  onPrefs,
  onWorkspace,
  onNavigate,
  index = false,
  limitDraft,
  setupStep,
  onAgentsChanged,
}: {
  /** Limits opens with a spend limit filled in, saved only on Save (Set up's Set a Spend Limit). */
  limitDraft?: "spend";
  /** The step of Set up on screen, from its address. */
  setupStep?: SetupStep;
  /** Set up installed agents: the agent list is read again. */
  onAgentsChanged?: () => void;
  me: Me;
  /** The saved preferences once prefsRead is "read"; until then, defaults that only draw the page. */
  prefs: Preferences;
  prefsRead?: PrefsRead;
  workspace: Workspace | null;
  agents: Revision[];
  /** The workspace's project names, for limits. */
  projects: string[];
  canAdmin: boolean;
  /** The section on screen. The sidebar links to some of them, so the caller holds it. */
  section: Section;
  onSection: (next: Section) => void;
  onPrefs: (next: Preferences) => void;
  onWorkspace: (next: Workspace) => void;
  onNavigate?: (route: Route) => void;
  /** Opened on the list of sections (`/settings`), which is all a phone shows then. */
  index?: boolean;
}) {
  const setSection = onSection;
  const [problem, setProblem] = useState<string | null>(null);
  // What the person typed, or null to show the saved name. A copy taken once
  // would be the empty default on a page opened before the saved name is read.
  const [draft, setDraft] = useState<string | null>(null);
  const name = draft ?? prefs.display_name;
  const file = useRef<HTMLInputElement>(null);
  const who = me.principal;
  const shown = prefs.display_name || who.name || who.email || who.subject;
  const read = prefsRead === "read";

  const fail = (fallback: string) => (e: unknown) =>
    setProblem(e instanceof ApiError ? e.message : fallback);
  // A save sends every field, so none is sent before the saved ones are read.
  const savePrefs = (
    patch: Partial<Pick<Preferences, "display_name" | "theme" | "accent" | "personal">>,
  ) => {
    if (!read) return;
    setProblem(null);
    api
      .savePreferences({
        display_name: prefs.display_name,
        theme: prefs.theme,
        accent: prefs.accent,
        ...patch,
      })
      .then((next) => {
        onPrefs(next);
        if (patch.display_name !== undefined) setDraft(null);
      })
      .catch(fail("Your preferences could not be saved."));
  };
  // In place of a control that would save over what is not read yet.
  const notRead =
    prefsRead === "failed" ? (
      <Problem message="Your preferences could not be read. Reload to try again." />
    ) : (
      <SkeletonRows count={2} />
    );
  const saveWorkspace = (patch: Partial<Workspace>) => {
    if (!workspace) return;
    setProblem(null);
    // The router is saved on its own route; a settings write leaves it be.
    const { router: _, ...next } = { ...workspace, ...patch };
    api
      .saveSettings(next)
      .then(onWorkspace)
      .catch(fail("The workspace settings could not be saved."));
  };

  const canGovern = me.permissions.includes("projects:govern");

  return (
    <div className="humagen-fade flex min-h-0 flex-1 flex-col md:flex-row">
      <SettingsNav
        me={me}
        section={section}
        index={index}
        onSection={(next) => {
          setSection(next);
          setProblem(null);
        }}
        onNavigate={onNavigate}
      />
      <div className={`aui-scroll min-h-0 flex-1 overflow-y-auto ${index ? "max-md:hidden" : ""}`}>
        <SettingsBack onNavigate={onNavigate} />
        <div className="mx-auto flex w-full max-w-3xl flex-col gap-4 px-5 pt-8 pb-12 max-md:pt-4 md:px-10">
          <Problem message={problem} />
          {section === "notifications" && (
            <PersonalPreferences section="notifications" onSaved={onPrefs} />
          )}
          {section === "voice" && (
            <>
              <header className="pb-2">
                <h1 className={pageTitle}>{defaultCopy.voiceSettings.title}</h1>
              </header>
              <VoiceSettings canEdit={me.permissions.includes("clients:write")} />
            </>
          )}

          {section === "deletions" &&
            (canGovern ? (
              <DeletionQueue />
            ) : (
              <>
                <h1 className={pageTitle}>{defaultCopy.deletions.title}</h1>
                <Problem message={defaultCopy.deletions.denied} />
              </>
            ))}

          {section === "setup" && (
            <WorkspaceSetup
              me={me}
              step={setupStep}
              onNavigate={onNavigate}
              onAgentsChanged={onAgentsChanged}
            />
          )}

          {section === "providers" && (
            <ModelProviderSettings canEdit={me.permissions.includes("clients:write")} />
          )}

          {section === "profile" && (
            <>
              <header className="pb-2">
                <h1 className={pageTitle}>{defaultCopy.navigation.profile}</h1>
              </header>
              <section className={`${card} flex flex-wrap items-center gap-4`}>
                <Avatar name={shown} prefs={prefs} size={72} />
                <div className="flex min-w-0 flex-1 flex-col gap-2">
                  <p className={settingName}>Profile picture</p>
                  <p className={settingHint}>A PNG, JPEG or WebP image up to 512 KB.</p>
                  <div className="flex flex-wrap gap-2">
                    <input
                      ref={file}
                      type="file"
                      accept="image/png,image/jpeg,image/webp"
                      className="sr-only"
                      aria-label="Choose a profile picture"
                      onChange={(e) => {
                        const picked = e.target.files?.[0];
                        e.target.value = "";
                        if (!picked) return;
                        setProblem(null);
                        api
                          .uploadPhoto(picked)
                          .then(onPrefs)
                          .catch(fail("The picture could not be uploaded."));
                      }}
                    />
                    <button type="button" className={button} onClick={() => file.current?.click()}>
                      {prefs.has_photo ? "Change Picture" : "Upload Picture"}
                    </button>
                    {prefs.has_photo && (
                      <button
                        type="button"
                        className={button}
                        onClick={() =>
                          api
                            .removePhoto()
                            .then(onPrefs)
                            .catch(fail("The picture could not be removed."))
                        }
                      >
                        Remove
                      </button>
                    )}
                  </div>
                </div>
              </section>
              {read ? (
                <form
                  className={`${card} flex flex-col gap-3`}
                  onSubmit={(e: FormEvent) => {
                    e.preventDefault();
                    savePrefs({ display_name: name });
                  }}
                >
                  {/* Named as every setting here is, not as a field in a form. */}
                  <label className="flex flex-col gap-2">
                    <span className={settingName}>Display name</span>
                    <input
                      className={field}
                      value={name}
                      maxLength={80}
                      onChange={(e) => setDraft(e.target.value)}
                    />
                    <span className={settingHint}>
                      Leave empty to use the name from sign-in{who.name ? `: ${who.name}` : ""}.
                    </span>
                  </label>
                  <div className="flex justify-end">
                    <button
                      type="submit"
                      className={primary}
                      disabled={name === prefs.display_name}
                    >
                      Save Name
                    </button>
                  </div>
                </form>
              ) : (
                <section className={card} aria-label="Display name">
                  {notRead}
                </section>
              )}
              {read && prefs.personal && (
                // The row keeps its own padding, so the card adds none above or below it.
                <section className={`${card} py-0`}>
                  <SettingsFormRow
                    id="suggest-skills"
                    label={defaultCopy.personalPreferences.suggestSkills}
                    description={defaultCopy.personalPreferences.suggestSkillsHint}
                    compact
                  >
                    <SettingSwitch
                      id="suggest-skills"
                      aria-describedby="suggest-skills-hint"
                      checked={prefs.personal.suggest_skills ?? false}
                      onCheckedChange={(on) =>
                        prefs.personal &&
                        savePrefs({ personal: { ...prefs.personal, suggest_skills: on } })
                      }
                    />
                  </SettingsFormRow>
                </section>
              )}
              <section
                id="access"
                aria-labelledby="personal-access"
                className="border-t border-aui-border pt-4"
              >
                <h2 id="personal-access" className="font-medium text-aui-base">
                  Access
                </h2>
                <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 py-3 text-aui-sm">
                  <dt className="text-aui-muted">Signed in as</dt>
                  <dd className="break-words text-aui-fg">
                    {who.email || who.name || who.subject}
                  </dd>
                  {workspace?.workspace_name && (
                    <>
                      <dt className="text-aui-muted">Workspace</dt>
                      <dd className="break-words text-aui-fg">{workspace.workspace_name}</dd>
                    </>
                  )}
                  <dt className="text-aui-muted">Roles</dt>
                  <dd className="break-words text-aui-fg">
                    {who.roles?.length ? who.roles.join(", ") : "None"}
                  </dd>
                  {who.subject === "dev" && (
                    <>
                      <dt className="text-aui-muted">Sign-in</dt>
                      <dd className="text-aui-fg">Local development mode</dd>
                    </>
                  )}
                </dl>
                {me.permissions.length > 0 && (
                  <details className="group/permissions border-t border-aui-border">
                    <summary className="flex cursor-pointer list-none items-center justify-between gap-2 rounded-sm py-2 text-aui-sm text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent">
                      Permissions
                      <ChevronRightIcon
                        size={16}
                        aria-hidden
                        className="text-aui-muted transition-transform group-open/permissions:rotate-90"
                      />
                    </summary>
                    <ul className="grid gap-x-6 gap-y-1 pb-2 text-aui-sm text-aui-muted sm:grid-cols-2">
                      {[...new Set(me.permissions.map((p) => doing[p] ?? p))].map((label) => (
                        <li key={label}>{label}</li>
                      ))}
                    </ul>
                  </details>
                )}
              </section>
            </>
          )}

          {section === "appearance" && (
            <>
              <header className="pb-2">
                <h1 className={pageTitle}>{defaultCopy.navigation.appearance}</h1>
              </header>
              {!read && <section className={card}>{notRead}</section>}
              {read && (
                <section className={`${card} flex flex-wrap items-center justify-between gap-3`}>
                  <span className={settingName}>Theme</span>
                  <Segmented
                    label="Theme"
                    value={prefs.theme}
                    onChange={(theme) => savePrefs({ theme })}
                    options={[
                      { id: "system", label: "System", icon: <MonitorIcon size={14} /> },
                      { id: "light", label: "Light", icon: <SunIcon size={14} /> },
                      { id: "dark", label: "Dark", icon: <MoonIcon size={14} /> },
                    ]}
                  />
                </section>
              )}
            </>
          )}

          {section === "workspace" && (
            <>
              <header className="pb-2">
                <h1 className={pageTitle}>{defaultCopy.navigation.workspace}</h1>
                {/* Not a description of the page: why every control on it is off. */}
                {!canAdmin && <p className={pageLede}>Only an admin can change these.</p>}
              </header>
              {!workspace ? null : (
                <>
                  <WorkspaceAgentSettings
                    agents={agents}
                    value={workspace}
                    canEdit={canAdmin}
                    canReadUsage={me.permissions.includes("billing:read")}
                    onSave={saveWorkspace}
                    onNavigate={onNavigate}
                  />
                  <div className="border-t border-aui-border">
                    <SettingsFormRow
                      id="workspace-history"
                      label="Carry the conversation forward"
                      description="Include recent messages when starting the next turn."
                      compact
                    >
                      <SettingSwitch
                        id="workspace-history"
                        aria-describedby="workspace-history-hint"
                        checked={workspace.history === "recent"}
                        disabled={!canAdmin}
                        onCheckedChange={(on) => saveWorkspace({ history: on ? "recent" : "none" })}
                      />
                    </SettingsFormRow>
                    <SettingsFormRow
                      id="workspace-history-limit"
                      label="Keep at most (characters)"
                      description="Older messages stay on record and are left out of the next turn."
                    >
                      <Input
                        id="workspace-history-limit"
                        aria-describedby="workspace-history-limit-hint"
                        type="number"
                        min={1000}
                        max={200000}
                        step={1000}
                        disabled={!canAdmin || workspace.history !== "recent"}
                        defaultValue={workspace.history_limit}
                        key={workspace.history_limit}
                        onBlur={(e) => {
                          const n = Number(e.target.value);
                          if (n !== workspace.history_limit) saveWorkspace({ history_limit: n });
                        }}
                      />
                    </SettingsFormRow>
                  </div>
                </>
              )}
            </>
          )}

          {section === "images" && (
            <ImageSettings canEdit={me.permissions.includes("clients:write")} />
          )}

          {section === "limits" && (
            <BillingSettings
              projects={projects}
              agents={agents.map((a) => a.spec.name)}
              canWrite={me.permissions.includes("billing:write")}
              draft={limitDraft}
            />
          )}

          {section === "connections" && (
            <ClientSettings canWrite={me.permissions.includes("clients:write")} />
          )}
        </div>
      </div>
    </div>
  );
}

/**
 * The settings list: your settings, then the workspace's, both always, so
 * either reaches the other (navigationLists.ts). Beside the page on a wide
 * screen; on a phone it is the grouped list settings opens on (`index`),
 * and a page opened from it has a way back to it (`SettingsBack`).
 */
export function SettingsNav({
  me,
  section,
  active,
  index = false,
  onSection,
  onNavigate,
}: {
  me: Me;
  section?: Section;
  /** The label of a linked page on screen, which then shows as current. */
  active?: string;
  /** Settings opened on its list: on a phone the list is the page. */
  index?: boolean;
  onSection: (next: Section) => void;
  onNavigate?: (route: Route) => void;
}) {
  const groups = settingsGroups((p) => me.permissions.includes(p), me.principal.roles ?? []);
  const sectionLink =
    "flex min-h-9 pointer-coarse:min-h-11 w-full items-center gap-2.5 rounded-aui px-2.5 text-left text-aui-sm text-aui-muted transition-colors hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent aria-[current=page]:bg-aui-hover aria-[current=page]:text-aui-fg";
  return (
    <div
      className={`aui-scroll shrink-0 overflow-y-auto md:w-52 md:border-aui-border md:border-r ${index ? "max-md:flex-1" : "max-md:hidden"}`}
    >
      <nav aria-label="Settings sections" className="flex flex-col gap-0.5 px-4 py-4 md:p-3">
        {groups.map((g) => (
          <Fragment key={g.id}>
            <p className="px-2.5 pt-4 pb-1 text-aui-xs font-medium text-aui-muted first:pt-0">
              {g.title}
            </p>
            {g.items.map((item) => {
              const Glyph = placeIcon(item.id);
              const glyph = Glyph && <Glyph size={16} />;
              if (item.route.page === "settings") {
                const id = item.route.section;
                return (
                  <button
                    key={item.id}
                    type="button"
                    aria-current={!active && section === id ? "page" : undefined}
                    onClick={(e) => {
                      dropPointerFocus(e);
                      onSection(id);
                    }}
                    className={sectionLink}
                  >
                    {glyph}
                    {item.label}
                  </button>
                );
              }
              return (
                onNavigate && (
                  <a
                    key={item.id}
                    href={href(item.route)}
                    onClick={follow(() => onNavigate(item.route))}
                    aria-current={active === item.label ? "page" : undefined}
                    className={sectionLink}
                  >
                    {glyph}
                    {item.label}
                  </a>
                )
              );
            })}
          </Fragment>
        ))}
      </nav>
    </div>
  );
}

/** On a phone, above a settings page: the way back to the list of them. */
function SettingsBack({ onNavigate }: { onNavigate?: (route: Route) => void }) {
  const list: Route = { page: "settings", section: "profile", index: true };
  return (
    <nav aria-label="Breadcrumb" className="shrink-0 px-5 pt-4 md:hidden">
      <a
        href={href(list)}
        onClick={onNavigate ? follow(() => onNavigate(list)) : undefined}
        className="inline-flex min-h-11 items-center rounded-aui text-aui-muted text-aui-sm underline-offset-4 hover:text-aui-fg hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent"
      >
        {defaultCopy.navigation.settings}
      </a>
    </nav>
  );
}

/** A workspace page shown inside settings, beside the settings sections. */
export function SettingsFrame({
  me,
  active,
  onSection,
  onNavigate,
  children,
}: {
  me: Me;
  active: string;
  onSection: (next: Section) => void;
  onNavigate: (route: Route) => void;
  children: ReactNode;
}) {
  return (
    <div className="humagen-fade flex min-h-0 flex-1 flex-col md:flex-row">
      <SettingsNav me={me} active={active} onSection={onSection} onNavigate={onNavigate} />
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <SettingsBack onNavigate={onNavigate} />
        {children}
      </div>
    </div>
  );
}
