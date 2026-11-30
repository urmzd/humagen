import {
  type BatchAnswerRequest,
  batchOfAction,
  batchPath,
  batchReport,
  interruptOf,
  settledFromOutcome,
  type WireBatchAnswer,
  type WireQuestion,
} from "@humagen/adapter/question";
import { batchName, defaultCopy } from "@humagen/components";
import type { Interrupt, UiAction } from "@humagen/core";
import { noteAnswered } from "./answered.ts";
import { ApiError, call } from "./api.ts";

type Send = (req: BatchAnswerRequest) => Promise<{ answers: WireBatchAnswer[] }>;
const post: Send = (req) => call("POST", batchPath(req), req.body);

/** The calls a batch's answers record, as their cards draw them. */
function recorded(got: readonly WireBatchAnswer[]): Interrupt[] {
  const out: Interrupt[] = [];
  for (const a of got) {
    if (a.status !== "answered" && a.status !== "settled") continue;
    const parts = (
      a.message as { parts?: { question?: WireQuestion; outcome?: Record<string, unknown> }[] }
    )?.parts;
    const part = parts?.find((p) => p.question?.id === a.question);
    const settled = part?.outcome && settledFromOutcome(part.outcome);
    if (!part?.question || !settled) continue;
    const shown = interruptOf(part.question, settled);
    if (shown) out.push(shown);
  }
  return out;
}

/**
 * Send a batch card's action: exactly the calls it carries, as one request.
 * The cards then show what was recorded for each, and the result is what to
 * tell the person: null when every call went as they asked, else which did
 * not and why. `questions` names the run's calls as their cards do.
 */
export async function answerBatch(
  action: UiAction,
  questions: (run: string) => readonly WireQuestion[] | undefined,
  send: Send = post,
): Promise<string | null> {
  const req = batchOfAction(action);
  if (!req) return null;
  if (req.body.questions.length === 0) return defaultCopy.batchAnswers.noneChosen;
  try {
    const { answers } = await send(req);
    noteAnswered(req.run, recorded(answers));
    const named = (id: string) => {
      const q = questions(req.run)?.find((x) => x.id === id);
      const shown = q ? interruptOf(q) : null;
      return shown?.type === "approval" ? batchName(shown) : undefined;
    };
    return batchReport(req, answers, named);
  } catch (e) {
    return e instanceof ApiError && e.status === 403
      ? defaultCopy.noPermission
      : e instanceof ApiError
        ? e.message
        : defaultCopy.failure.internal();
  }
}
