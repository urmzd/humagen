import { defaultCopy } from "@humagen/components";
import {
  BellIcon,
  BrainIcon,
  ClockIcon,
  EyeIcon,
  MessageIcon,
  MonitorIcon,
  PlugIcon,
  ProjectIcon,
  ShieldIcon,
  UserIcon,
} from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Input } from "@humagen/renderweb/ui/input";
import { Label as FieldLabel } from "@humagen/renderweb/ui/label";
import { NativeSelect } from "@humagen/renderweb/ui/native-select";
import { Switch } from "@humagen/renderweb/ui/switch";
import { Textarea } from "@humagen/renderweb/ui/textarea";
import { type ReactNode, useEffect, useId, useState } from "react";
import type { PersonalPreferences as Personal } from "../../../packages/client/src/generated/types.ts";
import { ApiError, api, type Preferences } from "./api.ts";
import { browserNotifications, pushDevice, setBrowserNotifications } from "./browserReach.ts";
import { kindWords, mutedKinds, turnOn } from "./mutedSuggestions.ts";
import { PersonalAgents } from "./PersonalAgents.tsx";
import { SettingRow } from "./SettingsParts.tsx";
import { boxedRows, Page, Problem, SkeletonRows } from "./ui.tsx";
import { isIOS, type WindowLike } from "./viewport.ts";

function PreferenceRow({
  icon,
  label,
  description,
  checked,
  onChange,
  disabled,
}: {
  icon: ReactNode;
  label: string;
  description: ReactNode;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
}) {
  const id = useId();
  return (
    <SettingRow
      id={id}
      label={label}
      hint={description}
      icon={icon}
      control={
        <Switch
          id={id}
          checked={checked}
          onCheckedChange={onChange}
          disabled={disabled}
          aria-describedby={`${id}-hint`}
        />
      }
    />
  );
}

/**
 * Notifications on this device alone: turned on, the browser asks first, and
 * updates are pushed to it, or shown by the page while it is open where no
 * push can reach it (browserReach.ts, pushDevice.ts). Kept apart from the
 * preferences saved below.
 */
function BrowserNotificationsRow() {
  const copy = defaultCopy.personalPreferences;
  const [state, setState] = useState(browserNotifications);
  const [pushed, setPushed] = useState(() => !!pushDevice());
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const turn = async (on: boolean) => {
    // The browser asks only for a press, so nothing comes before this.
    const next = await setBrowserNotifications(on);
    const push = await import("./pushDevice.ts");
    if (!on) {
      await push.stopPush().catch(async (failure) => {
        await setBrowserNotifications(true);
        throw failure;
      });
      return next;
    }
    if (next !== "on") return next;
    let failed = false;
    const reached = await push.syncPush().catch(() => {
      failed = true;
      return false;
    });
    setPushed(reached);
    if (reached || push.pageShows()) return next;
    // A phone shows only what is pushed to it, so on would be a promise it does not keep.
    setProblem(failed ? copy.browserFailed : copy.browserNotHere);
    return setBrowserNotifications(false);
  };
  const change = (on: boolean) => {
    setProblem(null);
    setBusy(true);
    turn(on)
      .then(setState, () => setProblem(on ? copy.browserFailed : copy.browserOffFailed))
      .finally(() => setBusy(false));
  };
  const hint = {
    blocked: copy.browserBlocked,
    unsupported: isIOS(window as unknown as WindowLike)
      ? copy.browserHomeScreen
      : copy.browserUnsupported,
    on: pushed ? copy.browserPushed : copy.browserOpenOnly,
    off: copy.browserHint,
  }[state];
  return (
    <PreferenceRow
      icon={<MonitorIcon size={18} />}
      label={copy.browser}
      description={
        problem ? (
          <span role="alert" className="text-aui-bad">
            {problem}
          </span>
        ) : (
          hint
        )
      }
      checked={state === "on"}
      disabled={busy || state === "blocked" || state === "unsupported"}
      onChange={change}
    />
  );
}

/**
 * The kinds of suggestion the person muted, each with Turn On. Nothing is
 * drawn while none is muted. Turn On saves at once, apart from the form.
 */
function MutedSuggestions({
  profile,
  onChange,
}: {
  profile: Preferences;
  onChange: (p: Preferences) => void;
}) {
  const words = defaultCopy.suggestions;
  const id = useId();
  const [busy, setBusy] = useState<string>();
  const [failed, setFailed] = useState(false);
  const kinds = mutedKinds(profile);
  if (kinds.length === 0) return null;
  return (
    <section aria-labelledby={id}>
      <h2 id={id} className="flex items-center gap-2 text-sm font-medium">
        <BellIcon size={18} className="text-aui-muted" />
        {words.mutedTitle}
      </h2>
      {failed && <Problem message={words.turnOnFailed} />}
      <ul className="mt-2 flex flex-col">
        {kinds.map((kind) => (
          <li key={kind} className="flex min-h-11 items-center justify-between gap-3 text-sm">
            <span>{kindWords(kind)}</span>
            <Button
              variant="outline"
              size="sm"
              disabled={busy !== undefined}
              onClick={() => {
                setBusy(kind);
                setFailed(false);
                turnOn([kind])
                  .then(onChange, () => setFailed(true))
                  .finally(() => setBusy(undefined));
              }}
            >
              {words.turnOn}
            </Button>
          </li>
        ))}
      </ul>
    </section>
  );
}

const initial: Personal = {
  briefing: "",
  notifications: {},
  quiet_start: "",
  quiet_end: "",
  timezone: "UTC",
  remember: false,
  use_personal_memory_in_projects: false,
};

// A person whose zone was never saved has only the server's default, so the
// form starts from the browser's zone. A saved zone, theirs or the one their
// browser gave at first sign-in (`timezone_set`), is shown as it is.
function withBrowserZone(personal: Personal, saved = false): Personal {
  if (saved || personal.quiet_start || personal.quiet_end || personal.timezone !== "UTC")
    return personal;
  try {
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    return zone ? { ...personal, timezone: zone } : personal;
  } catch {
    return personal;
  }
}

export function PersonalPreferences({
  section = "profile",
  onSaved,
}: {
  section?: "profile" | "notifications" | "privacy" | "agents";
  onSaved?: (p: Preferences) => void;
}) {
  const copy = defaultCopy.personalPreferences;
  const formID = useId();
  const [profile, setProfile] = useState<Preferences | null>(null);
  const [emailAvailable, setEmailAvailable] = useState(false);
  const [roles, setRoles] = useState<string[]>([]);
  const [value, setValue] = useState<Personal>(initial);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [saved, setSaved] = useState(false);
  const [emailConflict, setEmailConflict] = useState(false);
  useEffect(() => {
    let live = true;
    Promise.all([api.preferences(), api.me()])
      .then(([preferences, me]) => {
        if (live) {
          setProfile(preferences);
          setValue(withBrowserZone(preferences.personal ?? initial, preferences.timezone_set));
          setRoles(me.principal.roles ?? []);
          setEmailAvailable(me.email_notifications_available === true);
        }
      })
      .catch(() => {
        if (live) setFailed(true);
      });
    return () => {
      live = false;
    };
  }, []);
  const save = async () => {
    if (!profile) return;
    setBusy(true);
    setFailed(false);
    setSaved(false);
    setEmailConflict(false);
    try {
      const result = await api.savePreferences({
        display_name: profile.display_name,
        theme: profile.theme,
        accent: profile.accent,
        personal: value,
      });
      setProfile(result);
      onSaved?.(result);
      setValue(withBrowserZone(result.personal ?? initial, result.timezone_set));
      setSaved(true);
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        try {
          const latest = await api.preferences();
          setValue((current) => ({
            ...current,
            email: latest.personal?.email ?? false,
            email_version: latest.personal?.email_version ?? 0,
          }));
          setEmailConflict(true);
        } catch {
          setFailed(true);
        }
      } else setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Page title={copy[section]} narrow>
      {section === "agents" ? (
        <PersonalAgents />
      ) : (
        <>
          {failed && <Problem message={copy.failed} />}{" "}
          {emailConflict && <Problem message={copy.emailChanged} />}{" "}
          {saved && <p role="status">{copy.saved}</p>}
          {!profile ? (
            <SkeletonRows count={3} />
          ) : (
            <form
              className="space-y-5"
              onSubmit={(event) => {
                event.preventDefault();
                void save();
              }}
            >
              {section === "profile" && (
                <>
                  <div className={boxedRows}>
                    <SettingRow
                      id={`${formID}-name`}
                      label={copy.displayName}
                      hint={copy.displayNameHint}
                      icon={<UserIcon size={18} />}
                      field
                      control={
                        <Input
                          id={`${formID}-name`}
                          aria-describedby={`${formID}-name-hint`}
                          autoComplete="name"
                          value={profile.display_name}
                          maxLength={80}
                          disabled={busy}
                          onChange={(event) => {
                            setProfile({ ...profile, display_name: event.target.value });
                            setSaved(false);
                          }}
                        />
                      }
                    />
                    <SettingRow
                      id={`${formID}-briefing`}
                      label={copy.briefing}
                      hint={copy.briefingHint}
                      icon={<MessageIcon size={18} />}
                      field
                      control={
                        <Textarea
                          id={`${formID}-briefing`}
                          aria-describedby={`${formID}-briefing-hint`}
                          rows={4}
                          className="min-h-28 resize-y"
                          maxLength={500}
                          value={value.briefing}
                          disabled={busy}
                          onChange={(event) => {
                            setValue({ ...value, briefing: event.target.value });
                            setSaved(false);
                          }}
                        />
                      }
                    />
                  </div>
                  <p className="text-aui-xs text-aui-muted">
                    {copy.role}: {roles.join(", ")}
                  </p>
                  <div className="flex flex-col gap-2 sm:flex-row">
                    <Button asChild variant="outline" className="justify-start">
                      <a href="/connections">
                        <PlugIcon aria-hidden="true" />
                        {copy.connections}
                      </a>
                    </Button>
                    <Button asChild variant="outline" className="justify-start">
                      <a href="/library/memory">
                        <BrainIcon aria-hidden="true" />
                        {copy.memory}
                      </a>
                    </Button>
                  </div>
                </>
              )}
              {section === "notifications" && (
                <>
                  <section aria-label={copy.notifications}>
                    <p className="pb-2 text-sm leading-6 text-aui-muted">{copy.priorityHint}</p>
                    <div className={boxedRows}>
                      <PreferenceRow
                        icon={<BellIcon size={18} />}
                        label={copy.email}
                        description={
                          emailAvailable ? copy.emailDescription : copy.deliveryUnavailable
                        }
                        checked={value.email ?? false}
                        disabled={busy || (!emailAvailable && !value.email)}
                        onChange={(email) => {
                          setValue({ ...value, email });
                          setSaved(false);
                        }}
                      />
                      <BrowserNotificationsRow />
                      <PreferenceRow
                        icon={<EyeIcon size={18} />}
                        label={copy.notificationDetails}
                        description={copy.notificationDetailsHint}
                        checked={value.notification_details ?? false}
                        disabled={busy}
                        onChange={(notification_details) => {
                          setValue({ ...value, notification_details });
                          setSaved(false);
                        }}
                      />
                      {(
                        [
                          ...Object.entries(copy.priorities),
                          // What an agent waits on the person for: a new person starts on Immediately.
                          ["approval", copy.events.approval],
                          ["clarification", copy.events.clarification],
                        ] as [string, string][]
                      ).map(([kind, label]) => (
                        <SettingRow
                          key={kind}
                          id={`${formID}-${kind}`}
                          label={label}
                          field
                          control={
                            <NativeSelect
                              id={`${formID}-${kind}`}
                              value={value.notifications[kind] ?? "off"}
                              disabled={busy}
                              onChange={(event) => {
                                setValue({
                                  ...value,
                                  notifications: {
                                    ...value.notifications,
                                    [kind]: event.target.value as "immediate" | "digest" | "off",
                                  },
                                });
                                setSaved(false);
                              }}
                            >
                              {(["immediate", "digest", "off"] as const).map((mode) => (
                                <option key={mode} value={mode}>
                                  {copy[mode]}
                                </option>
                              ))}
                            </NativeSelect>
                          }
                        />
                      ))}
                    </div>
                  </section>
                  <section aria-labelledby={`${formID}-quiet`}>
                    <h2
                      id={`${formID}-quiet`}
                      className="flex items-center gap-2 text-sm font-medium"
                    >
                      <ClockIcon size={18} className="text-aui-muted" />
                      {copy.quiet}
                    </h2>
                    <div className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-[1fr_1fr_2fr]">
                      {(
                        [
                          ["quiet_start", copy.start],
                          ["quiet_end", copy.end],
                        ] as const
                      ).map(([key, label]) => (
                        <div key={key} className="space-y-2">
                          <FieldLabel htmlFor={`${formID}-${key}`}>{label}</FieldLabel>
                          <Input
                            id={`${formID}-${key}`}
                            type="time"
                            value={value[key]}
                            disabled={busy}
                            onChange={(event) => {
                              setValue({ ...value, [key]: event.target.value });
                              setSaved(false);
                            }}
                          />
                        </div>
                      ))}
                      <div className="col-span-2 space-y-2 sm:col-span-1">
                        <FieldLabel htmlFor={`${formID}-timezone`}>{copy.timezone}</FieldLabel>
                        <Input
                          id={`${formID}-timezone`}
                          value={value.timezone}
                          disabled={busy}
                          onChange={(event) => {
                            setValue({ ...value, timezone: event.target.value });
                            setSaved(false);
                          }}
                        />
                      </div>
                    </div>
                  </section>
                  {profile && <MutedSuggestions profile={profile} onChange={setProfile} />}
                </>
              )}
              {section === "privacy" && (
                <div className="space-y-5">
                  <section className="flex items-start gap-3 border-b border-aui-border pb-5">
                    <ShieldIcon size={20} className="mt-1 shrink-0 text-aui-muted" />
                    <div>
                      <h2 className="text-sm font-medium">{copy.privateTitle}</h2>
                      <p className="mt-1 text-sm leading-6 text-aui-muted">{copy.privateDefault}</p>
                    </div>
                  </section>
                  <section aria-label={copy.memorySettings} className={boxedRows}>
                    <PreferenceRow
                      icon={<BrainIcon size={18} />}
                      label={copy.remember}
                      description={copy.rememberHint}
                      checked={value.remember}
                      disabled={busy}
                      onChange={(remember) => {
                        setValue({ ...value, remember });
                        setSaved(false);
                      }}
                    />
                    <PreferenceRow
                      icon={<ProjectIcon size={18} />}
                      label={copy.personalMemory}
                      description={copy.personalMemoryHint}
                      checked={value.use_personal_memory_in_projects}
                      disabled={busy}
                      onChange={(use_personal_memory_in_projects) => {
                        setValue({ ...value, use_personal_memory_in_projects });
                        setSaved(false);
                      }}
                    />
                  </section>
                  <Button asChild variant="outline">
                    <a href="/library/memory">
                      <BrainIcon aria-hidden="true" />
                      {copy.memory}
                    </a>
                  </Button>
                </div>
              )}
              <div className="flex justify-end border-t border-aui-border pt-4">
                <Button type="submit" disabled={busy}>
                  {copy.save}
                </Button>
              </div>
            </form>
          )}
        </>
      )}
    </Page>
  );
}
