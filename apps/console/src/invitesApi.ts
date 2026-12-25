import type {
  Invite,
  OwnInvite,
  SentInvite,
} from "../../../packages/client/src/generated/types.ts";
import { call } from "./api.ts";

export type { Invite, OwnInvite, SentInvite };

const at = "/api/v1/invites";
const mine = "/api/v1/me/invite";

/** The open invites, and whether the server emails them (people:write, as an admin). */
export const openInvites = () => call<{ invites: Invite[]; emails: boolean }>("GET", at);
export const invite = (address: string, role: string) =>
  call<SentInvite>("POST", at, { address, role });
/** Whether the server's own sign-in settings keep an address out. */
export const checkAddress = (address: string) =>
  call<{ blocked: boolean; domain?: string }>("POST", `${at}/check`, { address });
/** Under a new link; the one before stops working. */
export const resendInvite = (id: string) =>
  call<SentInvite>("POST", `${at}/${encodeURIComponent(id)}/resend`);
export const cancelInvite = (id: string) => call<void>("DELETE", `${at}/${encodeURIComponent(id)}`);

/** The invite of a link's token, for whoever is signed in. The token is posted, so no address holds it. */
export const ownInvite = (token: string) => call<OwnInvite>("POST", mine, { token });
export const sendInviteCode = (token: string) => call<void>("POST", `${mine}/code`, { token });
export const joinByInvite = (token: string, code?: string) =>
  call<void>("POST", `${mine}/join`, code ? { token, code } : { token });
