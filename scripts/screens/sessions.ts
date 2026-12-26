import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import type { Locator, Page } from "playwright-core";
import { defaultCopy } from "../../packages/components/src/copy.ts";
import { peopleScreens } from "./people.ts";
import { assertSelectionBar, topOf } from "./selection.ts";
import {
  ALERT_TITLE,
  FINDING_TITLE,
  REVIEW_TITLE,
  type SessionFixtures,
  SHARED_FILES,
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

const DETAILS = /^Details(, \d+ waiting for you)?(, \d+ working)?$/;

async function readySession(page: Page): Promise<void> {
  await composer(page).waitFor();
  // The Details button says how many agents work or wait ("Details, 1 waiting for you, 1 working").
  await page.getByRole("button", { name: DETAILS }).waitFor();
}

/**
 * An agent that waits on the reader (DES-097, DES-184): Details says so and
 * lists it, nothing stands over the prompt bar for it, a still ring stops it
 * in both places, and its row goes to the question, over which no pane is left
 * where Details covers the conversation.
 */
async function assertLiveAgent(page: Page): Promise<void> {
  const details = page.getByRole("button", { name: "Details, 1 waiting for you", exact: true });
  await details.click();
  const list = page.getByRole("region", { name: "In progress", exact: true });
  await list.getByRole("button", { name: /Needs approval$/ }).waitFor();
  await list.getByRole("button", { name: "Stop Screens Approval", exact: true }).waitFor();
  const covers = (page.viewportSize()?.width ?? 0) < 1024;
  await list.getByRole("button", { name: /Needs approval$/ }).click();
  if (covers) await list.waitFor({ state: "hidden" });
  await page.waitForFunction(
    () => !!document.activeElement?.closest("[data-docked] [data-turn-id]"),
  );
  if (!covers) await details.click();
  await list.waitFor({ state: "hidden" });
  const answer = page.getByRole("article", { name: "Screens Approval message", exact: true });
  const ring = answer.locator('[data-aui="stop-ring"]');
  assert.equal(await ring.count(), 1, "The agent that waits can be stopped from its own mark");
  assert.equal(
    await ring.evaluate((el) => getComputedStyle(el).animationName),
    "none",
    "What waits on a person never moves",
  );
}

/**
 * An answer under an agent's name is two columns (DES-182): every shape that
 * starts a line is centred under the agent's picture, all the words start under
 * its name, and its time ends where the answer does.
 */
async function assertAnswerColumns(page: Page): Promise<void> {
  const answers = page.locator("article.aui-voice:has(> div > header)");
  await answers.first().waitFor();
  const measured = await answers.evaluateAll((all) =>
    all.map((answer) => {
      const box = (el: Element | null | undefined) => el?.getBoundingClientRect();
      const middle = (el: Element | null | undefined) => {
        const b = box(el);
        return b ? b.left + b.width / 2 : Number.NaN;
      };
      const start = (el: Element) => {
        const words = document.createRange();
        words.selectNodeContents(el);
        return words.getBoundingClientRect().left;
      };
      const header = answer.querySelector(":scope > div > header");
      const name = header?.querySelector(".font-semibold");
      const seen = (el: Element) => el.getClientRects().length > 0;
      return {
        picture: middle(header?.querySelector("svg")),
        name: name ? start(name) : Number.NaN,
        shapes: [...answer.querySelectorAll(".aui-mark, .aui-decision-mark")]
          .filter(seen)
          .map((el) => middle(el.querySelector("svg"))),
        words: [
          ...answer.querySelectorAll(
            ".aui-says > *:first-child p, .aui-mark + *, .aui-decision-heading strong",
          ),
        ]
          .filter((el) => seen(el) && el.textContent?.trim())
          .map((el) => ({ text: el.textContent?.trim().slice(0, 40), left: start(el) })),
        end: box(answer)?.right,
        time: box(header?.querySelector('[data-aui="message-time"]'))?.right,
      };
    }),
  );
  for (const { picture, name, shapes, words, end, time } of measured) {
    for (const x of shapes)
      assert.ok(Math.abs(x - picture) <= 1.5, `a shape at ${x} under a picture at ${picture}`);
    for (const { text, left } of words)
      assert.ok(Math.abs(left - name) <= 1.5, `"${text}" starts at ${left}, the name at ${name}`);
    if (time !== undefined)
      assert.ok(Math.abs(time - (end ?? 0)) <= 1, `the time ends at ${time}, the answer at ${end}`);
  }
  assert.ok(
    measured.some(({ words }) => words.length > 0),
    "an answer has words to measure",
  );
}

/**
 * An answer's work is one line between its first words and what it came to
 * (DES-183). Both suites use the same multi-step plan. Leave the work
 * open so the legacy timeline can inspect its calls and file links.
 */
export async function openPlanWork(answer: Locator): Promise<Locator> {
  const work = answer.getByTestId("step-group");
  assert.equal(await work.count(), 1, "one line of work");
  const inOrder = async (parts: string[]) => {
    const text = (await answer.innerText()).replace(/\s+/g, " ");
    let from = 0;
    for (const part of parts) {
      const at = text.indexOf(part, from);
      assert.ok(at >= 0, `"${part}" comes next in "${text}"`);
      from = at + part.length;
    }
  };
  await inOrder(["I'll draft the plan", "Updated plan.md, read 2 files", "The plan now keeps"]);
  assert.equal(await answer.getByText("The draft is there.").count(), 0, "remarks have folded");
  assert.ok(((await work.boundingBox())?.height ?? 0) <= 48, "folded work is one line high");
  await work.getByRole("button", { expanded: false }).first().click();
  await answer.getByText("The draft is there.").waitFor();
  await inOrder([
    "Wrote plan.md",
    "The draft is there.",
    "File read plan.md",
    "File list",
    "The owner is missing",
    "Updated plan.md",
    "The plan now keeps",
  ]);
  return work;
}

async function assertOneLineOfWork(page: Page): Promise<void> {
  const answer = page.getByRole("article", { name: "Screens Writer message", exact: true });
  const work = await openPlanWork(answer);
  await work.getByRole("button", { expanded: true }).first().click();
  await answer.getByText("The draft is there.").waitFor({ state: "detached" });
}

/**
 * Folding the sidebar's sessions passes through heights between open and shut
 * (DES-181). Only a browser can say so: a DOM test sees the ends alone, and a
 * time misread from the stylesheet or a list that may not shrink still jumps.
 */
async function foldEases(page: Page): Promise<void> {
  // A phone keeps its sidebar in a drawer.
  if ((page.viewportSize()?.width ?? 0) < 1024) return;
  await page.emulateMedia({ reducedMotion: "no-preference" });
  const heights = await page.evaluate(async () => {
    const section = document.querySelector("li[data-glide]")?.closest("section");
    const rows = section?.querySelector("ul");
    const heading = section?.querySelector<HTMLElement>("[data-fold]");
    if (!rows || !heading) return [];
    const seen: number[] = [];
    const follow = async () => {
      const from = performance.now();
      while (performance.now() - from < 500) {
        await new Promise(requestAnimationFrame);
        const height = Math.round(rows.getBoundingClientRect().height);
        if (seen.at(-1) !== height) seen.push(height);
      }
    };
    heading.click();
    await follow();
    heading.click();
    await follow();
    return seen;
  });
  // Every other screen is drawn with motion reduced, on this same page.
  await page.emulateMedia({ reducedMotion: "reduce" });
  const between = heights.filter((h) => h > 0 && h < Math.max(...heights));
  assert.ok(between.length > 4, `The Sessions list folds in steps, not at once: ${heights}`);
}

async function assertComposerFooterAlignment(page: Page): Promise<void> {
  const footer = page.locator('[data-layer="composer-footer"]');
  const notice = footer.locator('[data-layer="ai-notice"]');
  const meter = footer.locator('[data-layer="usage-meter"]');
  if ((page.viewportSize()?.width ?? 0) < 768) {
    assert.equal(await notice.isVisible(), false, "The notice stays in the phone menu");
    assert.equal(await meter.isVisible(), false, "Context is in Details");
    assert.equal(await footer.boundingBox(), null, "No blank context row");
    return;
  }
  await meter.waitFor();
  const [prompt, usage] = await Promise.all([
    page.locator('form[aria-label="Message"]').boundingBox(),
    meter.boundingBox(),
  ]);
  assert.ok(prompt && usage);
  await notice.waitFor();
  const disclaimer = await notice.boundingBox();
  assert.ok(disclaimer && disclaimer.y >= prompt.y + prompt.height - 1);
  if (prompt.width < 368) {
    assert.ok(disclaimer.y >= usage.y + usage.height - 1, "A narrow pane keeps separate rows");
    return;
  }
  assert.ok(
    Math.abs(disclaimer.y + disclaimer.height / 2 - (usage.y + usage.height / 2)) <= 1,
    "The notice and context meter share the same vertical center",
  );
  assert.ok(usage.x - (disclaimer.x + disclaimer.width) >= 11, "The meter has its own space");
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
  await browser.getByRole("button", { name: "plan.md", exact: true }).click();
  // A page to read opens as one; Edit has the file as it was written.
  await panel.getByRole("button", { name: defaultCopy.workspaceFiles.edit, exact: true }).click();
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
  if ((page.viewportSize()?.width ?? 0) >= 1024) await assertComposerFooterAlignment(page);
}

/**
 * DES-076: from 1024px a session's pane has one width for every tab. Opens
 * Details, then each tab its strip offers, then the Workspace's files from ⋮,
 * and checks that neither the pane nor the conversation moves. Ends on
 * Changes, the state captured. Under 1024px the pane is a sheet over the page.
 */
async function paneTabsReady(page: Page): Promise<void> {
  await readySession(page);
  await page.getByTestId("session-panel").first().waitFor();
  if ((page.viewportSize()?.width ?? 0) < 1024) return;
  // The dock eases to its width: wait until two reads 100ms apart agree.
  const measure = async () => {
    await page.evaluate(() => {
      (globalThis as { lastDock?: number }).lastDock = undefined;
    });
    await page.waitForFunction(
      () => {
        const g = globalThis as { lastDock?: number };
        const dock = document.querySelector(".humagen-inspector-dock");
        const width = dock?.getBoundingClientRect().width ?? 0;
        const same = width > 0 && width === g.lastDock;
        g.lastDock = width;
        return same;
      },
      undefined,
      { polling: 100 },
    );
    return page.evaluate(() => {
      const width = (selector: string) =>
        Math.round(document.querySelector(selector)?.getBoundingClientRect().width ?? 0);
      return {
        pane: width(".humagen-inspector-dock > .humagen-inspector[open]"),
        conversation: width("[data-docked]"),
        strip: [...document.querySelectorAll("[data-pane-tab]")]
          .slice(0, 5)
          .map((tab) => tab.getAttribute("data-pane-tab"))
          .join(" "),
      };
    });
  };
  const first = await measure();
  assert.match(first.strip, /^details files changes artifacts/, "the pane's strip starts the same");
  assert.ok(first.pane >= 320, "the pane is docked beside the conversation");
  for (const view of ["files", "artifacts", "changes", "computers", "new"]) {
    // The computer is there only for a session whose reader may use one.
    const tab = page.locator(`[data-pane-tab="${view}"]`);
    if (!(await tab.count())) continue;
    await tab.first().click();
    await page.waitForURL((url) =>
      view === "files" || view === "artifacts"
        ? url.searchParams.get("panel") === "files"
        : url.searchParams.get("bench") === view,
    );
    assert.deepEqual(
      await measure(),
      first,
      `${view} keeps the pane, the conversation and the strip`,
    );
  }
}

/** A bounded acceptance set. Every state is captured at each configured width and theme. */
/** Details at rest. The fixture's model reports no window, so how full it is is answered in the browser. */
async function detailsReady(page: Page): Promise<void> {
  await page.route(/\/api\/v1\/sessions\/[^/]+\/usage$/, async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    body.context = {
      run: body.context?.run ?? "",
      agent: "screens-writer",
      model: "screens-model",
      tokens: 66_560,
      window: 128_000,
    };
    body.compaction = { status: "ready" };
    await route.fulfill({ response, json: body });
  });
  await page.reload();
  await readySession(page);
  const details = page.getByTestId("session-panel").first();
  // A phone's header has the reading, so its Details does not repeat it.
  const phone = (page.viewportSize()?.width ?? 0) < 768;
  await (phone
    ? details.getByTestId("panel-memory")
    : details.getByRole("meter", { name: "Context" })
  ).waitFor();
  await page.evaluate(() => document.fonts.ready);
}

/** The window a row of Details or of a project opens, showing one of its lines whole. */
async function listWindowReady(page: Page, title: string, line: RegExp): Promise<void> {
  const over = page.getByRole("dialog", { name: title, exact: true });
  await over.getByRole("navigation", { name: title }).getByRole("button", { name: line }).click();
  await over.getByTestId("list-window-detail").waitFor();
  // The window has its size before its lists are read, and nothing in it is cut off sideways.
  const cut = await over.evaluate((el) => el.scrollWidth - el.clientWidth);
  assert.ok(cut <= 1, `${title} is ${cut}px wider than its window`);
  await page.evaluate(() => document.fonts.ready);
}

/**
 * A session's Memory, in the window its row in Details opens. Two notes are kept
 * through the session's real memory route; a proposal to change one, which only
 * the memory agent makes, and the other's correction are added in the browser.
 */
async function memoryReady(page: Page, session: string): Promise<void> {
  await readySession(page);
  const row = page.getByTestId("panel-memory");
  const details = page.getByTestId("session-panel").first();
  await details.waitFor();
  await page.locator('[data-section="environment"]').first().waitFor();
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
  // The console reads the notes at their v1 path.
  await page.route(new RegExp(`/api/v1/sessions/${id}/memory$`), async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    const kept = (words: RegExp) => body.notes.find((n: { text: string }) => words.test(n.text));
    const launch = kept(/launch on November 12/);
    if (launch) launch.edited_at = new Date(Date.parse(launch.at) + 60_000).toISOString();
    body.notes.push({
      id: "m_screens_proposal",
      text: "The developer owns the briefing; review the draft with Lena on Friday.",
      replaces: kept(/with Lena on Monday/)?.id,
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
  // A row that says what waits, and a window with a yes or a no for the proposed memory.
  await row.getByText("1 to review").waitFor();
  await row.click();
  await listWindowReady(page, "Memory", /with Lena on Friday/);
  await page
    .getByRole("dialog", { name: "Memory", exact: true })
    .getByRole("button", { name: /^Approve/ })
    .waitFor();
}

/** The same window at a kept memory, with what happened to it open under its words. */
async function memoryHistoryReady(page: Page, session: string): Promise<void> {
  await memoryReady(page, session);
  const back = page.getByRole("button", { name: "Back to Memory", exact: true });
  if (await back.isVisible()) await back.click();
  await listWindowReady(page, "Memory", /launch on November 12/);
  await page.getByRole("button", { name: "History", exact: true }).click();
  await page.getByTestId("memory-history").getByText("Changed", { exact: true }).waitFor();
}

/** A session's Instructions, in the window its row in Details opens: the answering agent's, or a phone's list. */
async function instructionsReady(page: Page): Promise<void> {
  await readySession(page);
  await page.getByTestId("session-panel").first().waitFor();
  await page.getByTestId("panel-instructions").click();
  await listWindowReady(page, "Instructions", /Screens Writer/);
  const back = page.getByRole("button", { name: "Back to Instructions", exact: true });
  // A phone shows the list or the chosen one; its list is what this state shows there.
  if (await back.isVisible()) await back.click();
}

const SUGGESTED =
  "The launch is Tuesday, November 12. Marketing has booked the press slot, so the date holds.";

/**
 * Suggested memories in a list, each with its Decline and Approve (DES-177).
 * Only the memory agent makes one, so the notes are answered in the browser.
 * The words are read whole and keep their width: where the answers do not fit
 * beside them, they stand under them, at the end.
 */
async function suggestedMemoriesReady(page: Page, notes: RegExp): Promise<void> {
  const note = (id: string, text: string, status: string, kind: string) => ({
    id,
    text,
    status,
    kind,
    source: "consolidated",
    source_name: "Launch planning",
    at: new Date(Date.now() - 86_400_000).toISOString(),
  });
  await page.route(notes, (route) =>
    route.request().method() === "GET"
      ? route.fulfill({
          json: {
            notes: [
              note("m_screens_1", SUGGESTED, "pending", "decision"),
              note("m_screens_2", "Prefers short answers.", "pending", "preference"),
              note(
                "m_screens_3",
                "Lena reviews every draft before it goes out.",
                "approved",
                "fact",
              ),
            ],
          },
        })
      : route.continue(),
  );
  await page.reload({ waitUntil: "domcontentloaded" });
  const approve = page.getByRole("button", { name: `Approve: ${SUGGESTED}`, exact: true });
  await approve.waitFor();
  await approve.scrollIntoViewIfNeeded();
  await page.evaluate(() => document.fonts.ready);
  const words = page.getByText(SUGGESTED, { exact: true }).first();
  const row = page.locator("li").filter({ has: approve });
  const [text, line, yes] = await Promise.all([
    words.boundingBox(),
    row.boundingBox(),
    approve.boundingBox(),
  ]);
  assert.ok(text && line && yes);
  assert.ok(
    text.width >= Math.min(260, line.width * 0.7),
    `A suggested memory has ${Math.round(text.width)}px of a ${Math.round(line.width)}px row`,
  );
  assert.equal(
    await words.evaluate((el) => el.scrollHeight > el.clientHeight + 1 && el.clientHeight > 0),
    false,
    "A suggested memory is not cut short",
  );
  assert.ok(line.x + line.width - yes.x - yes.width <= 16, "Approve stands at the end of the row");
}

export function sessionScreens(ids: SessionFixtures): SessionScreen[] {
  const session = `/messages/${ids.work.id}`;
  return [
    // A shared session's menu.
    {
      name: "session-shared",
      path: `/messages/${ids.shared.id}`,
      act: async (page) => {
        await readySession(page);
        await page.getByRole("button", { name: "Session actions", exact: true }).click();
        await page.getByRole("menu", { name: "Session actions" }).waitFor();
      },
    },
    ...peopleScreens,
    ...computerScreens(ids.shared.id),
    ...(ids.side ? sideThreadScreens(ids.shared.id, ids.side) : []),
    // Share offers #pricing, restricted to its members; before restricted channels, open.
    {
      name: "share-restricted-channel",
      path: `/messages/${ids.draft}?share=1`,
      act: async (page) => {
        const channel = page.locator('select:has(option[value="pricing"])');
        await channel.waitFor();
        await channel.selectOption("pricing");
      },
    },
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
        // One line says what happened, and its ⋮ what to do about it.
        const [short = ""] = defaultCopy.runFailure.because.max_iterations.split(/(?<=\.) /);
        await page.getByText(short, { exact: true }).first().waitFor();
        // Asked again it would run out of steps again, so there is no Retry on the line.
        const line = page.getByRole("region", { name: defaultCopy.status.failed, exact: true });
        const retry = line.getByRole("button", { name: defaultCopy.retry, exact: true });
        if (await retry.count())
          throw new Error("A run that failed at its step limit offers Retry, which cannot help");
        await assertAnswerColumns(page);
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
        // Each file shows what it looks like: the picture itself, and a text file's first line.
        const drawn = uploads.locator('[data-thumb="image"] img');
        await drawn.waitFor();
        await page.waitForFunction(
          (img) => img instanceof HTMLImageElement && img.complete && img.naturalWidth > 0,
          await drawn.elementHandle(),
        );
        await uploads.getByText("Developer owns the briefing.").waitFor();
        await uploads.getByText("launch-notes.txt", { exact: true }).waitFor();
        // Pressed, the picture opens whole, with its download beside it.
        await uploads.getByRole("button", { name: "Open capture.png" }).click();
        const dialog = page.getByRole("dialog", { name: "capture.png" });
        await dialog.getByRole("img", { name: "capture.png" }).waitFor();
        const [download] = await Promise.all([
          page.waitForEvent("download"),
          dialog.getByRole("link", { name: "Download" }).click(),
        ]);
        assert.equal(download.suggestedFilename(), "capture.png");
        await dialog.getByRole("button", { name: "Close" }).click();
        await dialog.waitFor({ state: "hidden" });
      },
    },
    {
      // Every kind of file shows what is in it: a Word file, a sheet and slides
      // by their first lines, and a PDF by its first page, all read in the browser.
      name: "session-file-previews",
      path: `/messages/${ids.shared.id}`,
      act: async (page) => {
        await readySession(page);
        const uploads = page.getByRole("list", { name: defaultCopy.details.used.uploads }).first();
        await uploads.scrollIntoViewIfNeeded();
        const [plan = "", sheet = "", slides = "", pdf = ""] = SHARED_FILES;
        const card = (name: string) => uploads.getByRole("button", { name: `Open ${name}` });
        for (const name of [plan, sheet, slides])
          await card(name)
            .locator('[data-thumb="text"]')
            .filter({ hasText: /\w{3,}/ })
            .waitFor();
        await card(pdf).locator('[data-thumb="image"] img').waitFor();
        // Pressed, the Word file opens as its words.
        await card(plan).click();
        const dialog = page.getByRole("dialog", { name: plan });
        await dialog.getByText("Recommendation", { exact: true }).waitFor();
        await dialog.getByRole("button", { name: "Close" }).click();
        await dialog.waitFor({ state: "hidden" });
        await uploads.scrollIntoViewIfNeeded();
      },
    },
    {
      // A PDF opens as its pages, on a phone too.
      name: "session-file-pdf",
      path: `/messages/${ids.shared.id}`,
      act: async (page) => {
        await readySession(page);
        const pdf = SHARED_FILES.find((name) => name.endsWith(".pdf")) ?? "";
        await page.getByRole("button", { name: `Open ${pdf}` }).click();
        const first = page
          .getByRole("dialog", { name: pdf })
          .getByRole("listitem", { name: /^Page 1 of / });
        // Its words are there for a reader who cannot see the page.
        await first.getByText(/Recommendation/).waitFor({ state: "attached" });
        await page.waitForFunction(
          (canvas) => {
            if (!(canvas instanceof HTMLCanvasElement)) return false;
            const drawn = canvas.getContext("2d")?.getImageData(0, 0, canvas.width, canvas.height);
            return (
              !!drawn &&
              drawn.data.some((value, i) => i % 4 !== 3 && value < 128 && drawn.data[i | 3] === 255)
            );
          },
          await first.locator("canvas").elementHandle(),
        );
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
      // Two scans read at once: a fax page and a JPEG 2000 one, each of which needs
      // a decoder of its own and is a blank page without it.
      name: "composer-file-previews",
      path: "/",
      act: async (page) => {
        await composer(page).waitFor();
        const scans = ["signed-quote.pdf", "receipt.pdf"];
        await page.locator('input[type="file"]').setInputFiles(
          scans.map((name) => ({
            name,
            mimeType: "application/pdf",
            buffer: readFileSync(new URL(`scans/${name}`, import.meta.url)),
          })),
        );
        const files = page.getByRole("list", { name: "Attached files" }).getByRole("listitem");
        for (const name of scans) {
          const picture = files.filter({ hasText: name }).locator('[data-thumb="image"] img');
          await picture.waitFor();
          const inked = await picture.evaluate(async (img) => {
            if (!(img instanceof HTMLImageElement)) return false;
            await img.decode();
            const canvas = document.createElement("canvas");
            canvas.width = img.naturalWidth;
            canvas.height = img.naturalHeight;
            const pen = canvas.getContext("2d");
            pen?.drawImage(img, 0, 0);
            const seen = pen?.getImageData(0, 0, canvas.width, canvas.height).data ?? [];
            return seen.some((value, i) => i % 4 === 0 && value < 128 && seen[i + 3] === 255);
          });
          assert.ok(inked, `${name} shows its first page, not a blank one`);
        }
      },
    },
    {
      name: "new",
      path: "/",
      act: async (page) => {
        await composer(page).waitFor();
        const width = page.viewportSize()?.width ?? 0;
        await page.evaluate(() => document.fonts.ready);
        if (width >= 768) {
          const project = page.getByRole("button", { name: /^Project:/ });
          await project.waitFor();
          const greeting = await page.getByRole("heading", { level: 1 }).boundingBox();
          const form = await page.getByRole("form", { name: "Message" }).boundingBox();
          const stage = await page.locator(".humagen-home-stage").boundingBox();
          assert.ok(greeting && form && stage);
          // From a tablet up, the mark, the greeting and the prompt are one group a
          // little above the middle; a phone keeps the prompt at the lower edge.
          const gap = form.y - greeting.y - greeting.height;
          assert.ok(gap >= 24, "The greeting has room above the prompt");
          assert.ok(gap < 96, "The prompt sits with the greeting");
          assert.ok(
            (greeting.y + form.y + form.height) / 2 < stage.y + stage.height / 2,
            "The greeting and the prompt sit above the middle",
          );
          assert.ok(Math.abs(greeting.x + greeting.width / 2 - form.x - form.width / 2) <= 1);
          await project.click();
          const pane = page.getByRole("dialog", { name: defaultCopy.chat.menu });
          await pane.waitFor();
          const paneBounds = await pane.boundingBox();
          const scopeBounds = await project.boundingBox();
          const height = page.viewportSize()?.height ?? 0;
          assert.ok(paneBounds && scopeBounds);
          // The + menu opens on the side of the prompt with more room (ComposerPaneMenu),
          // clear of the scope it opened from and inside the window.
          const scopeBottom = scopeBounds.y + scopeBounds.height;
          assert.ok(scopeBounds.y >= form.y + form.height);
          const opensUp = form.y > height - scopeBottom;
          assert.ok(
            opensUp
              ? paneBounds.y + paneBounds.height <= form.y + 1
              : paneBounds.y >= scopeBottom - 1,
            `The project menu opens ${opensUp ? "above the prompt" : "below the scope"}`,
          );
          assert.ok(
            paneBounds.y >= 0 && paneBounds.y + paneBounds.height <= height + 1,
            "The project menu stays inside the window",
          );
          await project.click();
          await pane.waitFor({ state: "hidden" });
          return;
        }
        const shortcut = page.locator("[data-composer-context]:visible").first();
        await shortcut.waitFor();
        const bounds = await shortcut.boundingBox();
        const form = await page.getByRole("form", { name: "Message" }).boundingBox();
        assert.ok(
          bounds && form && Math.abs(bounds.x - form.x) <= 1,
          "Context starts at the composer’s left edge",
        );
        assert.ok(bounds.y >= form.y + form.height, "Context sits below the prompt");
        if (width < 390) return;
        const alignment = await composer(page).evaluate((field) => {
          const rect = field.getBoundingClientRect();
          const style = getComputedStyle(field);
          const text = rect.top + parseFloat(style.paddingTop) + parseFloat(style.lineHeight) / 2;
          return [...(field.parentElement?.querySelectorAll("button") ?? [])]
            .filter((b) => b.offsetWidth)
            .map((button) => {
              const bounds = button.getBoundingClientRect();
              return {
                name: button.getAttribute("aria-label"),
                offset: bounds.top + bounds.height / 2 - text,
              };
            });
        });
        assert.ok(alignment.length >= 2, "Idle actions are visible");
        for (const control of alignment)
          assert.ok(
            Math.abs(control.offset) <= 1,
            `${control.name} is ${control.offset}px off center`,
          );
      },
    },
    {
      name: "home-skills",
      path: "/",
      act: async (page) => {
        const field = composer(page);
        await field.waitFor();
        await page.route("**/api/v1/skills?**", (route) =>
          route.fulfill({
            json: {
              skills: [
                {
                  name: "review-change",
                  description: "Check a change before publishing",
                  from: "",
                },
              ],
            },
          }),
        );
        await page.reload();
        await field.fill("Review this draft");
        const picker = page.getByRole("dialog", { name: defaultCopy.chat.menu });
        // Skills are a row of + at every width: no separate control sits above the prompt.
        await page.getByRole("button", { name: defaultCopy.chat.plus, exact: true }).click();
        await picker
          .getByRole("button", { name: defaultCopy.chat.picker.skills, exact: true })
          .click();
        const search = picker.getByRole("searchbox", { name: defaultCopy.chat.picker.findSkill });
        await search.fill("change");
        await search.press("Enter");
        await page.waitForFunction(
          () =>
            (document.getElementById("composer-input") as HTMLTextAreaElement)?.value ===
            "/review-change Review this draft",
        );
        assert.equal(new URL(page.url()).pathname, "/");
        await field.fill("/review-change Review this draft /");
        await field.press("End");
        const command = page.getByRole("option", { name: /review-change/ });
        await command.waitFor();
        assert.equal(await command.getAttribute("aria-disabled"), "true");
        const bounds = await command.boundingBox();
        const composerBounds = await field.boundingBox();
        assert.ok(
          bounds && composerBounds && bounds.y < composerBounds.y,
          "Commands open above the dock",
        );
      },
    },
    {
      name: "home-next-actions",
      path: "/",
      act: async (page) => {
        const origin = new URL(page.url()).origin;
        const me = await (await page.request.get(`${origin}/api/me`)).json();
        const branding = await (await page.request.get(`${origin}/api/branding`)).json();
        await page.route("**/api/v1/runs", async (route) => {
          const response = await route.fetch();
          const body = await response.json();
          const source = body.runs.find(
            (run: { thread: string; parent?: string; status: string }) =>
              run.thread === ids.work.id && !run.parent && run.status === "completed",
          );
          assert.ok(source, "the suggestion has a readable source run");
          body.runs = [
            {
              ...source,
              agent: branding.entry_agent,
              actor: { id: me.principal.subject, user: me.principal.subject },
              outcome: {
                kind: "recommendation",
                summary: "The plan has an owner and a review date.",
                next_action: "Confirm the launch briefing with the owner.",
              },
            },
          ];
          await route.fulfill({ response, json: body });
        });
        await page.reload();
        const preview = page
          .locator("summary")
          .filter({ hasText: defaultCopy.home.suggestedActions });
        await preview.click();
        await page.getByRole("button", { name: defaultCopy.home.draftAction }).waitFor();
        // A next step is dismissed from its ⋯ (RFC 0019 slice 6).
        await page.getByRole("button", { name: defaultCopy.home.stepMore }).waitFor();
      },
    },
    {
      name: "navigation",
      path: "/",
      act: async (page) => {
        const opener = page.getByRole("button", { name: /^Open sidebar/ });
        if (await opener.isVisible()) await opener.click();
        const sections = page.getByRole("navigation", { name: "Sections", exact: true });
        if (
          (await page.getByTestId("drawer-button").count()) &&
          (page.viewportSize()?.width ?? 0) < 768
        ) {
          const drawer = page.getByRole("complementary", { name: "Navigation" });
          await drawer.waitFor();
          assert.equal((await drawer.boundingBox())?.width, page.viewportSize()?.width);
          await sections.getByRole("link", { name: "Customize", exact: true }).click();
          await drawer.waitFor({ state: "hidden" });
          await page.waitForURL("**/agents");
          // Customize's tabs fill the bar, so the way back to the drawer is the tab bar's Sessions.
          const places = page.getByRole("navigation", { name: "Places", exact: true });
          await places.getByRole("link", { name: "Sessions", exact: true }).click();
          await page.waitForURL("**/sessions");
          await page.getByTestId("drawer-button").click();
          await drawer.waitFor();
        }
        // Settings opens from the account row, not from Sections.
        for (const name of ["New", "Projects", "Library", "Customize"])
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
        for (const id of ["project", "agents", "repos"])
          await menu.locator(`[data-pane-row="${id}"]`).waitFor();
        // Runs here are not sandboxed, so there is no image to choose and no row for it.
        assert.equal(await menu.locator('[data-pane-row="image"]').count(), 0);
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
        await foldEases(page);
      },
    },
    {
      name: "sessions-agent-alignment",
      path: "/sessions",
      act: async (page) => {
        await page.route("**/api/v1/sessions?*", async (route) => {
          // The thread view of the same route is the sidebar's, not this table's.
          if (new URL(route.request().url()).searchParams.get("view")) return route.fallback();
          const response = await route.fetch();
          const json = await response.json();
          const rows = json.sessions ?? [];
          if (rows[1]) rows[1] = { ...rows[1], agent: "legacy-worker" };
          await route.fulfill({ response, json });
        });
        await page.reload();
        const table = page.getByRole("table", { name: "Sessions" });
        await table.getByRole("row").nth(2).waitFor();
        // The Agent column shows by the table's own width (DataTable, 36rem), not the window's.
        const wide = await page
          .locator("[data-table-width]")
          .first()
          .evaluate(
            (element) =>
              element.getBoundingClientRect().width >=
              36 * Number.parseFloat(getComputedStyle(document.documentElement).fontSize),
          );
        const agentHeading = table.locator("thead th").filter({ hasText: /^Agent$/ });
        if (!wide) {
          assert.equal(
            await agentHeading.isVisible(),
            false,
            "a narrow table hides the Agent column",
          );
        } else {
          const legacy = table.getByText("Legacy Worker", { exact: true });
          await legacy.waitFor();
          const labelX = await legacy.evaluate((element) => element.getBoundingClientRect().left);
          const headingX = await agentHeading.evaluate((element) => {
            const range = document.createRange();
            range.selectNodeContents(element);
            return range.getBoundingClientRect().left;
          });
          assert.ok(
            Math.abs(headingX - labelX) <= 1,
            `Agent heading starts at ${headingX}px and agent names at ${labelX}px`,
          );
        }
      },
    },
    {
      name: "sessions-selection",
      path: "/sessions",
      act: async (page) => {
        const table = page.getByRole("table", { name: "Sessions" });
        await table.waitFor();
        const row = table.getByRole("link").first();
        const before = await topOf(row);
        // A narrow list shows its boxes once the person asks to choose several.
        const choose = page.getByRole("button", { name: "Select", exact: true });
        if (await choose.isVisible()) await choose.click();
        await page.getByRole("checkbox", { name: "Select All Loaded", exact: true }).click();
        const bar = page.getByRole("toolbar", { name: "Session selection" });
        await bar.getByText(/ selected$/).waitFor();
        await assertSelectionBar(page, bar);
        assert.equal(await topOf(row), before, "starting a selection moves no row");
      },
    },
    {
      name: "alerts-selection",
      path: "/alerts",
      act: async (page) => {
        await page.getByText(ALERT_TITLE, { exact: true }).waitFor();
        const list = page.getByRole("list", { name: "Alerts", exact: true });
        const last = list.getByRole("listitem").last();
        const before = await topOf(last);
        const choose = page.getByRole("button", { name: "Select", exact: true });
        if (await choose.isVisible()) await choose.click();
        const boxes = list.getByRole("checkbox");
        await boxes.nth(0).check();
        await boxes.nth(2).click({ modifiers: ["Shift"] });
        const bar = page.getByRole("toolbar", { name: "Alert selection" });
        await bar.getByText("3 selected").waitFor();
        await assertSelectionBar(page, bar);
        assert.equal(await topOf(last), before, "starting a selection moves no row");
      },
    },
    {
      name: "notifications-selection",
      path: "/notifications",
      act: async (page) => {
        const rows = page.locator("main li:has([data-message])");
        await rows.nth(1).waitFor();
        const before = await topOf(rows.first());
        const boxes = rows.locator('input[type="checkbox"]');
        await boxes.nth(0).check();
        await boxes.nth(1).check();
        const bar = page.getByRole("toolbar", { name: defaultCopy.inboxViews.bulk, exact: true });
        await bar.getByText("2 selected").waitFor();
        await assertSelectionBar(page, bar);
        assert.equal(await topOf(rows.first()), before, "starting a selection moves no row");
      },
    },
    {
      name: "alerts",
      path: "/alerts",
      act: async (page) => {
        await page.getByRole("heading", { name: "Notifications", exact: true }).waitFor();
        await page.getByText(ALERT_TITLE, { exact: true }).waitFor();
        const alerts = page.getByRole("list", { name: "Alerts", exact: true });
        const review = alerts.getByRole("button", {
          name: "Review Approval",
          exact: true,
          includeHidden: true,
        });
        await review.waitFor({ state: "attached" });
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
                ...item.querySelectorAll(
                  "button:not([aria-controls^='triage-']):not([aria-controls^='alert-more-'])",
                ),
              ]
                // What an open row says of the cause has a button of its own.
                .filter((button) => !button.closest("[id^='triage-']"))
                .map((button) => button.getBoundingClientRect());
              // A stacked row is its title's line; open, its actions sit side by side under it.
              const lead = boxes[0]?.y ?? top;
              const title = item.querySelector("a > span");
              return {
                // The table has a track for each column; a stacked row has the box and the alert.
                table: getComputedStyle(item).gridTemplateColumns.split(" ").length > 3,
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
          row.buttons
            .slice(0, 2)
            .map(({ x, fromLead, width, right }) => ({ x, fromLead, width, right }));

        const closed = await layout();
        const table = closed[0]?.table ?? false;
        // Stacked, a row says one line, and what to do about it is a tap away.
        const more = rows.nth(1).locator("[aria-controls^='triage-']");
        if (table) await review.waitFor();
        else {
          assert.equal(await review.isVisible(), false, "a closed row shows no action");
          assert.ok(
            closed.every((row) => row.rowHeight <= 60),
            "a closed row is one line",
          );
          await more.click();
          await rows.nth(1).getByRole("button", { name: "Review", exact: true }).waitFor();
          await page.waitForTimeout(400);
        }
        const initial = await layout();
        const [first, second] = initial;
        assert.ok(first && second, "the fixture has two alerts");
        assert.equal(second.table, table, "both rows use one layout");
        assert.equal(first.buttons.length, 3, "the fixture can manage alerts");
        if (table) {
          assert.ok(Math.abs(first.rowHeight - second.rowHeight) <= 1, "equal row heights");
          assert.deepEqual(first.buttons, second.buttons, "the same three action slots");
        } else {
          const [lead, done, menu] = second.buttons;
          assert.ok(lead && done && menu);
          assert.equal(lead.y, done.y, "the two actions share a line");
          assert.ok(Math.abs(lead.width - done.width) <= 1, "and a size");
          assert.ok(menu.x > done.x, "the menu ends their line");
        }
        assert.ok(
          initial.every(({ buttons, right }) => buttons.every((button) => button.right <= right)),
          "every action stays inside the row",
        );

        // Dynamic content can be longer than either fixture, without shifting a control.
        const secondRow = rows.nth(1);
        await secondRow.evaluate((row) => {
          const title = row.querySelector("a > span");
          const action = row.querySelector("[id^='alert-more-'] button > span");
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
          // Touch has no tooltip, so an open row shows the whole of a long title.
          assert.ok(lengthened.titleLines > 2, "an open row's title is whole");
          assert.deepEqual(
            slots(lengthened),
            slots(second),
            "long labels do not move action slots",
          );
        }
        await page.goto(new URL("/alerts", page.url()).href);
        await review.waitFor({ state: "attached" });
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
          name: defaultCopy.attention.triage.more(ALERT_TITLE),
          exact: true,
        });
        await toggle.click();
        const detail = defaultCopy.attention.detail;
        const panel = page.getByRole("region", {
          name: defaultCopy.attention.triage.label,
          exact: true,
        });
        await panel.waitFor();
        // Where it came from: a labelled link to its session, and its id.
        const where = panel.getByRole("region", { name: detail.where, exact: true });
        await where.getByRole("link").first().waitFor();
        await where.getByText(/^al-\d+$/).waitFor();
        await panel.getByText(/^Review the draft and confirm its owner/).waitFor();
        assert.equal(await toggle.getAttribute("aria-expanded"), "true");
        assert.match(page.url(), /[?&]alert=al-/, "the open triage has an address");
        // The row's own menu reaches past the row that eased open around it.
        const row = page.getByRole("listitem").filter({ has: toggle });
        await row.getByRole("button", { name: defaultCopy.attention.more, exact: true }).click();
        const snooze = row.getByRole("menuitem", {
          name: defaultCopy.attention.snooze,
          exact: true,
        });
        await snooze.waitFor();
        await page.waitForTimeout(400);
        // Not a click: that would scroll a clipped menu into view first.
        assert.equal(
          await snooze.evaluate((item) => {
            const { left, top, width, height } = item.getBoundingClientRect();
            const seen = document.elementFromPoint(left + width / 2, top + height / 2);
            return !!seen && item.contains(seen);
          }),
          true,
          "the row's menu is in view, not cut off by the row",
        );
        await page.keyboard.press("Escape");
        await snooze.waitFor({ state: "detached" });
        // A person who may change the alert says whether the suggestion is wrong (slice 6).
        await panel
          .getByRole("button", { name: defaultCopy.attention.triage.notRight, exact: true })
          .waitFor();
      },
    },
    {
      // A kind muted after three dismissals, dressed in the browser only, since
      // the fixture dismisses no suggestions: Notifications lists it with Turn On.
      name: "notifications-muted",
      path: "/settings/notifications",
      act: async (page) => {
        await page.route(/\/api\/v1\/preferences(?:\?|$)/, async (route) => {
          if (route.request().method() !== "GET") return route.fallback();
          const response = await route.fetch();
          const body = await response.json();
          await route.fulfill({
            response,
            json: { ...body, muted_suggestions: ["agent.unused", "project.weekly_update"] },
          });
        });
        await page.reload();
        await page
          .getByRole("heading", { name: defaultCopy.suggestions.mutedTitle, exact: true })
          .waitFor();
        await page.getByRole("button", { name: defaultCopy.suggestions.turnOn }).first().waitFor();
      },
    },
    {
      // A project's Action items with one an agent proposed (record_outcome's
      // next_actions), dressed in the browser only, since the local model
      // proposes none.
      name: "project-action-items",
      path: "/projects/Launch",
      act: async (page) => {
        await page.route(/\/api\/v1\/projects\/Launch\/action-items(?:\?|$)/, async (route) => {
          const base = {
            source_run: "run-screens",
            thread: ids.work.id,
            title: "Launch plan",
            can_start: true,
          };
          await route.fulfill({
            json: {
              items: [
                { ...base, id: "ai-1", text: "Confirm the launch briefing with the owner." },
                {
                  ...base,
                  id: "ai-2",
                  text: "Draft the customer email for November 12.",
                  proposed: true,
                },
              ],
              next: "",
            },
          });
        });
        await page.reload();
        await page
          .getByRole("heading", { name: defaultCopy.projects.actionItems.title, exact: true })
          .waitFor();
        await page
          .getByText(defaultCopy.projects.actionItems.status.proposed, { exact: true })
          .first()
          .waitFor();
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
      name: "agent-instructions",
      path: "/agents",
      act: async (page) => {
        const card = page.locator('[data-linked-card]:has(a[href="/agents/approver"])');
        const description = card.locator("p").first();
        await description.waitFor();
        await description.evaluate((el: HTMLElement) => {
          const selection = window.getSelection();
          selection?.selectAllChildren(el);
          el.click();
          selection?.removeAllRanges();
        });
        assert.equal(new URL(page.url()).pathname, "/agents");
        await description.click();
        await page.waitForURL(/\/agents\/approver(?:\/prompt)?$/);
        await page.goto(new URL("/agents/approver/general", page.url()).href);
        const picker = page.getByRole("button", { name: "Section Profile" });
        const compact = await page.evaluate(() => matchMedia("(max-width: 1023px)").matches);
        if (compact) await picker.click();
        await page.getByRole("link", { name: "Instructions", exact: true }).click();
        if (compact) {
          await page.getByRole("dialog", { name: "Agent settings" }).waitFor({ state: "hidden" });
          await page.getByRole("button", { name: "Section Instructions" }).waitFor();
        }
        const prompt = page.locator("#agent-prompt");
        await prompt.waitFor();
        const readable = await prompt.evaluate((el: HTMLTextAreaElement) => {
          el.select();
          const selected = el.selectionEnd === el.value.length && el.value.length > 0;
          el.setSelectionRange(0, 0);
          el.blur();
          return (
            selected &&
            !el.disabled &&
            el.readOnly &&
            el.clientHeight >= 200 &&
            el.clientWidth >= Math.min(window.innerWidth - 60, 300)
          );
        });
        assert.ok(readable, "built-in instructions are readable and selectable");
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
      // Every app the workspace answers through, a row an installation, under the default they inherit.
      name: "connections",
      path: "/settings/apps",
      act: async (page) => {
        await page.getByRole("heading", { name: "Apps", exact: true, level: 1 }).waitFor();
        await page.getByLabel("Answers when nobody is named").waitFor();
        // A section's name ends with how many it holds.
        const slack = page.getByRole("region", { name: /^Slack/ });
        const github = page.getByRole("region", { name: /^GitHub/ });
        await slack.getByText("Not in Slack yet").waitFor();
        const app = github.getByRole("link", { name: /Local review evidence/ });
        const on = github.getByRole("checkbox", { name: /^Local review evidence/ });
        await app.waitFor();
        const first = await slack.boundingBox();
        const second = await github.boundingBox();
        assert.ok(first && second);
        assert.equal(first.x, second.x, "Slack and GitHub share a column at every width");
        const name = await app.boundingBox();
        const control = await on.boundingBox();
        assert.ok(name && control);
        assert.ok(control.x >= name.x + name.width, "an app's switch follows its name");
        assert.ok(
          Math.abs(control.y + control.height / 2 - (name.y + name.height / 2)) <= 2,
          "an app's switch is on its name's line at every width",
        );
      },
    },
    {
      // Setting an app up asks only what it is and where its credentials come from.
      name: "app-setup",
      path: "/settings/apps",
      act: async (page) => {
        await page.getByRole("button", { name: "Set Up GitHub", exact: true }).click();
        const drawer = page.getByRole("dialog", { name: "Set up GitHub", exact: true });
        await drawer.getByLabel(/^Token or private key/).waitFor();
        await drawer.getByRole("button", { name: "Reference", exact: true }).waitFor();
      },
    },
    {
      // One app: its settings in one column, and each longer part a row that opens its own page.
      name: "app",
      path: "/settings/apps/github/screens-github",
      act: async (page) => {
        await page.getByRole("heading", { name: /Local review evidence/, level: 1 }).waitFor();
        await page.getByRole("region", { name: "Repositories, people and access" }).waitFor();
        assert.equal(await page.getByRole("main").getByRole("tablist").count(), 0, "no tabs");
      },
    },
    {
      name: "app-capabilities",
      path: "/settings/apps/github/screens-github/capabilities",
      act: async (page) => {
        await page.getByRole("heading", { name: /Events and Actions/, level: 1 }).waitFor();
        await page.getByRole("button", { name: "Turn On All" }).first().waitFor();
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
        ["settings-accounts-google-sign-in-failed", false, false, true],
      ] as const
    ).map(([name, needsGrant, linked, googleSignInFailed]) => ({
      name,
      path: "/settings/plugins",
      act: async (page: Page) => {
        await page.route(/\/api\/v1\/connections\/presets(?:\?|$)/, async (route) => {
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
        if (googleSignInFailed) {
          await page.goto(new URL("/settings/plugins?connection_signin=google", page.url()).href);
          await page
            .getByRole("alert")
            .filter({ hasText: defaultCopy.plugins.googleSignInFailed })
            .waitFor();
        } else {
          await page.reload();
        }
        await page.getByRole("list", { name: "Connected accounts", exact: true }).waitFor();
      },
    })),
    {
      name: "artifacts",
      path: "/files?tab=deliverables",
      act: async (page) => {
        // Deliverables are what agents made in Library: the old tab opens that filter.
        const words = defaultCopy.materials;
        await page.getByRole("searchbox", { name: words.search, exact: true }).waitFor();
        await page
          .getByRole("combobox", { name: words.madeBy, exact: true, includeHidden: true })
          .getByText(words.anyAgent, { exact: true })
          .waitFor({ state: "attached" });
        // The empty state is its title as text, not a heading. Nothing seeds an
        // artifact here: there is no model to seed one with, so the filter hides all.
        await page
          .getByRole("list", { name: "Deliverables", exact: true })
          .or(page.getByText(words.noMatch, { exact: true }))
          .waitFor();
      },
    },
    {
      name: "artifacts-storage",
      path: "/files?tab=deliverables",
      act: async (page) => {
        const personal = "personal-0123456789abcdef0123456789abcdef";
        await page.route("**/api/v1/artifacts?*", (route) =>
          route.fulfill({
            json: {
              artifacts: [
                {
                  title: "Release notes.md",
                  project: personal,
                  size: 36 * 1024,
                  version: 7,
                  preview: "# Release notes\n\n- Previews for every file\n- Marks on one line",
                },
                {
                  title: "Launch plan.md",
                  project: "Launch",
                  size: 2 * 1024,
                  version: 1,
                  preview: "# Launch plan\n\n- Keep November 12\n- Review the draft on Monday",
                },
                {
                  title: "Launch plan.pdf",
                  project: "Launch",
                  size: 24 * 1024,
                  version: 4,
                  mime: "application/pdf",
                },
              ].map((artifact, index) => ({
                kind: "document",
                mime: "text/markdown",
                ...artifact,
                id: `example-artifact-${index}`,
                created_at: new Date(Date.now() - index * 60 * 60_000).toISOString(),
                created_by: "dev",
                agent: "screens-writer",
                run: ids.work.id,
                thread: ids.work.id,
                sha256: "a".repeat(64),
              })),
              next: null,
            },
          }),
        );
        await page.route("**/api/v1/storage", (route) =>
          route.fulfill({
            json: {
              used_bytes: 38 * 1024,
              count: 8,
              limit_bytes: null,
              by_project: [
                { name: "Launch", bytes: 2 * 1024, count: 1 },
                { name: personal, bytes: 36 * 1024, count: 7 },
              ],
              by_agent: [],
            },
          }),
        );
        // A PDF has no text kept beside it, so its card reads the file.
        await page.route("**/api/v1/artifacts/example-artifact-2/content", (route) =>
          route.fulfill({
            contentType: "application/pdf",
            body: readFileSync(
              new URL(
                "../../docs/assets/workspace-prototype/exports/Launch-plan-v4.pdf",
                import.meta.url,
              ),
            ),
          }),
        );
        await page.reload();
        const cards = page.getByTestId("stored-row");
        await cards
          .locator('[data-thumb="text"]')
          .filter({ hasText: "Keep November 12" })
          .waitFor();
        await cards.filter({ hasText: "Launch plan.pdf" }).scrollIntoViewIfNeeded();
        await cards.locator('[data-thumb="image"] img').waitFor();
        const summary = page.getByTestId("storage-use");
        await summary.scrollIntoViewIfNeeded();
        const projects = summary.getByRole("list", { name: "Storage by project" });
        await projects.waitFor();
        await projects
          .getByRole("listitem")
          .first()
          .getByText("Personal", { exact: true })
          .waitFor();
        assert.equal(await projects.getByText(personal, { exact: true }).count(), 0);
        assert.equal(await summary.getByRole("meter").count(), 0);
      },
    },
    {
      // DES-082: a project is set up the same way, a question a screen.
      name: "project-setup",
      path: "/projects/Launch/setup",
      act: async (page) => {
        await page.locator("[data-setup]").getByRole("heading", { level: 1 }).waitFor();
        assert.equal(await page.getByRole("complementary", { name: "Navigation" }).count(), 0);
      },
    },
    {
      // DES-200: so is a knowledge base, starting with its name.
      name: "corpus-setup",
      path: "/knowledge-setup",
      act: async (page) => {
        await page.locator("[data-setup]").getByRole("heading", { level: 1 }).waitFor();
        await page
          .getByRole("textbox", { name: defaultCopy.corpora.setup.name.label, exact: true })
          .waitFor();
        assert.equal(await page.getByRole("complementary", { name: "Navigation" }).count(), 0);
      },
    },
    {
      name: "get-started",
      path: "/get-started",
      act: async (page) => {
        const words = defaultCopy.getStarted;
        await page.locator("[data-setup]").getByRole("heading", { level: 1 }).waitFor();
        await page.locator('[data-step="session"]').waitFor();
        assert.ok(await page.getByRole("button", { name: words.later, exact: true }).isVisible());
        // The guide has the window to itself.
        assert.equal(await page.getByRole("complementary", { name: "Navigation" }).count(), 0);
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
          (url) => url.pathname === "/api/v1/read-audit",
          (route) => route.fulfill({ json: { records: generatedReads } }),
        );
        await page.route(
          (url) => url.pathname === "/api/v1/audit",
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
        // Settings switches to a picker on tablets. Measure the space left for
        // the full-width section, as the filter-row container query does.
        const columnRem = await changes.evaluate(
          (section) =>
            section.getBoundingClientRect().width /
            parseFloat(getComputedStyle(document.documentElement).fontSize),
        );
        if (viewport.width >= 768 && columnRem >= 26) {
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
            columnRem >= 42 ? 4 : 2,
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
        await assertAnswerColumns(page);
        await assertOneLineOfWork(page);
        const controls = page.locator(".humagen-composer-row > button:visible");
        await assertComposerFooterAlignment(page);
        const measure = (buttons: Element[]) => ({
          target: matchMedia("(pointer: coarse)").matches ? 44 : 32,
          buttons: buttons.map((button) => {
            const { width, height } = button.getBoundingClientRect();
            const icon = button.querySelector("svg")?.getBoundingClientRect();
            return { width, height, icon: icon && { width: icon.width, height: icon.height } };
          }),
        });
        const geometry = await controls.evaluateAll(measure);
        const measureRow = () =>
          composer(page).evaluate((field) => {
            const row = field.closest(".humagen-composer-row");
            const pane = row?.closest("[data-docked]");
            if (!row || !pane) throw new Error("Expected a docked session composer");
            const box = field.getBoundingClientRect();
            return {
              narrow:
                pane.clientWidth <=
                32 * parseFloat(getComputedStyle(document.documentElement).fontSize),
              spare: row.clientWidth - box.width,
              offsets: [...row.querySelectorAll("button")]
                .filter((b) => b.offsetWidth)
                .map((b) => b.getBoundingClientRect().top - box.bottom),
            };
          });
        const idle = await measureRow();
        if (idle.narrow) {
          assert.ok(
            idle.offsets.every((y) => y < 0),
            "Idle controls sit beside the field",
          );
          await composer(page).focus();
          const layout = await measureRow();
          assert.ok(await page.locator(".humagen-composer-submit").isVisible());
          assert.ok(layout.spare <= 1, "The draft takes the full row");
          assert.ok(
            layout.offsets.every((y) => y >= 0),
            "Controls sit below the draft",
          );
          assert.ok(
            Math.max(...layout.offsets) - Math.min(...layout.offsets) <= 1,
            "Controls share a row",
          );
          await composer(page).blur();
          assert.deepEqual(await measureRow(), idle, "An empty composer collapses on blur");
        }
        for (const selector of ["[data-plus-button]", ".humagen-composer-submit"]) {
          const radius = await page
            .locator(selector)
            .evaluate((el) => getComputedStyle(el).borderRadius);
          assert.equal(radius, "50%", "The + and Send controls are circular");
        }
        assert.ok(geometry.buttons.length >= 2, "Attachment and reply controls are visible");
        for (const { width, height, icon } of geometry.buttons) {
          assert.equal(width, geometry.target, "Composer controls share a target width");
          assert.equal(height, geometry.target, "Composer controls share a target height");
          if (icon)
            assert.deepEqual(icon, { width: 18, height: 18 }, "Composer icons share a size");
        }
        assert.equal(await page.getByRole("button", { name: /^Approval mode:/ }).count(), 0);
        assert.equal(await page.getByRole("button", { name: /^Who answers:/ }).count(), 0);
        // An answer shows its steps and called agents in itself: nothing under it opens them again.
        assert.equal(
          await page.getByTestId("worked").count(),
          0,
          "no activity control under an answer",
        );
      },
    },
    {
      name: "session-reply-approval",
      path: session,
      act: async (page) => {
        await readySession(page);
        await page.getByRole("button", { name: defaultCopy.chat.plus, exact: true }).click();
        const menu = page.getByRole("dialog", { name: defaultCopy.chat.menu, exact: true });
        const words = defaultCopy.approvals;
        if ((page.viewportSize()?.width ?? 0) < 768) {
          await menu.getByText(defaultCopy.dock.aiNoticeShort, { exact: true }).waitFor();
          assert.equal(
            await page
              .locator('[data-layer="composer-footer"] [data-layer="ai-notice"]')
              .isVisible(),
            false,
          );
        }
        await menu.locator('[data-pane-row="approval"]').click();
        await menu.getByRole("menu", { name: words.label }).waitFor();
        assert.equal(await menu.getByRole("menuitemradio").count(), 2);
      },
    },
    {
      name: "workbench-coordinator",
      path: `/messages/${ids.whoAgent.id}`,
      act: async (page) => {
        await readySession(page);
        await page.getByRole("button", { name: /^Details(?:,|$)/ }).click();
        await page.getByRole("region", { name: defaultCopy.details.agents, exact: true }).waitFor();
        // The pane's one strip leads to its other views (DES-188). Wait for the dock to settle.
        await page.locator('[role=tab][data-pane-tab="changes"]').waitFor({ state: "attached" });
        if ((page.viewportSize()?.width ?? 0) >= 1024) {
          const conversation = page.locator("[data-docked]").first();
          const bounds = await conversation.boundingBox();
          const rem = await page.evaluate(() =>
            parseFloat(getComputedStyle(document.documentElement).fontSize),
          );
          assert.ok(bounds && bounds.width >= 30 * rem);
          await page.getByRole("button", { name: defaultCopy.workbench.expand }).press("Enter");
          await conversation.waitFor({ state: "hidden" });
          await page.getByRole("button", { name: defaultCopy.workbench.collapse }).press("Enter");
          await conversation.waitFor({ state: "visible" });
        }
      },
    },
    {
      name: "session-legacy-routing",
      path: `/messages/${ids.whoNamed.id}`,
      act: async (page) => {
        await readySession(page);
        await page.locator("[data-unanswered]").first().waitFor();
        await page.locator('[data-who-answers-change="named"]').waitFor();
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
      name: "sidebar-selection",
      path: session,
      act: async (page) => {
        await readySession(page);
        await dressSources(page, ids.work.id);
        const recents = page.getByRole("list", { name: defaultCopy.sidebar.recents, exact: true });
        const links = recents.locator("a[data-thread-row]");
        await links.nth(2).waitFor();
        await links.first().scrollIntoViewIfNeeded();
        const before = await topOf(links.first());
        await links.first().click({ modifiers: ["Shift"] });
        const bar = page.getByRole("toolbar", { name: "Session selection" });
        await bar.getByText("1 selected").waitFor();
        assert.equal(await topOf(links.first()), before, "starting a selection moves no row");
        await links.nth(2).click({ modifiers: ["Shift"] });
        await bar.getByText("3 selected").waitFor();
        await assertSelectionBar(page, bar);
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
        const phone = (page.viewportSize()?.width ?? 0) < 768;
        await page.getByRole("button", { name: "Session actions", exact: true }).click();
        const menu = page.getByRole("menu", { name: "Session actions", exact: true });
        await menu.getByRole("menuitem", { name: "Rename", exact: true }).waitFor();
        await menu.getByRole("menuitem", { name: "Archive", exact: true }).waitFor();
        if (phone) {
          const start = menu.getByRole("menuitem", { name: "New Session", exact: true });
          await start.waitFor();
          assert.equal(await start.getAttribute("href"), "/");
          assert.equal(await start.evaluate((element) => document.activeElement === element), true);
          await page.keyboard.press("ArrowDown");
          const files = menu.getByRole("menuitem", { name: "Files", exact: true });
          assert.equal(await files.evaluate((element) => document.activeElement === element), true);
          await page.keyboard.press("Escape");
          const trigger = page.getByRole("button", { name: "Session actions", exact: true });
          assert.equal(await trigger.getAttribute("aria-expanded"), "false");
          await menu.waitFor({ state: "hidden" });
          await trigger.click();
          await menu.getByRole("menuitem", { name: "Copy Session ID", exact: true }).waitFor();
        }
      },
    },
    {
      // DES-188: every tab of the pane, then what can be done, in the header's one menu.
      name: "session-more-views",
      path: session,
      act: async (page) => {
        await readySession(page);
        const header = page.locator("header.humagen-conversation-header");
        assert.equal(await header.locator("[data-alert-jump]").isVisible(), true);
        await header.getByRole("button", { name: "Session actions", exact: true }).click();
        const menu = page.getByRole("menu", { name: "Session actions", exact: true });
        for (const row of ["Files", "Changes", "My Computer", "Artifacts"])
          await menu.getByRole("menuitem", { name: row, exact: true }).waitFor();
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
      name: "session-pane-tabs",
      path: `${session}?panel=details`,
      act: paneTabsReady,
    },
    {
      // DES-193: one file's changes, coloured, with the changed lines marked.
      name: "session-changes-diff",
      path: `${session}?panel=details&bench=changes&benchRef=plan.md`,
      act: async (page) => {
        await readySession(page);
        const diff = page.getByTestId("changes-diff");
        await diff.waitFor();
        await diff.scrollIntoViewIfNeeded();
      },
    },
    {
      // DES-189: the bell opens a panel beside the session. A phone has the page.
      name: "notifications-panel",
      path: session,
      act: async (page) => {
        await readySession(page);
        if ((page.viewportSize()?.width ?? 0) < 768) {
          await page.goto(new URL("/notifications", page.url()).href);
          await page.getByRole("searchbox").first().waitFor();
          return;
        }
        await page.locator("[data-notifications-toggle]").filter({ visible: true }).click();
        const panel = page.locator("[data-notifications]");
        await panel.locator("[data-notification]").first().waitFor();
      },
    },
    {
      // DES-080: Details itself, at rest: plain rows, one bar, and what opens.
      name: "session-details",
      path: `${session}?panel=details`,
      act: detailsReady,
    },
    {
      // DES-093, DES-187: a session's memory, in the window its row in Details opens.
      name: "session-details-memory",
      path: `${session}?panel=details`,
      act: (page) => memoryReady(page, session),
    },
    {
      // DES-187: what happened to a kept memory, open under it.
      name: "session-details-memory-history",
      path: `${session}?panel=details`,
      act: (page) => memoryHistoryReady(page, session),
    },
    {
      // DES-187: what a session is told, in the same window.
      name: "session-details-instructions",
      path: `${session}?panel=details`,
      act: instructionsReady,
    },
    {
      // DES-187: the same window from a project's page, opened ready to write.
      name: "project-instructions",
      path: "/projects/Launch",
      act: async (page) => {
        const show = page.getByRole("button", { name: "Show", exact: true });
        const add = page.getByRole("button", { name: /^(Add|Edit) Instructions$/ });
        await add.or(show).first().waitFor();
        // Under Recents' width the setup is folded.
        if (await show.isVisible()) await show.click();
        await add.click();
        await page
          .getByRole("dialog", { name: "Instructions", exact: true })
          .getByRole("textbox", { name: "Instructions", exact: true })
          .fill(
            "Keep the November 12 date. Name an owner for every step.\n\nWrite for people who have not seen the plan: say what changed, who decides, and by when.",
          );
        await page.evaluate(() => document.fonts.ready);
      },
    },
    {
      name: "memory-suggested",
      path: "/library/memory",
      act: (page) => suggestedMemoriesReady(page, /\/api\/v1\/me\/memory$/),
    },
    {
      name: "agent-memory-suggested",
      path: "/agents/screens-writer/memory",
      act: (page) => suggestedMemoriesReady(page, /\/api\/v1\/agents\/screens-writer\/memory$/),
    },
    {
      name: "session-approval",
      path: `/messages/${ids.approval.id}`,
      act: async (page) => {
        await readySession(page);
        await page
          .getByRole("button", { name: /^Approve(?::|$)/ })
          .first()
          .waitFor();
        await assertAnswerColumns(page);
        await assertLiveAgent(page);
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

/**
 * The reader's own computer in a session, as the server answers one that is on
 * and one waiting for room: dressed in the browser, since the fixture has no
 * sandbox to run one in.
 */
function computerScreens(session: string): SessionScreen[] {
  const words = defaultCopy.computers;
  const joined = async (page: Page, computer: Record<string, unknown>) => {
    const mine = {
      id: "pc-0123456789abcdef",
      session,
      name: words.mine,
      image: "code",
      automatic: true,
      agent: false,
      expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
      ...computer,
    };
    const path = `/api/v1/sessions/${session}/computers`;
    await page.route(new RegExp(`${path}/join$`), (route) => route.fulfill({ json: mine }));
    await page.route(new RegExp(`${path}$`), (route) =>
      route.fulfill({ json: { computers: [mine], classes: [] } }),
    );
    await page.reload();
    await readySession(page);
  };
  const pane = `/messages/${session}?panel=details&bench=computers`;
  return [
    {
      name: "my-computer",
      path: `${pane}&benchRef=mine.files`,
      act: async (page) => {
        await joined(page, {
          status: "ready",
          resources: {
            name: "standard",
            cpuMillis: 2000,
            memoryMiB: 2048,
            diskMiB: 1024,
            pids: 256,
          },
          loaded: {
            files: true,
            conversation: true,
            repositories: [
              { repo: "acme/launch-site", dir: "/project/repos/launch-site" },
              { repo: "acme/pricing", reason: "it is larger than a checkout may be" },
            ],
            problems: [],
          },
        });
        // The computer's own Files, not the pane's.
        await page
          .getByRole("tab", { name: words.files, exact: true })
          .and(page.locator(":not([data-pane-tab])"))
          .waitFor();
        await page.getByText("/project/repos/launch-site", { exact: true }).waitFor();
        await page.getByText("/me/conversation.md", { exact: true }).waitFor();
      },
    },
    {
      name: "my-computer-waiting",
      path: pane,
      act: async (page) => {
        await joined(page, { status: "queued" });
        await page.getByText(words.queued, { exact: true }).waitFor();
        await page.getByRole("tab", { name: words.tab.browser, exact: true }).waitFor();
      },
    },
  ];
}

/** Rests a finger on the middle of an element until it is a hold, then lifts it. */
async function holdFinger(page: Page, target: Locator): Promise<void> {
  await target.scrollIntoViewIfNeeded();
  const box = await target.boundingBox();
  assert.ok(box, "What a finger holds is on screen");
  const touch = await page.context().newCDPSession(page);
  const touchPoints = [{ x: box.x + box.width / 2, y: box.y + box.height / 2 }];
  await touch.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints });
  await page.waitForTimeout(700);
  await touch.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  await touch.detach();
}

/** A side thread: opened on an answer, in its tab beside the session, and as a page of its own. */
function sideThreadScreens(
  shared: string,
  { id: side, through }: NonNullable<SessionFixtures["side"]>,
): SessionScreen[] {
  const words = defaultCopy.sideThread;
  return [
    {
      name: "side-thread-draft",
      // The answer has a side thread already, which its button opens; the
      // address of a new one is what Start Another opens.
      path: `/messages/${shared}?panel=details&bench=computers&benchRef=side:new:${through}`,
      act: async (page) => {
        const draft = page.locator(`[data-side-thread-draft="${through}"]`);
        await draft.getByText(words.fromAnswer("Screens Writer"), { exact: true }).waitFor();
        await draft.getByRole("textbox").fill(SIDE_ASK);
        await page.evaluate(() => document.fonts.ready);
      },
    },
    {
      name: "side-thread-beside",
      path: `/messages/${shared}`,
      act: async (page) => {
        await readySession(page);
        const answer = page.locator(`#turn-${through}`);
        await answer.scrollIntoViewIfNeeded();
        await answer.hover();
        await answer.locator('[data-side-thread="open"]').click();
        const beside = page.locator(`[data-side-thread="${side}"]`);
        await beside.getByText(SIDE_ASK, { exact: true }).waitFor();
        await beside.getByText(words.alone, { exact: true }).waitFor();
        await page.evaluate(() => document.fonts.ready);
      },
    },
    {
      name: "side-thread",
      path: `/messages/${side}`,
      act: async (page) => {
        await readySession(page);
        await page.getByText(words.only, { exact: true }).waitFor();
        await page.getByRole("link", { name: words.from, exact: true }).waitFor();
        const message = page
          .getByRole("article", { name: "Message from Developer", exact: true })
          .last();
        // Reactions are the first row of the message's one menu, whole on every
        // width. A finger holds the message; a mouse has the button.
        if (await page.evaluate(() => matchMedia("(pointer: coarse)").matches))
          await holdFinger(page, message.locator("[data-message-text]"));
        else
          await message
            .getByRole("button", { name: defaultCopy.conversation.moreActions, exact: true })
            .click();
        const menu = page.getByRole("menu");
        await menu
          .getByRole("group", { name: defaultCopy.conversation.react, exact: true })
          .waitFor();
        const bounds = await menu.boundingBox();
        const viewport = page.viewportSize();
        assert.ok(
          bounds && viewport && bounds.x >= 0 && bounds.x + bounds.width <= viewport.width,
          "The message menu stays inside the viewport",
        );
      },
    },
  ];
}
