import assert from "node:assert/strict";
import { test } from "node:test";
import type { Client } from "./api.ts";
import { appAt, appSections, appSlug, sectionOf } from "./appAddress.ts";
import {
  answersOf,
  appIdentity,
  editable,
  muteOf,
  reachable,
  readPeople,
  removable,
} from "./appFacts.ts";

const app = (id: string, over: Partial<Client> = {}): Client =>
  ({ id, name: id, surface: "slack", identity: {}, enabled: true, ...over }) as Client;

const server = app("slack-app-t048d06cu04", { managed: "app", identity: { team: "T048D06CU04" } });
const hq = app("slack-t0acmehq1", { managed: "installation", identity: { team: "T0ACMEHQ1" } });
const acme = app("github-42", {
  surface: "github",
  managed: "installation",
  identity: { owners: ["Acme"], installation: "42" },
});
const hand = app("our-slack", { identity: { team: "T1" } });

test("a slug says which app it is without the workspace's id where the name stands alone", () => {
  const all = [server, hq, acme, hand];
  assert.deepEqual(
    all.map((a) => appSlug(a, all)),
    // An installation named only by its surface and its workspace keeps both.
    ["slack-app", "slack-t0acmehq1", "acme", "our-slack"],
  );
  for (const a of all) {
    assert.equal(appAt(all, appSlug(a, all), a.surface), a, "its slug opens it");
    assert.equal(appAt(all, a.id), a, "its id always opens it");
  }
});

test("a rename changes no address", () => {
  assert.equal(appSlug({ ...server, name: "Helpdesk" } as Client, [server]), "slack-app");
});

test("a slug two apps would share names neither, so a link never opens the wrong one", () => {
  const second = app("slack-app-t9", { managed: "app", identity: { team: "T9" } });
  const both = [server, second];
  assert.deepEqual(
    both.map((a) => appSlug(a, both)),
    both.map((a) => a.id),
  );
  assert.equal(appAt(both, "slack-app"), undefined);
  // An app whose id is another's slug keeps it: an id is never taken over.
  const named = app("slack-app");
  const all = [server, named];
  assert.equal(appAt(all, "slack-app"), named);
  assert.equal(appSlug(server, all), server.id);
});

test("a surface in the address narrows the search, so one name may stand on each", () => {
  const slack = app("acme");
  const all = [acme, slack];
  assert.equal(appAt(all, "acme", "github"), acme);
  assert.equal(appAt(all, "acme", "slack"), slack);
});

test("a part an app does not have opens its nearest", () => {
  assert.equal(sectionOf(server, "repositories"), "channels");
  assert.equal(sectionOf(acme, "channels"), "repositories");
  assert.equal(sectionOf(server, "rules"), "general");
  assert.equal(sectionOf(server), "general");
  assert.ok(!appSections(server).includes("rules"));
});

test("what an administrator may change and remove depends on who owns the record", () => {
  const owners = [undefined, "app", "installation", "env", "file", "static"];
  assert.deepEqual(
    owners.map((managed) => [editable({ managed }), removable({ managed })]),
    [
      [true, true],
      [true, false],
      [true, true],
      [false, false],
      [false, false],
      [false, false],
    ],
  );
});

test("an app that names no default answers with the workspace's, and may reach it", () => {
  const follows = app("a", {
    agents: ["triage"],
    default_resolved: { agent: "helper", from: "workspace" },
  } as Partial<Client>);
  assert.equal(answersOf(follows).inherited, true);
  assert.deepEqual(reachable(follows, ["helper", "triage", "other"]), ["helper", "triage"]);
  const own = { ...follows, default_agent: "triage" } as Client;
  assert.equal(answersOf(own).inherited, false);
  assert.deepEqual(reachable({ ...own, agents: ["*"] } as Client, ["a", "b"]), ["a", "b"]);
  assert.equal(answersOf(app("b")).agent, undefined);
});

test("an app that is on says what still keeps it from answering", () => {
  const limited = (events: string[], deliver_outcomes: boolean) =>
    app("a", { capabilities: { events, actions: [], deliver_outcomes } } as Partial<Client>);
  assert.equal(muteOf(app("a")), undefined, "no list is no limit");
  assert.equal(muteOf(limited([], true)), "nothing");
  assert.equal(muteOf(limited(["message"], false)), "silent");
  assert.equal(muteOf(limited(["message"], true)), undefined);
});

test("people are read a line at a time, and one bad line saves nothing", () => {
  assert.deepEqual(readPeople(" U1 = ana \n\nU2=okta|bo=b"), {
    people: { U1: "ana", U2: "okta|bo=b" },
  });
  assert.equal(readPeople("U1=ana\nnobody").bad, "nobody");
  assert.equal(readPeople("=ana").bad, "=ana");
});

test("an app's account is named in its surface's words", () => {
  assert.equal(appIdentity(server), "Workspace T048D06CU04");
  assert.equal(appIdentity(acme), "Acme, Installation 42");
});
