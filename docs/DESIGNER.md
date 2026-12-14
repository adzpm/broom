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

## Using it

- **Screens** are the tabs over the canvas. `+` adds one, `⎘` duplicates the
  current one, `🗑` deletes it (undo brings it back). Double-click a tab to
  rename it, drag it to reorder. The size of a screen is set over the canvas:
  80×24, 100×30, 120×40, or any other.
- **Elements** are on the left: click one to add it where there is room,
  or drag it onto the screen. They are broom's own parts, drawn as broom
  draws them now:
  - the **title bar**, one line in capitals over the brand rule, and the
    **masthead**, the tall top with a line of air, the facts on the left
    and the keys in columns at the right edge (broom has no logo and no
    mascot, and a screen whose masthead holds the keys has no line of key
    hints at its foot);
  - text, a **list with badges**, whose cursor is a band over the row and
    whose badges (`CAUTION`, `IN USE`, `NO ACCESS`) stand at the right edge
    of the row against the count and the size, and a **menu with a
    two-row band**, as on the main screen, where the band spans the item
    and its description under it;
  - the **progress lane**, a solid bar that grows by eighths over a faint
    track, and the thin **share bar**;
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
  and place in cells, padding, styles and what its type draws. Styles are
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

**Export → Brief** writes a Markdown file for whoever builds the screens:
for each screen, its text as a terminal shows it, every element with its
place, size and properties, and the open comments with their replies.
**Export → Screen** writes a PNG of the current screen.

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
masthead with its keys, the key hints of a footer, separators, a list with
the cursor's band and the badges of its rows, a menu with its two-row band,
big buttons, big digits and the progress lane. It keeps one only when it
draws exactly what was captured; everything else becomes text, with its
styles.

## The design file

A design file is JSON; `tools/designer/design.schema.json` is its JSON
Schema. Version 3 (see below for the older ones):

```json
{
 "format": "broom-design",
 "version": 3,
 "title": "broom screens",
 "theme": "dark",
 "created": "2026-12-13T10:00:00.000Z",
 "modified": "2026-12-13T11:30:00.000Z",
 "screens": [
  {
   "id": "s1",
   "name": "02-review",
   "cols": 80,
   "rows": 24,
   "source": "docs/screens/02-review.txt",
   "elements": [
    { "id": "e1", "type": "header", "name": "Title bar", "x": 0, "y": 0, "w": 80, "h": 2,
      "locked": false, "hidden": false, "group": null,
      "props": { "variant": "bar", "brand": "broom", "title": "Junk cleanup", "badge": "Sandbox", "status": "scanned in 0.0s", "rule": true } }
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

- Positions and sizes are whole cells: `x` from the left and `y` from the
  top, both from 0. `elements` are drawn in order, so a later one covers an
  earlier one.
- `props` hold what each type draws. Any property left out takes its
  default, so a file stays readable as the designer grows:

  | type | props |
  |---|---|
  | `header` | `variant` (`bar`, one line all in capitals, or `masthead`, under a line of air), for the bar `brand`, `title`, `badge`, `status`; for the masthead `facts` (a line each: label, tab, value) and `keys` (in columns of four at the right edge); `rule` (the brand rule under it: the bar has one, the masthead has not) |
  | `text` | `text`, `style`, `bold`, `underline`, `align`, `wrap` |
  | `list` | `items` (a line each: `label`, or `label⇥measures`, or `label⇥badge⇥measures`; see below), `cursor` (from 0), `cursorStyle` (`band`, a band over the row; `pill`, the two-row band of the main screen, which goes on over an indented line under the cursor's item; `none`), `style`, `rightStyle` (of the measures) |
  | `progress` | `variant` (`lane`, the solid bar of progress that grows by eighths over a faint track, or `bar`, a thin line for a share), `fraction` (0 to 1) |
  | `buttons` | `yesKey`, `yes`, `noKey`, `no`, `phase` |
  | `bignum` | `value`, as broom formats it: `≈ 83 MB` |
  | `box` | `border` (`normal`, `rounded`, `thick`, `double`, `block`, `hidden`), `borderStyle`, `title`, `titleStyle`, `text`, `style`, `align`, `wrap` |
  | `separator` | `char`, `style`, `orientation` |
  | `keyhints` | `keys` (a line each: the key, a space, what it does), `variant` (`chips` or `column`) |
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
