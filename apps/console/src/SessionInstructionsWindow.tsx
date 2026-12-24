import { defaultCopy } from "@humagen/components";
import { Button } from "@humagen/renderweb/ui/button";
import { Textarea } from "@humagen/renderweb/ui/textarea";
import { useEffect, useState } from "react";
import { ApiError } from "./api.ts";
import { SplitWindow, WindowPane, WindowRow } from "./SplitWindow.tsx";
import {
  type InstructionLevel,
  readInstructions,
  type SessionInstructions,
} from "./sessionInstructions.ts";
import { Empty, Problem, SkeletonRows, textAction } from "./ui.tsx";

const shared = defaultCopy.sessionWindows;
const words = shared.instructions;

/** The first line that says something, for the list. */
const firstLine = (text: string) => text.split("\n").find((line) => line.trim());

/**
 * A session's Instructions: what its agents are told, by the level it is kept
 * at, on the left, and the one picked on the right, written in place by
 * whoever may change it. An unsaved change stays with its level while another
 * is read, and closing the window asks before it is lost.
 */
export function SessionInstructionsWindow({
  open,
  project,
  agent,
  onClose,
}: {
  open: boolean;
  project: string;
  agent?: string;
  onClose: () => void;
}) {
  const [read, setRead] = useState<SessionInstructions>();
  const [tick, setTick] = useState(0);
  const [picked, setPicked] = useState<string>();
  const [drafts, setDrafts] = useState<Readonly<Record<string, string>>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [said, setSaid] = useState("");
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick reads it again.
  useEffect(() => {
    let on = true;
    void readInstructions({ project, agent }).then((next) => on && setRead(next));
    return () => {
      on = false;
    };
  }, [project, agent, tick]);

  const levels = read?.levels ?? [];
  const chosen = levels.find((l) => l.id === picked);
  const level = chosen ?? levels[0];
  const textOf = (l: InstructionLevel) => drafts[l.id] ?? l.text;
  const changed = (l: InstructionLevel) => textOf(l).trim() !== l.text.trim();
  const drop = (id: string) =>
    setDrafts((now) => Object.fromEntries(Object.entries(now).filter(([key]) => key !== id)));
  const pick = (id: string | undefined) => {
    setPicked(id);
    setProblem(null);
    setSaid("");
  };
  const save = async (l: InstructionLevel) => {
    if (!l.save) return;
    setBusy(true);
    setProblem(null);
    setSaid("");
    try {
      const saved = await l.save(textOf(l));
      setRead(
        (now) => now && { ...now, levels: now.levels.map((x) => (x.id === l.id ? saved : x)) },
      );
      drop(l.id);
      setSaid(words.saved);
    } catch (e) {
      setProblem(e instanceof ApiError && e.status < 500 ? e.message : words.saveFailed);
    } finally {
      setBusy(false);
    }
  };
  return (
    <SplitWindow
      open={open}
      title={words.title}
      label={words.list}
      opened={!!chosen}
      onBack={() => pick(undefined)}
      onClose={() => {
        if (!levels.some(changed) || window.confirm(shared.leaveDraft)) onClose();
      }}
      said={said}
      list={
        <div className="flex flex-col gap-1" data-testid="session-instructions">
          {read?.partial && (
            <Problem
              message={shared.failed}
              action={
                <button type="button" className={textAction} onClick={() => setTick((t) => t + 1)}>
                  {defaultCopy.retry}
                </button>
              }
            />
          )}
          {!read && <SkeletonRows count={4} className="px-2.5" />}
          <ul className="flex flex-col gap-0.5">
            {levels.map((l) => (
              <WindowRow
                key={l.id}
                testId="instruction-level"
                picked={l === level}
                detail={firstLine(textOf(l)) ?? words.none}
                onPick={() => pick(l.id)}
              >
                {l.title}
              </WindowRow>
            ))}
          </ul>
        </div>
      }
    >
      {level && (
        <WindowPane
          actions={
            level.save ? (
              <>
                {said && !changed(level) && (
                  <span aria-hidden className="mr-auto text-aui-muted text-aui-xs">
                    {said}
                  </span>
                )}
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={busy || !changed(level)}
                  onClick={() => {
                    drop(level.id);
                    setProblem(null);
                  }}
                >
                  {shared.cancel}
                </Button>
                <Button
                  size="sm"
                  disabled={busy || !changed(level)}
                  onClick={() => void save(level)}
                >
                  {shared.save}
                </Button>
              </>
            ) : (
              level.href && (
                <Button size="sm" variant="outline" asChild>
                  <a href={level.href}>{words.openAgent}</a>
                </Button>
              )
            )
          }
        >
          {level.save ? (
            <Textarea
              key={level.id}
              aria-label={level.title}
              className="min-h-48 flex-1 resize-none"
              maxLength={level.most}
              placeholder={words.placeholder}
              value={textOf(level)}
              disabled={busy}
              onChange={(e) => {
                const text = e.target.value;
                setDrafts((now) => ({ ...now, [level.id]: text }));
                setSaid("");
              }}
            />
          ) : level.text.trim() ? (
            <p className="whitespace-pre-wrap text-aui-fg text-aui-sm [overflow-wrap:anywhere]">
              {level.text}
            </p>
          ) : (
            <Empty inline title={words.none} />
          )}
          <Problem message={problem} />
          <div className="flex justify-between gap-3 text-aui-muted text-aui-xs">
            <span data-testid="instruction-reach">{level.reach}</span>
            {level.save && (
              <span className="shrink-0 tabular-nums">
                {words.count(textOf(level).length, level.most)}
              </span>
            )}
          </div>
        </WindowPane>
      )}
    </SplitWindow>
  );
}
