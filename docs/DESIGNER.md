# The screen designer

`tools/designer` is a page for laying out broom's terminal screens before
they are built: move and edit every block of a screen on a grid of terminal
cells, down to the parts of the masthead, leave comments on them, and hand
the result to whoever builds it as a design file, a Markdown brief and the
tree of every screen. It is a separate tool. Nothing in broom reads it, and
it changes nothing of how broom runs.

It is plain HTML, CSS and JavaScript: no build step, no dependencies, no
server.

![The designer with broom's review screen: the status at the top selected inside its component (a picture of the Title bar, before the Masthead took its place)](designer/edit.png)

## Opening it

Open `tools/designer/index.html` in Chrome or Safari, straight from disk
(double-click it, or `open tools/designer/index.html`). The first time, it
opens with broom's own screens, imported from the captures in
`tools/designer/captures`. After that it opens with whatever you left in it:
every change is kept in the browser at once. A design kept by an older
designer is brought up to this one when the page opens (see *The design
file*); its old text stays in the browser too, under
`broom-designer.doc.before-v5`.

The page speaks English or Russian, as the browser does; the button at the
top right switches.

## What the canvas shows

The canvas is broom's screen, cell for cell: the designer draws the grid of
cells its model makes, each character in its cell, each background over the
whole cell, in the terminal's font (SF Mono where the browser has it, else
Menlo), in cells as Terminal.app makes them: the font's advance and its
line height (ascent and descent), each rounded up to a whole point (SF Mono
at 11 points gives 7 by 14). Block characters (`█ ▀ ▄ ▌`, the eighths of the lane)
and box lines are drawn as shapes that fill their cell, so that big digits,
bands and frames join without seams, as a terminal that draws them itself does (Terminal.app draws them
from the font, and shows thin seams between them).

Each screen side by side with Terminal.app, showing the same capture:
[01-home](designer/terminal/01-home.png), [18-scanning](designer/terminal/18-scanning.png),
[05-help](designer/terminal/05-help.png), [02-review](designer/terminal/02-review.png),
[08-confirm](designer/terminal/08-confirm.png), [16-confirm-wide](designer/terminal/16-confirm-wide.png),
[settings-01-main](designer/terminal/settings-01-main.png), [dupes-06-review](designer/terminal/dupes-06-review.png).
The terminal's ground is its profile's (broom draws none).

The screens it opens with are broom's own: each is imported from a capture
of the real interface, and every block of it holds the words, colors and
sizes of that capture. Nothing is drawn by JavaScript that imitates the Go
code. `go test ./tools/designer` renders every screen and every component
with the code the canvas draws with and compares them with the captures cell
by cell (character, colors, bold, faint, reverse, underline); it fails on a
single difference, and when broom's interface changes and the designer is
not written again (see *Captures*).

## Blocks

Everything on a screen is a block:

- **Text**: words in a style of the Bristle theme, on one line or more.
  `{muted:these words}` draws words in another style.
- **Container**: a box of blocks, nested to any depth, like a `div` in a
  `div`. Its layout is one of
  - *absolute*: each child at an offset in cells from the edge it is
    anchored to (left, right or center) and from the top;
  - *row* or *column*: a stack, as `lipgloss.JoinHorizontal` and
    `JoinVertical` make one, with a gap between the children, an alignment
    along it (start, center, end, space between) and across it.

  Its width and height are fixed, fit what it holds, or fill its parent; it
  has padding, an optional border (thin, rounded, thick, double) in a style,
  and a fill: `band` draws the box as broom's cursor band, the text in it in
  the band's colors, as `Theme.Selected` draws a row.
- **Instance**: a component placed on a screen.

A block in a stack can still be moved: x and y then nudge it from where the
stack puts it.

## Components

broom draws its screens from a few shared parts. In the designer each is a
**component**, listed on the left, and the screens are made of
**instances** of them. Each is a tree of blocks as the Go code puts it
together; every block names the Go code that draws it, and every container
how it maps onto lipgloss.

| Component | Drawn by | Its blocks |
|---|---|---|
| Masthead | `internal/shell/frame.go`: `App.masthead`, `App.topRow`, `App.facts` | the top row: a left group (brand chip, separator, module name) and a right group, anchored right (status, separator, sandbox chip), inside a margin of two cells; under it the facts, a fact a row (its label and its value), shown on the main screens and hidden on the others |
| Key hints | `internal/shell/frame.go`: `App.footer` | a pair a key: its chip and its words |
| Headline | `internal/ui/flow_view.go`: `Flow.viewConfirm`, `Flow.headline`, `Flow.bigUnder` | the heading, the separator, the size or remark; a line of air; a Big number inside it |
| Big number | `internal/ui/big.go`: `Theme.Big` | the sign, the digits, the unit |
| Progress lane | `internal/ui/lane.go`: `Theme.Lane` | the bar and the track |
| Big buttons | `internal/ui/theme.go`: `Theme.Buttons` | each button, framed, and its label |
| Totals | `internal/ui/flow_view.go`: `Flow.totalsLines` | the rule; after the margin the size chip, the count, the filter |
| Rule | `internal/ui/theme.go`: `Theme.Line` | the line |
| Tree list | `internal/ui/tree_view.go`: `Tree.View`, `Tree.renderRow` | a row each, of three kinds (group row, list row, cursor row in the band): the margin of two cells, checkbox, indent, marker, label; badge, count and size at the right margin |
| Module menu | `internal/shell/home.go`: `App.moduleLines`, `App.band`, `App.bandUnder` | a module a row: number and title; the chosen one a band of two rows |
| Settings rows | `internal/settings/view.go`: `Screen.viewMain` | a setting a row: label and value; the chosen one in the band |
| Cursor band | `internal/ui/theme.go`: `Theme.Selected` | the row under the cursor of a list that is not a tree |

The words, colors and sizes of each component come from a capture of broom
(its reference screen); on every other screen its instance holds the words
broom put there: its **content**, which is the screen's, not an override.

Components that repeat a row (key hints, the facts, a tree, a menu) are
containers that repeat: their children are the kinds of row, and each
instance says which rows it has. A change to a kind changes every row of
that kind on every screen.

### Going into a component

Click picks a block at the level you are at; a double-click (or Enter) goes
into it and picks what is under the pointer there; Esc comes out a level.
The path of where you are is over the canvas, and the layers on the left
show the whole tree, open where the selection is.

![A component edited on its own: its blocks, one selected (a picture of the Title bar, before the Masthead took its place)](designer/components.png)

### Where an edit goes

When the selection is inside an instance, the switch over the canvas (or
**M**) says where an edit goes:

- **◇ Component: all screens**: the change is made to the component, and
  every screen that uses it follows (the status bar says how many). The
  words broom puts on a screen stay the screen's: a change to them is made
  on that screen only, even here.
- **This screen only**: the change is an **override** of this instance. It
  is marked with a violet dot, on the canvas, in the layers and on the
  property it changes; ↺ next to a property, or **Reset to component**,
  gives it back, and the instance has **Reset to component** for all of its
  overrides.

![The status moved on one screen only: an override, marked, with Reset to component](designer/instance.png)

A component can also be edited on its own: click it in Components (or
**Edit the component** on an instance). Its blocks are then the page's own,
and they can be restructured: moved into other containers in the layers,
wrapped, unwrapped.

Every block can be selected, moved (drag or arrows, Shift for five cells),
resized with the handles, given other words, another style of the theme,
another anchor, hidden, deleted (on one instance, as an override), and a
block can be added to any container. A block added to a component whose
rows repeat (the facts of the masthead, the keys, the rows of a tree)
goes into it once, after its rows, not into every row. Undo and redo take
every change back.

### Constraints

Every block has a constraint in each axis that says what it does when its
parent (the screen, a container, a component) changes size, as in Figma:

- horizontally **Left**, **Right** (it keeps its offset from that edge),
  **Left and right** (it stretches and keeps both margins), **Center** (it
  keeps its offset from the middle) or **Scale** (it keeps its share of the
  width, rounded to cells);
- vertically **Top**, **Bottom**, **Top and bottom**, **Center** or
  **Scale**.

The square under Constraints in the properties shows them: a toggle on each
side pins the block to that edge, both opposite sides stretch it, the lines
through the middle centre it; the two lists next to it say the same, with
Scale. On several blocks a value they do not share shows as Mixed, and a
change sets it on all of them. Changed on one instance it is an override,
marked and reset like any other. Changing a constraint keeps the block
where it is drawn. The selected block shows its pinned edges on the canvas:
a dashed line from each pinned edge to its parent's, with the margin in
cells.

![The constraints of the buttons of a confirmation: pinned left and to the bottom](designer/constraints-widget.png)

In a row or a column the stack places its blocks along it (fixed, fit or
fill); across it the block's own constraint aligns it (top, bottom, center)
or stretches it (top and bottom), as `lipgloss.JoinHorizontal` aligns the
heights of what it joins.

broom's screens come with the constraints broom's layout gives their parts,
and the panel names the Go code each comes from: the masthead stretches
across the top and the keys across the bottom
(`App.render`); the tree of a review takes the rows the bottom leaves, and
the separator, the details and the totals stay at the bottom
(`Flow.viewReview`); the list of a confirmation grows and the answers stay
last (`Flow.viewConfirm`); rules, bands and the rows of the settings and
the menu are as wide as the terminal. `test/resize.test.js` resizes screens
of 80×24 by their constraints alone to the size of larger captures of the
same screens (100×28, 100×24, 120×36), and checks cell by cell that the
frame, the totals, the buttons and the separators stand and stretch where
broom draws them; what broom fills anew at another size (more rows of a
list, text wrapped to the width) is listed,
not compared.

### Seeing a screen at another size

Drag the right edge, the bottom edge or the corner of the screen to see it
at another size, in whole cells, with the size shown while you drag; or
pick one of the sizes over the canvas: 80×24, 100×30, 120×36, 160×48, and
50×12, the smallest terminal broom draws in. That is a **preview**: the
screen keeps its own size (the size in the bar, which you can still type),
so trying sizes never changes the design. The bar over the canvas says so,
with **Make it the screen's size** (one step of undo) and **Back**.

![08-confirm of 80×24 seen at 120×36: the top stretches, the answers and the keys stay at the bottom (a picture of before the masthead)](designer/constraints-confirm-120x36-live-resize.png)

### Components of your own

Select blocks of a screen and **Wrap** them in a container (⌘G) or a row
(⌥⌘G); containers nest. **Make component** (⌥⌘K, ◇) turns a block, or
several wrapped first, into a component of your own (◆ in the list), and
the selection into an instance of it; ＋ on a component, or dragging it
onto a screen, places another. They work as broom's do: an edit of the
master changes every instance, an edit of one instance is an override.
A text of a component named a **slot** is filled by each instance (its
field is in the instance's properties). A component may hold instances of
others; components are renamed, duplicated and deleted in their
properties. **Detach** (⌥⌘B, ◈) turns an instance into the blocks it
draws.

![A component of two nested containers on two screens](designer/build.png)

## Copy and paste

Anything that can be selected can be copied: a block, a block inside a
component (the status of the masthead), a container with all it holds, an
instance, several at once. **⌘C** copies, **⌘X** cuts, **⌘V** pastes,
**⌘D** duplicates; the same are in **Edit** and in the menu of a right
click on the canvas and in the layers. While a text field has focus, the
keys are the field's.

Where a paste goes:

- in a component's own view: into the selected container, else into the
  one you are in, else into the component (every screen that uses it has
  it);
- on a screen: into the selected container or the one you are in when it
  is the screen's own, else onto the screen. A paste never goes into a
  component for every screen by itself: inside an instance it goes onto
  the screen, unless a container of the instance is selected and the
  switch over the canvas says **This screen only**, where it is an override
  of that instance (marked, and Reset takes it away);
- what was copied and is still selected (an instance, a container) gets
  the copy next to it, not inside it.

It goes in the cells where the copy was drawn; several blocks keep their
places to each other. Where the same thing already stands there (the
original, or what was just pasted), it goes a cell right and down, and
again. What is pasted is selected. Duplicate (⌘D) follows the same rules,
next to the original.

A pasted instance stays an instance of its component; a pasted block gets
new ids and keeps its overrides; comments are not copied. Cut and paste are
one step of undo each.

The clipboard is the system's: what is copied is JSON marked
`broom-designer` with the version of the file, so it pastes into another
tab or window of the designer, and a component of your own that the other
design does not have comes with it. Text copied from elsewhere pastes as a
text block (with ⌘V). Ctrl+C and Ctrl+V, which send no clipboard event on
a Mac, and the Paste of the menus use the designer's own last copy, which
every tab of the designer shares: the browser never asks for a permission
to read the clipboard.

![The menu of a right click on the canvas](designer/copy-context-menu-canvas.png)

## Comments

Pick the comment tool (✎, or C) and click a block to pin a comment to it,
or an empty cell to pin it there. Put your name at the top first: every
comment and reply keeps its author. The Comments panel lists them (open,
resolved, or all; this screen or all screens); click one to jump to its
pin. Threads take replies, and can be resolved and opened again.

![A comment pinned to the status at the top of a screen, with a reply](designer/comments.png)

## Files and exports

**File → Save** (⌘S) writes the design to a `.json` file; **File → Open**
(⌘O) reads one, of any version. **File → New** starts again from broom's
screens or from an empty screen. **File → Import capture** adds a screen
from a capture (`.ans` with colors, or the plain `.txt` of `docs/screens`):
the import finds broom's components in it, and keeps each only where it
draws exactly what was captured; the rest is text.

**Export → Brief** writes a Markdown file for whoever builds the screens.
It puts the changes to the components first, block by block: *Change
Masthead (`internal/shell/frame.go: App.masthead`): affects 42 screens*, then
for each changed block the Go code that draws it and the change in cells
(*offset −3,±0 cells, anchored right*; a width, a style, words). Then each
screen: its text as a terminal shows it, the overrides of its instances
block by block (*this screen only*), its own blocks added, moved or
removed, a table of how its blocks follow a resize (their constraints, the
Go code of broom's, ★ where the design changed broom's), and its open
comments.

**Export → Tree** writes every screen and component as a JSON tree: for
each block its type, layout, place and size, its constraints in both axes
(with their margins, the Go code that gives broom's parts theirs, how to
draw them with lipgloss, and whether they are broom's), style, text and slot, the Go
code that draws it, how it maps onto lipgloss, and whether it is as broom
draws it, changed in its component, overridden on a screen, or new. It is
meant to be complete enough to port the design to Go without the designer
open.

**Export → Screen** writes a PNG of the canvas.

## Updating to current broom

A design keeps in `base` what the designer shipped when it was made. When
broom has changed since, the page says so over the canvas, with **Update to
current broom** and **Not now**. The update takes today's screens and
components in place of those of before, and keeps what is the design's
own: its screens, its own blocks on broom's screens, the overrides of its
instances, its components, and its comments (on the block of today that
stands in the place of the one they were on, or at their cell). Changes
made to broom's own components are not kept: they are what the update
replaces. Undo takes the update back.

![A design of an older broom: the page offers today's screens](designer/update.png)

## Captures

The screens the designer opens with are in `tools/designer/captures`, one
`.ans` file each, and `js/captures.js` holds them for the page; the theme
is `js/theme.js`. They are drawn by the tests of `internal/screens`, which
drive the real interface in the process (see
[ARCHITECTURE.md](ARCHITECTURE.md#the-captures-of-the-screens)); one,
`18-scanning`, is caught half way by timing and is taken in a terminal with
`scripts/screens.sh --ansi tools/designer/captures 18-scanning`.

`go test ./tools/designer` (and `task designer`) fails when

- a capture is not, byte for byte, what the interface draws now;
- `js/captures.js` or `js/theme.js` is not what the captures and the theme
  of `internal/ui` make;
- a screen the designer opens with, or a component it ships, does not draw
  what broom drew, cell for cell (`cells_test.go`, which runs
  `test/export.js` with node: on CI node must be there);
- the page's own tests fail (`node --test tools/designer/test/`);
- the page, opened from file:// in a headless Chrome and used with the
  mouse and the keys only (`test/browser/use-*.test.js`, run by
  `TestThePageByHand` when node and Chrome are installed, as on CI),
  does not do what a person asks: one block added is one block, ⌘C ⌘V
  and Ctrl+C Ctrl+V paste once where they should, the menus, wrapping,
  the layers, a component of one's own.

After a change to `internal/ui`, `internal/shell`, a module's screens or
the words:

```sh
task screens:update       # docs/screens
task designer:update      # = go test ./tools/designer -update
```

To add a screen to those the designer opens with, put its name (a name of
`scripts/screens.sh --list`) in `order` in `designer_test.go` and run
`task designer:update`.

## The design file

A design file is JSON; `tools/designer/design.schema.json` is its JSON
Schema. Version 7:

```json
{
 "format": "broom-design",
 "version": 7,
 "title": "broom screens",
 "theme": "dark",
 "base": "…",
 "components": [
  { "id": "k-masthead", "name": "Masthead", "code": "internal/shell/frame.go: App.masthead", "builtin": true,
    "root": { "id": "mast", "type": "container", "layout": "column", "sizeW": "fixed", "w": 80, "children": [
      { "id": "top", "type": "container", "layout": "absolute", "padding": [0, 2, 0, 2], "sizeW": "fill", "h": 1, "children": [
        { "id": "left", "type": "container", "layout": "row", "anchor": "left", "children": [
          { "id": "brand", "type": "text", "text": " BROOM ", "style": "band", "code": "internal/shell/frame.go: topRow — th.Band(…)" } ] },
        { "id": "right", "type": "container", "layout": "row", "anchor": "right", "children": [ "…" ] } ] },
      { "id": "facts", "type": "container", "layout": "column", "padding": [1, 0, 0, 2], "repeat": true, "children": [ "…" ] } ] } }
 ],
 "screens": [
  { "id": "s1", "name": "uninstall-02-applications", "cols": 80, "rows": 24, "source": "docs/screens/uninstall-02-applications.txt",
    "nodes": [
     { "id": "uninstall-02-applications-1", "type": "instance", "component": "k-masthead", "x": 0, "y": 1, "w": 80, "h": 1,
       "content": { "title": { "text": "UNINSTALL APPLICATIONS" }, "status": { "text": "11 APPLICATIONS" }, "facts": { "hidden": true } },
       "overrides": { "status": { "x": 2 } } }
    ],
    "comments": [ { "id": "c1", "anchor": { "node": "uninstall-02-applications-1/top/right/status" }, "resolved": false,
      "thread": [ { "id": "m1", "author": "Ann", "text": "Status further in?", "at": "2026-12-14T11:00:00.000Z" } ] } ] }
 ],
 "assets": { "a-02-review": { "cols": 80, "rows": 24, "source": "docs/screens/02-review.txt", "ansi": "…" } }
}
```

- A screen is an absolute container of `cols` by `rows`; `nodes` are its
  blocks, drawn in order.
- An instance names its `component`; `content` holds the screen's own
  words for blocks of it (as broom drew them), `overrides` what the owner
  changed on this instance, and `extra` blocks added on this instance only.
  Their keys are the ids of the blocks in the component; for a block in a
  component placed inside it, that instance's id, `/`, the block's id; for
  a block of the item i of a repeating container, `id[i]/` first.
- A comment is pinned to a block, by its path on the screen (the ids from
  the top, `/` between), or to a cell.

A designer refuses a file of a newer `version` than its own, and says why
when a file is not a design. An older file is brought forward when it is
opened (the next save writes version 7):

- **1 → 4**: as the designer of version 4 did (`js/legacy.js`): the logo
  goes, the masthead loses its rule, badges move to the right edge, broom's
  parts become instances of the components of then.
- **4 → 5**: broom's screens become today's, made of blocks; what the
  design made itself (elements of its own, screens of its own, components
  of its own) stays as it was drawn, as blocks of type `legacy`; every
  comment stays, on the block of today that stands in the place of the one
  it was on (the same component, or what covers most of it), or at its
  cell; the comments of broom's components stay on them.
- **5 → 6**: constraints in both axes. Every block keeps its horizontal
  anchor and gets **Top**; the parts the import made of broom's screens
  take the constraints broom's layout gives them, as an import of today
  does. Nothing of the design's own changes.
- **6 → 7**: the Title bar is gone; the Masthead is the top of every
  screen, its top row what the Title bar drew and its facts what the
  Masthead of before drew. Every instance of the Title bar (on a screen,
  in a container, in a component of the design's own, on the clipboard)
  becomes one of the Masthead with the words it showed, its facts
  hidden, its overrides kept (the sandbox badge is the sandbox chip);
  every instance of the Masthead of before becomes one with its facts
  and no top row. The comments on either, or on their blocks, stay on
  the same blocks of the Masthead (`…/right/status` is
  `…/top/right/status`). Update to current broom then puts the owner's
  overrides and comments of the Title bar on today's masthead, a row
  lower. `test/migrate.test.js` opens designs saved by the designers of
  versions 4 and 6 (`test/fixtures`), and one of 6 made version 5, and
  checks that nothing of their own is lost.
