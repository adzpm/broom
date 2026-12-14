# The screen designer

`tools/designer` is a page for laying out broom's terminal screens before
they are built: move and edit the parts of a screen on a grid of terminal
cells, leave comments on them, and hand the result to whoever builds it as a
design file and a Markdown brief. It is a separate tool. Nothing in broom
reads it, and it changes nothing of how broom runs.

It is plain HTML, CSS and JavaScript: no build step, no dependencies, no
server.

![The designer with broom's review screen, the list selected](designer/edit.png)

## Opening it

Open `tools/designer/index.html` in Chrome or Safari, straight from disk
(double-click it, or `open tools/designer/index.html`). The first time, it
opens with broom's own screens, imported from the captures in
`tools/designer/captures`. After that it opens with whatever you left in it:
every change is kept in the browser at once.

The page speaks English or Russian, as the browser does; the button at the
top right switches.

## Components

broom draws its screens from a few shared pieces: the title bar, the key
hints at the foot, the rows of a tree, the badges, the progress lane. In
the designer each of them is a **component**, a parent, listed on the left
under **Components**, and the screens are made of **instances** of them.
Change a parent and every screen that uses it changes at once, as a
change to the Go code that draws it would.

![The Group row component: every tree on every screen draws its top rows with it](designer/components.png)

The components that come with the designer, each with the code that
draws it (`code` in the file; the page's tests check that the file and
the functions are there):

| Component | Drawn by | Where |
|---|---|---|
| Title bar | `internal/shell/frame.go`: `App.titleBar` | every screen but the home screens and the wide ones |
| Masthead | `internal/shell/frame.go`: `App.masthead`, `mastheadLines` | the home screens and the wide ones |
| Key hints | `internal/shell/frame.go`: `App.footer` (`Theme.Chip`) | the foot of a screen without a masthead |
| Tree list | `internal/ui/tree_view.go`: `Tree.View` | junk cleanup, uninstall, large files, duplicates, startup, undo, the rules |
| List row | `internal/ui/tree_view.go`: `Tree.renderRow` | every row of every tree |
| Group row | `internal/ui/tree_view.go`: `Tree.renderRow` (`Theme.Title` at the top) | the rows at the top of a tree |
| Cursor band | `internal/ui/theme.go`: `Theme.Selected` (`Theme.Band`) | the row under the cursor of a tree |
| Badge: CAUTION, IN USE, CHECK FIRST, PARTLY READABLE, NO ACCESS, STAYS, TAGS DIFFER, RUNNING, LOADED, NOT LOADED, DISABLED, BROKEN, LABEL CLASH, UNREADABLE | `internal/ui/tree_view.go`: `Tree.tone` (`Theme.Upper`) | the rows that say it |
| Module menu | `internal/shell/home.go`: `App.moduleLines`, `App.band`, `App.bandUnder` | the home screens |
| Settings rows | `internal/settings/view.go`: `Screen.viewMain` | the settings |
| Rule | `internal/ui/theme.go`: `Theme.Line` | the lines across a screen |
| Totals | `internal/ui/flow_view.go`: `Flow.totalsLines` | the line of the selection under a tree |
| Progress lane | `internal/ui/lane.go`: `Theme.Lane` | scanning |
| Share bar | `internal/ui/theme.go`: `Theme.Bar` | (none yet: disk usage draws its bars in its rows) |
| Big number | `internal/ui/big.go`: `Theme.Big` | scanning, and in the headline |
| Big buttons | `internal/ui/theme.go`: `Theme.Buttons` | every confirmation |
| Headline with a big number | `internal/ui/flow_view.go`: `Flow.viewConfirm`, `Flow.viewSummary`, `Flow.bigUnder` | the confirmation and the summary of a clean-up |

A tree is drawn row by row with the parents of its rows: the row under
the cursor by **Cursor band**, a row at the top by **Group row**, the
others by **List row**, and a badge by the **Badge** of its word. So a
change to Group row (its label in another style, say) shows in every
tree; a change to the CAUTION badge (its word or its style) on every row
that says it.

- **Edit a parent**: click it in Components (or **Edit the parent** on an
  instance). The canvas shows the parent alone, under a violet tab: its
  parts are elements like any other, so its styles, size, padding, its
  parts and where they stand all change as on a screen, and undo takes
  every change back. The panel says which Go code draws it and lists the
  screens that use it. Comments pin to a parent as to a screen. `Esc` or
  × goes back to the screens.
- **Where a parent is used**: the pointer over a parent in Components,
  a parent being edited, or a selected instance light up the tabs of the
  screens that use it, and its instances on the screen, in violet. The
  number after a parent is how many screens use it.
- **An instance** shows its parent at the top of the panel. What is
  changed on it (the title of a screen, its rows, which row is focused)
  is an **override**: marked with a violet dot, and given back to the
  parent with ↺; **Reset all overrides** gives all of them back.
  Everything not overridden follows the parent. An instance can be made
  wider or narrower than its parent: a part that reaches the right or the
  bottom edge of the parent stretches with it (a title bar on a screen of
  120 columns).
- **Detach** (⌥⌘B) turns an instance into the plain elements it draws,
  overrides included; a parent of several parts gives a group.
- **Make a component** (⌥⌘K, or ◇ in the bar over the canvas) of the
  selection: it becomes a new parent, and the selection one instance of
  it. ＋ on a parent, or dragging it onto the screen, puts an instance
  there.

![An instance of Title bar with its title overridden; the screens that use it are lit](designer/instance.png)

## Using it

- **Screens** are the tabs over the canvas. `+` adds one, `⎘` duplicates the
  current one, `🗑` deletes it (undo brings it back). Double-click a tab to
  rename it, drag it to reorder. The size of a screen is set over the canvas:
  80×24, 100×30, 120×40, or any other.
- **Elements** are on the left, under the components: click one to add
  it where there is room, or drag it onto the screen. They are plain
  elements, not shared: broom's own parts, drawn as broom draws them now:
  - the **title bar**, one line in capitals, its parts set apart by a
    dot (`BROOM · JUNK CLEANUP`, `SANDBOX · SCANNING`), over a line of
    air, and the **masthead**, the tall top with a line of air and the
    facts (broom has no logo and no mascot; the keys are in the line of
    key hints at the foot of every screen);
  - text, a **tree list**, a tree of broom row by row, a **list with badges**, whose cursor is a band over the row and
    whose badges (`CAUTION`, `IN USE`, `NO ACCESS`) stand at the right edge
    of the row against the count and the size, and a **menu with a
    two-row band**, as on the main screen, where the band spans the item
    and its description under it;
  - the **progress lane**, a solid bar that grows by eighths over a
    track of grey blocks, and the thin **share bar**;
  - big buttons, a big number, a box with a border, a separator, the key
    hints of the footer, and a checkbox or toggle row.
- **Select** with a click; a click on a grouped element selects its group,
  a double-click the element alone. Shift-click adds to the selection, and
  dragging across empty cells selects everything it touches.
- **Move** by dragging (Shift keeps to one axis) or with the arrow keys, a
  cell at a time (Shift: five). **Resize** with the handles. Everything
  snaps to cells.
- **Arrange** from the bar over the canvas or the panel: align (one element
  to the screen, several to each other), bring forward or send back (⌘] and
  ⌘[, with ⌥ to the front or the back), group and ungroup (⌘G, ⇧⌘G),
  duplicate (⌘D), delete (⌫), lock, hide. The layers on the left list every
  element from the top down, and lock and hide them; a locked element is
  picked there, not on the canvas.
- **Properties** of the selected element are on the right: its text, size
  and place in cells, padding, styles and what its type draws (the style
  of each of its pieces, too: the title and the status of a title bar,
  the keys of the key hints, the digits of a big number). Styles are
  the names of the Bristle theme (`internal/ui/theme.go`): `text`, `muted`,
  `faint`, `title`, `accent`, `hot`, `warn`, `bad`, `good`, `key`, `rule`,
  and `grad` (the gradient of headings), `band` (the cursor's band) and
  `chip` (a key). In text, `{muted:these words}` are drawn in another style;
  in a list, a tab sets the rest of the item against the right edge.
  Double-click an element to edit its text.
- **Undo and redo** (⌘Z, ⇧⌘Z) take back every change, comments included.
- **Comments**: pick the comment tool (✎, or C) and click an element to pin
  a comment to it, or an empty cell to pin it there. Put your name at the
  top first: every comment and reply keeps its author. The Comments panel
  lists them (open, resolved, or all; this screen or all screens); click one
  to jump to its pin. Threads take replies, and can be resolved and opened
  again. A comment on an element that is deleted stays at its place.
![Comments pinned to an element and to a cell, with a reply](designer/comments.png)

- **Preview** (P) plays broom's motions on the screen: the cursor's band
  glides from row to row on a spring (in a menu the description follows
  the item it is under), the progress lane fills, the button breathes.
  A screen change is not animated: broom shows every screen at once.
- **Dark and light**: the button at the top draws the screens in either
  theme of broom.

![A new screen built from broom's parts, with the Russian interface](designer/build.png)

The captured screen itself is kept under each imported screen as a locked,
hidden layer, *Capture: ...*: show it from the layers to compare a design
with what broom draws today.

## Files

**File → Save** (⌘S) writes the design to a `.json` file. In Chrome it
saves to the same file again after the first time; Safari, which has no
access to files, downloads it instead. **File → Open** (⌘O) reads one.
**File → New** starts again from broom's screens or from an empty screen.
**File → Import capture** adds a screen: one of the captures that come
with the designer, or a file from the tests of `internal/screens` or `scripts/screens.sh`
(`.ans` with colors, or the plain `.txt` of `docs/screens`).

**Export → Brief** writes a Markdown file for whoever builds the screens.
It puts the changes to the components first, each as one change to the
Go code: *Change Title bar in `internal/shell/frame.go`: affects 31
screens*, with what changed (``titleStyle`: `grad` → `hot``), the
screens, and the comments on the parent. Then each screen: its text as a
terminal shows it, what the design changed on it besides its components
(against the screen it was imported from: an override, an element moved,
added or removed), every element with its place, size and properties (of
an instance, what it overrides), and the open comments with their
replies.
**Export → Screen** writes a PNG of the current screen.

## Updating to current broom

The page keeps the design of last time, and a file keeps what it was
made of: the screens and the components as broom drew them then. When
broom has changed since (the designer ships other captures or other
components), the page says so over the canvas, with **Update to current
broom** and **Not now**:

![A design of an older broom: the page offers today's screens](designer/update.png)

The update takes the screens and the components the designer ships now
in place of the ones it shipped before, and keeps what is the design's
own:

- its own screens, as they are, and the screens that come with the
  designer and that it did not have are added after them;
- its own elements on a screen of broom (what the import did not make:
  an element that draws something the capture did not show, and that
  today's screen has nothing of the same kind in the place of), over
  today's screen;
- its comments: on the element of today that stands for the one they
  were on (the same part of broom, or what covers most of it), or, when
  there is none, at the cell where it was; on a parent, on the same part
  of today's parent;
- its own components.

Changes made to broom's own screens and parents are not kept: they are
what the update replaces. Undo takes the update back; **Not now** hides
the notice for this design until broom changes again.

A comment that a change to broom has answered ships in the designer,
resolved, with its answer, where it was: on a parent, or on a screen of
broom on the instance it was on. When a design holds the same comment
(on the same parent or screen, of the same minute), the update gives it
the answer and resolves it. The comments of the reviews of December 14,
2026, of the components and of the screens, ship so.

## Captures

The screens the designer opens with are in `tools/designer/captures`, one
`.ans` file each (the screen with its colors, as ANSI escape sequences),
and `js/captures.js` holds them for the page. They are drawn by the tests
of `internal/screens`, which drive the real interface in the process (see
[ARCHITECTURE.md](ARCHITECTURE.md#the-captures-of-the-screens)); the
designer's test runs them and takes the colored copies. The list it opens
with is `order` in `tools/designer/designer_test.go`: junk cleanup, the
settings, and a few screens of every module.

**The designer cannot fall behind.** `go test ./tools/designer` (and `task
designer`) fails when

- a capture in `tools/designer/captures` is not, byte for byte, what the
  interface draws now;
- `js/captures.js` is not made of those captures, or `js/theme.js` is not
  the theme of `internal/ui` (its colors, the 64 steps of its gradient and
  the big digits);
- the page's own tests fail: they import every capture and check that it
  draws again as broom drew it, and that the progress lane and the share
  bar are those of `ui.Theme`.

So a change to the interface that is not followed by the command below
turns the macOS job red, as a change to `docs/screens` does. After a
change to `internal/ui`, `internal/shell`, a module's screens or the
words (`docs/screens` first, then the designer):

```sh
task screens:update       # docs/screens
task designer:update      # = go test ./tools/designer -update
```

`-update` draws the screens again, writes `captures/*.ans`, `js/captures.js`
and `js/theme.js`, and deletes a capture that is no longer in the list.
The tests draw over a macOS sandbox, so on Linux the comparison with the
interface is skipped (the macOS job does it); the page's own tests run
everywhere `node` is installed, or with `node --test
tools/designer/test/core.test.js`.

One screen, `18-scanning`, is caught half way by timing and only a terminal
can capture it. It is taken with `scripts/screens.sh --ansi
tools/designer/captures 18-scanning`; the test checks its text against
`docs/screens/18-scanning.txt` and its lane against `ui.Theme.Lane`.

To add a screen to the list, put its name (a name of `scripts/screens.sh
--list`) in `order` and run `task designer:update`.

An import recognizes broom's parts in a capture: the title bar or the
masthead with its facts, the key hints of a footer, separators, a tree
row by row (its checkboxes, levels, badges, counts and sizes), a list
with the cursor's band, a menu with its two-row band, big buttons, big
digits and the progress lane. It keeps one only when it draws exactly
what was captured; everything else becomes text, with its styles. Then
what a component draws becomes an instance of it, with what is the
screen's own as overrides, each only where the screen then draws exactly
as before. The page's tests check that every capture, rebuilt from the
shipped components and their instances, draws again as broom drew it,
character for character.

## The design file

A design file is JSON; `tools/designer/design.schema.json` is its JSON
Schema. Version 4 (see below for the older ones):

```json
{
 "format": "broom-design",
 "version": 4,
 "title": "broom screens",
 "theme": "dark",
 "created": "2026-12-13T10:00:00.000Z",
 "modified": "2026-12-13T11:30:00.000Z",
 "base": "ea575b486522796b",
 "components": [
  { "id": "k-titlebar", "name": "Title bar", "code": "internal/shell/frame.go: App.titleBar", "w": 80, "h": 2,
    "parts": [ { "id": "p1", "type": "header", "name": "Title bar", "x": 0, "y": 0, "w": 80, "h": 2,
      "props": { "variant": "bar", "brand": "broom", "title": "Junk cleanup", "badge": "Sandbox", "status": "Scanned in 0.0s", "rule": false, "titleStyle": "grad" } } ],
    "comments": [] }
 ],
 "screens": [
  {
   "id": "s1",
   "name": "02-review",
   "cols": 80,
   "rows": 24,
   "source": "docs/screens/02-review.txt",
   "elements": [
    { "id": "e1", "type": "instance", "name": "Title bar", "x": 0, "y": 0, "w": 80, "h": 2,
      "locked": false, "hidden": false, "group": null,
      "props": { "component": "k-titlebar", "overrides": { "p1": { "status": "Confirm" } } } }
   ],
   "comments": [
    { "id": "c1", "anchor": { "element": "e1" }, "resolved": false,
      "thread": [ { "id": "m1", "author": "Ann", "text": "Shorter title?", "at": "2026-12-13T11:00:00.000Z" } ] },
    { "id": "c2", "anchor": { "x": 40, "y": 12 }, "resolved": true,
      "thread": [ { "id": "m2", "author": "Bob", "text": "Room for the details here.", "at": "2026-12-13T11:05:00.000Z" } ] }
   ]
  }
 ],
 "assets": { "a1": { "cols": 80, "rows": 24, "source": "docs/screens/02-review.txt", "lines": ["…"], "runs": [[[0, 11, 0]]], "styles": [{ "fg": "#FF6B35", "bg": null, "bold": true, "reverse": true, "underline": false }] } }
}
```

- `base` is a stamp of what the designer shipped when the design was
  made (its captures and its components); see *Updating to current
  broom*. A file without it is taken for one made before.
- `components` are the parents. Each is a small screen of its own: `w`
  and `h`, and `parts`, elements placed in its box (their ids are the
  component's own: `p1`, `p2`). `code` names the Go code that draws it.
  `role` marks the parents a tree draws its rows with (`row`, `group`,
  `cursor`, and `badge` with the word it draws in `match`). A component
  keeps its comments, pinned to its parts or its cells, as a screen does.
- An element of type `instance` draws its parent: `props.component` is
  the parent's id, `props.overrides` what it changes, by part and
  property (`{ "p1": { "title": "Confirm" } }`); the rest is the parent's.
  Its box may differ from the parent's: a part that reaches the right or
  bottom edge of the parent stretches with it. A part of a parent may be
  an instance of another (the big number of the headline); an override
  of it goes to that parent's first part.
- Positions and sizes are whole cells: `x` from the left and `y` from the
  top, both from 0. `elements` are drawn in order, so a later one covers an
  earlier one.
- `props` hold what each type draws. Any property left out takes its
  default, so a file stays readable as the designer grows:

  | type | props |
  |---|---|
  | `header` | `variant` (`bar`, one line all in capitals, or `masthead`, under a line of air), for the bar `brand`, `title`, `badge`, `status` and their styles `brandStyle`, `titleStyle`, `badgeStyle`, `statusStyle`; for the masthead `facts` (a line each: label, tab, value) and `keys` (in columns of four at the right edge, as an older broom had them; broom has them at the foot now), and `labelStyle`, `factStyle`, `keyStyle`, `descStyle`; `rule` (a brand rule under it, as an older broom drew under the bar; broom has none now) and `ruleStyle` |
  | `text` | `text`, `style`, `bold`, `underline`, `align`, `wrap` |
  | `tree` | `items`, a row each: the checkbox (`◼`, `◻`, `◧`, or `·` for a row that cannot be picked), a blank, two blanks a level, `▾ ` or `▸ ` for a group (two blanks for a row), the label; then after tabs the badge, the count of a group and the size: `◻   ▸ Trash⇥caution⇥2 items⇥5.3 MB`. `cursor` (from 0; -1 none), `countWidth` and `sizeWidth` (the columns of `Tree.renderRow`). The styles of its rows are those of List row, Group row and Cursor band; a badge draws as the Badge of its word, or in the style it is marked with (`{bad:unreadable}`), else muted |
  | `row` | one row of a tree, `item` as above, and the tokens a tree takes from it: `labelStyle`, `disabledStyle`, `markerStyle`, `boxAll`, `boxNone`, `boxSome`, `boxBlocked`, `countStyle`, `sizeStyle`, `bandStyle` and `pointer` (of the cursor's row, with `focused`) |
  | `badge` | `text` (put in capitals), `style` |
  | `instance` | `component`, `overrides` |
  | `list` | `items` (a line each: `label`, or `label⇥measures`, or `label⇥badge⇥measures`; see below), `cursor` (from 0), `cursorStyle` (`band`, a band over the row; `pill`, the two-row band of the main screen, which goes on over an indented line under the cursor's item; `none`), `style`, `rightStyle` (of the measures) |
  | `progress` | `variant` (`lane`, the solid bar of progress that grows by eighths over a track of grey blocks, or `bar`, a thin line for a share), `fraction` (0 to 1), `fillStyle`, `trackStyle` |
  | `buttons` | `yesKey`, `yes`, `noKey`, `no`, `phase`, `yesStyle` (the frame of the button that acts), `yesLabelStyle`, `noStyle`, `frameStyle` (the frame of the other); both are framed in the same thin line |
  | `bignum` | `value`, as broom formats it: `≈ 83 MB`; `digitStyle`, `unitStyle`, `signStyle` |
  | `box` | `border` (`normal`, `rounded`, `thick`, `double`, `block`, `hidden`), `borderStyle`, `title`, `titleStyle`, `text`, `style`, `align`, `wrap` |
  | `separator` | `char`, `style`, `orientation` |
  | `keyhints` | `keys` (a line each: the key, a space, what it does), `variant` (`chips` or `column`), `keyStyle`, `descStyle` |
  | `checkbox` | `variant` (`checkbox` or `toggle`), `state` (`on`, `off`, `some`), `label`, `value`, `labelWidth`, `focused` |
  | `capture` | `asset` (an id in `assets`), `source`, `dim` |

  Every type also takes `padding` (`[top, right, bottom, left]`) and
  `opaque` (false lets what is under it show through its blanks).
- In a list, what follows the first tab of an item stands at the right edge
  (a count and a size, in `rightStyle`). With two tabs the middle part is a
  **badge**: it is put in capitals (as `Theme.Upper` does), is `warn` unless
  it is marked (`{bad:no access}`, `{muted:running}`), and stands at the
  right edge of the room the measures leave, against them, at least two
  cells from the label, as `Tree.renderRow` sets it; a long label gives way
  to it. A badge without measures goes to the edge: `label⇥{bad:broken}⇥`.
- A comment is pinned to an element (`anchor.element`) or to a cell
  (`anchor.x`, `anchor.y`); its `thread` is the comment and its replies, each
  with its author and time.
- `assets` hold the captured screens the `capture` elements show: the text
  of each row, and runs of styled cells (`[column, width, style]`) into a
  table of styles. They are written a line each and never edited.

A designer refuses a file of a newer `version` than its own, and says why
when a file is not a design. When the format changes, the version goes up
and `migrate` in `js/core.js` brings older files forward, one version at a
time, when the file is opened (the next save writes the new version):

- **1 → 2**: broom has no logo any more. The logo is dropped, and a comment
  on it stays where it was.
- **2 → 3**: the masthead has no line under it (`rule` goes off) and holds
  the keys: where it has none and the screen has a line of key hints at its
  foot, the keys move up and the footer goes (a comment on it moves with
  them). A badge written after a label (`Trash {warn:CAUTION}⇥2 items`)
  moves to the right edge of its row. The captured screens a design keeps
  to compare with, where they are screens that come with the designer, are
  taken again, so that they show what broom draws now; a capture of the
  user's own is left as it was. Elements, positions and comments are not
  touched, and the title bar, the progress lane and the two-row band are
  drawn as broom draws them whatever version the file is.
- **3 → 4**: broom's parts are components. The design gets the
  components that ship with the designer, and its screens are made of
  them, as an import makes a captured screen: a list that is a tree of
  broom becomes a tree (holding the same words in the same colors, set
  out as broom sets a tree today, so a badge may move to where broom puts
  it), and what a component draws becomes an instance of it, each only
  where the screen then draws exactly as before. What is not shared stays
  as it was; comments stay on what they were pinned to.
