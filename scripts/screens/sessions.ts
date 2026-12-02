import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import type { Page } from "playwright-core";
import { defaultCopy } from "../../packages/components/src/copy.ts";
import {
  ALERT_TITLE,
  FINDING_TITLE,
  REVIEW_TITLE,
  type SessionFixtures,
  SIDE_ASK,
  STEP_LIMIT_ANSWER,
} from "./session-fixtures.ts";
import {
  assertCalmFocus,
  assertSources,
  dressSources,
  focusLog,
  hoverRow,
  hoverState,
  previewReason,
  resizeSidebar,
} from "./sidebar-sources.ts";

export interface SessionScreen {
  name: string;
  path: string;
  act?: (page: Page) => Promise<void>;
}

const composer = (page: Page) => page.locator('form[aria-label="Message"] textarea');

/** The session's who-answers control under the composer, by what it says. */
const whoAnswers = (page: Page, says: string) =>
  page.getByRole("button", { name: `${defaultCopy.whoAnswers.label}: ${says}`, exact: true });

async function readySession(page: Page): Promise<void> {
  await composer(page).waitFor();
  // The Details button says how many calls are running ("Details, 1 working").
  await page.getByRole("button", { name: /^Details(, \d+ working)?$/ }).waitFor();
}

/** The session's Files: the Workspace drawer, a dialog on a phone and beside the thread on a wide screen. */
const workspace = (page: Page) => page.getByRole("dialog", { name: "Workspace", exact: true });

async function workspaceReady(page: Page): Promise<void> {
  const panel = workspace(page);
  await panel.waitFor();
  const viewport = page.viewportSize();
  assert.ok(viewport);
  const bounds = await panel.boundingBox();
  assert.ok(bounds && bounds.x >= -1 && bounds.x + bounds.width <= viewport.width + 1);
}

async function filesReady(page: Page): Promise<void> {
  await workspaceReady(page);
  const panel = workspace(page);
  const browser = panel.locator('[data-slot="file-browser"]');
  await browser.waitFor();
  const picker = browser.getByRole("button", {
    name: defaultCopy.workspaceFiles.files,
    exact: true,
  });
  if (await picker.isVisible()) {
    await picker.click();
    await page
      .getByRole("dialog", { name: defaultCopy.workspaceFiles.files, exact: true })
      .getByRole("button", { name: "plan.md", exact: true })
      .click();
  } else {
    await browser.getByRole("button", { name: "plan.md", exact: true }).click();
  }
  const editor = panel.getByRole("textbox", {
    name: defaultCopy.editor.edit("plan.md"),
    exact: true,
  });
  await editor.waitFor();
  assert.equal(
    await editor.inputValue(),
    "# Launch plan\n\n- Keep November 12\n- Developer owns the briefing\n- Review the draft on Monday\n",
    "The native work-session file must contain the completed multi-step draft",
  );
  await panel
    .getByRole("button", { name: defaultCopy.workspaceFiles.preview, exact: true })
    .click();
  await panel.getByRole("heading", { name: "Launch plan", exact: true }).waitFor();
  const owner = panel.getByText("Developer owns the briefing", { exact: true });
  await owner.waitFor();
  await owner.scrollIntoViewIfNeeded();
}

/** A bounded acceptance set. Every state is captured at each configured width and theme. */
/**
 * A session's Details with its Memory section in view. Two notes are kept
 * through the session's real memory route; a proposal, which only the memory
 * agent makes, is added in the browser. A console from before the section
 * shows Details as it was, so the same state captures both.
 */
async function memoryReady(page: Page, session: string): Promise<void> {
  await readySession(page);
  const section = page.locator('[data-section="memory"]');
  const details = page.getByTestId("session-panel").first();
  await details.waitFor();
  await page.locator('[data-section="environment"]').first().waitFor();
  if ((await section.count()) === 0) {
    await page.waitForTimeout(500);
    if ((await section.count()) === 0) return;
  }
  const id = session.split("/").pop() ?? "";
  const origin = new URL(page.url()).origin;
  const path = `/api/sessions/${id}/memory`;
  const held = await page.request.get(`${origin}${path}`);
  const notes = ((await held.json()) as { notes: { text: string }[] }).notes;
  for (const text of [
    "We keep the launch on November 12; marketing has booked the press slot.",
    "The developer owns the briefing; review the draft with Lena on Monday.",
  ])
    if (!notes.some((n) => n.text === text)) {
      const r = await page.request.post(`${origin}${path}`, {
        data: { text },
        headers: { origin },
      });
      assert.equal(r.status(), 201, await r.text());
    }
  await page.route(new RegExp(`${path}$`), async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    body.notes.push({
      id: "m_screens_proposal",
      text: "Open question: does the press kit need the pricing page?",
      source: "consolidated",
      status: "pending",
      at: new Date().toISOString(),
    });
    await route.fulfill({ response, json: body });
  });
  // Beside the sidebar and the docked Details at 1024, the session's header
  // has no room left for its title (a fault of the header, not of Memory):
  // the sidebar is folded there, as a person reading Details would.
  const width = page.viewportSize()?.width ?? 0;
  if (width >= 1024 && width < 1280)
    await page.evaluate(() => localStorage.setItem("humagen.sidebar", "0"));
  await page.reload();
  await readySession(page);
  await page.evaluate(() => localStorage.removeItem("humagen.sidebar"));
  await section.getByText(defaultCopy.sessionPanel.memoryProposed, { exact: true }).waitFor();
  await section.scrollIntoViewIfNeeded();
  await page.evaluate(() => document.fonts.ready);
}

export function sessionScreens(ids: SessionFixtures): SessionScreen[] {
  const session = `/messages/${ids.work.id}`;
  return [
    // A shared session's menu, which offers Side Thread; before side threads, without it.
    {
      name: "session-shared",
      path: `/messages/${ids.shared.id}`,
      act: async (page) => {
        await readySession(page);
        await page.locator('h1 button[aria-haspopup="menu"]').click();
        await page.getByRole("menu", { name: "Session actions" }).waitFor();
      },
    },
    ...(ids.side ? sideThreadScreens(ids.shared.id, ids.side.id) : []),
    {
      name: "session-inline-code",
      path: `/messages/${ids.inlineCode.id}`,
      act: async (page) => {
        await readySession(page);
        const answer = page.getByRole("article", { name: "Screens Writer message", exact: true });
        await answer.getByText("ok example.com/calc", { exact: true }).waitFor();
        await page.evaluate(() => document.fonts.ready);
        const fragments = await answer.locator(".aui-prose code").evaluateAll((nodes) =>
          nodes.flatMap((node) => {
            const parent = node.closest("p")?.getBoundingClientRect();
            if (!parent) throw new Error("Inline code must belong to prose");
            return Array.from(node.getClientRects(), (rect) => ({
              left: rect.left,
              right: rect.right,
              min: parent.left,
              max: parent.right,
            }));
          }),
        );
        assert.ok(fragments.length >= 3, "The recorded short chips and long path must render");
        for (const fragment of fragments)
          assert.ok(
            fragment.left >= fragment.min - 1 && fragment.right <= fragment.max + 1,
            `Inline code escapes its text column: ${JSON.stringify(fragment)}`,
          );
      },
    },
    {
      // A real run that reached its step limit: the runtime asked for its
      // answer with tools withheld, and the console says it may be incomplete.
      name: "session-step-limit",
      path: `/messages/${ids.stepLimit.id}`,
      act: async (page) => {
        await readySession(page);
        await page.getByText(defaultCopy.stepLimit.title, { exact: true }).first().waitFor();
        await page.getByText(STEP_LIMIT_ANSWER, { exact: true }).first().waitFor();
      },
    },
    {
      // The same reader, whose last answer was empty: the run failed at its
      // step limit, and the card says what to do.
      name: "session-step-limit-failed",
      path: `/messages/${ids.stepLimitFailed.id}`,
      act: async (page) => {
        await readySession(page);
        await page.getByText(defaultCopy.runFailure.because.max_iterations).first().waitFor();
      },
    },
    {
      // Usage over the fixtures: the reader's answer at its step limit is
      // its own series, apart from runs completed without help.
      name: "usage-step-limit",
      path: "/settings/usage",
      act: async (page) => {
        const legend = page.getByText(defaultCopy.usagePage.stepLimited, { exact: true }).first();
        await legend.waitFor();
        await page.getByRole("group", { name: defaultCopy.usagePage.chartLabel }).waitFor();
      },
    },
    {
      name: "session-uploads",
      path: session,
      act: async (page) => {
        await readySession(page);
        // Reloaded from the actual session API, rather than the composer's local draft.
        const message = page
          .getByRole("article", { name: "Message from Developer", exact: true })
          .first();
        await message.scrollIntoViewIfNeeded();
        const uploads = message.getByRole("list", { name: defaultCopy.details.used.uploads });
        await uploads.getByText("capture.png", { exact: true }).waitFor();
        await uploads.getByText("launch-notes.txt", { exact: true }).waitFor();
      },
    },
    {
      name: "composer-attachments",
      path: "/",
      act: async (page) => {
        await composer(page).waitFor();
        await page.locator('input[type="file"]').setInputFiles({
          name: "capture.png",
          mimeType: "image/png",
          buffer: readFileSync(new URL("../../showcase/ui-approval.png", import.meta.url)),
        });
        await page.getByText("capture.png", { exact: true }).waitFor();
        await composer(page).fill("Inspect this screenshot.");
      },
    },
    {
      name: "new",
      path: "/",
      act: async (page) => {
        await composer(page).waitFor();
      },
    },
    {
      name: "navigation",
      path: "/",
      act: async (page) => {
        const opener = page.getByRole("button", { name: /^Open sidebar/ });
        if (await opener.isVisible()) await opener.click();
        const sections = page.getByRole("navigation", { name: "Sections", exact: true });
        // Settings opens from the account row, not from Sections.
        for (const name of [
          "New",
          "Sessions",
          "Alerts",
          "Projects",
          "Agents",
          "Automations",
          "Artifacts",
        ])
          await sections.getByRole("link", { name: new RegExp(`^${name}(?:[ ,]|$)`) }).waitFor();
      },
    },
    {
      name: "composer-menu",
      path: "/",
      act: async (page) => {
        await composer(page).fill("Keep this unsent draft while choosing context.");
        // The session's settings under +: the menu opens with its rows, and the draft stays.
        await page.getByRole("button", { name: defaultCopy.chat.plus, exact: true }).click();
        const menu = page.getByRole("dialog", { name: defaultCopy.chat.menu, exact: true });
        for (const id of ["project", "agents", "repos", "image"])
          await menu.locator(`[data-pane-row="${id}"]`).waitFor();
        assert.equal(
          await composer(page).inputValue(),
          "Keep this unsent draft while choosing context.",
        );
      },
    },
    {
      name: "sessions",
      path: "/sessions",
      act: async (page) => {
        await page.getByRole("heading", { name: "Sessions", exact: true }).waitFor();
        await page.locator(`main a[href="${session}"]`).first().waitFor();
      },
    },
    {
      name: "alerts",
      path: "/alerts",
      act: async (page) => {
        await page.getByRole("heading", { name: "Alerts", exact: true }).waitFor();
        await page.getByText(ALERT_TITLE, { exact: true }).waitFor();
        const alerts = page.getByRole("list", { name: "Alerts", exact: true });
        await alerts.getByRole("button", { name: "Review Approval", exact: true }).waitFor();
        const rows = alerts.getByRole("listitem");
        // The fixture's alert, the parked approval, the failure of the run
        // that failed at its step limit, and the online eval of the run that
        // answered there (step_limit).
        assert.equal(await rows.count(), 4);
        const layout = () =>
          rows.evaluateAll((items) =>
            items.map((item) => {
              const { top, height: rowHeight, right } = item.getBoundingClientRect();
              // The row's actions; the triage line under the title opens a panel, not an action.
              const boxes = [
                ...item.querySelectorAll("button:not([aria-controls^='triage-'])"),
              ].map((button) => button.getBoundingClientRect());
              const lead = boxes[0]?.y ?? top;
              const title = item.querySelector("a > span");
              return {
                // The table has a track for each column; a stacked row has the box and the alert.
                table: getComputedStyle(item).gridTemplateColumns.split(" ").length > 2,
                rowHeight,
                right,
                titleLines: title
                  ? Math.round(
                      title.getBoundingClientRect().height /
                        Number.parseFloat(getComputedStyle(title).lineHeight),
                    )
                  : 0,
                buttons: boxes.map((box) => ({
                  x: box.x,
                  y: box.y - top,
                  fromLead: box.y - lead,
                  width: box.width,
                  right: box.right,
                })),
              };
            }),
          );
        type Row = Awaited<ReturnType<typeof layout>>[number];
        // A stacked title may take a second line, which moves the actions down together.
        const slots = (row: Row) =>
          row.buttons.map(({ x, fromLead, width, right }) => ({ x, fromLead, width, right }));

        const initial = await layout();
        const [first, second] = initial;
        assert.ok(first && second, "the fixture has two alerts");
        const table = first.table;
        assert.equal(second.table, table, "both rows use one layout");
        assert.equal(first.buttons.length, 3, "the fixture can manage alerts");
        if (table) {
          assert.ok(Math.abs(first.rowHeight - second.rowHeight) <= 1, "equal row heights");
          assert.deepEqual(first.buttons, second.buttons, "the same three action slots");
        } else {
          assert.deepEqual(slots(first), slots(second), "the same three action slots");
        }
        assert.ok(
          initial.every(({ buttons, right }) => buttons.every((button) => button.right < right)),
          "every action stays inside the row",
        );

        // Dynamic content can be longer than either fixture, without shifting a control.
        const secondRow = rows.nth(1);
        await secondRow.evaluate((row) => {
          const title = row.querySelector("a > span");
          const action = row.querySelector("button:not([aria-controls^='triage-']) > span");
          if (title)
            title.textContent = "A title for an alert with unusually long details ".repeat(5);
          if (action)
            action.textContent = "Review the very long approval details before continuing";
        });
        const long = await layout();
        const lengthened = long[1];
        assert.ok(lengthened, "the lengthened alert is still listed");
        if (table) {
          assert.deepEqual(long, initial, "long labels do not resize rows or action slots");
        } else {
          // Touch has no tooltip, so a stacked row shows the second line of a long title.
          assert.equal(lengthened.titleLines, 2, "a stacked title takes two lines");
          assert.deepEqual(
            slots(lengthened),
            slots(second),
            "long labels do not move action slots",
          );
        }
        await page.reload();
        await alerts.getByRole("button", { name: "Review Approval", exact: true }).waitFor();
      },
    },
    {
      // Every alert is labelled as it opens: here by the rules, since the
      // fixture's workspace chose no triage agent. Its line opens the panel.
      name: "alerts-triage",
      path: "/alerts",
      act: async (page) => {
        await page.getByText(ALERT_TITLE, { exact: true }).waitFor();
        const toggle = page.getByRole("button", {
          name: `Show suggested triage for ${ALERT_TITLE}`,
          exact: true,
        });
        await toggle.click();
        const panel = page.getByRole("region", { name: "Suggested triage", exact: true });
        await panel.waitFor();
        await panel.getByText("Probable cause", { exact: true }).waitFor();
        assert.equal(await toggle.getAttribute("aria-expanded"), "true");
        assert.match(page.url(), /[?&]alert=al-/, "the open triage has an address");
      },
    },
    {
      name: "agents",
      path: "/agents",
      act: async (page) => {
        await page.getByRole("heading", { name: "Agents", exact: true }).waitFor();
        await page.getByRole("button", { name: "New Agent", exact: true }).waitFor();
      },
    },
    {
      // A new agent starts from its goal (DES-081); describing it to the builder stays a choice.
      name: "agent-builder-entry",
      path: "/agents/new",
      act: async (page) => {
        await page.getByRole("heading", { name: "What's it for?", exact: true }).waitFor();
        await page.getByRole("radio", { name: /^Start from scratch/ }).waitFor();
        await page.getByRole("button", { name: /^Describe It to/ }).waitFor();
      },
    },
    {
      // Apps are the workspace's installs, on an administrator's page of their own.
      name: "connections",
      path: "/settings/apps",
      act: async (page) => {
        await page.getByRole("heading", { name: "Apps", exact: true, level: 1 }).waitFor();
        const apps = page.getByRole("list", { name: "Apps", exact: true });
        const slack = apps.getByRole("listitem", { name: "Slack", exact: true });
        const github = apps.getByRole("listitem", { name: "GitHub", exact: true });
        const enable = slack.getByRole("button", { name: "Enable", exact: true });
        // An installed app's status is its control: pressing it manages the app.
        const manage = github.getByRole("button", { name: /^(Installed|Connected)$/ });
        await enable.waitFor();
        await manage.waitFor();
        const first = await slack.boundingBox();
        const second = await github.boundingBox();
        assert.ok(first && second);
        assert.equal(first.x, second.x, "Apps share a column at every width");
        assert.ok(first.y + first.height <= second.y, "Apps are stacked");
        await manage.click();
        const detail = page.getByRole("dialog", { name: "GitHub", exact: true });
        await detail.waitFor();
        await page.keyboard.press("Escape");
        await detail.waitFor({ state: "hidden" });
        await manage.and(page.locator("button:focus")).waitFor();
        await manage.blur();
        await page.mouse.move(0, 0);
        // The fixture's GitHub is installed through a client, a row with no menu. Shown, in
        // the browser only, as installed from this page, it gains the menu an administrator sees.
        await page.route(/\/api\/connections\/presets(?:\?|$)/, async (route) => {
          const response = await route.fetch();
          const presets = await response.json();
          for (const preset of presets) if (preset.id === "github") preset.connected = true;
          await route.fulfill({ response, json: presets });
        });
        await page.reload();
        const more = github.getByRole("button", { name: "More for GitHub", exact: true });
        await more.waitFor();
        await page.evaluate(() => document.fonts.ready);
        const action = await manage.boundingBox();
        const menu = await more.boundingBox();
        const row = await github.boundingBox();
        // A soft rounded row keeps its controls inside its padding.
        const inset = await github.evaluate((li) =>
          Number.parseFloat(getComputedStyle(li).paddingRight),
        );
        assert.ok(action && menu && row);
        assert.ok(
          Math.abs(menu.y + menu.height / 2 - (action.y + action.height / 2)) <= 1,
          "the menu shares the status button's line at every width",
        );
        assert.ok(menu.x >= action.x + action.width, "the menu follows the status button");
        assert.ok(
          Math.abs(menu.x + menu.width - (row.x + row.width - inset)) <= 1,
          "the menu ends the row",
        );
      },
    },
    {
      name: "connections-mcps",
      path: "/settings/plugins",
      act: async (page) => {
        await page.getByRole("heading", { name: "Plugins", exact: true }).waitFor();
        // The catalog is one region of shelves, each its own list.
        await page.getByRole("region", { name: "MCPs", exact: true }).waitFor();
      },
    },
    // Connected accounts, dressed in the browser only, since nothing links an
    // account offline: GitHub ready to link, then the warning a person whose
    // subject may not start runs sees on the GitHub row, before and after
    // linking.
    ...(
      [
        ["settings-accounts", false, false],
        ["settings-accounts-needs-grant", true, false],
        ["settings-accounts-linked-needs-grant", true, true],
      ] as const
    ).map(([name, needsGrant, linked]) => ({
      name,
      path: "/settings/plugins",
      act: async (page: Page) => {
        await page.route(/\/api\/connections\/presets(?:\?|$)/, async (route) => {
          const response = await route.fetch();
          const presets = (await response.json()) as { id: string }[];
          const github = {
            id: "github-account",
            name: "GitHub",
            kind: "account_oauth",
            available: true,
            connected: linked,
            scope: "person",
            ...(needsGrant ? { asking_needs_grant: true } : {}),
            ...(linked
              ? {
                  account: {
                    surface: "github",
                    id: "42",
                    login: "octocat",
                    subject: "dev",
                    linked_at: "2026-11-30T10:00:00Z",
                  },
                }
              : {}),
          };
          const slack = {
            id: "slack-account",
            name: "Slack",
            kind: "account_oauth",
            available: true,
            connected: false,
            scope: "person",
          };
          const rest = presets.filter((p) => p.id !== "github-account" && p.id !== "slack-account");
          await route.fulfill({ response, json: [github, slack, ...rest] });
        });
        await page.reload();
        await page.getByRole("list", { name: "Connected accounts", exact: true }).waitFor();
      },
    })),
    {
      name: "artifacts",
      path: "/artifacts",
      act: async (page) => {
        await page.getByRole("heading", { name: "Artifacts", exact: true }).waitFor();
        await page.getByRole("searchbox", { name: "Search artifacts", exact: true }).waitFor();
        // The empty state is its title as text, not a heading. Nothing seeds an
        // artifact here: there is no model to seed one with.
        await page
          .getByRole("list", { name: "Artifacts", exact: true })
          .or(page.getByText("No artifacts yet", { exact: true }))
          .waitFor();
      },
    },
    {
      name: "settings",
      path: "/settings/appearance",
      act: async (page) => {
        await page.getByRole("heading", { name: "Appearance", exact: true }).waitFor();
      },
    },
    {
      // Generated records, not ones a run made: nothing seeds a break-glass read, so
      // both lists are answered here, as the two audit routes answer. The reads are
      // among the changes too, as the server returns them, and must show once.
      name: "audit",
      path: "/settings/audit",
      act: async (page) => {
        const at = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
        const generatedReads = [
          { subject: "ana", project: "Launch", route: "GET /api/projects/{name}", at: at(12) },
          {
            subject: "ana",
            project: "Launch",
            thread: ids.work.id,
            route: "GET /api/threads/{id}",
            at: at(95),
          },
        ];
        const change = (
          n: number,
          actor: string,
          action: string,
          resource: string,
          minutes: number,
          rest: Record<string, unknown> = {},
        ) => ({
          id: `generated-audit-${n}`,
          actor,
          at: at(minutes),
          action,
          resource,
          resource_id: `generated-${resource}-${n}`,
          scope: "workspace",
          outcome: "succeeded",
          ...rest,
        });
        const generatedChanges = [
          ...generatedReads.map((read, n) =>
            change(n, read.subject, "project.break_glass_read", "project", 0, {
              ...read,
              resource_id: read.project,
              scope: "project",
              rule: "projects:govern",
            }),
          ),
          change(2, "developer", "memory.edit", "memory", 31, {
            scope: "personal",
            before: { text: "Review the draft on Friday" },
            after: { text: "Review the draft on Monday" },
          }),
          change(3, "ana", "skill.publish", "skill", 48, {
            scope: "project",
            project: "Launch",
          }),
          change(4, "developer", "source.create", "source", 140, { outcome: "failed" }),
          change(5, "ana", "policy.action", "action_policy", 215, { outcome: "pending" }),
          change(6, "developer", "connection.connect", "credential", 380),
        ];
        await page.route(
          (url) => url.pathname === "/api/read-audit",
          (route) => route.fulfill({ json: { records: generatedReads } }),
        );
        await page.route(
          (url) => url.pathname === "/api/audit",
          (route) => route.fulfill({ json: { records: generatedChanges } }),
        );
        await page.reload({ waitUntil: "domcontentloaded" });
        const copy = defaultCopy.audit;
        await page.getByRole("heading", { name: copy.title, exact: true, level: 1 }).waitFor();
        const reads = page.getByRole("region", { name: defaultCopy.readAudit.title });
        const changes = page.getByRole("region", { name: copy.changes });
        const first = changes.getByRole("listitem").first();
        await first.getByRole("heading", { name: "Memory edit", exact: true }).waitFor();
        await reads.getByRole("listitem").first().waitFor();
        assert.equal(await reads.getByRole("listitem").count(), 2);
        assert.equal(await changes.getByRole("listitem").count(), 5, "A read is listed once");
        const fields = changes.getByRole("textbox", { name: copy.actor, exact: true });
        const apply = changes.getByRole("button", { name: copy.apply, exact: true });
        const filter = changes.getByRole("button", { name: copy.filter, exact: true });
        const viewport = page.viewportSize();
        assert.ok(viewport);
        // The filters fold in a phone's window (under 768), and in a column too narrow for
        // two fields side by side (under 26rem): the one a 768 window leaves beside the
        // sidebar and the settings list. Beside the default sidebar a 1024 window does not.
        if (viewport.width >= 1024) {
          await fields.waitFor();
          await apply.waitFor();
          await changes.getByRole("button", { name: copy.refresh, exact: true }).waitFor();
          await changes.getByRole("button", { name: copy.export, exact: true }).waitFor();
          assert.equal(await filter.count(), 0, "The filters are not folded");
          assert.equal(
            await changes.getByRole("button", { name: defaultCopy.more, exact: true }).count(),
            0,
            "Refresh and Export CSV are in the header, not under More",
          );
          const columns = await apply.evaluate(
            (button) =>
              getComputedStyle(button.closest("form") as HTMLFormElement).gridTemplateColumns,
          );
          assert.equal(
            columns.split(" ").length,
            viewport.width >= 1280 ? 4 : 2,
            "The filter row keeps its columns",
          );
          return;
        }
        // Folded, the header holds two controls and the first record is on the first screen.
        await filter.waitFor();
        await changes.getByRole("button", { name: defaultCopy.more, exact: true }).waitFor();
        assert.equal(await fields.count(), 0, "The filters are folded");
        for (const name of [copy.refresh, copy.export])
          assert.equal(
            await changes.getByRole("button", { name, exact: true }).count(),
            0,
            "Folded, Refresh and Export CSV are under More",
          );
        const box = await first.boundingBox();
        assert.ok(
          box && box.y + box.height <= viewport.height,
          "The first record is on the first screen",
        );
        // Apply Filters folds the fields again and hands focus back to Filter.
        await filter.click();
        await fields.waitFor();
        await apply.click();
        await fields.waitFor({ state: "hidden" });
        await filter.and(page.locator("button:focus")).waitFor();
        await filter.blur();
        await page.mouse.move(0, 0);
        await first.waitFor();
      },
    },
    {
      name: "session",
      path: session,
      act: async (page) => {
        await readySession(page);
        const controls = page
          .locator(".humagen-composer-row > button")
          .or(page.locator('[data-layer="usage-ring"]'));
        await page.locator('[data-layer="usage-ring"]').waitFor();
        const measure = (buttons: Element[]) => ({
          target: matchMedia("(pointer: coarse)").matches ? 44 : 32,
          buttons: buttons.map((button) => {
            const { width, height } = button.getBoundingClientRect();
            const icon = button.querySelector("svg")?.getBoundingClientRect();
            return { width, height, icon: icon && { width: icon.width, height: icon.height } };
          }),
        });
        const geometry = await controls.evaluateAll(measure);
        assert.ok(geometry.buttons.length >= 3, "Compose and usage controls are visible");
        for (const { width, height, icon } of geometry.buttons) {
          assert.equal(width, geometry.target, "Composer controls share a target width");
          assert.equal(height, geometry.target, "Composer controls share a target height");
          if (icon)
            assert.deepEqual(icon, { width: 18, height: 18 }, "Composer icons share a size");
        }
        const mode = page.getByRole("button", { name: /^Approval mode: / });
        assert.equal(await mode.count(), 1, "the composer has one approval mode button");
        assert.match((await mode.innerText()).trim(), /^(Manual|Auto)$/);
        const { target, buttons } = await mode.evaluateAll(measure);
        const [button] = buttons;
        assert.ok(button);
        assert.equal(button.height, target, "the mode matches the other controls' height");
        assert.ok(button.width >= target, "the mode has a full hit target");
        assert.equal(button.icon, undefined, "the mode button shows only its name");
        // An answer shows its steps and called agents in itself: nothing under it opens them again.
        assert.equal(
          await page.getByTestId("worked").count(),
          0,
          "no activity control under an answer",
        );
      },
    },
    // DES-093: who answers a session's untagged messages, as quiet text under the composer.
    {
      name: "composer-who-answers",
      path: `/messages/${ids.whoAgent.id}`,
      act: async (page) => {
        await readySession(page);
        await whoAnswers(page, "@screens-writer answers").click();
        const menu = page.getByRole("menu", { name: defaultCopy.whoAnswers.label, exact: true });
        await menu.getByRole("menuitemradio", { name: /Agents decide/ }).waitFor();
        await menu.locator("[data-hand-to]").first().waitFor();
      },
    },
    {
      name: "composer-who-answers-decide",
      path: `/messages/${ids.whoDecide.id}`,
      act: async (page) => {
        await readySession(page);
        await whoAnswers(page, defaultCopy.whoAnswers.decide).waitFor();
      },
    },
    {
      name: "composer-who-answers-named",
      path: `/messages/${ids.whoNamed.id}`,
      act: async (page) => {
        await readySession(page);
        await whoAnswers(page, defaultCopy.whoAnswers.named).waitFor();
        await page.locator("[data-unanswered]").first().waitFor();
        await page.locator('[data-who-answers-change="named"]').waitFor();
      },
    },
    {
      name: "composer-post-only",
      path: `/messages/${ids.whoAgent.id}`,
      act: async (page) => {
        await readySession(page);
        await whoAnswers(page, "@screens-writer answers").click();
        await page
          .getByRole("menuitemcheckbox", { name: new RegExp(defaultCopy.whoAnswers.postOnly) })
          .click();
        await whoAnswers(page, defaultCopy.whoAnswers.postOnlyOn).waitFor();
      },
    },
    {
      name: "session-handoff",
      path: `/messages/${ids.handedOff.id}`,
      act: async (page) => {
        await readySession(page);
        await page.locator('[data-handoff="screens-reader"]').waitFor();
        await whoAnswers(page, "@screens-reader answers").waitFor();
      },
    },
    {
      name: "sidebar-sources",
      path: session,
      // DES-054: where each session came from, pinned, selected and hovered rows,
      // with keyboard focus on the conversation beside them.
      act: async (page) => {
        await readySession(page);
        await dressSources(page, ids.work.id);
        await assertSources(page);
        await hoverState(page);
        await previewReason(page);
        if ((page.viewportSize()?.width ?? 0) >= 768) {
          await focusLog(page);
          await assertCalmFocus(page);
        }
        await hoverRow(page);
      },
    },
    {
      name: "sidebar-resized",
      path: session,
      // The sidebar's edge dragged 48px wider; on a phone it stays a drawer.
      act: async (page) => {
        await readySession(page);
        await dressSources(page, ids.work.id);
        await resizeSidebar(page);
        await page.evaluate(() => localStorage.removeItem("humagen.sidebar.width"));
      },
    },
    {
      name: "session-log-focus",
      path: session,
      act: async (page) => {
        await readySession(page);
        await focusLog(page);
        await assertCalmFocus(page);
      },
    },
    {
      name: "session-menu",
      path: session,
      act: async (page) => {
        await readySession(page);
        await page.locator('h1 button[aria-haspopup="menu"]').click();
        const menu = page.getByRole("menu", { name: "Session actions", exact: true });
        await menu.getByRole("menuitem", { name: "Rename", exact: true }).waitFor();
        await menu.getByRole("menuitem", { name: "Archive", exact: true }).waitFor();
      },
    },
    {
      name: "session-feedback",
      path: session,
      act: async (page) => {
        await readySession(page);
        const answer = page
          .getByRole("article", { name: "Screens Writer message", exact: true })
          .last();
        await answer.click({ position: { x: 4, y: 4 } });
        const down = answer.getByRole("button", { name: "Not helpful", exact: true }).last();
        if ((await down.getAttribute("aria-pressed")) === "true") {
          await down.click();
          await page.waitForFunction(
            (el) => el?.getAttribute("aria-pressed") === "false",
            await down.elementHandle(),
          );
        }
        await down.click();
        const dialog = page.getByRole("dialog", { name: "What went wrong?", exact: true });
        await dialog.getByRole("button", { name: "Incomplete", exact: true }).click();
        await dialog.getByRole("textbox").fill("Include the owner and the next review date.");
      },
    },
    {
      // Sources, Steps and Sessions left the drawer: the conversation shows them in place.
      name: "session-details-files",
      path: `${session}?panel=files`,
      act: filesReady,
    },
    {
      // DES-093: a session's own memory, in its Details.
      name: "session-details-memory",
      path: `${session}?panel=details`,
      act: (page) => memoryReady(page, session),
    },
    {
      name: "session-approval",
      path: `/messages/${ids.approval.id}`,
      act: async (page) => {
        await readySession(page);
        await page.getByRole("button", { name: "Ask a Question", exact: true }).first().waitFor();
        await page
          .getByRole("button", { name: /^Approve(?::|$)/ })
          .first()
          .waitFor();
      },
    },
    {
      name: "session-review",
      path: `/messages/${ids.review.id}`,
      act: async (page) => {
        await readySession(page);
        await page.getByText(REVIEW_TITLE, { exact: true }).waitFor();
        await page.getByText(FINDING_TITLE, { exact: true }).waitFor();
        assert.equal(await page.getByText('"format"', { exact: true }).count(), 0);
      },
    },
  ];
}

/** The Side Thread sheet over a shared session, and a side thread opened from it. */
function sideThreadScreens(shared: string, side: string): SessionScreen[] {
  const words = defaultCopy.sideThread;
  return [
    {
      name: "side-thread-sheet",
      path: `/messages/${shared}?side=1`,
      act: async (page) => {
        await readySession(page);
        const sheet = page.getByRole("dialog", { name: words.title, exact: true });
        await sheet.getByRole("option", { name: "screens-writer" }).waitFor({ state: "attached" });
        await sheet.getByLabel(words.message).fill(SIDE_ASK);
      },
    },
    {
      name: "side-thread",
      path: `/messages/${side}`,
      act: async (page) => {
        await readySession(page);
        await page.getByText(words.only, { exact: true }).waitFor();
        await page.getByRole("link", { name: words.from, exact: true }).waitFor();
      },
    },
  ];
}
