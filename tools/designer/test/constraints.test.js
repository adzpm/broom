// The tests of constraints (js/constraints.js and the layout in
// js/core.js): run with `node --test tools/designer/test/` (go test
// ./tools/designer runs them when node is installed).
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');

const C = require('./load.js')();

const flat = (doc, s) => C.flatten(C.layoutScreen(s, doc.components));
const rectOf = (doc, s, n) => flat(doc, s).find((r) => r.def === n || r.instance === n).rect;
const box = (r) => [r.x, r.y, r.w, r.h];

// A screen of 40 by 10 with one block of 4 by 2 at 10,3: right margin
// 26, bottom margin 5.
function one(h, v) {
  const doc = C.newDoc();
  const s = C.newScreen('t', 40, 10);
  doc.screens.push(s);
  const n = C.node('text', { text: 'ABCD\nEFGH', x: 10, y: 3, sizeW: 'fixed', w: 4, sizeH: 'fixed', h: 2 });
  s.nodes.push(n);
  const r = flat(doc, s).find((x) => x.def === n);
  C.setConstraints(r, h, v, 'master', s);
  assert.deepEqual(box(rectOf(doc, s, n)), [10, 3, 4, 2], 'a change of constraints keeps the block where it is');
  s.cols = 60;
  s.rows = 14;
  return box(rectOf(doc, s, n));
}

test('each horizontal constraint, the parent 20 cells wider', () => {
  assert.deepEqual(one('left', 'top'), [10, 3, 4, 2]);
  assert.deepEqual(one('right', 'top'), [30, 3, 4, 2]);
  assert.deepEqual(one('leftRight', 'top'), [10, 3, 24, 2]);
  assert.deepEqual(one('center', 'top'), [20, 3, 4, 2]);
  assert.deepEqual(one('scale', 'top'), [15, 3, 6, 2]);
});

test('each vertical constraint, the parent 4 rows higher', () => {
  assert.deepEqual(one('left', 'bottom'), [10, 7, 4, 2]);
  assert.deepEqual(one('left', 'topBottom'), [10, 3, 4, 6]);
  assert.deepEqual(one('left', 'center'), [10, 5, 4, 2]);
  assert.deepEqual(one('left', 'scale'), [10, 4, 4, 3]);
});

test('a smaller parent: a stretch shrinks, pins keep their margins', () => {
  const doc = C.newDoc();
  const s = C.newScreen('t', 40, 10);
  const n = C.node('text', { text: 'X', x: 10, y: 3, sizeW: 'fixed', w: 20, sizeH: 'fixed', h: 2 });
  s.nodes.push(n);
  C.setConstraints(flat(doc, s)[0], 'leftRight', 'bottom', 'master', s);
  s.cols = 35;
  s.rows = 8;
  assert.deepEqual(box(rectOf(doc, s, n)), [10, 1, 15, 2]);
});

test('the widget: a side pins, both sides stretch, none centres, in both axes', () => {
  assert.equal(C.toggleSide('left', 'right'), 'leftRight');
  assert.equal(C.toggleSide('leftRight', 'left'), 'right');
  assert.equal(C.toggleSide('right', 'right'), 'center');
  assert.equal(C.toggleSide('center', 'left'), 'left');
  assert.equal(C.toggleSide('scale', 'right'), 'right');
  assert.equal(C.toggleSide('top', 'bottom'), 'topBottom');
  assert.equal(C.toggleSide('topBottom', 'top'), 'bottom');
  assert.equal(C.toggleSide('bottom', 'bottom'), 'center');
  assert.equal(C.toggleSide('center', 'top'), 'top');
  assert.deepEqual(C.pins('leftRight', 'h'), { start: true, end: true });
  assert.deepEqual(C.pins('center', 'v'), { start: false, end: false });
  assert.equal(C.mixedValue(['left', 'left']), 'left');
  assert.equal(C.mixedValue(['left', 'right']), 'mixed');
});

test('constraints of a multi-selection: each block keeps its place, then follows', () => {
  const doc = C.newDoc();
  const s = C.newScreen('t', 40, 10);
  const a = C.node('text', { text: 'A', x: 2, y: 1 }), b = C.node('text', { text: 'BB', x: 30, y: 6 });
  s.nodes.push(a, b);
  flat(doc, s).forEach((r) => C.setConstraints(r, 'right', 'bottom', 'master', s));
  assert.deepEqual([box(rectOf(doc, s, a)), box(rectOf(doc, s, b))], [[2, 1, 1, 1], [30, 6, 2, 1]]);
  assert.equal(C.mixedValue(flat(doc, s).map((r) => r.anchor)), 'right');
  s.cols = 50;
  assert.deepEqual([rectOf(doc, s, a).x, rectOf(doc, s, b).x], [12, 40]);
});

test('in a stack the cross axis aligns or stretches, the stack places along it', () => {
  const doc = C.newDoc();
  const s = C.newScreen('t', 40, 10);
  const a = C.node('text', { text: 'A' }), b = C.node('text', { text: 'B' });
  const row = C.node('container', { layout: 'row', gap: 1, x: 0, y: 0, sizeW: 'fixed', w: 10, sizeH: 'fixed', h: 4, children: [a, b] });
  s.nodes.push(row);
  const rb = flat(doc, s).find((r) => r.def === b);
  assert.ok(C.inStack(rb));
  C.setConstraints(rb, null, 'bottom', 'master', s);
  assert.deepEqual(box(rectOf(doc, s, b)), [2, 3, 1, 1]);
  C.setConstraints(flat(doc, s).find((r) => r.def === b), null, 'topBottom', 'master', s);
  assert.deepEqual(box(rectOf(doc, s, b)), [2, 0, 1, 4]);
  assert.deepEqual(box(rectOf(doc, s, a)), [0, 0, 1, 1], 'a stays at the top, the row’s align');
});

test('a constraint changed on one instance is an override; reset gives it back', () => {
  const doc = C.shippedDoc();
  const s = doc.screens.find((x) => x.name === '02-review'), o = doc.screens.find((x) => x.name === '03-details');
  const left = flat(doc, s).find((r) => r.def && r.def.id === 'left');
  assert.equal(C.setConstraints(left, 'center', null, 'instance', s), 'override');
  const after = flat(doc, s).find((r) => r.def && r.def.id === 'left');
  assert.equal(after.anchor, 'center');
  assert.equal(after.rect.x, left.rect.x, 'it stays where it was');
  assert.equal(flat(doc, o).find((r) => r.def && r.def.id === 'left').anchor, 'left', 'the other screens keep the component’s');
  const ov = C.overridden(after);
  assert.ok(ov[0].props.indexOf('anchor') >= 0);
  C.resetOverride(ov[0].inst, ov[0].key);
  assert.equal(flat(doc, s).find((r) => r.def && r.def.id === 'left').anchor, 'left');
  s.cols = 120;
  const bar = flat(doc, s).find((r) => r.instance && r.comp === 'k-masthead');
  assert.equal(bar.rect.w, 120, 'the masthead stretches with the screen');
});

test('broom’s screens get broom’s constraints, and name the Go code', () => {
  const doc = C.shippedDoc();
  const s = doc.screens.find((x) => x.name === '02-review');
  const of = (comp) => s.nodes.find((n) => n.component === comp);
  assert.deepEqual([of('k-masthead').anchor, of('k-masthead').anchorV, of('k-masthead').y], ['leftRight', 'top', 1]);
  assert.match(of('k-masthead').why, /App\.render — the masthead first/);
  assert.deepEqual([of('k-keyhints').anchor, of('k-keyhints').anchorV, of('k-keyhints').y], ['leftRight', 'bottom', 1], 'over a line of air');
  assert.deepEqual([of('k-tree').anchor, of('k-tree').anchorV], ['leftRight', 'topBottom']);
  assert.deepEqual([of('k-totals').anchorV, of('k-rule').anchorV], ['bottom', 'bottom']);
  assert.match(of('k-tree').why, /Flow\.viewReview/);
  assert.match(of('k-keyhints').why, /App\.render/);
  const confirm = doc.screens.find((x) => x.name === '08-confirm');
  assert.equal(confirm.nodes.find((n) => n.component === 'k-buttons').anchorV, 'bottom');
  const tree = C.exportTree(doc).screens.find((x) => x.name === '02-review').tree.find((n) => n.component === 'k-tree');
  assert.equal(tree.constraints.v, 'topBottom');
  assert.equal(tree.constraints.asBroom, true);
  assert.match(tree.constraints.go.h, /Width\(parentWidth - x - xr\)/);
});

test('a design of version 5 keeps its anchors and gets broom’s constraints for broom’s parts', () => {
  const doc = C.shippedDoc();
  const s = doc.screens.find((x) => x.name === '02-review');
  s.nodes.push(C.node('text', { id: 'mine', text: 'MINE', x: 3, y: 16, anchor: 'right' }));
  const v5 = JSON.parse(C.save(doc));
  v5.version = 5;
  // As version 5 kept them: an anchor, a place from the top, no more.
  const tops = C.layoutScreen(doc.screens.find((x) => x.name === '02-review'), doc.components);
  v5.screens.find((x) => x.name === '02-review').nodes.forEach((n) => {
    const r = tops.find((t) => t.def === n || (t.instance && t.instance.id === n.id));
    ['anchorV', 'xr', 'yb', 'refW', 'refH', 'why'].forEach((k) => delete n[k]);
    if (n.id !== 'mine' && r) { n.anchor = 'left'; n.x = r.rect.x; n.y = r.rect.y; }
  });
  const m = C.load(v5);
  assert.equal(m.version, C.VERSION);
  const ms = m.screens.find((x) => x.name === '02-review');
  assert.equal(ms.nodes.find((n) => n.component === 'k-masthead').anchor, 'leftRight');
  assert.equal(ms.nodes.find((n) => n.component === 'k-keyhints').anchorV, 'bottom');
  const mine = ms.nodes.find((n) => n.id === 'mine');
  assert.deepEqual([mine.anchor, mine.anchorV, mine.x, mine.y], ['right', 'top', 3, 16]);
});
