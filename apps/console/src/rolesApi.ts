import { call } from "./api.ts";

/** What a page of People also says to an admin of a server that keeps given roles. */
export type RolesOffered = {
  /** The roles the reader may give, in the policy's order. */
  roles_to_give?: string[];
};

/**
 * Gives a person a role in place of the one an admin gave them, or with none
 * takes that one away. It holds from their next request (people:write).
 */
export const setRole = (person: string, role?: string) =>
  role
    ? call<void>("PUT", `/api/v1/role-grants/${encodeURIComponent(person)}`, { role })
    : call<void>("DELETE", `/api/v1/role-grants/${encodeURIComponent(person)}`);
