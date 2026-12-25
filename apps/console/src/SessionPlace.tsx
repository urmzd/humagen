import { defaultCopy } from "@humagen/components";
import { useEffect, useState } from "react";
import { api } from "./api.ts";
import { OriginMark } from "./MessageRefs.tsx";
import { type AudienceKind, type Place, placeOf, type Reference } from "./trace.ts";

const words = defaultCopy.trace;

type ThreadPlace = Parameters<typeof placeOf>[0] & { id?: string };

/**
 * The Slack team a client answers in, so a thread opens in Slack's web
 * client. Read once per page; a reader who may not list clients gets the
 * channel link instead.
 */
const teams = new Map<string, Promise<string>>();
function teamOf(client: string): Promise<string> {
  let p = teams.get(client);
  if (!p) {
    p = api
      .clients()
      .then(
        (r) => r.clients.find((c) => c.name === client || c.id === client)?.identity?.team ?? "",
      )
      .catch(() => "");
    teams.set(client, p);
  }
  return p;
}

/**
 * The audience a session's place reported, from the messages API. Read once
 * per session per page: it is fixed when the session starts.
 */
const audiences = new Map<string, Promise<AudienceKind | undefined>>();
function audienceOf(session: string): Promise<AudienceKind | undefined> {
  let p = audiences.get(session);
  if (!p) {
    p = api
      .messageNode(session)
      .then((n) => n.audience?.kind)
      .catch(() => undefined);
    audiences.set(session, p);
  }
  return p;
}

/**
 * A session's place and audience: worked out from its thread and, for Slack,
 * its client's team, with the audience the place reported when it did.
 */
export function usePlace(thread: ThreadPlace | undefined): Place | undefined {
  const client = thread?.surface?.client ?? "";
  const [team, setTeam] = useState("");
  const [reported, setReported] = useState<AudienceKind>();
  useEffect(() => {
    if (!client) return;
    let live = true;
    teamOf(client).then((t) => live && setTeam(t));
    return () => {
      live = false;
    };
  }, [client]);
  // Only a place outside the console reports an audience.
  const elsewhere = !!thread && placeOf(thread).kind !== "console";
  const session = elsewhere ? (thread?.id ?? "") : "";
  useEffect(() => {
    setReported(undefined);
    if (!session) return;
    let live = true;
    audienceOf(session).then((a) => live && setReported(a));
    return () => {
      live = false;
    };
  }, [session]);
  return thread ? withScheduleLink(placeOf(thread, team, reported)) : undefined;
}

/** A schedule opens on its own page here; Slack and GitHub open where they live. */
function withScheduleLink(place: Place): Place {
  if (place.kind !== "schedule" || !place.origin) return place;
  const name = place.origin.slice("schedule://".length).split("/")[0] ?? "";
  return { ...place, url: `/schedules/${encodeURIComponent(name)}` };
}

/** A place as a reference, for the origin chip under the root message. */
export function referenceOfPlace(place: Place | undefined): Reference | undefined {
  if (!place || place.kind === "console") return undefined;
  return { kind: place.kind, label: place.label, url: place.url };
}

function openWords(place: Place): string {
  return place.kind === "slack"
    ? words.place.openIn("Slack")
    : place.kind === "github"
      ? words.place.openIn("GitHub")
      : place.kind === "schedule"
        ? words.place.openSchedule
        : words.place.openIn(place.label);
}

/**
 * Where the session started, as one quiet mark after its title: the mark of
 * Slack, GitHub or a schedule, which opens it there. What the place is called,
 * who sent the first message and who can read it there are its tooltip and its
 * name. A session started on the web needs no mark.
 */
export function SessionPlace({ place, sender }: { place: Place | undefined; sender?: string }) {
  if (!place || place.kind === "console") return null;
  const audience = `${words.audience.label}: ${defaultCopy.trace.audience[place.audience]}`;
  const from = [place.label, sender && words.place.from(sender)].filter(Boolean).join(" ");
  const box = "inline-flex size-6 shrink-0 items-center justify-center rounded-aui";
  if (!place.url)
    return (
      <span
        role="img"
        data-testid="session-place"
        aria-label={`${words.place.label} ${from}, ${audience}`}
        title={`${from}\n${audience}`}
        className={box}
      >
        <OriginMark kind={place.kind} size={14} />
      </span>
    );
  const open = openWords(place);
  return (
    <a
      href={place.url}
      data-testid="session-place"
      aria-label={`${open}: ${from}, ${audience}`}
      title={`${open}\n${from}\n${audience}`}
      {...(place.kind === "schedule" ? {} : { target: "_blank", rel: "noreferrer" })}
      className={`${box} hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11`}
    >
      <OriginMark kind={place.kind} size={14} />
    </a>
  );
}
