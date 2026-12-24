import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

// One component per job (DES-164 to DES-168). The owner asked for components
// "so we can use the same underlying principles consistency throughout" and
// for "proper drawers with standard animations". Each test below reads the
// console's source and fails when a retired way of doing one of those jobs
// comes back. A file that still has one is named in a list here with the
// reason; a list entry that is no longer needed fails too, so the lists only
// shrink.

const src = dirname(fileURLToPath(import.meta.url));
const sources = readdirSync(src)
  .filter((f) => /\.tsx?$/.test(f) && !f.includes(".test.") && !f.endsWith(".d.ts"))
  .map((file) => ({ file, text: readFileSync(join(src, file), "utf8") }));

/** Every file whose text matches, with how many times. */
function count(pattern: RegExp): Map<string, number> {
  const found = new Map<string, number>();
  const global = new RegExp(
    pattern.source,
    pattern.flags.includes("g") ? pattern.flags : `${pattern.flags}g`,
  );
  for (const { file, text } of sources) {
    const n = [...text.matchAll(global)].length;
    if (n > 0) found.set(file, n);
  }
  return found;
}

/**
 * Fails on a file the allowlist does not name, on a file that has more than
 * its allowance, and on an entry that is no longer needed.
 */
function onlyAllowed(
  what: string,
  found: Map<string, number>,
  allowed: Record<string, { n: number; why: string }>,
) {
  for (const [file, n] of found) {
    const ok = allowed[file];
    assert.ok(ok, `${file} has ${n} ${what}. ${fix[what] ?? ""}`);
    assert.ok(
      n <= ok.n,
      `${file} has ${n} ${what}, ${ok.n} allowed (${ok.why}). ${fix[what] ?? ""}`,
    );
  }
  for (const [file, ok] of Object.entries(allowed)) {
    const n = found.get(file) ?? 0;
    assert.ok(n >= ok.n, `${file} now has ${n} ${what}: lower its entry here to ${n}, or drop it.`);
  }
}

/** What to use instead, said once per retired pattern. */
const fix: Record<string, string> = {
  "sheet imports": "Open a form or a picker in `Drawer` from @humagen/web (DES-164).",
  inspectors:
    "A form opened from a page is a `Drawer`; `Inspector` is for a panel that docks beside a conversation (DES-164).",
  "empty-state paragraphs":
    "Draw it with `Empty` from ui.tsx, `inline` inside a section (DES-165).",
  "raw selects":
    "Use `NativeSelect` from @humagen/renderweb/ui/native-select for a form field, `Menu` for a toolbar choice (DES-167).",
  "hand-built choice groups": "One of a few choices is `Segmented` from ui.tsx (DES-168).",
};

// Files another change owns while this one lands; each moves in a follow-up.
const followUp = "owned by the agents-card-grid work; moves in a follow-up";

test("every sheet is a Drawer", () => {
  onlyAllowed("sheet imports", count(/from "@humagen\/renderweb\/ui\/sheet"/), {});
  // A right-hand panel drawn by hand, or a native dialog, instead of Drawer or Modal.
  for (const { file, text } of sources) {
    assert.ok(
      !/\bfixed\b[^"`]*\binset-y-0\b[^"`]*\bright-0\b/.test(text),
      `${file} draws a side panel by hand. ${fix["sheet imports"]}`,
    );
    if (file !== "Deliverables.tsx")
      assert.ok(
        !text.includes("<dialog"),
        `${file} opens a native <dialog>. Use Drawer for a side panel or Modal from @humagen/web for a dialog.`,
      );
  }
});

test("an Inspector is a panel beside a conversation, never a form opened from a page", () => {
  const beside = { n: 1, why: "a panel that docks beside a conversation" };
  onlyAllowed("inspectors", count(/<Inspector\b/), {
    "ConversationShell.tsx": beside,
    "ConversationForkPanels.tsx": beside,
    "Deliverables.tsx": beside,
    "ForkConversation.tsx": beside,
    "OutcomeActions.tsx": beside,
    "ResponseActivity.tsx": beside,
    "SessionPanel.tsx": beside,
    "Share.tsx": beside,
    "Workbench.tsx": beside,
    "Workspace.tsx": beside,
    "WorkspaceFiles.tsx": beside,
  });
});

test("an empty state is Empty", () => {
  for (const { file, text } of sources)
    assert.ok(
      !text.includes("@humagen/renderweb/ui/empty"),
      `${file} imports the composable shadcn Empty. ${fix["empty-state paragraphs"]}`,
    );
  // A muted paragraph whose words are a list's "none", "empty", "no ..." or "nothing ...".
  // One with a role (an announced status, an alert) is not an empty state.
  const paragraph =
    /<p\b(?![^>]*\brole=)[^>]*className=(?:"[^"]*text-aui-muted[^"]*"|\{`[^`]*text-aui-muted[^`]*`\})[^>]*>\s*(?:\{[^}]*?(?:\.(?:empty|none|nothing)\w*|\.no[A-Z]\w*)[^}]*\}|(?:No|Nothing|None)\b)/s;
  onlyAllowed("empty-state paragraphs", count(paragraph), EMPTY_ALLOWED);
});

test("settings rows are SettingRow", () => {
  for (const { file, text } of sources)
    assert.ok(
      !/<SettingsFormRow\b|function SettingsFormRow\b/.test(text),
      `${file} draws SettingsFormRow, which is retired. Use SettingRow in a SettingsGroup (DES-166).`,
    );
});

test("people, roles and agents are picked with TokenField", () => {
  // PickMany stays for attaching things that each carry a line of their own
  // (sources, skills); who may do something is picked in one TokenField or
  // ApproversField, as reviewers are.
  const found = new Map<string, number>();
  for (const { file, text } of sources)
    for (const m of text.matchAll(/<PickMany\b[\s\S]*?\/>/g))
      if (/people|person|role|agent|project|directory/i.test(m[0]))
        found.set(file, (found.get(file) ?? 0) + 1);
  onlyAllowed("PickMany pickers of people, roles or agents", found, {
    "Corpora.tsx": { n: 2, why: `projects and agents of a corpus, ${followUp}` },
  });
});

test("a form's choice from a list is NativeSelect", () => {
  onlyAllowed("raw selects", count(/<select\b/), {
    "AgentDefaultSkills.tsx": { n: 1, why: followUp },
    "Assignments.tsx": { n: 4, why: followUp },
    "FilesPage.tsx": { n: 1, why: followUp },
    "Governance.tsx": { n: 1, why: followUp },
    "GitHubTab.tsx": { n: 1, why: "inline after its label text, for the same reason" },
  });
});

test("one of a few choices is Segmented", () => {
  // A literal list mapped to buttons, each pressed when the state equals it.
  const group =
    /\.map\(\(?(\w+)\)?\s*=>\s*\(?\s*<(?:button|Button)\b[^>]*?aria-pressed=\{\s*[\w.]+\s*===\s*\1\s*\}/s;
  onlyAllowed("hand-built choice groups", count(group), {
    "AgentLookEditor.tsx": { n: 1, why: `a grid of characters to pick by picture, ${followUp}` },
    "Deliverables.tsx": {
      n: 1,
      why: "an artifact's Preview, Versions and Sources are tabs; a follow-up moves them to Tabs",
    },
    "Evals.tsx": { n: 1, why: "six schedule presets that wrap so every one is in view on a phone" },
  });
});

// The console and the parts it shares with other web surfaces (DES-176).
const shared = join(src, "../../../packages/web/src");
const web = [
  ...sources,
  ...readdirSync(shared)
    .filter((f) => /\.tsx?$/.test(f) && !f.includes(".test."))
    .map((file) => ({ file, text: readFileSync(join(shared, file), "utf8") })),
];

/** How many matches every web file holds together: it may only fall. */
function atMost(what: string, pattern: RegExp, most: number, use: string) {
  const code = web.map(({ text }) => text.replace(/^\s*(?:\/\/|\/?\*).*$/gm, ""));
  const n = code.reduce((sum, text) => sum + [...text.matchAll(pattern)].length, 0);
  assert.ok(n <= most, `${n} ${what}, ${most} allowed. ${use}`);
  assert.equal(n, most, `${n} ${what} are left: lower the number here to ${n}.`);
}

test("choosing several rows has one bar", () => {
  for (const { file, text } of web) {
    if (file === "SelectionBar.tsx") continue;
    assert.ok(
      !/\bdefaultCopy\.selection\.(?:selected|clear|all)\b|\$\{[^}]*\} selected\b/.test(text),
      `${file} counts what is picked by itself. Use useSelection and SelectionBar from @humagen/web (DES-176).`,
    );
  }
});

test("yes or no to something proposed is one pair", () => {
  // A skill proposal's sheet ends in a DrawerFooter, which has the same words in the same order.
  for (const { file, text } of web) {
    if (file === "SkillProposals.tsx") continue;
    assert.ok(
      !/<Button\b(?:(?!<\/Button>)[\s\S])*?\{\s*\w+(?:\.\w+)*\.(?:decline|deny)\s*\}\s*<\/Button>/.test(
        text,
      ) || file === "DecisionPair.tsx",
      `${file} says no by itself. Use DecisionPair from @humagen/web (DES-177).`,
    );
    // A check and a cross say it too, by their names.
    assert.ok(
      !/label=\{`(?:Keep|Discard|Approve|Decline|Deny): /.test(text),
      `${file} draws yes or no as icons. Use DecisionPair from @humagen/web (DES-177).`,
    );
  }
});

test("an overflow menu's mark is three vertical dots", () => {
  for (const { file, text } of web)
    assert.ok(
      !/\b(?:EllipsisIcon|MoreHorizontal)\b/.test(text),
      `${file} draws horizontal dots. Use MoreMenu, or EllipsisVerticalIcon (DES-176).`,
    );
});

test("a duration is read from the theme with its unit", () => {
  for (const { file, text } of web)
    assert.ok(
      !/(?:parseFloat|Number)\([^;]*(?:getPropertyValue|--(?:aui|humagen)-dur)/.test(text),
      `${file} reads a duration as a bare number. A built stylesheet writes 180ms as .18s: use cssTime from @humagen/web (DES-181).`,
    );
});

test("facts are set apart by space, and no new button is drawn by hand", () => {
  atMost(
    "lines that set facts apart with a dot",
    /^.*(?:content-\['·'\]|"·"|>·<| · ).*$/gm,
    24,
    "Use a gap (DES-002, DES-176).",
  );
  atMost(
    "buttons with a shape of their own",
    /<button\b(?:[^>"{]|"[^"]*"|\{(?:[^{}]|\{(?:[^{}]|\{[^{}]*\})*\})*\})*?className=(?:"[^"]*\brounded|\{`[^`]*\brounded)/g,
    150,
    "Use Button from @humagen/renderweb, or a class string from ui.tsx (DES-176).",
  );
});

/**
 * The muted paragraphs the empty-state check still finds, and why each one
 * stays: a hint, a status that is announced, or a file another change owns.
 */
const EMPTY_ALLOWED: Record<string, { n: number; why: string }> = {
  "AgentCreate.tsx": { n: 1, why: "a hint naming the model a new agent starts on" },
  "BangCommand.tsx": { n: 1, why: "a command that printed nothing, a result line" },
  "WorkbenchTerminal.tsx": { n: 1, why: "a command that printed nothing, a result line" },
  "Integrations.tsx": { n: 1, why: "a hint beside the catalog until one is chosen" },
  "OutcomeActions.tsx": { n: 2, why: "notes on what saving needs, not a list" },
  "RunUsage.tsx": { n: 1, why: "a run whose usage is not reported yet, a status" },
  "Assignments.tsx": { n: 1, why: followUp },
  "Corpora.tsx": { n: 5, why: followUp },
};
