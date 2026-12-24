import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { Me, Preferences } from "./api.ts";
import { stubFetch, underTitle } from "./dom.ts";
import { ModeSwitch } from "./ModeSwitch.tsx";
import type { PrefsRead } from "./preferences.ts";
import type { SettingsSection } from "./route.ts";
import { Settings, SettingsNav } from "./Settings.tsx";
import { SidebarItem } from "./Sidebar.tsx";
import { Tabs } from "./ui.tsx";

// The loader imports every DOM file into one process, where a top-level hook
// runs after other files' tests too, so it acts only on what this file set up.
let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  if (!net) return;
  cleanup();
  net.restore();
  net = undefined;
});

const me: Me = {
  principal: { subject: "ada", tenant: "acme", kind: "user", name: "Developer", roles: ["admin"] },
  permissions: ["runs:read", "runs:write"],
};
// What the console draws with before the saved preferences are read.
const defaults: Preferences = {
  display_name: "",
  theme: "system",
  accent: "red",
  has_photo: false,
  photo_version: 0,
  pinned: [],
  muted: [],
};
const saved: Preferences = { ...defaults, display_name: "Ada", theme: "dark", accent: "green" };

function page(
  prefs: Preferences,
  prefsRead: PrefsRead,
  section: SettingsSection = "profile",
  onPrefs: (p: Preferences) => void = () => {},
  reader: { me: Me; canAdmin: boolean } = { me, canAdmin: false },
) {
  const noop = () => {};
  return (
    <Settings
      me={reader.me}
      prefs={prefs}
      prefsRead={prefsRead}
      workspace={null}
      agents={[]}
      projects={[]}
      canAdmin={reader.canAdmin}
      section={section}
      onSection={noop}
      onPrefs={onPrefs}
      onWorkspace={noop}
    />
  );
}

const nameField = () => screen.getByRole("textbox") as HTMLInputElement;
const saveName = () => screen.getByRole("button", { name: "Save Name" }) as HTMLButtonElement;

test("opened before the saved name is read, the profile shows it once it is, and Save Name waits for a change", async () => {
  net = stubFetch({});
  const { rerender } = render(page(defaults, "reading"));
  // Nothing that could save is offered over a name not read yet.
  assert.ok(!screen.queryByRole("textbox"));
  assert.ok(!screen.queryByRole("button", { name: "Save Name" }));

  rerender(page(saved, "read"));
  assert.equal(nameField().value, "Ada");
  assert.ok(saveName().disabled, "Save Name with nothing changed");
  assert.ok(!net.seen.some((r) => r.method === "PATCH"));
});

test("a name typed is saved, and the field then follows what was saved", async () => {
  let shown = saved;
  net = stubFetch({
    "PATCH /api/v1/preferences": (body) => ({ ...shown, ...(body as Partial<Preferences>) }),
  });
  const { rerender } = render(page(shown, "read", "profile", (p) => (shown = p)));
  fireEvent.change(nameField(), { target: { value: "Ada L." } });
  assert.ok(!saveName().disabled);
  fireEvent.click(saveName());
  await waitFor(() => assert.equal(shown.display_name, "Ada L."));
  const put = net.seen.find((r) => r.method === "PATCH" && r.path === "/api/v1/preferences");
  assert.deepEqual(put?.body, { display_name: "Ada L.", theme: "dark", accent: "green" });
  rerender(page(shown, "read", "profile", (p) => (shown = p)));
  assert.equal(nameField().value, "Ada L.");
  assert.ok(saveName().disabled);
});

test("the theme and accent are not offered, so not saved, before the saved ones are read", () => {
  net = stubFetch({});
  render(page(defaults, "reading", "appearance"));
  assert.ok(!screen.queryByRole("button", { name: "Dark" }));
  assert.ok(!net.seen.some((r) => r.method === "PATCH"));
  cleanup();
  render(page(defaults, "failed", "appearance"));
  assert.ok(screen.getByText("Your preferences could not be read. Reload to try again."));
  assert.ok(!screen.queryByRole("button", { name: "Dark" }));
});

test("appearance is the theme alone: no accent presets, no font specimen, nothing saved on open", () => {
  net = stubFetch({});
  render(page({ ...saved, accent: "purple" }, "read", "appearance"));
  assert.equal(
    net.seen.some((request) => request.method === "PATCH"),
    false,
  );
  assert.ok(screen.getByRole("button", { name: "System" }));
  assert.equal(screen.queryByRole("button", { name: "Purple" }), null);
  assert.equal(screen.queryByText(/IBM Plex/), null);
  assert.equal(screen.queryByText("These follow you to any browser you sign in from."), null);
});

test("workspace settings have one audit destination alongside the deletion queue", () => {
  net = stubFetch({});
  render(
    <SettingsNav
      me={{ ...me, permissions: ["projects:govern", "agents:write"] }}
      active="Audit"
      onSection={() => {}}
      onNavigate={() => {}}
    />,
  );
  const nav = screen.getByRole("navigation", { name: "Settings sections" });
  assert.equal(within(nav).getAllByText("Audit", { exact: true }).length, 1);
  assert.equal(screen.queryByText("Read Audit", { exact: true }), null);
  assert.ok(within(nav).getByText("Deletion queue", { exact: true }));
});

test("a pointer's click leaves no focus on a navigation item or a tab, and Enter keeps it", () => {
  net = stubFetch({});
  const went: string[] = [];
  render(
    <>
      <SettingsNav
        me={{ ...me, permissions: ["agents:write", "clients:write"] }}
        active="Apps"
        onSection={(s) => went.push(s)}
        onNavigate={(r) => went.push(r.page)}
      />
      <Tabs
        label="Kinds"
        value="mcps"
        tabs={[
          { id: "mcps", label: "MCPs" },
          { id: "skills", label: "Skills" },
        ]}
        onChange={(t) => went.push(t)}
      />
      <SidebarItem
        icon={null}
        label="Sessions"
        href="/sessions"
        active
        open
        onClick={() => went.push("sessions")}
      />
      <ModeSwitch current="chat" waiting={0} onGo={(r) => went.push(r.page)} />
    </>,
  );
  const nav = screen.getByRole("navigation", { name: "Settings sections" });
  const apps = within(nav).getByRole("link", { name: "Apps" });
  const limits = within(nav).getByRole("link", { name: "Limits" });
  const skills = screen.getByRole("tab", { name: "Skills" });
  const sessions = screen.getByRole("link", { name: "Sessions" });
  const work = within(screen.getByRole("navigation", { name: "Chat or work" })).getByRole("link", {
    name: "Work",
  });
  // The selected item says so by aria-current, the console's selected style, not by focus.
  assert.equal(apps.getAttribute("aria-current"), "page");
  for (const item of [apps, limits, skills, sessions, work]) {
    // A mouse click: focus lands on it, then is let go, so no later key draws a ring.
    item.focus();
    fireEvent.click(item, { detail: 1 });
    assert.notEqual(document.activeElement, item, `${item.textContent} kept a pointer's focus`);
    // Enter or Space clicks with no detail: a keyboard keeps its place.
    item.focus();
    fireEvent.click(item, { detail: 0 });
    assert.equal(document.activeElement, item, `${item.textContent} lost a keyboard's focus`);
  }
  assert.deepEqual(went, [
    ...["connections", "connections", "limits", "limits", "skills", "skills"],
    ...["sessions", "sessions", "inbox", "inbox"],
  ]);
  // A modified click opens a new tab and leaves focus where it was.
  sessions.focus();
  fireEvent.click(sessions, { detail: 1, metaKey: true });
  assert.equal(document.activeElement, sessions, "a Cmd+click let go of focus");
});

const everySection: SettingsSection[] = [
  "profile",
  "notifications",
  "appearance",
  "workspace",
  "providers",
  "images",
  "limits",
  "voice",
  "deletions",
];

test("a settings page is headed by its title alone, with no line of explanation under it", () => {
  const admin: Me = {
    ...me,
    permissions: ["agents:write", "billing:write", "clients:write", "projects:govern"],
  };
  for (const section of everySection) {
    net = stubFetch({});
    render(page(saved, "read", section, undefined, { me: admin, canAdmin: true }));
    assert.equal(screen.getAllByRole("heading", { level: 1 }).length, 1, section);
    assert.deepEqual(underTitle(), [], section);
    cleanup();
    net.restore();
  }
  net = undefined;
});

test("the workspace's own section is General, so the Workspace group holds no second Workspace", () => {
  net = stubFetch({});
  render(page(saved, "read", "workspace"));
  assert.equal(screen.getByRole("heading", { level: 1 }).textContent, "General");
  assert.equal(
    within(screen.getByRole("navigation", { name: "Settings sections" })).queryByText(
      "Workspace settings",
    ),
    null,
  );
});

test("someone who cannot change General or Limits is told only that an admin can", () => {
  for (const section of ["workspace", "limits"] as const) {
    net = stubFetch({});
    render(page(saved, "read", section));
    assert.deepEqual(underTitle(), ["Only an admin can change these."], section);
    cleanup();
    net.restore();
  }
  net = undefined;
});

test("on a phone, a section the list does not offer leaves the picker on no section, not the first", () => {
  net = stubFetch({});
  // A reader who may change nothing of the workspace's has no General in the list.
  const member = { ...me, principal: { ...me.principal, roles: ["member"] } };
  render(page(saved, "read", "workspace", () => {}, { me: member, canAdmin: false }));
  assert.ok(screen.getByRole("button", { name: "Section" }));
});

test("the profile turns skill suggestions on, saving the rest of the person's settings as they were", async () => {
  let sent: Preferences | undefined;
  net = stubFetch({
    "PATCH /api/v1/preferences": (body) => {
      sent = body as Preferences;
      return body;
    },
  });
  const personal = {
    briefing: "Lead with the answer",
    notifications: {},
    quiet_start: "",
    quiet_end: "",
    timezone: "UTC",
    remember: true,
    use_personal_memory_in_projects: false,
  };
  render(page({ ...saved, personal }, "read"));
  const toggle = screen.getByRole("switch", { name: "Suggest Skills as I Type" });
  assert.equal(toggle.getAttribute("aria-checked"), "false");
  fireEvent.click(toggle);
  await waitFor(() => assert.ok(sent));
  assert.deepEqual(sent?.personal, { ...personal, suggest_skills: true });
  assert.equal(sent?.display_name, "Ada");
});

test("the profile saves Manual as the new session default, saving the rest of the person's settings as they were", async () => {
  let sent: Preferences | undefined;
  net = stubFetch({
    "PATCH /api/v1/preferences": (body) => {
      sent = body as Preferences;
      return body;
    },
  });
  const personal = {
    briefing: "Lead with the answer",
    notifications: {},
    quiet_start: "",
    quiet_end: "",
    timezone: "UTC",
    remember: true,
    use_personal_memory_in_projects: false,
  };
  render(page({ ...saved, personal }, "read"));
  const toggle = screen.getByRole("switch", { name: "Use Manual for new sessions" });
  assert.equal(toggle.getAttribute("aria-checked"), "false");
  fireEvent.click(toggle);
  await waitFor(() => assert.ok(sent));
  assert.deepEqual(sent?.personal, { ...personal, manual_approvals: true });
  assert.equal(sent?.display_name, "Ada");
});

test("Profile contains access and permissions without an administration page", () => {
  net = stubFetch({});
  render(page(saved, "read"));
  const access = screen.getByRole("region", { name: "Access" });
  const disclosure = access.querySelector("details");
  assert.equal(disclosure?.open, false);
  assert.ok(within(access).getByText("Signed in as"));
  assert.ok(within(access).getByText("Permissions"));
  assert.equal(screen.queryByRole("link", { name: "Access" }), null);
});
