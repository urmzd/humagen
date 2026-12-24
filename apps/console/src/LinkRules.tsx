import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { Drawer, DrawerFooter } from "@humagen/web";
import { type FormEvent, useCallback, useEffect, useState } from "react";
import type {
  SourceLinkRule,
  SourceLinkSuggestion,
  SourceRuleMatch,
  SourceRuleResource,
} from "./api.ts";
import { appApi } from "./appApi.ts";
import { follow, Pill } from "./cards.tsx";
import { href } from "./route.ts";
import { SettingsGroup } from "./SettingsParts.tsx";
import { sourceProblem } from "./SourceLifecycle.tsx";
import {
  boxedRow,
  button,
  Empty,
  field,
  Label,
  MoreMenu,
  Problem,
  primary,
  SkeletonRows,
  textLink,
} from "./ui.tsx";

const words = defaultCopy.sourceOperations;
const modes = { suggest: words.suggest, auto_link: words.auto, off: words.off };
const PROVIDERS = ["drive", "onedrive", "notion", "github", "slack"];

function ruleInput(rule: SourceLinkRule) {
  const { id, copied_from, ...input } = rule;
  return input;
}

/** What the drawer holds: a rule being written, or none when it only tries a resource. */
type Open = { rule: SourceLinkRule | null; resource: string; attributes: string };

/**
 * What links a system's resources to projects by themselves: the rules, and
 * the links they suggest. An app's page shows its own, and a source's page the
 * ones for its provider.
 */
export function LinkRules({
  client,
  source,
  provider,
  canWrite,
}: {
  client?: string;
  source?: string;
  provider: string;
  canWrite: boolean;
}) {
  const [rules, setRules] = useState<SourceLinkRule[] | null>(null);
  const [open, setOpen] = useState<Open | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [suggestions, setSuggestions] = useState<SourceLinkSuggestion[] | null>(null);
  const [suggestionProblem, setSuggestionProblem] = useState<string | null>(null);
  const [tick, setTick] = useState(0);
  const [state, setState] = useState<SourceLinkSuggestion["state"]>("suggested");
  const supported = PROVIDERS.includes(provider);

  // biome-ignore lint/correctness/useExhaustiveDependencies: `tick` reads the list again.
  useEffect(() => {
    if (!supported) return;
    let active = true;
    setSuggestions(null);
    setSuggestionProblem(null);
    appApi
      .sourceLinkSuggestions(client, source, state)
      .then((items) => {
        if (active)
          setSuggestions(
            items.filter(
              (item) =>
                item.resource.provider === provider && (!source || item.knowledge === source),
            ),
          );
      })
      .catch((error) => {
        if (active) setSuggestionProblem(sourceProblem(error));
      });
    return () => {
      active = false;
    };
  }, [client, source, provider, supported, tick, state]);
  const load = useCallback(() => {
    if (!supported) return;
    setProblem(null);
    appApi
      .sourceLinkRules()
      .then(setRules)
      .catch((error) => setProblem(sourceProblem(error)));
  }, [supported]);
  useEffect(load, [load]);

  const remove = async (rule: SourceLinkRule) => {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    try {
      await appApi.deleteSourceLinkRule(rule.id);
      load();
    } catch (error) {
      setProblem(sourceProblem(error));
    } finally {
      setBusy(false);
    }
  };
  const decide = async (item: SourceLinkSuggestion, action: "link" | "ignore") => {
    if (!canWrite || busy) return;
    setBusy(true);
    setSuggestionProblem(null);
    try {
      const changed = await appApi.decideSourceLink(item.id, action, item.version);
      setSuggestions(
        (previous) => previous?.map((row) => (row.id === changed.id ? changed : row)) ?? [changed],
      );
    } catch (error) {
      setSuggestionProblem(sourceProblem(error));
    } finally {
      setBusy(false);
    }
  };
  const newRule = (): Open => ({
    rule: {
      id: "",
      provider: provider as SourceLinkRule["provider"],
      attribute: "name",
      pattern: "",
      project: "",
      channel: "",
      mode: "suggest",
    },
    resource: "",
    attributes: "{}",
  });
  /** A suggestion's resource as the start of a rule. The link itself stays a separate decision. */
  const turnRule = (item: SourceLinkSuggestion) => {
    const pair = Object.entries(item.resource.attributes)
      .sort(([a], [b]) => a.localeCompare(b))
      .find(([, values]) => values.length > 0);
    setOpen({
      rule: {
        id: "",
        provider: item.resource.provider as SourceLinkRule["provider"],
        attribute: pair?.[0] ?? "name",
        pattern: pair?.[1][0] ?? item.resource.id,
        project: item.project,
        channel: item.channel ?? "",
        mode: "suggest",
      },
      resource: item.resource.id,
      attributes: JSON.stringify(item.resource.attributes, null, 2),
    });
  };
  /** Where a rule or a link leads. */
  const place = (project: string, channel?: string) => (
    <a
      href={href({ page: "project", name: project })}
      className={textLink}
      onClick={(e) => follow(e)}
    >
      {project || words.workspace}
      {channel ? ` / #${channel}` : ""}
    </a>
  );

  if (!supported) return <Empty inline title={words.rulesUnsupported} />;
  const mine = rules?.filter((rule) => rule.provider === provider);
  return (
    <>
      <Problem message={problem} />
      {!mine ? (
        !problem && <SkeletonRows count={2} height="3rem" />
      ) : (
        <SettingsGroup
          title={words.ruleTitle}
          hint={words.ruleHint}
          count={mine.length}
          list
          actions={
            <>
              <button
                type="button"
                className={button}
                onClick={() => setOpen({ rule: null, resource: "", attributes: "{}" })}
              >
                {words.preview}
              </button>
              {canWrite && (
                <button type="button" className={button} onClick={() => setOpen(newRule())}>
                  {words.newRule}
                </button>
              )}
            </>
          }
        >
          {mine.length === 0 && (
            <li className={boxedRow}>
              <Empty inline title={words.noRules} />
            </li>
          )}
          {mine.map((rule) => (
            <li key={rule.id} className={boxedRow} aria-label={rule.pattern}>
              <span className="flex min-w-0 flex-1 flex-col">
                <span className="break-words text-aui-sm">
                  {rule.attribute}: {rule.pattern}
                </span>
                <span className="text-aui-xs">{place(rule.project, rule.channel)}</span>
              </span>
              <span className="flex shrink-0 items-center gap-2">
                <Pill tone={rule.mode === "auto_link" ? "ok" : "neutral"}>{modes[rule.mode]}</Pill>
                {canWrite && (
                  <MoreMenu
                    describedBy={rule.pattern}
                    items={[
                      {
                        label: words.edit,
                        onSelect: () =>
                          setOpen({ rule: { ...rule }, resource: "", attributes: "{}" }),
                      },
                      {
                        label: words.remove,
                        onSelect: () => void remove(rule),
                        disabled: busy,
                        destructive: true,
                      },
                    ]}
                  />
                )}
              </span>
            </li>
          ))}
        </SettingsGroup>
      )}

      <SettingsGroup
        title={words.suggestions}
        list
        actions={
          <>
            <NativeSelect
              aria-label={words.linkHistory}
              value={state}
              onChange={(event) => setState(event.target.value as SourceLinkSuggestion["state"])}
            >
              {Object.entries(words.linkStates).map(([value, label]) => (
                <NativeSelectOption key={value} value={value}>
                  {label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
            <button
              type="button"
              className={button}
              disabled={busy}
              onClick={() => setTick((value) => value + 1)}
            >
              {words.refreshSuggestions}
            </button>
          </>
        }
      >
        {suggestionProblem && (
          <li className={boxedRow}>
            <Problem message={suggestionProblem} />
          </li>
        )}
        {!suggestions && !suggestionProblem && (
          <li className={boxedRow}>
            <SkeletonRows count={1} height="1.5rem" />
          </li>
        )}
        {suggestions?.length === 0 && (
          <li className={boxedRow}>
            <Empty inline title={words.noSuggestions} />
          </li>
        )}
        {suggestions?.map((item) => (
          <li key={item.id} className={boxedRow}>
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="break-words text-aui-sm font-medium">{item.resource.id}</span>
              <span className="text-aui-xs">{place(item.project, item.channel)}</span>
              <span className="text-aui-xs text-aui-muted">
                {words.matchedRules}: {item.rules.join(", ")}
              </span>
            </span>
            {item.state === "suggested" ? (
              canWrite && (
                <span className="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    className={button}
                    disabled={busy}
                    onClick={() => void decide(item, "ignore")}
                  >
                    {words.ignore}
                  </button>
                  <button
                    type="button"
                    className={button}
                    disabled={busy}
                    onClick={() => void decide(item, "link")}
                  >
                    {words.link}
                  </button>
                  <MoreMenu
                    describedBy={item.resource.id}
                    items={[{ label: words.turnRule, onSelect: () => turnRule(item) }]}
                  />
                </span>
              )
            ) : (
              <output className="text-aui-sm">
                {item.state === "linked"
                  ? item.automatic && "active" in item && item.active === false
                    ? words.inactive
                    : words.linked
                  : words.ignored}
              </output>
            )}
          </li>
        ))}
      </SettingsGroup>

      <Drawer
        open={open !== null}
        title={open?.rule ? (open.rule.id ? words.edit : words.newRule) : words.preview}
        onClose={() => setOpen(null)}
      >
        {open && (
          <RuleForm
            key={open.rule?.id ?? "preview"}
            start={open}
            provider={provider}
            onClose={() => setOpen(null)}
            onSaved={() => {
              setOpen(null);
              load();
            }}
          />
        )}
      </Drawer>
    </>
  );
}

/**
 * One rule, and a resource to try it on. A rule that is on is saved only
 * after it was tried as it now reads, so nobody turns on a rule unseen.
 */
function RuleForm({
  start,
  provider,
  onClose,
  onSaved,
}: {
  start: Open;
  provider: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [rule, setRule] = useState(start.rule);
  const [resource, setResource] = useState(start.resource);
  const [attributes, setAttributes] = useState(start.attributes);
  const [matches, setMatches] = useState<SourceRuleMatch[] | null>(null);
  const [previewed, setPreviewed] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const signature = rule ? JSON.stringify(ruleInput(rule)) : null;
  const unseen = rule !== null && rule.mode !== "off" && previewed !== signature;

  const preview = async () => {
    setMatches(null);
    let value: Record<string, string[]>;
    try {
      const parsed = JSON.parse(attributes);
      if (
        !parsed ||
        Array.isArray(parsed) ||
        typeof parsed !== "object" ||
        Object.values(parsed).some((v) => !Array.isArray(v) || v.some((i) => typeof i !== "string"))
      )
        throw new Error(words.invalidJSON);
      value = parsed;
    } catch {
      setProblem(words.invalidJSON);
      return;
    }
    setBusy(true);
    setProblem(null);
    try {
      const result = await appApi.previewSourceLinkRules({
        provider: provider as SourceRuleResource["provider"],
        id: resource,
        attributes: value,
        ...(rule ? { candidate: ruleInput(rule) } : {}),
      });
      setMatches(result.matches);
      setPreviewed(signature);
    } catch (error) {
      setProblem(sourceProblem(error));
    } finally {
      setBusy(false);
    }
  };
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (busy) return;
    if (!rule) return preview();
    if (unseen) return;
    setBusy(true);
    setProblem(null);
    try {
      await appApi.saveSourceLinkRule(rule, !rule.id);
      onSaved();
    } catch (error) {
      setProblem(sourceProblem(error));
      setBusy(false);
    }
  };
  return (
    <form className="flex min-w-0 flex-1 flex-col gap-4" onSubmit={(e) => void submit(e)}>
      <Problem message={problem} />
      {rule && (
        <>
          <Label text={words.attribute}>
            <input
              className={field}
              required
              maxLength={64}
              value={rule.attribute}
              onChange={(e) => setRule({ ...rule, attribute: e.target.value })}
            />
          </Label>
          <Label text={words.pattern}>
            <input
              className={field}
              required
              maxLength={256}
              value={rule.pattern}
              onChange={(e) => setRule({ ...rule, pattern: e.target.value })}
            />
          </Label>
          <Label text={words.destination}>
            <input
              className={field}
              required
              value={rule.project || "~"}
              onChange={(e) =>
                setRule({ ...rule, project: e.target.value === "~" ? "" : e.target.value })
              }
            />
          </Label>
          <Label text={words.channel}>
            <input
              className={field}
              maxLength={40}
              value={rule.channel ?? ""}
              onChange={(e) => setRule({ ...rule, channel: e.target.value })}
            />
          </Label>
          <Label text={words.ruleMode}>
            <NativeSelect
              aria-label={words.ruleMode}
              value={rule.mode}
              onChange={(e) => setRule({ ...rule, mode: e.target.value as SourceLinkRule["mode"] })}
            >
              {Object.entries(modes).map(([value, label]) => (
                <NativeSelectOption key={value} value={value}>
                  {label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Label>
        </>
      )}
      <Label text={words.resourceID}>
        <input
          className={field}
          required={!rule}
          maxLength={256}
          value={resource}
          onChange={(e) => setResource(e.target.value)}
        />
      </Label>
      <Label text={words.metadata} hint={rule ? words.previewBeforeSave : words.previewHint}>
        <textarea
          className={field}
          required
          rows={4}
          maxLength={16000}
          value={attributes}
          onChange={(e) => setAttributes(e.target.value)}
        />
      </Label>
      {matches?.length === 0 && <Empty inline title={words.noMatches} />}
      {matches && matches.length > 0 && (
        <ul>
          {matches.map((match) => (
            <li
              key={`${match.project}:${match.channel ?? ""}`}
              className="break-words py-2 text-aui-sm"
            >
              {match.project || words.workspace}
              {match.channel ? ` / #${match.channel}` : ""}: {modes[match.mode]}
              <span className="block text-aui-xs text-aui-muted">
                {match.rules
                  ?.map((id) => (id === "preview-candidate" ? words.previewCandidate : id))
                  .join(", ") ?? ""}
              </span>
            </li>
          ))}
        </ul>
      )}
      <DrawerFooter>
        <button type="button" className={button} onClick={onClose}>
          {words.cancel}
        </button>
        {rule ? (
          <>
            <button
              type="button"
              className={button}
              disabled={busy || !resource.trim()}
              onClick={() => void preview()}
            >
              {words.preview}
            </button>
            <button type="submit" className={primary} disabled={busy || unseen}>
              {words.save}
            </button>
          </>
        ) : (
          <button type="submit" className={primary} disabled={busy}>
            {words.preview}
          </button>
        )}
      </DrawerFooter>
    </form>
  );
}
