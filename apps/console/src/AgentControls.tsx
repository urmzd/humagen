import { defaultCopy } from "@humagen/components";
import { Button } from "@humagen/renderweb/ui/button";
import { Modal } from "@humagen/web";
import { useCallback, useEffect, useRef, useState } from "react";
import { type AgentControl, api } from "./api.ts";
import { OperationPersonField } from "./OperationPersonField.tsx";
import { href } from "./route.ts";
import { AgentMark, field, Label, Page, Problem, primary } from "./ui.tsx";

const words = defaultCopy.operations;

export function AgentControls({
  agent = "",
  canWrite,
  onChanged,
}: {
  agent?: string;
  canWrite: boolean;
  onChanged?: () => void;
}) {
  const [control, setControl] = useState<AgentControl | null>(null);
  const [manager, setManager] = useState("");
  const [stopRules, setStopRules] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirmPause, setConfirmPause] = useState(false);
  const [reminder, setReminder] = useState(240);
  const [blockedReminder, setBlockedReminder] = useState(120);
  const [reminderChanged, setReminderChanged] = useState(false);
  const [baselineVersion, setBaselineVersion] = useState(0);
  const [dirty, setDirty] = useState(false);
  const dirtyRef = useRef(false);
  const refreshEpoch = useRef(0);
  const changed = () => {
    dirtyRef.current = true;
    setDirty(true);
  };
  const adopt = useCallback((c: AgentControl) => {
    setManager(c.manager ?? "");
    setStopRules(c.stop_rules ?? "");
    setReminder((c.reminder_after_seconds ?? c.effective_reminder_after_seconds ?? 14400) / 60);
    setBlockedReminder(
      (c.blocked_reminder_after_seconds ?? c.effective_blocked_reminder_after_seconds ?? 7200) / 60,
    );
    setBaselineVersion(c.version);
    setReminderChanged(false);
    dirtyRef.current = false;
    setDirty(false);
  }, []);
  const selected = useRef(agent);
  selected.current = agent;
  useEffect(() => {
    let live = true;
    setControl(null);
    setBusy(false);
    setConfirmPause(false);
    setReminderChanged(false);
    setProblem(null);
    dirtyRef.current = false;
    setDirty(false);
    const refresh = async () => {
      const epoch = refreshEpoch.current;
      try {
        const c = await api.agentControl(agent);
        if (!live || epoch !== refreshEpoch.current) return;
        setControl(c);
        if (!dirtyRef.current) adopt(c);
        setProblem(null);
      } catch {
        if (live) setProblem(words.loadFailed);
      }
    };
    void refresh();
    const timer = window.setInterval(() => void refresh(), 5000);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [agent, adopt]);
  const save = async (paused: boolean, mode: "settings" | "pause") => {
    if (!control || busy || !canWrite || (dirty && control.version !== baselineVersion)) return;
    if (
      mode === "settings" &&
      (!Number.isInteger(reminder) ||
        !Number.isInteger(blockedReminder) ||
        reminder < 0 ||
        reminder > 10080 ||
        blockedReminder < 0 ||
        blockedReminder > 10080)
    ) {
      setProblem(words.reminderInvalid);
      return;
    }
    refreshEpoch.current += 1;
    setBusy(true);
    setProblem(null);
    try {
      const c = await api.saveAgentControl(agent, {
        paused,
        manager: mode === "settings" ? manager : (control.manager ?? ""),
        stop_rules: mode === "settings" ? stopRules : (control.stop_rules ?? ""),
        version: baselineVersion,
        ...(mode === "settings" && reminderChanged
          ? {
              reminder_after_seconds: Math.round(reminder * 60),
              blocked_reminder_after_seconds: Math.round(blockedReminder * 60),
            }
          : {}),
      });
      if (selected.current !== agent) return;
      setControl(c);
      if (mode === "pause" && dirtyRef.current) setBaselineVersion(c.version);
      else adopt(c);
      setConfirmPause(false);
      onChanged?.();
    } catch (e) {
      if (selected.current === agent) setProblem(e instanceof Error ? e.message : words.failed);
    } finally {
      if (selected.current === agent) {
        refreshEpoch.current += 1;
        setBusy(false);
      }
    }
  };
  const stale = !!control && dirty && control.version !== baselineVersion;
  return (
    <Page
      // The workspace-wide page by the one name settings and the browser tab give it.
      title={agent ? words.controls : defaultCopy.navigation.controls}
      icon={agent ? <AgentMark name={agent} /> : undefined}
      lede={words.controlsHint}
    >
      {!confirmPause && <Problem message={problem} />}
      {stale && control && (
        <button type="button" className={primary} onClick={() => adopt(control)}>
          {words.reviewLatest}
        </button>
      )}
      {!control ? (
        <output>{words.loading}</output>
      ) : (
        <div className="flex max-w-xl flex-col gap-5">
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-aui-lg border border-aui-border px-4 py-3">
            <output className="text-aui-sm text-aui-fg">
              {(control.effective_paused ?? control.paused) ? words.paused : words.active}
            </output>
            {agent && control.needs_skill_review && (
              <div className="grid gap-2">
                <p className="text-aui-sm">{defaultCopy.agentSkillDefaults.needsReview}</p>
                <a
                  className="inline-flex min-h-11 items-center text-aui-accent"
                  href={href({ page: "agent", name: agent, tab: "skills" })}
                >
                  {defaultCopy.agentSkillDefaults.review}
                </a>
              </div>
            )}
            {control.pause_reason && (
              <p className="text-aui-sm text-aui-muted">
                {words.pauseReasons[control.pause_reason]}
              </p>
            )}
            <Button
              variant={!agent && !control.paused ? "destructive" : "outline"}
              disabled={!canWrite || busy || stale}
              onClick={() => {
                if (!agent && !control.paused) setConfirmPause(true);
                else void save(!control.paused, "pause");
              }}
            >
              {agent
                ? control.paused
                  ? words.resume
                  : words.pause
                : control.paused
                  ? words.resumeAll
                  : words.pauseAll}
            </Button>
          </div>
          <div className="flex flex-col gap-4">
            <Label text={words.unansweredReminder}>
              <input
                type="number"
                min={0}
                max={10080}
                step={1}
                className={field}
                value={reminder}
                disabled={!canWrite || busy}
                onChange={(event) => {
                  setReminder(Number(event.target.value));
                  setReminderChanged(true);
                  changed();
                }}
              />
            </Label>
            <Label text={words.blockedReminder}>
              <input
                type="number"
                min={0}
                max={10080}
                step={1}
                className={field}
                value={blockedReminder}
                disabled={!canWrite || busy}
                onChange={(event) => {
                  setBlockedReminder(Number(event.target.value));
                  setReminderChanged(true);
                  changed();
                }}
              />
            </Label>
            <p className="text-aui-xs text-aui-muted">{words.reminderHint}</p>
            {!agent && (
              <button
                type="button"
                className={`${primary} self-start`}
                disabled={!canWrite || busy || stale}
                onClick={() => void save(control.paused, "settings")}
              >
                {busy ? words.saving : words.save}
              </button>
            )}
            {agent && (
              <>
                <OperationPersonField
                  label={words.manager}
                  value={manager}
                  displayName={control.manager_name}
                  disabled={!canWrite || busy}
                  onChange={(value) => {
                    setManager(value);
                    changed();
                  }}
                />
                <Label text={words.stopRules}>
                  <textarea
                    className={field}
                    value={stopRules}
                    maxLength={4000}
                    disabled={!canWrite || busy}
                    onChange={(e) => {
                      setStopRules(e.target.value);
                      changed();
                    }}
                  />
                </Label>
                <p className="text-aui-xs text-aui-muted">{words.stopRulesHint}</p>
                <button
                  type="button"
                  className={`${primary} self-start`}
                  disabled={!canWrite || busy || stale}
                  onClick={() => void save(control.paused, "settings")}
                >
                  {busy ? words.saving : words.save}
                </button>
              </>
            )}
          </div>
        </div>
      )}
      {confirmPause && (
        <Modal
          compact
          title={words.pauseAll}
          onClose={() => {
            if (busy) return;
            setConfirmPause(false);
            setProblem(null);
          }}
        >
          <div className="flex min-w-0 flex-col gap-4 p-5">
            <p className="text-aui-lg font-medium">{words.pauseAll}</p>
            <p className="text-aui-sm text-aui-muted">{words.controlsHint}</p>
            <Problem message={stale ? words.reviewLatest : problem} />
            <div className="flex flex-wrap justify-end gap-2">
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setConfirmPause(false);
                  setProblem(null);
                }}
              >
                {defaultCopy.confirm.keep}
              </Button>
              <Button
                variant="destructive"
                disabled={busy || stale || !canWrite}
                onClick={() => void save(true, "pause")}
              >
                {words.pauseAll}
              </Button>
            </div>
          </div>
        </Modal>
      )}
    </Page>
  );
}
