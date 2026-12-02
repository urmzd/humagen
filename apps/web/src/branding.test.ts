import assert from "node:assert/strict";
import { test } from "node:test";
import {
  accentAttribute,
  agentShown,
  applyCopy,
  brandCopy,
  servedBranding,
  setEntryAgent,
  titled,
} from "./branding.ts";
import { documentTitle } from "./route.ts";

test("the workspace accent, and no choice yet, draw with the branded accent", () => {
  assert.equal(accentAttribute("workspace"), "brand");
  assert.equal(accentAttribute(undefined), "brand");
  assert.equal(accentAttribute(""), "brand");
  assert.equal(accentAttribute("teal"), "teal");
});

test("before the workspace's branding is read, the served name brands the console", () => {
  assert.deepEqual(servedBranding("Humagen"), {
    name: "Humagen",
    wordmark: "Humagen",
    title: "Humagen",
    logo: null,
    logo_dark: null,
    logo_alt: "Humagen",
    logo_vector: false,
    logo_dark_vector: false,
    style: null,
    starters: null,
    copy: {},
    entry_agent: "humagen",
    terms_url: null,
  });
  const acme = servedBranding("Acme");
  assert.equal(acme.wordmark, "Acme");
  assert.equal(acme.title, "Acme");
});

test("the tab title ends with the branded product's name", () => {
  assert.equal(documentTitle({ page: "inbox" }, 0, "Acme"), "Notifications - Acme");
  assert.equal(documentTitle({ page: "inbox" }, 2, "Acme"), "(2) Notifications - Acme");
});

test("the workspace's text replaces the console's by key, and nothing else", () => {
  const copy = {
    navigation: { agents: "Agents", projects: "Projects" },
    chat: { placeholderOne: (agent: string) => `Message ${agent}` },
  };
  applyCopy(copy, {
    "navigation.agents": "Assistants",
    "chat.placeholderOne": "not a function",
    "navigation.missing": "ignored",
    "nowhere.at.all": "ignored",
  });
  assert.equal(copy.navigation.agents, "Assistants");
  assert.equal(copy.navigation.projects, "Projects");
  assert.equal(typeof copy.chat.placeholderOne, "function");
  assert.equal("missing" in copy.navigation, false);
});

test("the product's own sender takes the product's name, unless the workspace words it", () => {
  const copy = { product: "Humagen", navigation: { agents: "Agents" } };
  brandCopy(copy, { ...servedBranding("Acme"), copy: { "navigation.agents": "Assistants" } });
  assert.equal(copy.product, "Acme");
  assert.equal(copy.navigation.agents, "Assistants");
  brandCopy(copy, { ...servedBranding("Acme"), copy: { product: "Acme HQ" } });
  assert.equal(copy.product, "Acme HQ");
});

test("a tab title follows the workspace's words for the page", async () => {
  const { defaultCopy } = await import("@humagen/components/copy");
  const was = defaultCopy.navigation.agents;
  defaultCopy.navigation.agents = "Assistants";
  try {
    assert.equal(documentTitle({ page: "agents" }, 0, "Acme"), "Assistants - Acme");
  } finally {
    defaultCopy.navigation.agents = was;
  }
});

test("the entry agent is shown by the workspace's name, every other agent by its handle written as a name", () => {
  setEntryAgent("", "");
  assert.equal(agentShown("humagen"), "Humagen");
  brandCopy({}, { ...servedBranding("Acme"), entry_agent: "humagen" });
  assert.equal(agentShown("humagen"), "Acme");
  assert.equal(agentShown("billing"), "Billing");
  assert.equal(agentShown("security-reviewer"), "Security Reviewer");
  assert.equal(agentShown("data_analyst"), "Data Analyst");
  brandCopy({}, { ...servedBranding("Acme"), entry_agent: "front-desk" });
  assert.equal(agentShown("front-desk"), "Acme");
  assert.equal(agentShown("humagen"), "Humagen");
  // A name the workspace typed is shown as typed, whatever its words or capitals.
  for (const typed of ["Github Sre Devops", "acme ai", "the qa_desk", "front-desk"]) {
    brandCopy({}, { ...servedBranding(typed), entry_agent: "front-desk" });
    assert.equal(agentShown("front-desk"), typed);
  }
  brandCopy({}, { ...servedBranding("Acme"), entry_agent: "front-desk" });
  // A name already written as one is kept as it is.
  assert.equal(titled("GitHub-bot"), "GitHub Bot");
  // A short word a name writes in capitals stays in capitals.
  assert.equal(agentShown("qa-reviewer"), "QA Reviewer");
  // A brand keeps its own capitals.
  assert.equal(agentShown("github-reviewer"), "GitHub Reviewer");
  assert.equal(agentShown("slack_triage"), "Slack Triage");
  assert.equal(agentShown("openai-evals"), "OpenAI Evals");
  assert.equal(titled("GITHUB bigquery-analyst"), "GitHub BigQuery Analyst");
});
