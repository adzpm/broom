// Constraints, tested against broom: each screen of 80x24 is resized in
// the designer to the size of a larger capture of the same screen
// (captures/*-wider.ans and others, which broom drew at that size), by
// the constraints of its blocks alone, and compared with it cell by
// cell. The parts broom keeps fixed (the frame, the totals, the buttons,
// the separators) must draw exactly where broom draws them, stretched as
// broom stretches them; what broom fills anew at another size (more rows
// of a list, text wrapped to the width) is listed, not compared.
// BROOM_RESIZE_REPORT=file writes the report of every difference.
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const C = require('./load.js')();

const CAPTURES = path.join(__dirname, '..', 'captures');

// [larger capture, its size, the screen of 80x24, the frame is the same,
// what broom draws anew at that size]
const PAIRS = [
  ['21-review-wider', 100, 28, '02-review', true, 'more rows of the tree: the tree takes the rows the bottom leaves (Flow.viewReview)'],
  ['22-confirm-wider', 100, 28, '08-confirm', true, 'more rows of the list of what goes (Flow.confirmList)'],
  ['settings-11-main-wider', 100, 28, 'settings-01-main', true, 'the hint under the settings wraps to the width (Screen.wrapped)'],
  ['dupes-24-wide-confirm', 100, 24, 'dupes-17-confirm', true, 'the explanation under the headline wraps to the width'],
  ['19-home-wider', 120, 36, '01-home', true, 'the introduction fits on one line (App.homeLines), so what follows it is a row higher'],
  ['16-confirm-wide', 120, 36, '08-confirm', false, 'from 30 rows broom draws the masthead instead of the title bar (App.mastheadOn): another frame'],
  ['settings-08-wide', 120, 36, 'settings-01-main', false, 'another frame (the masthead), and another setting under the cursor'],
];

// The parts whose place and size come from the layout alone.
const FIXED = { 'k-titlebar': 1, 'k-masthead': 1, 'k-keyhints': 1, 'k-totals': 1, 'k-rule': 1, 'k-buttons': 1, 'k-headline': 1, 'k-bignum': 1, 'k-lane': 1, 'k-settings': 1 };

function resized(doc, name, cols, rows) {
  const s = C.clone(doc.screens.find((x) => x.name === name));
  s.cols = cols;
  s.rows = rows;
  return s;
}

const doc = C.shippedDoc();
const report = ['| Larger capture | From | Size | Cells that differ | Rows | Why |', '|---|---|---|---|---|---|'];

for (const [wide, cols, rows, base, sameFrame, why] of PAIRS) {
  test(`${base} resized to ${cols}×${rows} by its constraints draws ${wide}${sameFrame ? '' : ' (another frame: listed only)'}`, () => {
    const want = C.parseAnsi(fs.readFileSync(path.join(CAPTURES, wide + '.ans'), 'utf8'), cols, rows);
    const s = resized(doc, base, cols, rows);
    const out = C.render(s, { lib: doc.components });
    const diffs = C.diffGrids(want, out.grid);
    const byRow = {};
    diffs.forEach((d) => { byRow[d.y] = (byRow[d.y] || 0) + 1; });
    report.push(`| ${wide} | ${base} | ${cols}×${rows} | ${diffs.length} | ${Object.keys(byRow).join(', ') || '—'} | ${why} |`);
    if (!sameFrame) return;
    // Every fixed part draws exactly what broom draws, where it does.
    let fixed = 0;
    out.tops.forEach((r) => {
      if (!r.instance || !FIXED[r.comp]) return;
      if (base === '01-home' && r.comp !== 'k-masthead' && r.comp !== 'k-keyhints') return;
      fixed++;
      const inside = diffs.filter((d) => d.x >= r.rect.x && d.x < r.rect.x + r.rect.w && d.y >= r.rect.y && d.y < r.rect.y + r.rect.h);
      assert.deepEqual(inside.map((d) => `${d.x},${d.y}: ${JSON.stringify(d.want.ch)} vs ${JSON.stringify(d.got.ch)}`), [], `${base}: ${r.comp} at ${JSON.stringify(r.rect)}`);
    });
    assert.ok(fixed >= 2, base + ' has fixed parts');
  });
}

test.after(() => {
  if (process.env.BROOM_RESIZE_REPORT) fs.writeFileSync(process.env.BROOM_RESIZE_REPORT, report.join('\n') + '\n');
});
