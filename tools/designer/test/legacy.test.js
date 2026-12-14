// The tests of the designer of version 4 (js/legacy.js), which opens
// files of versions 1 to 4 before they become version 5: run with
// `node --test tools/designer/test/legacy.test.js`
// (go test ./tools/designer runs them when node is installed).
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');

globalThis.window = globalThis;
require(path.join(__dirname, '..', 'js', 'theme.js'));
// The captures of the time of the designer of version 4: the title
// bar on the first row (broom has drawn the masthead on every screen
// since).
require(path.join(__dirname, 'fixtures', 'captures-titlebar.js'));
const C = require(path.join(__dirname, '..', 'js', 'legacy.js'));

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

test('an imported capture draws again as broom drew it, from the instances of the shipped components', () => {
  for (const cap of window.BROOM_CAPTURES) {
    const doc = C.newDoc();
    const screen = C.importCapture(doc, cap);
    const want = C.parseAnsi(cap.ansi, cap.cols, cap.rows);
    const got = C.render(screen, { mode: 'dark', assets: doc.assets, lib: doc.components });
    const alike = cellsAlike(want, got);
    assert.equal(alike.text, 1, `${cap.name}: ${(alike.text * 100).toFixed(1)}% of the cells hold the same character\n` +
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
  // What a screen draws, its instances expanded.
  const kinds = (name) => {
    const doc = C.newDoc();
    return C.expand(C.importCapture(doc, byName[name]).elements, doc.components).map((e) => e.type);
  };
  assert.ok(kinds('02-review').includes('header'));
  assert.ok(kinds('02-review').includes('tree'));
  assert.ok(kinds('02-review').includes('keyhints'));
  assert.ok(kinds('02-review').includes('separator'));
  assert.ok(kinds('08-confirm').includes('buttons'));
  assert.ok(kinds('08-confirm').includes('bignum'));
  assert.ok(kinds('18-scanning').includes('progress'));
  const doc = C.newDoc();
  const home = C.expand(C.importCapture(doc, byName['01-home']).elements, doc.components);
  const head = home.find((e) => e.type === 'header');
  assert.equal(head.props.variant, 'masthead');
  assert.equal(head.props.keys, '', 'the masthead holds no keys');
  assert.match(head.props.facts, /~ \{muted:·\} \{warn:SANDBOX\}/, 'the location is set apart by a dot');
  const foot = home.find((e) => e.type === 'keyhints');
  assert.ok(foot && foot.props.keys.includes('enter') && foot.y === 23, 'the keys are at the foot');
  const list = home.find((e) => e.type === 'list');
  assert.equal(list.props.cursorStyle, 'pill');
});

test('a plain text capture imports too', () => {
  const cap = window.BROOM_CAPTURES.find((c) => c.name === '02-review');
  const want = C.gridText(C.parseAnsi(cap.ansi, cap.cols, cap.rows));
  // As the interface draws for NO_COLOR, a plain text has no band: the
  // cursor's row has the pointer in its first cell instead.
  const grid = C.parseAnsi(cap.ansi, cap.cols, cap.rows);
  const cursorRow = Array.from({ length: cap.rows }, (_, y) => y).find((y) => grid.cells.slice(y * cap.cols, (y + 1) * cap.cols).filter((c) => c.reverse).length >= cap.cols * 0.3);
  const lines = want.split('\n');
  assert.ok(cursorRow >= 1, 'the cursor is in the list');
  lines[cursorRow] = '▶' + lines[cursorRow].slice(1);
  const text = lines.join('\n');
  const doc = C.newDoc();
  const screen = C.importCapture(doc, { name: 'plain', text, cols: cap.cols, rows: cap.rows });
  const got = C.gridText(C.render(screen, { mode: 'dark', assets: doc.assets }));
  assert.equal(got, want);
  const types = C.expand(screen.elements, doc.components).map((e) => e.type);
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

// An old design, as the designer wrote it before broom lost its logo
// and its footer: a masthead with a logo and a rule, the keys in a line
// at the foot, a badge written after the label, and the screen it was
// imported from kept as an asset.
function oldDesign(version) {
  const home = window.BROOM_CAPTURES.find((c) => c.name === '01-home');
  const doc = C.newDoc();
  const shot = C.importCapture(doc, home);
  const [layer] = shot.elements;
  const old = {
    format: 'broom-design', version, title: 'old', theme: 'dark', created: 'x', modified: 'x', assets: doc.assets,
    screens: [{
      id: 's1', name: '01-home', cols: 80, rows: 24, source: home.source,
      elements: [
        layer,
        ...(version < 2 ? [{ id: 'a', type: 'logo', x: 30, y: 1, w: 42, h: 4, props: { phase: 0.2 } }] : []),
        { id: 'b', type: 'header', x: 0, y: 0, w: 80, h: 5, props: { variant: 'masthead', logo: true, rule: true, facts: 'Home\t~  {warn:SANDBOX}', keys: '' } },
        { id: 'k', type: 'keyhints', x: 0, y: 23, w: 80, h: 1, props: { keys: '↑/k up\n↓/j down\nenter open\n? help', variant: 'chips', padding: [0, 0, 0, 1] } },
        { id: 'l', type: 'list', x: 0, y: 7, w: 80, h: 3, props: { items: ' ◻   ▸ Trash  {warn:CAUTION}\t2 items    5.3 MB\n ◻   ▸ Logs\t3 items    680 kB\n ◻   ▸ Chrome  {bad:NO ACCESS}\t1 item     2.0 MB', cursor: 1, cursorStyle: 'band' } },
        { id: 'p', type: 'progress', x: 2, y: 12, w: 40, h: 1, props: { variant: 'lane', fraction: 0.5 } },
      ],
      comments: [
        { id: 'c1', anchor: { element: version < 2 ? 'a' : 'b' }, resolved: false, thread: [{ id: 'm1', author: 'Ann', text: 'No logo', at: '2026-12-13T10:00:00Z' }] },
        { id: 'c2', anchor: { element: 'k' }, resolved: false, thread: [{ id: 'm2', author: 'Ann', text: 'Keys', at: '2026-12-13T10:00:00Z' }] },
      ],
    }],
  };
  return JSON.parse(JSON.stringify(old));
}

test('a file of version 1 opens without its logo', () => {
  const doc = C.load(oldDesign(1));
  assert.equal(doc.version, C.VERSION);
  const els = doc.screens[0].elements;
  assert.equal(els.some((e) => e.type === 'logo'), false);
  assert.equal('logo' in els.find((e) => e.id === 'b').props, false);
  assert.deepEqual(doc.screens[0].comments[0].anchor, { x: 30, y: 1 }, 'a comment on the logo stays where it was');
  assert.throws(() => C.load({ format: 'broom-design', version: 2, screens: [{ id: 's', cols: 80, rows: 24, elements: [{ id: 'a', type: 'logo', x: 0, y: 0, w: 1, h: 1 }] }] }), /type/);
});

test('an older file gets the keys in its masthead, badges at the right edge and today\'s captures', () => {
  for (const version of [1, 2]) {
    const doc = C.load(oldDesign(version));
    const s = doc.screens[0];
    assert.equal(s.elements.find((e) => e.id === 'b').props.component, 'k-masthead', 'the masthead is an instance');
    const head = C.expand(s.elements, doc.components).find((e) => e.instance === 'b');
    assert.equal(head.props.rule, false, 'no line under the masthead');
    assert.equal(head.props.keys, '↑/k up\n↓/j down\nenter open\n? help', 'the keys moved up from the foot');
    assert.equal(s.elements.some((e) => e.id === 'k'), false, 'and the line at the foot is gone');
    assert.deepEqual(s.comments[1].anchor, { element: 'b' }, 'a comment on it follows the keys');
    const list = s.elements.find((e) => e.id === 'l');
    assert.equal(list.type, 'list', 'a list that is not a tree of broom stays a list');
    assert.deepEqual(list.props.items.split('\n'), [
      ' ◻   ▸ Trash\tcaution\t2 items    5.3 MB',
      ' ◻   ▸ Logs\t3 items    680 kB',
      ' ◻   ▸ Chrome\t{bad:no access}\t1 item     2.0 MB',
    ]);
    const text = C.gridText(C.render(s, { assets: doc.assets, lib: doc.components })).split('\n');
    assert.match(text[7], /Trash +CAUTION 2 items    5\.3 MB$/);
    assert.match(text[9], /Chrome +NO ACCESS 1 item     2\.0 MB$/);
    // The capture kept for comparison is the screen of today.
    const home = window.BROOM_CAPTURES.find((c) => c.name === '01-home');
    const asset = doc.assets[s.elements[0].props.asset];
    assert.equal(C.gridText(C.render({ cols: 80, rows: 24, elements: [{ ...s.elements[0], hidden: false }] }, { assets: doc.assets, dimCaptures: false })), C.gridText(C.parseAnsi(home.ansi, home.cols, home.rows)));
    assert.equal(asset.source, home.source);
  }
});

test('a file of the current version is not changed by opening it', () => {
  const doc = C.load(oldDesign(1));
  const json = C.save(doc);
  assert.equal(C.save(C.load(json)), json);
});

test('a design of version 2 keeps its own captures, whose source is not one that ships', () => {
  const old = oldDesign(2);
  const id = Object.keys(old.assets)[0];
  old.assets[id].source = 'my own capture.ans';
  old.assets[id].lines[1] = 'edited by hand';
  const doc = C.load(old);
  assert.equal(doc.assets[id].lines[1], 'edited by hand');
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
    if (type === 'capture' || type === 'instance') continue;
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

test('a badge stands against the measures at the right edge of its row', () => {
  const s = C.newScreen('t', 40, 4);
  const el = C.newElement('list', 0, 0, { w: 40, h: 4 });
  el.props.cursorStyle = 'none';
  el.props.items = ' Trash\tin use\t 2 items    5.3 MB\n A very long name of a folder that goes on\tcaution\t 2 items    5.3 MB\n Broken\t{bad:broken}\t\n Plain\t2 items';
  s.elements.push(el);
  const lines = C.gridText(C.render(s)).split('\n');
  assert.equal(lines[0], ' Trash         IN USE  2 items    5.3 MB');
  assert.equal(lines[1].length, 40);
  assert.match(lines[1], /^ A very lon… {2}CAUTION {2}2 items    5\.3 MB$/, 'a long label gives way to it');
  assert.ok(lines[2].startsWith(' Broken ') && lines[2].endsWith(' BROKEN') && lines[2].length === 40, 'without measures it goes right to the edge');
  assert.ok(lines[3].startsWith(' Plain ') && lines[3].endsWith(' 2 items') && lines[3].length === 40, 'one tab: the measures are at the edge');
  const grid = C.render(s);
  assert.equal(grid.cells[2 * 40 + 34].fg, C.palette('dark').colors.bad, 'its tone is the style it is marked with');
  assert.equal(grid.cells[0 * 40 + 16].fg, C.palette('dark').colors.warn, 'and warn when it is not marked');
});

test('every preset of the palette draws what broom draws, and a menu has its two-row band', () => {
  assert.ok(!C.PRESETS.some((p) => /logo|mascot/i.test(p.id)));
  const ids = C.PRESETS.map((p) => p.id);
  for (const id of ['titlebar', 'masthead', 'list', 'menu', 'lane', 'share']) assert.ok(ids.includes(id), id);
  for (const pr of C.PRESETS) {
    const s = C.newScreen('t', 80, 24);
    const el = C.newFromPreset(pr.id, 0, 0);
    el.w = Math.min(el.w, 80);
    s.elements.push(el);
    assert.ok(C.gridText(C.render(s)).trim(), pr.id + ' draws something');
  }
  const bar = C.newScreen('t', 80, 24);
  bar.elements.push(C.newFromPreset('titlebar', 0, 0));
  const [top, rule] = C.gridText(C.render(bar)).split('\n');
  assert.match(top, /^ BROOM {2}· JUNK CLEANUP +SANDBOX · SCANNED IN 0\.0S$/, 'the parts are set apart by dots');
  const narrow = C.newScreen('t', 47, 5);
  const nb = C.newFromPreset('titlebar', 0, 0);
  nb.w = 47;
  narrow.elements.push(nb);
  assert.match(C.gridText(C.render(narrow)), /^ BROOM {3}JUNK CLEANUP +SANDBOX {2}SCANNED IN 0\.0S$/, 'or by blanks where the dots leave no room');
  assert.ok(!top.includes('/'), 'no slashes in the title bar');
  assert.equal(rule, undefined, 'no brand rule under it: a line of air');
  const mast = C.newScreen('t', 80, 24);
  mast.elements.push(C.newFromPreset('masthead', 0, 0));
  const rows = C.gridText(C.render(mast)).split('\n');
  assert.equal(rows[0], '', 'a line of air on top');
  assert.match(rows[1], /^ HOME +~ · SANDBOX$/, 'the facts alone, the keys are at the foot');
  assert.equal(rows.length <= 5, true, 'no rule under it');
  const menu = C.newScreen('t', 80, 24);
  menu.elements.push(C.newFromPreset('menu', 0, 0));
  const g = C.render(menu);
  assert.notEqual(g.cells[0 * 80 + 1].ch, '▶', 'the band alone shows the cursor, no pointer');
  assert.equal(g.cells[0 * 80 + 2].ch, '0', 'the number stands where the other rows have it');
  assert.ok(g.cells[0 * 80 + 10].reverse && g.cells[1 * 80 + 10].reverse, 'the band spans the item and its description');
  assert.ok(!g.cells[2 * 80 + 10].reverse);
  const lane = C.newScreen('t', 80, 3);
  lane.elements.push(C.newFromPreset('lane', 0, 0));
  const lg = C.render(lane);
  assert.match(C.gridText(lg), /^█+[▏▎▍▌▋▊▉]?█+$/, 'a solid bar over a track of blocks');
  assert.notEqual(lg.cells[0].fg, C.palette('dark').colors.faint, 'the bar is in the gradient');
  assert.equal(lg.cells[71].fg, C.palette('dark').colors.faint, 'the track is grey');
  const buttons = C.newScreen('t', 80, 5);
  buttons.elements.push(C.newFromPreset('buttons', 0, 0));
  const bg = C.render(buttons);
  assert.deepEqual(C.gridText(bg).split('\n'), [
    '┌──────────────┐   ┌────────────┐',
    '│ y  CLEAN NOW │   │ n  GO BACK │',
    '└──────────────┘   └────────────┘',
  ], 'the two buttons are framed alike');
  assert.ok(!bg.cells.some((c) => c.reverse), 'the one that acts is not filled');
  assert.notEqual(bg.cells[0].fg, bg.cells[19].fg, 'its frame is in the gradient, the other quiet');
  assert.ok(bg.cells[80 + 4].bold, 'its label in bold');
});

test('what the interface draws is what the page draws (fixtures of the Go tests)', (t) => {
  const file = process.env.BROOM_DESIGNER_FIXTURES;
  if (!file) { t.skip('run by go test ./tools/designer'); return; }
  const fx = JSON.parse(require('node:fs').readFileSync(file, 'utf8'));
  assert.ok(fx.lanes.length > 10);
  for (const f of fx.lanes) {
    const s = C.newScreen('t', Math.max(f.width, 10), 5);
    s.elements.push(C.newElement('progress', 0, 0, { w: f.width, h: 1, props: { variant: 'lane', fraction: f.fraction } }));
    assert.equal(C.gridText(C.render(s)).split('\n')[0], f.text.replace(/\s+$/, ''), 'lane ' + f.width + ' at ' + f.fraction);
  }
  for (const f of fx.bars) {
    const s = C.newScreen('t', Math.max(f.width, 10), 5);
    s.elements.push(C.newElement('progress', 0, 0, { w: f.width, h: 1, props: { variant: 'bar', fraction: f.fraction } }));
    assert.equal(C.gridText(C.render(s)).split('\n')[0], f.text.replace(/\s+$/, ''), 'bar ' + f.width + ' at ' + f.fraction);
  }
});

// A design of broom's own screens, as File → New makes it.
function broomDesign() {
  return C.shippedDoc();
}

const draw = (doc, s) => C.gridText(C.render(s, { assets: doc.assets, lib: doc.components }));

test('the shared pieces of the screens are instances of the components', () => {
  const doc = broomDesign();
  const count = (id) => C.usage(doc, id).length;
  const n = doc.screens.length;
  assert.equal(count('k-titlebar') + count('k-masthead'), n, 'every screen has a title bar or a masthead');
  assert.ok(count('k-keyhints') >= n - 6, 'and most the key hints at the foot');
  for (const id of ['k-tree', 'k-row', 'k-group', 'k-cursor', 'k-rule', 'k-totals', 'k-lane', 'k-bignum', 'k-buttons', 'k-headline', 'k-menu', 'k-settings', 'k-badge-caution', 'k-badge-in-use']) {
    assert.ok(count(id) >= 1, id + ' is used');
  }
  assert.ok(count('k-tree') >= 10, 'every tree of broom is one');
  // What is the screen's own stays a plain element.
  const review = doc.screens.find((s) => s.name === '02-review');
  assert.ok(review.elements.some((e) => e.type === 'text'));
  // Per screen what differs is kept: the title, which row is focused.
  const bar = review.elements.find((e) => e.props.component === 'k-titlebar');
  assert.equal((bar.props.overrides.p1 || {}).title, undefined, 'the title of junk cleanup is the parent’s');
  const tree = review.elements.find((e) => e.props.component === 'k-tree');
  assert.match(tree.props.overrides.p1.items, /System junk/);
});

test('every component names the Go code that draws it', () => {
  const fs = require('node:fs');
  const repo = path.join(__dirname, '..', '..', '..');
  for (const c of C.library()) {
    const at = c.code.indexOf(': ');
    const file = c.code.slice(0, at), funcs = c.code.slice(at + 2);
    const body = fs.readFileSync(path.join(repo, file), 'utf8');
    for (const f of funcs.replace(/\(.*\)/, '').split(',').map((x) => x.trim()).filter(Boolean)) {
      const name = f.split('.').pop();
      assert.ok(new RegExp('func (\\([^)]*\\) )?' + name + '\\(').test(body), `${c.name}: ${f} in ${file}`);
    }
  }
});

test('a change to a parent shows on every screen that uses it, and only there', () => {
  const doc = broomDesign();
  const before = doc.screens.map((s) => draw(doc, s));
  const users = C.usage(doc, 'k-badge-caution').map((s) => s.id);
  const badge = doc.components.find((c) => c.id === 'k-badge-caution');
  badge.parts[0].props.text = 'careful';
  doc.screens.forEach((s, i) => {
    const now = draw(doc, s);
    if (users.includes(s.id)) assert.ok(now.includes('CAREFUL') && !now.includes('CAUTION'), s.name);
    else assert.equal(now, before[i], s.name + ' is not touched');
  });
  // A style token of the rows of every tree.
  const group = doc.components.find((c) => c.id === 'k-group');
  group.parts[0].props.labelStyle = 'bad';
  const review = doc.screens.find((s) => s.name === '02-review');
  const g = C.render(review, { lib: doc.components });
  const y = C.gridText(g).split('\n').findIndex((l) => l.includes('Browsers'));
  const x = C.gridText(g).split('\n')[y].indexOf('Browsers');
  assert.equal(g.cells[y * 80 + x].fg, C.palette('dark').colors.bad);
  // The size and a part of a parent: the title bar loses its rule.
  doc.components.find((c) => c.id === 'k-titlebar').parts[0].props.rule = false;
  assert.ok(!draw(doc, review).split('\n')[1].includes('▀'));
});

test('an override stays when its parent changes, and a reset gives the parent back', () => {
  const doc = broomDesign();
  const s = doc.screens.find((x) => x.name === '02-review');
  const bar = s.elements.find((e) => e.props.component === 'k-titlebar');
  bar.props.overrides.p1 = Object.assign(bar.props.overrides.p1 || {}, { title: 'Sweep' });
  const parent = doc.components.find((c) => c.id === 'k-titlebar').parts[0].props;
  parent.title = 'Elsewhere';
  parent.badgeStyle = 'bad';
  assert.match(draw(doc, s).split('\n')[0], /SWEEP/);
  const other = doc.screens.find((x) => x.name === '20-nothing-to-clean');
  assert.match(draw(doc, other).split('\n')[0], /ELSEWHERE/, 'where it is not overridden, the parent shows');
  delete bar.props.overrides.p1.title;
  assert.match(draw(doc, s).split('\n')[0], /ELSEWHERE/);
});

test('an instance detached, or elements made a component, draw as they did', () => {
  const doc = broomDesign();
  for (const name of ['08-confirm', '02-review', 'settings-08-wide']) {
    const s = doc.screens.find((x) => x.name === name);
    const want = draw(doc, s);
    // A part that is an instance stays one: detach again.
    while (s.elements.some((x) => x.type === 'instance')) for (const e of s.elements.filter((x) => x.type === 'instance')) C.detach(doc, s, e.id);
    assert.ok(!s.elements.some((e) => e.type === 'instance'));
    assert.equal(draw(doc, s), want, name + ' detached');
    const texts = s.elements.filter((e) => e.type === 'text').map((e) => e.id);
    const made = C.makeComponent(doc, s, texts, 'Mine');
    assert.equal(made.component.parts.length, texts.length);
    assert.equal(draw(doc, s), want, name + ' made a component');
    assert.deepEqual(C.usage(doc, made.component.id).map((x) => x.name), [name]);
  }
  // A comment on what goes into an instance stays on it.
  const s = doc.screens.find((x) => x.name === '10-summary');
  const text = s.elements.find((e) => e.type === 'text');
  s.comments.push({ id: 'c9', anchor: { element: text.id }, resolved: false, thread: [{ id: 'm9', author: 'Ann', text: 'x', at: 'now' }] });
  const made = C.makeComponent(doc, s, [text.id], 'Note');
  assert.deepEqual(s.comments[0].anchor, { element: made.instance.id });
});

test('a design of version 4 keeps its components, their comments and the instances', () => {
  const doc = broomDesign();
  const c = doc.components.find((x) => x.id === 'k-masthead');
  c.parts[0].props.labelStyle = 'accent';
  c.comments.push({ id: 'k1', anchor: { element: 'p1' }, resolved: false, thread: [{ id: 'q1', author: 'Ann', text: 'Labels in accent?', at: '2026-12-14T10:00:00Z' }] });
  const json = C.save(doc);
  const back = C.load(json);
  assert.equal(back.version, 4);
  assert.equal(C.save(back), json);
  assert.equal(back.components.find((x) => x.id === 'k-masthead').comments[0].thread[0].text, 'Labels in accent?');
  back.screens.forEach((s, i) => assert.equal(draw(back, s), draw(doc, doc.screens[i])));
  const bad = JSON.parse(json);
  bad.screens[0].elements.find((e) => e.type === 'instance').props.component = 'k-nope';
  assert.throws(() => C.load(bad), /names no component/);
});

test('every older version opens as version 4, with its screens made of components', () => {
  for (const version of [1, 2, 3]) {
    const old = oldDesign(version);
    const doc = C.load(old);
    assert.equal(doc.version, 4);
    assert.ok(doc.components.length > 10);
    const s = doc.screens[0];
    const kinds = s.elements.map((e) => e.type === 'instance' ? e.props.component : e.type);
    assert.ok(kinds.includes('k-masthead') && kinds.includes('k-lane'), kinds.join());
    assert.equal(s.comments.length, 2, 'the comments stay');
  }
});

test('a list of an older file that is a tree of broom becomes a tree', () => {
  const doc = C.load({
    format: 'broom-design', version: 3, screens: [{
      id: 's', name: 'x', cols: 80, rows: 24, elements: [{
        id: 'l', type: 'list', x: 0, y: 2, w: 80, h: 3,
        props: { items: ' ◧ ▾ System junk\t14 items     42 MB\n {muted:◻   ▸} Trash\tcaution\t2 items    {text:5.3 MB}\n {good:◼}   {muted:▸} Logs\t3 items    {text:680 kB}', cursor: 0, cursorStyle: 'band', style: 'text' },
      }],
    }],
  });
  const el = doc.screens[0].elements[0];
  assert.equal(el.props.component, 'k-tree');
  const text = draw(doc, doc.screens[0]).split('\n');
  assert.match(text[3], /Trash +CAUTION {5}2 items {4}5\.3 MB$/, 'the badge stands where broom sets it');
});

test('the brief puts the changes to the components first, then each screen', () => {
  const doc = broomDesign();
  doc.components.find((c) => c.id === 'k-keyhints').parts[0].props.descStyle = 'text';
  const s = doc.screens.find((x) => x.name === '02-review');
  const ov = s.elements.find((e) => e.props.component === 'k-titlebar').props.overrides;
  ov.p1 = Object.assign(ov.p1 || {}, { title: 'Sweep' });
  const md = C.brief(doc);
  const comp = md.indexOf('### Change Key hints in `internal/shell/frame.go`: affects ' + C.usage(doc, 'k-keyhints').length + ' screens');
  assert.ok(comp > 0, md.slice(0, 2000));
  assert.ok(comp < md.indexOf('## Screens'));
  assert.match(md, /- `descStyle`: `muted` → `text`/);
  assert.match(md, /Title bar \(instance of Title bar\): `title` \(the component’s\) → "Sweep"/);
  assert.match(md, /Nothing is changed on this screen but what its components change\./);
});

test('a design of an older broom is offered today’s screens, and keeps what is its own', () => {
  const doc = broomDesign();
  assert.equal(C.outdated(doc), false, 'a design of today is not outdated');
  const old = C.load(C.save(doc));
  delete old.base;
  assert.ok(C.outdated(old), 'a design without the stamp of today is');
  // What the designer shipped before: a parent that drew otherwise,
  // and a screen as an older import made it (ids of its own).
  const bar = old.components.find((c) => c.id === 'k-titlebar');
  bar.parts[0].props.rule = true;
  bar.comments = [{ id: 'mine-bar', anchor: { element: 'p1' }, resolved: false, thread: [{ id: 'q1', author: 'Designer check', text: 'Remove the stripe', at: '2026-12-14T02:04:11.000Z' }] }];
  const buttons = old.components.find((c) => c.id === 'k-buttons');
  buttons.comments = [{ id: 'mine-buttons', anchor: { element: 'p1' }, resolved: false, thread: [{ id: 'q2', author: 'Designer check', text: 'Same frames', at: '2026-12-14T02:08:30.000Z' }] }];
  const review = old.screens.find((s) => s.name === '02-review');
  const tree = review.elements.find((e) => e.props.component === 'k-tree');
  review.comments.push({ id: 'on-tree', anchor: { element: tree.id }, resolved: false, thread: [{ id: 'q3', author: 'Ann', text: 'Shorter rows?', at: '2026-12-14T03:00:00Z' }] });
  tree.id = 'eolder1';
  review.comments[review.comments.length - 1].anchor.element = 'eolder1';
  // What is the design's own: an element, a comment on it, a screen.
  const note = C.newElement('text', 40, 20, { id: 'emine', w: 12, h: 1 });
  note.props.text = 'my own note';
  review.elements.push(note);
  review.comments.push({ id: 'on-note', anchor: { element: 'emine' }, resolved: false, thread: [{ id: 'q4', author: 'Ann', text: 'Mine', at: '2026-12-14T03:01:00Z' }] });
  const mine = C.newScreen('My screen', 80, 24);
  mine.elements.push(C.newElement('text', 2, 2, { id: 'eminescreen' }));
  old.screens.push(mine);

  const { doc: up, report } = C.update(old);
  assert.equal(C.outdated(up), false, 'updated, it is today’s');
  assert.equal(up.components.find((c) => c.id === 'k-titlebar').parts[0].props.rule, false, 'the parents are today’s');
  const barComments = up.components.find((c) => c.id === 'k-titlebar').comments;
  assert.equal(barComments.length, 1, 'a comment the designer ships answered is the design’s own, once');
  assert.equal(barComments[0].id, 'mine-bar');
  assert.equal(barComments[0].thread[0].text, 'Remove the stripe', 'its words stay');
  assert.ok(barComments[0].resolved, 'and it is resolved');
  assert.equal(barComments[0].thread[1].author, 'broom', 'with the answer');
  assert.ok(up.components.find((c) => c.id === 'k-buttons').comments[0].resolved);
  assert.equal(report.resolved, 2);
  assert.equal(report.kept, 1);

  const r2 = up.screens.find((s) => s.name === '02-review');
  assert.equal(r2.id, review.id, 'a screen keeps its id');
  assert.ok(r2.elements.some((e) => e.id === 'emine' && e.props.text === 'my own note'), 'the design’s own element stays');
  assert.equal(r2.comments.find((c) => c.id === 'on-note').anchor.element, 'emine', 'with its comment');
  const onTree = r2.comments.find((c) => c.id === 'on-tree').anchor.element;
  assert.equal(r2.elements.find((e) => e.id === onTree).props.component, 'k-tree', 'a comment on a part of broom goes to the same part of today');
  assert.ok(up.screens.some((s) => s.name === 'My screen' && s.elements.some((e) => e.id === 'eminescreen')), 'the design’s own screen stays');
  assert.equal(up.screens.length, doc.screens.length + 1);
  const fresh = broomDesign();
  for (const s of up.screens) {
    const f = fresh.screens.find((x) => x.source === s.source && s.source);
    if (!f || s === r2) continue;
    assert.equal(draw(up, s), draw(fresh, f), s.name + ' is today’s');
  }
  const back = C.load(C.save(up));
  assert.equal(C.outdated(back), false, 'the stamp is saved');
});

test('the comments of the review of the components ship answered and resolved', () => {
  const lib = C.library();
  const answered = lib.filter((c) => c.comments.length);
  assert.deepEqual(answered.map((c) => c.id).sort(), ['k-buttons', 'k-cursor', 'k-headline', 'k-lane', 'k-menu', 'k-settings', 'k-titlebar', 'k-tree']);
  for (const c of answered) {
    const m = c.comments[0];
    assert.ok(m.resolved, c.id);
    assert.equal(m.thread.length, 2, c.id + ': the comment and its answer');
    assert.ok(c.parts.some((p) => p.id === m.anchor.element), c.id + ': on a part of it');
  }
  // The brief lists open comments only.
  const doc = C.newDoc();
  assert.doesNotMatch(C.brief(doc), /Open comments/);
});

test('the comments of the review of the screens ship answered, and a design that holds them gets the answers', () => {
  const fresh = broomDesign();
  const answered = fresh.screens.flatMap((s) => s.comments.map((c) => [s.name, c]));
  assert.deepEqual(answered.map(([n]) => n).sort(), ['01-home', '05-help', '18-scanning', '18-scanning']);
  for (const [name, c] of answered) {
    assert.ok(c.resolved, name);
    const s = fresh.screens.find((x) => x.name === name);
    assert.ok(s.elements.some((e) => e.id === c.anchor.element && e.type === 'instance'), name + ': on an instance');
  }
  // An older design, with the owner's comment on the title bar of the
  // scanning screen, of the minute of the shipped one.
  const old = C.load(C.save(fresh));
  delete old.base;
  old.screens.forEach((s) => { s.comments = []; });
  const scan = old.screens.find((s) => s.name === '18-scanning');
  const bar = scan.elements.find((e) => e.props.component === 'k-titlebar');
  scan.comments.push({ id: 'mine', anchor: { element: bar.id }, resolved: false, thread: [
    { id: 'q1', author: 'Owner', text: 'Dots, please', at: '2026-12-14T10:37:12.000Z' },
    { id: 'q2', author: 'Owner', text: 'Everywhere', at: '2026-12-14T10:37:40.000Z' }] });
  const { doc: up } = C.update(old);
  const comments = up.screens.find((s) => s.name === '18-scanning').comments;
  assert.equal(comments.length, 2, 'the owner’s comment and the other one shipped');
  const mine = comments.find((c) => c.id === 'mine');
  assert.ok(mine.resolved);
  assert.deepEqual(mine.thread.map((m) => m.author), ['Owner', 'Owner', 'broom'], 'its words stay, the answer follows');
});
