# UI standards

What every page of the console is built to, on one page. Read it before you add
or change a page. Each rule names the part that already does it and the
requirement behind it. The parts are listed in full under Console patterns in
[AGENTS.md](https://github.com/urmzd/humagen/blob/main/AGENTS.md), and the reasons are in the
[design requirements](design-requirements.md).

## The page

- **A header is a title or its tabs, never both, and never a line of explanation
  under either.** `Page`.
- **Everything on a page ends at the same two edges**: the header's actions, the
  sections, the lists. Do not cap a list narrower than its header. A form or a
  guide takes `narrow`, which moves the header in with it.
- **One layout per page and one primary action in view** (DES-091).
- **A section is `Section`**; settings are a `SettingsGroup` of `SettingRow`s.

## A tab, or a page

- **A hub's tabs are the kinds of thing a person keeps**: Agents, Skills,
  Automations. A place that only adds to one of them is a page opened from it,
  as New Agent and the Agent Store are, and its header is the path back
  (DES-197).
- **A place has one name everywhere**: its title, the control that opens it,
  Search, messages and guides.
- **So has a thing** (DES-201). The Library holds Files, Artifacts and Knowledge
  bases, and a knowledge base holds Sources. The words of the API and the code
  (corpus, deliverable) are never on screen, in an error or in what agents are
  told. The names are in the [vocabulary](../architecture/vocabulary.md).

## A row

- **A row is a mark, a name, a line or two, where it stands, one verb, then ⋮**
  in that order. `StoreRow` for things to add, `SettingRow` for settings,
  `DataTable` for records, `ItemCard` for things browsed by picture.
- **The verb is the next thing to do**: Add, Connect, Set Up. Once it is done a
  `Pill` says so, and the rest is under ⋮.
- **Taking away is never as loud as adding.** Remove is last under ⋮, then asks
  once in place (`Confirm`).
- **The whole row opens what it is about**, in a `Drawer` or on its page.

## A control looks like one

- **What a person can press looks pressable before they touch it.** A verb in a row
  is a button with an edge: `button`, or `primary` for the page's one main action.
  A way back and See All are `textAction`, which is underlined. Muted words that
  only change under a pointer are a caption, and nobody presses a caption
  (DES-196).
- **The button says which way it goes.** Set Up starts a thing, Change opens one
  that is done, Hide closes what is open and is the quieter of the two.
- **The whole row may be the target too**, but the button is still drawn.
- **Where a person is stands out**: the open step's dot is long, a done one is
  filled.

## A list of facts

- **Never a run of names.** Tools, agents and connections are pills, each in words
  a person would say, with the mark of the service it belongs to. The raw name is
  on hover (DES-198).
- **Group what differs in consequence.** Tools go under Can read, Can write and
  Destructive, in that order, as the platform declares them. `ToolPills` does it.
  Never guess a group from a name.
- **More than about six of anything needs headings**, or it is a wall.

## Lining up

- **One set of columns in a list**: a mark, the words, the control at its end
  (DES-199). An indent never moves a control off its edge.
- **One box.** Rows inside a boxed row sit on hairlines, never in a second box.
- **What rows have in common is a label above them**, not a line on each.
- **A form is its fields, then its actions under them.** Actions side by side or one
  under the other are the same width (`setupActions`).
- **A helper line earns its place.** If a person can act without it, take it out.
- **Marks share a centre line.** The picture, icon or bell that starts a line stands in
  `aui-mark`, or is centred in a column as wide as the picture above it. What says a
  mark's state is a dot on it, never a second mark that pushes it over. The
  screens' `mark` check measures this in every transcript.
- **What wraps starts where the words do.** A mark stays on the first line of its words,
  and a record under them (who approved, and when) starts on their edge. The `mark`
  check measures this for every decision, waiting or answered.
- **An approval names what it shows as the console does**: Warehouse, Knowledge base,
  Query, never the call's own `connector`, `corpus` and `sql` (`copy.callFields`).

## Setting up

- **One question a screen**, never a list of steps that open in place (DES-200). The
  order is what the next step needs: a name, a model provider, its key, an agent.
  The last screen starts the first piece of real work.
- **A screen is `SetupScreen`** (`SetupScreen.tsx`): a heading that asks, one line on
  why, the answer, then the actions.
- **Continue is the main action on every screen.** It saves and moves on. It is not
  called Save here, or Set Up here and Connect there.
- **Skip where a person can do without an answer.** Where they cannot, there is no
  Skip, and Do This Later leaves with the way back kept.
- **The ways out are quiet.** A left arrow goes back and a cross leaves: icons alone,
  no box, their drawing on the column's edges. Skip is a word with no edge under or
  beside Continue, the same width. Nothing else is as loud as Continue.
- **Choose, then give.** What there is to choose from is one screen, each a
  `SetupPick` with a radio button at its end. What the choice takes is the next.
- **Nothing moves but the question.** The heading, Back, Do This Later and the dots
  stand at one place, and the actions stay in view under a long screen.
- **The window is the guide's alone.** No sidebar, no bar and no places beside it.
- **Every screen has an address**, so the browser's Back is the same as Back.
- **A page that needs setting up has one Set Up button**, never a list of Add buttons.
  It opens the guide, which moves by `useSetupFlow` (`setupFlow.ts`): Get Started for
  the workspace, `ProjectSetup` for a project, `CorpusSetup` for a knowledge base.
  What is set up already is listed under the button, each with Edit or View (DES-082).
- **Making a thing is its guide too.** The first screen asks its name, and Continue
  makes it, so leaving at any point keeps what was answered.
- **Say what a choice costs before it is made**, once, as the label over the rows it
  is true of.
- **Leave out a step with nothing to answer**: nothing to pick from, or no right to.

## Showing and hiding

- **No chevrons anywhere** (DES-196), and no browser triangle or ▸. The owner has
  asked for this many times, and then: "no chevrons anywhere, remove the last arrows"
  (2026-12-26). In place of one:

  | Where a chevron was | Now |
  |---|---|
  | A line that opens in place | An eye at its end: `OpenMark`, or `SummaryMark` in a `<summary>` |
  | A dropdown, a filter or a setting's value | The words alone |
  | The second half of a split button | ⋮, the same mark as every other menu |
  | A row that leads somewhere | Nothing. The whole row is pressed |
  | A path | `/` between its parts |
  | Back, a step through a set, a strip that scrolls | An arrow with a shaft |
  | Inside the sidebar's own icon | A plain panel. Its name says Open or Close |

- **Write short things out.** The model, the tools, a status and a count are
  never folded. If a row has no room for them, they go in its drawer.
- **Show is an eye, Hide is a slashed eye**, alone, with no box and no word:
  `ExpandButton`, `Fold` and `SetupGroup`. A button with a word does something.
- **An eye has one size and two places.** The owner, of eyes that had landed wherever
  an arrow used to be: "what's with the misalignment here?" (2026-12-26).

  | What it opens | Where the eye is |
  |---|---|
  | A heading or a line of text: Recent, Setup, "Thought for 3s", a failure | 8px after the last word: `gap-2`, or `ExpandButton` with `after` |
  | A row in a box, a list or a table: a changed file, a step, an alert | Last, at the row's right edge, after its count or time: `Fold` with `spread` |

  The eyes of one list stand in one column, and so do its counts: a total stands over
  the numbers it adds up. What starts a line starts at the same left edge as the
  lines around it. The screens' `eye` check measures the eyes on every captured screen.
- **Fold what is long and rarely needed** with `Fold`. A fold holds no fold.

## A file

- **A file shows what it looks like**, over its name: the picture, the first lines,
  the first rows in their columns, or a PDF's first page. Its name alone, or a
  download arrow, is not enough. The owner: "file previews are a must" (2026-12-26).
- Draw it with `FileThumb`, or `FilePicture` where the bytes have to be read
  first. Do not draw another. Its lines start on the name's edge, with no page
  inside the card, and a long name is cut before its type.
- Pressing it opens it here. Download is beside it once it is open, and is what
  pressing does only for a file that cannot be shown.
- The table of what each kind shows is DES-202.

## An empty page

- **Say what is missing and offer the one way to fill it.** `Empty` with
  `action` (DES-165).

## Before you call it done

1. Look at it at 1280 and at 390 wide, light and dark, in Chromium.
2. Put it beside its nearest sibling page. The same kind of thing looks and works
   the same on both. If it does not, move both to one part.
3. Count the marks: arrows, boxes in boxes, buttons of equal weight. Take out each
   one a person would not miss.
4. Run `pnpm test` in `apps/console`. `consolidation-guard.test.ts` fails when a
   retired way of doing one of these comes back.
5. When the owner corrects a pattern, fix every place that has it, add the rule
   here and in AGENTS.md, and add a guard test, so it is said once.
