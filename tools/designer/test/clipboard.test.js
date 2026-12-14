// The tests of copy and paste (js/clipboard.js): run with
// `node --test tools/designer/test/` (go test ./tools/designer runs them
// when node is installed).
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');

const C = require('./load.js')();

const flat = (doc, s) => C.flatten(C.layoutScreen(s, doc.components));
const byDef = (doc, s, id) => flat(doc, s).find((r) => r.def && r.def.id === id);
const screen = (doc, name) => doc.screens.find((s) => s.name === name);
const text = (doc, s) => C.gridText(C.render(s, { lib: doc.components, assets: doc.assets }).grid);
// Through the clipboard: as text, as the page writes and reads it.
const through = (payload) => C.parseClip(C.serializeClip(payload));

test('a block inside the title bar pastes onto another screen, where it was drawn', () => {
  const doc = C.shippedDoc();
  const from = screen(doc, '02-review'), to = screen(doc, '03-details');
  const status = byDef(doc, from, 'status');
  const p = through(C.copyBlocks(doc, from, [status]));
  assert.equal(p.marker, 'broom-designer');
  assert.equal(p.version, C.VERSION);
  const res = C.pasteBlocks(doc, to, p, null, 'master');
  assert.equal(res.made.length, 1);
  const n = res.made[0];
  assert.equal(n.type, 'text');
  assert.equal(n.text, 'SCANNED IN 0.0S');
  assert.equal(n.style, 'muted');
  assert.notEqual(n.id, 'status');
  // On 03-details the title bar's status is SCANNED IN 0.0S too, in the
  // same cells: the paste goes a cell right and down, not over it.
  const r = flat(doc, to).find((x) => x.def === n);
  assert.deepEqual([r.rect.x, r.rect.y], [status.rect.x + 1, status.rect.y + 1]);
  // And on a screen where nothing stands there, in the same cells.
  const other = screen(doc, '05-help');
  const res2 = C.pasteBlocks(doc, other, p, null, 'master');
  const r2 = flat(doc, other).find((x) => x.def === res2.made[0]);
  assert.equal(r2.rect.y, status.rect.y + 1, 'the title bar of 05-help has the status there');
});

test('a nested container pastes with all it holds, its blocks with fresh ids', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  const inner = C.node('container', { name: 'Row', layout: 'row', gap: 1, children: [C.node('text', { text: 'A', style: 'hot' }), C.node('text', { text: 'B' })] });
  const outer = C.node('container', { name: 'Card', layout: 'column', border: 'rounded', x: 50, y: 15, children: [inner, C.node('text', { text: 'C', style: 'muted' })] });
  s.nodes.push(outer);
  const r = flat(doc, s).find((x) => x.def === outer);
  const p = through(C.copyBlocks(doc, s, [r]));
  const t2 = screen(doc, '03-details');
  const before = text(doc, s);
  const made = C.pasteBlocks(doc, t2, p, null, 'master').made[0];
  const ids = [];
  C.walk(made, (m) => { ids.push(m.id); });
  assert.equal(ids.length, 5);
  const old = [];
  C.walk(outer, (m) => { old.push(m.id); });
  assert.ok(ids.every((id) => old.indexOf(id) < 0));
  assert.equal(made.children[0].children.length, 2);
  const pasted = flat(doc, t2).find((x) => x.def === made);
  assert.deepEqual([pasted.rect.x, pasted.rect.y, pasted.rect.w, pasted.rect.h], [r.rect.x, r.rect.y, r.rect.w, r.rect.h]);
  assert.equal(text(doc, s), before, 'the source is untouched');
});

test('a pasted instance stays an instance of its component, with its overrides', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review'), t2 = screen(doc, '05-help');
  C.moveBy(byDef(doc, s, 'status'), -2, 0, 'instance', s);
  const bar = flat(doc, s).find((r) => r.instance && r.comp === 'k-masthead');
  const made = C.pasteBlocks(doc, t2, through(C.copyBlocks(doc, s, [bar])), null, 'master').made[0];
  assert.equal(made.type, 'instance');
  assert.equal(made.component, 'k-masthead');
  assert.deepEqual(made.overrides, { status: { x: -2 } });
  // Linked: a change to the component shows on it.
  C.setProps(byDef(doc, s, 'brand'), { style: 'hot' }, 'master', s);
  const brand = flat(doc, t2).filter((r) => r.def && r.def.id === 'brand');
  assert.ok(brand.length === 2 && brand.every((r) => r.style === 'hot'));
  assert.equal(C.usage(doc, 'k-masthead').filter((x) => x === t2).length, 1);
});

test('a custom component comes along into a design that does not have it', () => {
  const a = C.shippedDoc(), b = C.shippedDoc();
  const s = screen(a, '02-review');
  const n = C.node('container', { layout: 'row', x: 40, y: 16, children: [C.node('text', { text: 'MINE', style: 'hot' })] });
  s.nodes.push(n);
  const made = C.makeComponent(a, s, flat(a, s).filter((r) => r.def === n), 'Mine');
  const inst = flat(a, s).find((r) => r.instance === made.instance);
  const p = through(C.copyBlocks(a, s, [inst]));
  assert.equal(p.components.length, 1);
  const t2 = screen(b, '03-details');
  const res = C.pasteBlocks(b, t2, p, null, 'master');
  assert.ok(C.findComponent(b.components, made.component.id));
  assert.equal(res.made[0].component, made.component.id);
  assert.match(text(b, t2), /MINE/);
});

test('a multi-selection keeps its blocks where they were to each other', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review'), t2 = screen(doc, '08-confirm');
  const a = C.node('text', { text: 'ONE', x: 40, y: 15 }), b = C.node('text', { text: 'TWO', x: 46, y: 17 });
  s.nodes.push(a, b);
  const rs = flat(doc, s).filter((r) => r.def === a || r.def === b);
  const made = C.pasteBlocks(doc, t2, through(C.copyBlocks(doc, s, rs)), null, 'master').made;
  assert.equal(made.length, 2);
  const ra = flat(doc, t2).find((r) => r.def === made[0]), rb = flat(doc, t2).find((r) => r.def === made[1]);
  assert.deepEqual([rb.rect.x - ra.rect.x, rb.rect.y - ra.rect.y], [6, 2]);
});

test('pasting into a component changes every screen; into one instance, only that one', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  const p = C.parseClip('NEW');
  assert.equal(p.blocks[0].node.text, 'NEW');
  // Into the right group of the masthead's top row, in the component.
  const right = byDef(doc, s, 'right');
  C.pasteBlocks(doc, s, p, right, 'master');
  assert.match(text(doc, screen(doc, '03-details')).split('\n')[1], /NEW/);
  // Into the left group, on this screen only.
  const left = byDef(doc, s, 'left');
  C.pasteBlocks(doc, s, C.parseClip('ONLY'), left, 'instance');
  assert.match(text(doc, s).split('\n')[1], /ONLY/);
  assert.doesNotMatch(text(doc, screen(doc, '03-details')).split('\n')[1], /ONLY/);
  const inst = s.nodes.find((n) => n.component === 'k-masthead');
  assert.equal(Object.keys(inst.extra).length, 1);
});

test('a component does not take an instance of itself', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  const bar = flat(doc, s).find((r) => r.instance && r.comp === 'k-masthead');
  const p = C.copyBlocks(doc, s, [bar]);
  const place = C.compPlace(C.findComponent(doc.components, 'k-masthead'));
  place.cols = 80; place.rows = 1;
  assert.equal(C.pasteBlocks(doc, place, p, null, 'master').error, 'self');
});

test('a payload of a newer designer is refused, plain text becomes a text block', () => {
  assert.equal(C.parseClip(JSON.stringify({ marker: 'broom-designer', kind: 'blocks', version: 99, blocks: [] })).error, 'newer');
  const p = C.parseClip('line one\nline {two}');
  assert.equal(p.blocks[0].node.type, 'text');
  assert.equal(C.plainOf(p.blocks[0].node.text), 'line one\nline {two}');
  assert.equal(C.parseClip(''), null);
});
