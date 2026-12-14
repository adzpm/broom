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
  or drag it onto the screen. They are broom's own parts: the header (the
  title bar, or the tall masthead with the keys), text, a list with the
  cursor's band, the thin bar of a share and the solid bar of progress, big
  buttons, a big number, a box with a border, a separator, the key hints,
  and a checkbox or toggle row.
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

- **Preview** (P) plays broom's main motions on the screen: the cursor's
  band glides down a list and back, progress fills, the button breathes.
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
with the designer, or a file from `scripts/screens.sh` (`.ans` with colors,
or the plain `.txt` of `docs/screens`).

**Export → Brief** writes a Markdown file for whoever builds the screens:
for each screen, its text as a terminal shows it, every element with its
place, size and properties, and the open comments with their replies.
**Export → Screen** writes a PNG of the current screen.

## Captures

The screens the designer opens with come from
`scripts/screens.sh --ansi <dir>`, which writes each screen with its colors
(`<name>.ans`, ANSI escape sequences as tmux holds them) next to the plain
text in `docs/screens`. To take them again and update the page:

```sh
scripts/screens.sh --ansi tools/designer/captures 02-review   # one screen, or several by pattern
go test ./tools/designer -update                             # writes js/captures.js and js/theme.js
```

The same files come, in seconds and without tmux, from the tests that
capture `docs/screens` (see
[ARCHITECTURE.md](ARCHITECTURE.md#the-captures-of-the-screens)):

```sh
go test ./internal/screens -lang en -screen 02-review -ansi tools/designer/captures
```

The list of screens it opens with is `order` in
`tools/designer/designer_test.go`. `js/theme.js` is the theme of broom as
`internal/ui` makes it (its colors, the 64 steps of its gradient and the
big digits); `go test ./tools/designer` fails when either file is out of
date, so a change to the theme cannot leave the designer behind.

An import recognizes broom's parts in a capture: the title bar or the
masthead, the key hints, separators, a list with the cursor's band, big
buttons, big digits and the progress lane. It keeps one only when it draws
exactly what was captured; everything else becomes text, with its styles.
The page's tests (`tools/designer/test/core.test.js`, run by
`go test ./tools/designer` when `node` is installed, or by
`node --test tools/designer/test/core.test.js`) import every capture and
check that it draws again as broom drew it.

## The design file

A design file is JSON; `tools/designer/design.schema.json` is its JSON
Schema. Version 2 (a file of version 1 opens too, without the logo that
broom no longer has):

```json
{
 "format": "broom-design",
 "version": 2,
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
  | `header` | `variant` (`bar`, all in capitals, or `masthead`, under a line of air), `brand`, `title`, `badge`, `status`; for the masthead `facts` (a line each: label, tab, value) and `keys` (set against the right edge); `rule` |
  | `text` | `text`, `style`, `bold`, `underline`, `align`, `wrap` |
  | `list` | `items` (a line each; a tab before the part set right), `cursor` (from 0), `cursorStyle` (`band`, `pill` as on the main screen, whose band goes on over an indented line under the cursor's item, `none`), `style`, `rightStyle` |
  | `progress` | `variant` (`bar`, a thin line, or `lane`, the solid bar of progress), `fraction` (0 to 1) |
  | `buttons` | `yesKey`, `yes`, `noKey`, `no`, `phase` |
  | `bignum` | `value`, as broom formats it: `≈ 83 MB` |
  | `box` | `border` (`normal`, `rounded`, `thick`, `double`, `block`, `hidden`), `borderStyle`, `title`, `titleStyle`, `text`, `style`, `align`, `wrap` |
  | `separator` | `char`, `style`, `orientation` |
  | `keyhints` | `keys` (a line each: the key, a space, what it does), `variant` (`chips` or `column`) |
  | `checkbox` | `variant` (`checkbox` or `toggle`), `state` (`on`, `off`, `some`), `label`, `value`, `labelWidth`, `focused` |
  | `capture` | `asset` (an id in `assets`), `source`, `dim` |

  Every type also takes `padding` (`[top, right, bottom, left]`) and
  `opaque` (false lets what is under it show through its blanks).
- A comment is pinned to an element (`anchor.element`) or to a cell
  (`anchor.x`, `anchor.y`); its `thread` is the comment and its replies, each
  with its author and time.
- `assets` hold the captured screens the `capture` elements show: the text
  of each row, and runs of styled cells (`[column, width, style]`) into a
  table of styles. They are written a line each and never edited.

A designer refuses a file of a newer `version` than its own, and says why
when a file is not a design. When the format changes, the version goes up
and `migrate` in `js/core.js` brings older files forward.
