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
