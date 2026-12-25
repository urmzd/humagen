import { defaultCopy } from "@humagen/components";
import { type FormEvent, useEffect, useState } from "react";
import { ApiError, type Branding } from "./api.ts";
import { dropInvite } from "./inviteLink.ts";
import { joinByInvite, type OwnInvite, ownInvite, sendInviteCode } from "./invitesApi.ts";
import { TitleCard } from "./TitleCard.tsx";
import { button, field, Problem, primary } from "./ui.tsx";

const words = defaultCopy.join;

type Step =
  | { at: "reading" | "over" | "held" | "waiting" | "lost" | "failed" }
  | { at: "offer" | "code"; invite: OwnInvite };

/** Where a refusal leaves the person, or null when they may try again where they are. */
function refusedTo(e: unknown): Step | null {
  switch (e instanceof ApiError ? e.code : undefined) {
    case "invite_over":
      return { at: "over" };
    case "invite_role_held":
      return { at: "held" };
    case "invite_refused":
    case "invite_code_unsent":
    case "invite_address_unproven":
      return { at: "waiting" };
    default:
      return null;
  }
}

/**
 * The page an invite's link opens, once the person has signed in: the
 * workspace, the role and Join. Nothing happens before Join is pressed. A
 * sign-in that does not carry the invited address, verified, is asked for a
 * code sent there; where that is not possible, they wait for an admin as
 * anyone with no role does.
 */
export function Join({
  branding,
  token,
  onSignOut,
  onJoined = () => window.location.assign("/"),
}: {
  branding: Branding;
  /** Null when this tab holds no invite, as after an identity proxy's own sign-in page. */
  token: string | null;
  onSignOut: () => void;
  onJoined?: () => void;
}) {
  const [step, setStep] = useState<Step>({ at: token ? "reading" : "lost" });
  const [busy, setBusy] = useState(false);
  const [code, setCode] = useState("");
  const [problem, setProblem] = useState<string | null>(null);
  const [reads, setReads] = useState(0);

  // biome-ignore lint/correctness/useExhaustiveDependencies: Try Again reads it again
  useEffect(() => {
    if (!token) return;
    let live = true;
    ownInvite(token).then(
      (invite) => live && setStep({ at: "offer", invite }),
      (e) => live && setStep(refusedTo(e) ?? { at: "failed" }),
    );
    return () => {
      live = false;
    };
  }, [token, reads]);

  // An invite that is over, or does nothing for them, is not asked about again.
  useEffect(() => {
    if (step.at === "over" || step.at === "held") dropInvite();
  }, [step.at]);

  const attempt = (work: Promise<void>, done: () => void) => {
    setBusy(true);
    setProblem(null);
    work
      .then(done)
      .catch((e) => {
        const next = refusedTo(e);
        if (next) setStep(next);
        else setProblem(e instanceof ApiError ? e.message : words.joinFailed);
      })
      .finally(() => setBusy(false));
  };
  const joined = () => {
    dropInvite();
    onJoined();
  };
  const press = () => {
    if (!token || busy || step.at !== "offer") return;
    const { invite } = step;
    if (invite.proof === "none") setStep({ at: "waiting" });
    else if (invite.proof === "code")
      attempt(sendInviteCode(token), () => setStep({ at: "code", invite }));
    else attempt(joinByInvite(token), joined);
  };
  const enter = (event: FormEvent) => {
    event.preventDefault();
    if (token && !busy) attempt(joinByInvite(token, code), joined);
  };

  const line = {
    reading: undefined,
    offer:
      "invite" in step
        ? words.offer(branding.name, defaultCopy.directory.role([step.invite.role]))
        : undefined,
    code: "invite" in step ? words.sent(step.invite.address) : undefined,
    over: words.over,
    held: words.held,
    waiting: words.waiting,
    lost: words.lost,
    failed: words.failed,
  }[step.at];
  const signOut = (
    <button type="button" className={button} onClick={onSignOut}>
      {defaultCopy.splash.signOut}
    </button>
  );
  const open = (
    <a className={primary} href="/">
      {words.open}
    </a>
  );
  return (
    <TitleCard branding={branding} line={line}>
      {/* Under the row's top, as the sign-in card's ways are, so the mark stands where it does. */}
      <div className="flex w-72 max-w-full flex-col items-center gap-3 self-start pb-6">
        {step.at === "reading" && (
          <span role="status" className="sr-only">
            {defaultCopy.app.loading}
          </span>
        )}
        {step.at === "code" && (
          <form className="flex w-full flex-col gap-3" onSubmit={enter}>
            <input
              aria-label={words.code}
              className={`${field} text-center tabular-nums tracking-widest`}
              value={code}
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={16}
              required
              // biome-ignore lint/a11y/noAutofocus: the code is the one thing this step asks for
              autoFocus
              onChange={(e) => setCode(e.target.value)}
            />
            <button type="submit" className={`${primary} w-full`} disabled={busy || !code.trim()}>
              {words.action}
            </button>
          </form>
        )}
        <Problem message={problem} />
        <div className="flex flex-wrap items-center justify-center gap-3">
          {step.at === "offer" && (
            <button type="button" className={primary} disabled={busy} onClick={press}>
              {words.action}
            </button>
          )}
          {step.at === "code" && (
            <button
              type="button"
              className={button}
              disabled={busy}
              onClick={() => token && attempt(sendInviteCode(token), () => setCode(""))}
            >
              {words.again}
            </button>
          )}
          {step.at === "failed" && (
            <button
              type="button"
              className={primary}
              onClick={() => {
                setStep({ at: "reading" });
                setReads((n) => n + 1);
              }}
            >
              {defaultCopy.splash.tryAgain}
            </button>
          )}
          {step.at === "held" || step.at === "lost" ? open : signOut}
        </div>
      </div>
    </TitleCard>
  );
}
