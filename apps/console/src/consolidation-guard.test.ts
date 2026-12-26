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
  "folds drawn by hand":
    "What opens in place is `Fold` from Fold.tsx, which ends in an eye and has no arrow. Write a short fact out instead (DES-196).",
  "Show and Hide as words":
    "Show and hide are an eye and a slashed eye: `ExpandButton` from @humagen/web, or `Fold` (DES-196).",
  "controls drawn as captions":
    "A control looks like something to press at rest, not only under a pointer: `button` or `primary` for a row's verb, `textAction` for a way back or See All (DES-196).",
  "tool names in a run":
    "A list of tools is `ToolPills`: pills in words, grouped by what each can do (DES-198).",
  "down arrows":
    "A control has no arrow beside its words: a fold is `Fold`, a row that opens in place ends in `SetupRow`'s button, a menu's button is its words alone (DES-096, DES-196).",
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
    "Corpora.tsx": { n: 1, why: `the agents of a knowledge base, ${followUp}` },
    "CorpusForms.tsx": { n: 1, why: `the projects that read one, ${followUp}` },
  });
});

test("a form's choice from a list is NativeSelect", () => {
  onlyAllowed("raw selects", count(/<select\b/), {
    "AgentDefaultSkills.tsx": { n: 1, why: followUp },
    "Assignments.tsx": { n: 4, why: followUp },
    "FilesPage.tsx": { n: 1, why: followUp },
    "Governance.tsx": { n: 1, why: followUp },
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
    22,
    "Use a gap (DES-002, DES-176).",
  );
  atMost(
    "buttons with a shape of their own",
    /<button\b(?:[^>"{]|"[^"]*"|\{(?:[^{}]|\{(?:[^{}]|\{[^{}]*\})*\})*\})*?className=(?:"[^"]*\brounded|\{`[^`]*\brounded)/g,
    139,
    "Use Button from @humagen/renderweb, or a class string from ui.tsx (DES-176).",
  );
});

test("what opens in place has an eye, and no arrow", () => {
  const transcript = "a step of the transcript, whose activity folds are a design of their own";
  onlyAllowed("folds drawn by hand", count(/<details\b/), {
    "Fold.tsx": { n: 1, why: "the one fold" },
    "ResponseActivity.tsx": { n: 4, why: transcript },
    "humanActivity.tsx": { n: 2, why: transcript },
    "SessionSections.tsx": { n: 1, why: "an agent's part of a session, in the Details pane" },
  });
  // A verb in a button does something. Showing and hiding is ExpandButton, Fold or SetupGroup.
  onlyAllowed(
    "Show and Hide as words",
    count(/\{[^{}\n]*\.(?:show|hide)(?:Details)?\b(?!\[)[^{}\n]*\}(?=\s*<\/)/),
    {},
  );
});

test("no chevron is drawn anywhere, in the console, the shared packages or the site", () => {
  // "no chevrons anywhere" (2026-12-26): the icons are gone, and this finds one drawn by hand,
  // a › between words, and a browser triangle. An arrow with a shaft steps or goes back.
  const chevron =
    /Chevron(?:Down|Up|Left|Right)|PanelLeft(?:Open|Close)|[▸▾▴▼▲►◂◀‹›⌄⌃]|["'](?:[mM]\s?\d+[ ,]\d+\s?l?[ ,]?-?(\d)(?:[ ,]?-?\1){3})+["']/;
  const root = join(src, "../../..");
  const found: string[] = [];
  for (const dir of [
    "apps/console/src",
    "apps/site/src",
    "packages/web/src",
    "packages/renderweb/src",
    "packages/components/src",
  ])
    for (const file of readdirSync(join(root, dir), { recursive: true, encoding: "utf8" })) {
      if (!/\.(?:tsx?|astro|css)$/.test(file) || file.includes(".test.")) continue;
      readFileSync(join(root, dir, file), "utf8")
        .split("\n")
        .forEach((line, i) => {
          // A comment may name a page by its path, "Settings › Events". Nothing draws it.
          if (/^\s*(?:\/\/|\/?\*)/.test(line)) return;
          if (chevron.test(line)) found.push(`${dir}/${file}:${i + 1}: ${line.trim()}`);
        });
    }
  assert.deepEqual(
    found,
    [],
    "End what opens in place in `OpenMark` or `SummaryMark`, a menu in ⋮, and a path in / (DES-196).",
  );
});

test("a control never looks like a caption, and a list of tools is never a run of names", () => {
  // Muted words that only light up under a pointer: no line, no box, no fill.
  onlyAllowed(
    "controls drawn as captions",
    count(
      /["`](?=[^"`\n]*\btext-aui-muted\b)(?=[^"`\n]*\bhover:text-aui-fg\b)(?![^"`\n]*(?:underline|hover:bg-|\bbg-|\bborder\b|border-b|\bsize-\d|composerIconControl))[^"`\n]+["`]/,
    ),
    CAPTIONS,
  );
  onlyAllowed("tool names in a run", count(/\btools\b[^\n;]*\.join\(", "\)/), {});
});

test("Get Started and a project's setup ask one thing a screen, from the same parts", () => {
  const text = (file: string) => sources.find((s) => s.file === file)?.text ?? "";
  for (const file of ["GetStarted.tsx", "ProjectSetup.tsx", "SetupIntegrations.tsx"]) {
    assert.match(text(file), /<SetupScreen\b/, `${file}: a screen of its own (DES-200)`);
    // Continue comes first and every action is one width: SetupActions draws them.
    assert.match(text(file), /<SetupActions\b/, `${file}: actions of one width (DES-199)`);
    assert.doesNotMatch(
      text(file),
      /className=\{primary\}|<h1\b/,
      `${file} draws its own heading or main button. Use SetupScreen and SetupActions (DES-200).`,
    );
  }
  // Every guide moves the same way, and a page to set up has one button into its guide.
  for (const file of ["GetStarted.tsx", "ProjectSetup.tsx"])
    assert.match(text(file), /\buseSetupFlow\b/, `${file} moves by useSetupFlow (DES-200)`);
  assert.match(text("Projects.tsx"), /page: "project-setup"/, "one Set Up button (DES-082)");
  assert.match(text("SetupScreen.tsx"), /setupActions =\s*"sticky [^"]*\bsm:auto-cols-fr\b/);
  // The ways out are icons alone, so Continue is the one button that stands out.
  assert.doesNotMatch(
    text("SetupScreen.tsx"),
    /\{words\.(?:back|later)\}\s*<\/button>|className=\{button\}/,
    "SetupScreen.tsx boxes a way out. Back is a left arrow and leaving is a cross (DES-200).",
  );
});

test("a store's things are StoreRow, and neither store has a fold or a tab", () => {
  const text = (file: string) => sources.find((s) => s.file === file)?.text ?? "";
  for (const file of ["AgentStore.tsx", "Connections.tsx"])
    assert.match(text(file), /<StoreRow\b/, `${file} draws its own rows. Use StoreRow (DES-197).`);
  for (const file of ["AgentStore.tsx", "Connections.tsx", "StoreRow.tsx"])
    assert.doesNotMatch(
      text(file),
      /<Fold\b|<details\b|<SplitButton\b/,
      `${file} hides something behind an arrow or a fold. A row's details are its drawer (DES-197).`,
    );
  assert.doesNotMatch(
    text("workspace-navigation.ts").match(/if \(hub === "customize"\) \{[\s\S]*?\n {2}\}/)?.[0] ??
      "",
    /agent-store/,
    "the Agent Store is opened from Agents and has no tab (DES-197)",
  );
});

/** Muted words that are pressed and may stay so: a path, a tab, and what the transcript draws. */
const CAPTIONS: Record<string, { n: number; why: string }> = {
  "Limits.tsx": { n: 1, why: "a fold's name, beside its eye" },
  "Projects.tsx": { n: 1, why: "the first part of a path" },
  "ResponseActivity.tsx": { n: 3, why: "a step of the transcript" },
  "Room.tsx": { n: 1, why: "a step of the transcript" },
  "Workspace.tsx": { n: 1, why: "the first part of a path" },
  "ui.tsx": { n: 1, why: "the first part of a page's path" },
};

/**
 * The muted paragraphs the empty-state check still finds, and why each one
 * stays: a hint, a status that is announced, or a file another change owns.
 */
const EMPTY_ALLOWED: Record<string, { n: number; why: string }> = {
  "AgentCreate.tsx": { n: 1, why: "a hint naming the model a new agent starts on" },
  "BangCommand.tsx": { n: 1, why: "a command that printed nothing, a result line" },
  "WorkbenchTerminal.tsx": { n: 1, why: "a command that printed nothing, a result line" },
  "OutcomeActions.tsx": { n: 2, why: "notes on what saving needs, not a list" },
  "RunUsage.tsx": { n: 1, why: "a run whose usage is not reported yet, a status" },
  "Assignments.tsx": { n: 1, why: followUp },
  "Corpora.tsx": { n: 4, why: followUp },
};
