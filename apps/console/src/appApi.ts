import type {
  ClientAppTokens,
  DecideSourceLinkSuggestionBody,
  ListClientBindingsResponse,
  ListSourceLinkSuggestionsResponse,
} from "../../../packages/client/src/generated/types.ts";
import {
  type BridgeDirection,
  type Channel,
  type Client,
  type ClientCapabilities,
  type ClientCapabilityInput,
  call,
  projectAt,
  type SourceLinkRule,
  type SourceLinkSuggestion,
  type SourceRuleMatch,
  type SourceRuleResource,
} from "./api.ts";

/**
 * What only an installed app's pages and the link rules read and write, kept
 * with them so Home does not load it.
 */
export const appApi = {
  /** Replaces the tokens of the Slack app the server starts. One left out stays as it is. */
  setAppTokens: (id: string, tokens: ClientAppTokens) =>
    call<Client>("PUT", `/api/v1/clients/${encodeURIComponent(id)}/app-tokens`, tokens),
  /** Returns that app to the platform's own tokens. */
  resetAppTokens: (id: string) =>
    call<Client>("DELETE", `/api/v1/clients/${encodeURIComponent(id)}/app-tokens`),
  sourceLinkRules: () => call<SourceLinkRule[]>("GET", "/api/v1/source-link-rules"),
  saveSourceLinkRule: (rule: SourceLinkRule, creating = false) => {
    const { id, copied_from, ...input } = rule;
    return call<SourceLinkRule>(
      creating ? "POST" : "PUT",
      creating
        ? "/api/v1/source-link-rules"
        : `/api/v1/source-link-rules/${encodeURIComponent(id)}`,
      input,
    );
  },
  deleteSourceLinkRule: (id: string) =>
    call<void>("DELETE", `/api/v1/source-link-rules/${encodeURIComponent(id)}`),
  previewSourceLinkRules: (resource: SourceRuleResource) =>
    call<{ matches: SourceRuleMatch[] }>("POST", "/api/v1/source-link-rules/preview", resource),
  clientCapabilities: (id: string) =>
    call<ClientCapabilities>("GET", `/api/v1/clients/${encodeURIComponent(id)}/capabilities`),
  saveClientCapabilities: (id: string, input: ClientCapabilityInput) =>
    call<ClientCapabilities>(
      "PUT",
      `/api/v1/clients/${encodeURIComponent(id)}/capabilities`,
      input,
    ),
  setSlackDirection: (project: string, channel: Channel, direction: BridgeDirection) =>
    call<Channel>("PATCH", `${projectAt(project)}/channels/${encodeURIComponent(channel.name)}`, {
      version: channel.version,
      title: channel.title ?? "",
      purpose: channel.purpose ?? "",
      default: channel.default ?? "",
      slack: { ...channel.slack, direction },
    }),
  clientBindings: (id: string) =>
    call<ListClientBindingsResponse>(
      "GET",
      `/api/v1/clients/${encodeURIComponent(id)}/bindings`,
    ).then((result) => result.bindings),

  sourceLinkSuggestions: (
    client?: string,
    knowledge?: string,
    state: SourceLinkSuggestion["state"] = "suggested",
  ) =>
    call<ListSourceLinkSuggestionsResponse>(
      "GET",
      `/api/v1/source-link-suggestions?${new URLSearchParams({ state, limit: "200", ...(client ? { client } : {}), ...(knowledge ? { knowledge } : {}) })}`,
    ).then((result) => result.suggestions),
  decideSourceLink: (
    id: string,
    action: DecideSourceLinkSuggestionBody["action"],
    version: number,
  ) =>
    call<SourceLinkSuggestion>(
      "POST",
      `/api/v1/source-link-suggestions/${encodeURIComponent(id)}/decision`,
      { action, version },
    ),
};
