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
- **Where a person is stands out**: the open step's circle is heavier, a done one is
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

- **One set of columns in a list, at every depth**: a mark, the words, a button of
  one width. What opens under a row starts where its words do (`SetupChoice.tsx`,
  DES-199). An indent never moves a button off its edge.
- **One box.** Rows inside a boxed row sit on hairlines, never in a second box.
- **Closed rows are one line and one height.** Help shows while the row is open.
- **What rows have in common is a label above them**, not a line on each.
- **A form is its fields, then its actions under them.** Actions side by side or one
  under the other are the same width (`setupActions`).
- **A step with more than one part is split into them** (`SetupGroup`), and what to
  do with them is the last part.
- **A helper line earns its place.** If a person can act without it, take it out.

## Showing and hiding

- **No arrows on controls.** No chevron, no browser triangle, no ▸ beside a name
  (DES-196). The owner has asked for this more than once.
- **Write short things out.** The model, the tools, a status and a count are
  never folded. If a row has no room for them, they go in its drawer.
- **Show is an eye, Hide is a slashed eye**, alone, with no box and no word:
  `ExpandButton`, `Fold` and `SetupGroup`. A button with a word does something.
- **Fold what is long and rarely needed** with `Fold`. A fold holds no fold.
- **A row that opens a form in place** is `SetupRow` or `SetupChoice` and ends in
  its verb as a button, then the slashed eye while it is open.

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
