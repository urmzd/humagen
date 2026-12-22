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
}

/** The models a provider serves, asked as it is written, before it is saved. */
export const findModels = (input: ModelProviderInput & { name?: string }) =>
  call<{ models: string[] }>("POST", "/api/v1/model-providers/models", input);
