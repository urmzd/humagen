import { call, type ModelProviderInput } from "./api.ts";

/** Where the server's identity token comes from: Google Cloud's metadata server, or its token file. */
export type IdentitySource = "gcp" | "file";

/** Signs in with the server's identity token in place of a key. */
export interface WorkloadIdentity {
  source: IdentitySource;
  audience?: string;
  federation_rule?: string;
  organization?: string;
  service_account?: string;
  workspace?: string;
  identity_provider?: string;
}

/** What a provider has beside its address and key, as it is written and as it is read. */
export interface ProviderTarget {
  bedrock?: { region: string };
  workload_identity?: WorkloadIdentity;
  /** The model the platform's own agents run on here. */
  model?: string;
  /** As read: an administrator approved this address for the data guard. */
  guard_approval?: { by: string; at: string };
  /** As written: approves it, or takes the approval back. */
  guard_approved?: boolean;
}

/** How the data guard inspects a request: for private data and secrets, or secrets alone. */
export type GuardInspection = "model" | "secrets";

/** What a workspace's administrators set for the data guard. */
export interface GuardPolicy {
  open_projects: boolean;
  inspect: GuardInspection;
}

/** The deployment's data guard. Its policy is set here only where the deployment lets it be. */
export interface DataGuard extends GuardPolicy {
  configurable: boolean;
}

export const setGuardPolicy = ({ open_projects, inspect }: GuardPolicy) =>
  call<DataGuard>("PUT", "/api/v1/data-guard", { open_projects, inspect });

/** The models a provider serves, asked as it is written, before it is saved. */
export const findModels = (input: ModelProviderInput & { name?: string }) =>
  call<{ models: string[] }>("POST", "/api/v1/model-providers/models", input);
