// The page's own tests: run with `node --test tools/designer/test/core.test.js`
// (go test ./tools/designer runs them when node is installed).
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');

globalThis.window = globalThis;
require(path.join(__dirname, '..', 'js', 'theme.js'));
require(path.join(__dirname, '..', 'js', 'captures.js'));
const C = require(path.join(__dirname, '..', 'js', 'core.js'));

// cellsAlike counts the cells of two grids that hold the same
// character, and of those that draw something, the ones in the same
// color.
function cellsAlike(a, b) {
  let same = 0, colored = 0, sameColor = 0;
  for (let i = 0; i < a.cells.length; i++) {
    const x = a.cells[i], y = b.cells[i];
    if (x.ch === y.ch) same++;
    if (x.ch.trim() || x.reverse) {
      colored++;
      const fx = x.reverse ? 'r' + x.fg : x.fg, fy = y.reverse ? 'r' + y.fg : y.fg;
      if (fx === fy) sameColor++;
    }
  }
  return { text: same / a.cells.length, color: colored ? sameColor / colored : 1 };
}

test('the shipped captures are the screens of scripts/screens.sh', () => {
  assert.ok(window.BROOM_CAPTURES.length >= 10);
  for (const cap of window.BROOM_CAPTURES) {
    const grid = C.parseAnsi(cap.ansi, cap.cols, cap.rows);
    assert.equal(grid.cols, cap.cols, cap.name);
    assert.equal(grid.rows, cap.rows, cap.name);
    assert.ok(grid.cells.some((c) => c.fg), cap.name + ' has colors');
    assert.equal(C.guessMode(grid), 'dark', cap.name);
  }
});

test('an imported capture draws again as broom drew it', () => {
  for (const cap of window.BROOM_CAPTURES) {
    const doc = C.newDoc();
    const screen = C.importCapture(doc, cap);
    const want = C.parseAnsi(cap.ansi, cap.cols, cap.rows);
    const got = C.render(screen, { mode: 'dark', assets: doc.assets });
    const alike = cellsAlike(want, got);
    assert.ok(alike.text >= 0.995, `${cap.name}: ${(alike.text * 100).toFixed(1)}% of the cells hold the same character\n` +
      C.gridText(got));
    assert.ok(alike.color >= 0.95, `${cap.name}: ${(alike.color * 100).toFixed(1)}% of the drawn cells have the same color`);
    assert.ok(screen.elements.length > 2, cap.name + ' is more than its capture');
  }
});

test('the capture layer is the capture itself', () => {
  const cap = window.BROOM_CAPTURES[0];
  const doc = C.newDoc();
  const screen = C.importCapture(doc, cap);
  const layer = screen.elements[0];
  assert.equal(layer.type, 'capture');
  assert.ok(layer.locked && layer.hidden);
  const only = { ...screen, elements: [{ ...layer, hidden: false }] };
  const got = C.render(only, { mode: 'dark', assets: doc.assets, dimCaptures: false });
  const want = C.parseAnsi(cap.ansi, cap.cols, cap.rows);
  assert.equal(C.gridText(got), C.gridText(want));
  for (let i = 0; i < want.cells.length; i++) {
    if (want.cells[i].ch.trim()) assert.equal(got.cells[i].fg, want.cells[i].fg, 'cell ' + i);
  }
});

test('the frame of broom is recognized', () => {
  const byName = Object.fromEntries(window.BROOM_CAPTURES.map((c) => [c.name, c]));
  const kinds = (name) => {
    const doc = C.newDoc();
    return C.importCapture(doc, byName[name]).elements.map((e) => e.type);
  };
  assert.ok(kinds('02-review').includes('header'));
  assert.ok(kinds('02-review').includes('list'));
  assert.ok(kinds('02-review').includes('keyhints'));
  assert.ok(kinds('02-review').includes('separator'));
  assert.ok(kinds('08-confirm').includes('buttons'));
  assert.ok(kinds('08-confirm').includes('bignum'));
  assert.ok(kinds('18-scanning').includes('progress'));
  const home = C.importCapture(C.newDoc(), byName['01-home']);
  const head = home.elements.find((e) => e.type === 'header');
  assert.equal(head.props.variant, 'masthead');
  assert.ok(head.props.keys.includes('enter'), 'the keys are in the masthead');
  const list = home.elements.find((e) => e.type === 'list');
  assert.equal(list.props.cursorStyle, 'pill');
});

test('a plain text capture imports too', () => {
  const cap = window.BROOM_CAPTURES.find((c) => c.name === '02-review');
  const text = cap.ansi.replace(/\x1b\[[0-9;]*m/g, '');
  const doc = C.newDoc();
  const screen = C.importCapture(doc, { name: 'plain', text, cols: cap.cols, rows: cap.rows });
  const got = C.gridText(C.render(screen, { mode: 'dark', assets: doc.assets }));
  const want = C.gridText(C.parseAnsi(cap.ansi, cap.cols, cap.rows));
  assert.equal(got, want);
  const types = screen.elements.map((e) => e.type);
  assert.ok(types.includes('header') && types.includes('list') && types.includes('keyhints'), types.join(','));
});

test('a design survives saving and loading', () => {
  const doc = C.newDoc();
  doc.screens.push(C.importCapture(doc, window.BROOM_CAPTURES[2]));
  const s = C.newScreen('Mine', 100, 30);
  const el = C.newElement('box', 3, 4, { w: 20, h: 5 });
  el.props.title = 'Hello {braces}';
  s.elements.push(el, C.newElement('buttons', 2, 20));
  s.comments.push({ id: 'c1', anchor: { element: el.id }, resolved: false, thread: [{ id: 'm1', author: 'Ann', text: 'Bigger?', at: '2026-12-13T10:00:00Z' }] });
  s.comments.push({ id: 'c2', anchor: { x: 5, y: 6 }, resolved: true, thread: [{ id: 'm2', author: 'Bob', text: 'ok', at: '2026-12-13T10:01:00Z' }] });
  doc.screens.push(s);

  const json = C.save(doc);
  const back = C.load(json);
  assert.deepEqual(back, JSON.parse(json));
  assert.equal(C.save(back), json, 'saving again writes the same file');
  assert.equal(back.format, 'broom-design');
  assert.equal(back.version, C.VERSION);
  assert.equal(C.gridText(C.render(back.screens[1], { assets: back.assets })), C.gridText(C.render(s, { assets: doc.assets })));
});

test('a file that is not a design is refused with a reason', () => {
  assert.throws(() => C.load('{nope'), /not JSON/);
  assert.throws(() => C.load('{"format":"other","version":1,"screens":[]}'), /format/);
  assert.throws(() => C.load({ format: 'broom-design', version: 99, screens: [] }), /newer/);
  assert.throws(() => C.load({ format: 'broom-design', version: 1, screens: [{ id: 's', cols: 80, rows: 24, elements: [{ id: 'a', type: 'nope', x: 0, y: 0, w: 1, h: 1 }] }] }), /type/);
  assert.throws(() => C.load({ format: 'broom-design', version: 1, screens: [{ id: 's', cols: 80, rows: 24, elements: [{ id: 'a', type: 'text', x: 0.5, y: 0, w: 1, h: 1 }] }] }), /whole number/);
});

test('a file of version 1 opens without its logo', () => {
  const doc = C.load({ format: 'broom-design', version: 1, screens: [{ id: 's', name: 'x', cols: 80, rows: 24, elements: [
    { id: 'a', type: 'logo', x: 30, y: 1, w: 42, h: 4, props: { phase: 0.2 } },
    { id: 'b', type: 'header', x: 0, y: 0, w: 80, h: 5, props: { variant: 'masthead', logo: true, rule: true } },
  ], comments: [{ id: 'c', anchor: { element: 'a' }, resolved: false, thread: [{ id: 'm', author: 'Ann', text: 'No logo', at: '2026-12-13T10:00:00Z' }] }] }] });
  assert.equal(doc.version, C.VERSION);
  const els = doc.screens[0].elements;
  assert.deepEqual(els.map((e) => e.type), ['header']);
  assert.equal('logo' in els[0].props, false);
  assert.deepEqual(doc.screens[0].comments[0].anchor, { x: 30, y: 1 }, 'a comment on the logo stays where it was');
  assert.throws(() => C.load({ format: 'broom-design', version: 2, screens: [{ id: 's', cols: 80, rows: 24, elements: [{ id: 'a', type: 'logo', x: 0, y: 0, w: 1, h: 1 }] }] }), /type/);
});

test('a file may leave out what has a default', () => {
  const doc = C.load({ format: 'broom-design', version: 1, screens: [{ id: 's', name: 'x', cols: 80, rows: 24, elements: [{ id: 'a', type: 'text', x: 1, y: 2, w: 10, h: 1, props: { text: 'hi' } }] }] });
  const el = doc.screens[0].elements[0];
  assert.equal(el.props.style, 'text');
  assert.equal(el.hidden, false);
  assert.deepEqual(doc.screens[0].comments, []);
  assert.equal(C.gridText(C.render(doc.screens[0])), '\n\n hi');
});

test('markup draws words in other styles', () => {
  const chars = C.parseMarkup('a {warn:B} {{c}}', { fg: 'text' });
  assert.equal(chars.map((c) => c.g).join(''), 'a B {c}');
  assert.equal(chars[2].st.name, 'warn');
  assert.equal(C.plainOf('{nope:x}'), '{nope:x}', 'an unknown style is text');
});

test('the brief has every screen, its elements and its open comments', () => {
  const doc = C.newDoc();
  const s = C.newScreen('Review', 80, 24);
  const el = C.newElement('text', 2, 3);
  el.props.text = 'Hello';
  s.elements.push(el);
  s.comments.push({ id: 'c', anchor: { element: el.id }, resolved: false, thread: [{ id: 'm', author: 'Ann', text: 'Say more', at: '2026-12-13T10:00:00Z' }, { id: 'n', author: 'Bob', text: 'Agreed', at: '2026-12-13T10:05:00Z' }] });
  s.comments.push({ id: 'd', anchor: { x: 1, y: 1 }, resolved: true, thread: [{ id: 'o', author: 'Ann', text: 'Fixed', at: '2026-12-13T11:00:00Z' }] });
  doc.screens.push(s);
  const md = C.brief(doc);
  assert.match(md, /## 1\. Review \(80×24\)/);
  assert.match(md, /\n\n\n  Hello\n/);
  assert.match(md, /\| 1 \| Text \| text \| 2,3 \| 30×1 \|/);
  assert.match(md, /\*\*Ann\*\* .*Say more/);
  assert.match(md, /\*\*Bob\*\* .*Agreed/);
  assert.doesNotMatch(md, /Fixed/);
  assert.match(md, /Resolved comments: 1/);
});

test('every element type draws inside its box', () => {
  for (const type of Object.keys(C.TYPES)) {
    if (type === 'capture') continue;
    const s = C.newScreen('t', 100, 30);
    const el = C.newElement(type, 5, 5);
    s.elements.push(el);
    const grid = C.render(s);
    for (let y = 0; y < grid.rows; y++) {
      for (let x = 0; x < grid.cols; x++) {
        const inside = x >= el.x && x < el.x + el.w && y >= el.y && y < el.y + el.h;
        if (!inside) assert.equal(grid.cells[y * grid.cols + x].ch, ' ', `${type} draws at ${x},${y}`);
      }
    }
    assert.ok(grid.cells.some((c) => c.ch.trim()), type + ' draws something');
  }
});

test('an element that is not opaque shows what is under its blanks', () => {
  const s = C.newScreen('t', 20, 3);
  const under = C.newElement('text', 0, 0, { w: 20, h: 1 });
  under.props.text = 'abcdefghij';
  const over = C.newElement('text', 0, 0, { w: 20, h: 1 });
  over.props.text = 'X   Y';
  s.elements.push(under, over);
  assert.equal(C.gridText(C.render(s)), 'X   Y');
  over.props.opaque = false;
  assert.equal(C.gridText(C.render(s)), 'XbcdYfghij');
});
