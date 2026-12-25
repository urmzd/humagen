import type {
  Note,
  NoteInput,
  SessionNoteList,
} from "../../../packages/client/src/generated/types.ts";
import { call } from "./api.ts";

// A session's own memory: what every agent answering in it is sent. Kept
// apart from api.ts, which Home loads, since only a session's Details reads it.

const path = (session: string) => `/api/v1/sessions/${encodeURIComponent(session)}/memory`;

export const sessionMemory = {
  read: (session: string) => call<SessionNoteList>("GET", path(session)),
  approve: (session: string, ids: string[]) =>
    call<{ approved: number }>("POST", `${path(session)}/approve`, { ids }),
  edit: (session: string, id: string, input: NoteInput) =>
    call<Note>("PUT", `${path(session)}/${encodeURIComponent(id)}`, input),
  forget: (session: string, id: string) =>
    call<void>("DELETE", `${path(session)}/${encodeURIComponent(id)}`),
};

/** An agent's own, kept wherever it answers, or with `project` what it keeps for that one alone. */
export const agentMemory = (agent: string, project = "") => {
  const at = (rest = "") =>
    `/api/v1/agents/${encodeURIComponent(agent)}/memory${rest}${project && `?project=${encodeURIComponent(project)}`}`;
  return {
    read: () => call<{ notes: Note[] }>("GET", at()).then((r) => r.notes),
    approve: (id: string) => call<{ approved: number }>("POST", at("/approve"), { ids: [id] }),
    edit: (id: string, input: NoteInput) =>
      call<Note>("PUT", at(`/${encodeURIComponent(id)}`), input),
    forget: (id: string) => call<void>("DELETE", at(`/${encodeURIComponent(id)}`)),
  };
};
