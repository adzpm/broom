// The tests of the model of the designer (version 5): run with
// `node --test tools/designer/test/` (go test ./tools/designer runs
// them when node is installed; what the designer draws is compared with
// broom cell by cell in cells_test.go).
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const C = require('./load.js')();

const flat = (doc, s) => C.flatten(C.layoutScreen(s, doc.components));
const byDef = (doc, s, id) => flat(doc, s).find((r) => r.def && r.def.id === id);
const screen = (doc, name) => doc.screens.find((s) => s.name === name);
const text = (doc, s) => C.gridText(C.render(s, { lib: doc.components, assets: doc.assets }).grid);

test('every capture imports into blocks that draw it again, cell for cell', () => {
  const doc = C.shippedDoc();
  assert.equal(doc.screens.length, window.BROOM_CAPTURES.length);
  for (const cap of window.BROOM_CAPTURES) {
    const s = screen(doc, cap.name);
    const got = C.render(s, { lib: doc.components, assets: doc.assets }).grid;
    assert.deepEqual(C.diffGrids(C.parseAnsi(cap.ansi, cap.cols, cap.rows), got), [], cap.name);
  }
});

test('the screens of broom are made of the theme, not of colors of their own', () => {
  const doc = C.shippedDoc();
  doc.screens.forEach((s) => s.nodes.forEach((n) => C.walk(n, (m) => {
    if (m.type === 'capture') return;
    assert.doesNotMatch(JSON.stringify(m), /#[0-9A-F]{6}/, s.name + ' ' + m.id);
  })));
});

test('broom’s composites are components of blocks, found on the screens', () => {
  const doc = C.shippedDoc();
  const used = (id) => C.usage(doc, id).length;
  assert.equal(C.findComponent(doc.components, 'k-titlebar'), null, 'the Title bar is gone');
  assert.equal(used('k-masthead'), doc.screens.length, 'the Masthead is on every screen');
  for (const id of ['k-keyhints', 'k-tree', 'k-menu', 'k-settings', 'k-totals', 'k-rule', 'k-lane', 'k-bignum', 'k-buttons', 'k-headline', 'k-cursor']) assert.ok(used(id) >= 1, id);
  const mast = C.findComponent(doc.components, 'k-masthead');
  const ids = [];
  C.walk(mast.root, (n) => { ids.push(n.id); });
  assert.deepEqual(ids, ['mast', 'top', 'left', 'brand', 'sep1', 'title', 'right', 'status', 'sep2', 'sandbox', 'facts', 'fact', 'label', 'value']);
  // The facts on the main screens only; the top row on every screen.
  const facts = doc.screens.filter((x) => flat(doc, x).some((r) => r.def && r.def.id === 'label' && !r.hidden && r.rect && r.rect.h));
  assert.deepEqual(facts.map((x) => x.name), ['01-home', 'dupes-01-home']);
});

test('every block of a component names Go code that exists', () => {
  const repo = path.join(__dirname, '..', '..', '..');
  for (const c of C.library()) {
    C.walk(c.root, (n) => {
      if (!n.code) { assert.ok(n.type === 'instance' || n.type === 'container', c.id + ' ' + n.id + ' has no code'); return; }
      const at = n.code.indexOf(': ');
      const file = n.code.slice(0, at);
      const body = fs.readFileSync(path.join(repo, file), 'utf8');
      const names = n.code.slice(at + 2).split(' — ')[0].split(/,| → /).map((x) => x.trim().split(' ')[0]).filter(Boolean);
      for (const f of names) {
        const name = f.split('.').pop().replace(/\(.*$/, '');
        assert.ok(new RegExp('func (\\([^)]*\\) )?' + name + '\\(').test(body) || fs.readdirSync(path.dirname(path.join(repo, file))).some((g) => /\.go$/.test(g) && new RegExp('func (\\([^)]*\\) )?' + name + '\\(').test(fs.readFileSync(path.join(path.dirname(path.join(repo, file)), g), 'utf8'))), `${c.id}/${n.id}: ${f} in ${file}`);
      }
    });
  }
});

test('the chips of the masthead stay two cells in from the edges on 80 and on 120 columns', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  const chip = byDef(doc, s, 'sandbox');
  assert.deepEqual([chip.rect.x + chip.rect.w, chip.rect.y], [78, 1]);
  assert.equal(byDef(doc, s, 'status').rect.x + byDef(doc, s, 'status').rect.w, 78 - 9 - 3, 'the status before it, after a dot');
  s.cols = 120;
  s.nodes.find((n) => n.component === 'k-masthead').w = 120;
  const wide = byDef(doc, s, 'sandbox');
  assert.equal(wide.rect.x + wide.rect.w, 118);
  assert.deepEqual([byDef(doc, s, 'brand').rect.x, byDef(doc, s, 'brand').rect.y], [2, 1]);
});

test('a block moved in its component moves on every screen; moved on one instance, only there; reset brings it back', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  const before = doc.screens.map((x) => text(doc, x));
  assert.equal(C.moveBy(byDef(doc, s, 'status'), -3, 0, 'master', s), 'master');
  const edge = (x) => { const r = byDef(doc, x, 'status'); return r && r.text ? x.cols - r.rect.x - r.rect.w : null; };
  const moved = doc.screens.map(edge).filter((v) => v !== null);
  assert.equal(moved.length, 35, 'every screen with a status');
  assert.deepEqual([...new Set(moved)], [17]);
  doc.screens.forEach((x, i) => { if (edge(x) === null) assert.equal(text(doc, x), before[i], x.name); });

  // An override of one instance.
  const other = screen(doc, '03-details');
  assert.equal(C.moveBy(byDef(doc, s, 'brand'), 2, 0, 'instance', s), 'override');
  assert.equal(byDef(doc, s, 'brand').rect.x, 4);
  assert.equal(byDef(doc, other, 'brand').rect.x, 2);
  const ov = C.overridden(byDef(doc, s, 'brand'));
  assert.equal(ov.length, 1);
  assert.deepEqual(ov[0].props, ['x']);
  C.resetOverride(ov[0].inst, ov[0].key);
  assert.equal(byDef(doc, s, 'brand').rect.x, 2);
  assert.equal(C.overridden(byDef(doc, s, 'brand')), null);
});

test('the words broom puts on a screen stay the screen’s, even in a change to the component', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, 'uninstall-02-applications');
  const title = byDef(doc, s, 'title');
  assert.equal(title.text, 'UNINSTALL APPLICATIONS');
  assert.equal(C.setProps(title, { text: 'APPS' }, 'master', s), 'override');
  assert.equal(byDef(doc, s, 'title').text, 'APPS');
  assert.equal(byDef(doc, screen(doc, '02-review'), 'title').text, 'JUNK CLEANUP');
  // Its style is the component's.
  C.setProps(byDef(doc, s, 'title'), { style: 'hot' }, 'master', s);
  assert.equal(byDef(doc, screen(doc, '02-review'), 'title').style, 'hot');
});

test('a block in a repeating component: the kind for all rows, one row on one screen', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  const keys = flat(doc, s).filter((r) => r.def && r.def.id === 'key');
  assert.equal(keys.length, 5);
  C.moveBy(keys[1], 1, 0, 'instance', s);
  const after = flat(doc, s).filter((r) => r.def && r.def.id === 'key');
  assert.equal(after[1].rect.x, keys[1].rect.x + 1);
  assert.equal(after[2].rect.x, keys[2].rect.x);
  C.setProps(after[0], { style: 'band' }, 'master', s);
  const other = flat(doc, screen(doc, '08-confirm')).filter((r) => r.def && r.def.id === 'key');
  assert.ok(other.length > 2 && other.every((r) => r.style === 'band'));
});

test('containers in containers make a component of the owner’s own, placed on two screens', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review'), t2 = screen(doc, '03-details');
  const a = C.node('text', { text: 'DISK', style: 'hot', x: 2, y: 14 });
  const b = C.node('text', { text: '42%', style: 'muted', x: 8, y: 14 });
  const c = C.node('text', { text: 'free', style: 'text', x: 2, y: 15 });
  s.nodes.push(a, b, c);
  const row = C.wrap(doc, s, flat(doc, s).filter((r) => r.def === a || r.def === b), 'row');
  assert.equal(row.layout, 'row');
  const outer = C.wrap(doc, s, flat(doc, s).filter((r) => r.def === row || r.def === c), 'column');
  outer.border = 'rounded';
  const made = C.makeComponent(doc, s, flat(doc, s).filter((r) => r.def === outer), 'Disk card');
  assert.ok(made);
  const comp = made.component;
  assert.equal(comp.builtin, false);
  let depth = 0;
  C.walk(comp.root, (n, p) => { if (p && p.type === 'container' && n.type === 'container') depth++; });
  assert.ok(depth >= 1, 'a container inside a container');
  t2.nodes.push(C.newInstance(comp, 40, 14));
  assert.equal(C.usage(doc, comp.id).length, 2);
  // An edit of the master shows on both.
  const inner = C.flatten(C.layoutScreen(C.compPlace(comp), doc.components)).find((r) => r.type === 'text' && r.text === 'DISK');
  C.setProps(inner, { text: 'SPACE' }, 'master', C.compPlace(comp));
  assert.match(text(doc, s), /SPACE/);
  assert.match(text(doc, t2), /SPACE/);
  // An override on one only.
  const there = flat(doc, t2).find((r) => r.type === 'text' && r.text === 'SPACE');
  C.setProps(there, { text: 'DATA' }, 'instance', t2);
  assert.match(text(doc, t2), /DATA/);
  assert.match(text(doc, s), /SPACE/);
  // The tree export has it, nested.
  const tree = C.exportTree(doc);
  const ex = tree.components.find((k) => k.id === comp.id);
  assert.equal(ex.status, 'new');
  assert.deepEqual(ex.usedOn.sort(), ['02-review', '03-details']);
  assert.ok(JSON.stringify(ex.tree).includes('"layout":{"mode":"row"'));
  // Detached, it draws as it did.
  const before = text(doc, t2);
  C.detach(doc, t2, flat(doc, t2).find((r) => r.instance && r.comp === comp.id));
  assert.equal(text(doc, t2), before);
});

test('unwrap puts a container’s blocks back where they were drawn', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  const a = C.node('text', { text: 'A', x: 3, y: 15 }), b = C.node('text', { text: 'B', x: 6, y: 16 });
  s.nodes.push(a, b);
  const before = text(doc, s);
  C.wrap(doc, s, flat(doc, s).filter((r) => r.def === a || r.def === b), 'absolute');
  assert.equal(text(doc, s), before);
  const box = flat(doc, s).find((r) => r.type === 'container' && r.kids.some((k) => k.def === a));
  C.unwrap(doc, s, box);
  assert.equal(text(doc, s), before);
});

test('a design survives saving and loading', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  C.moveBy(byDef(doc, s, 'status'), -1, 0, 'instance', s);
  s.comments.push({ id: 'c1', anchor: { node: '02-review-1/right/status' }, resolved: false, thread: [{ id: 'm1', author: 'Ann', text: 'Here', at: '2026-12-14T10:00:00.000Z' }] });
  const again = C.load(C.save(doc));
  assert.equal(again.version, C.VERSION);
  const s2 = screen(again, '02-review');
  assert.equal(text(again, s2), text(doc, s));
  assert.deepEqual(s2.comments, s.comments);
  assert.throws(() => C.load('{"format":"broom-design","version":99,"screens":[]}'), /newer/);
  assert.throws(() => C.load('nope'), /not JSON/);
});

test('a design of version 4 becomes version 5: broom’s screens of today, its own elements and every comment kept', () => {
  const L = window.BroomLegacy;
  const v4 = L.shippedDoc();
  const review = v4.screens.find((s) => s.name === '02-review');
  // An element of the owner's own, a comment on the top row (which
  // the designer of version 4 reads as text), one on a cell.
  review.elements.push(Object.assign(L.newElement('text', 5, 15), { id: 'mine', props: Object.assign(L.newElement('text').props, { text: 'MY NOTE', style: 'hot' }) }));
  const bar = review.elements.find((e) => e.y === 1 && e.type === 'text');
  review.comments.push({ id: 'c-bar', anchor: { element: bar.id }, resolved: false, thread: [{ id: 'm', author: 'Алексей', text: 'Шапка', at: '2026-12-14T11:00:00.000Z' }] });
  review.comments.push({ id: 'c-cell', anchor: { x: 40, y: 18 }, resolved: true, thread: [{ id: 'm2', author: 'Ann', text: 'Air here', at: '2026-12-14T11:01:00.000Z' }] });
  v4.base = 'older';
  const doc = C.load(JSON.parse(L.save(v4)));
  assert.equal(doc.version, C.VERSION);
  assert.equal(doc.screens.length, v4.screens.length);
  const s = screen(doc, '02-review');
  assert.match(text(doc, s), /MY NOTE/);
  const mine = s.nodes.find((n) => n.id === 'mine');
  assert.equal(mine.type, 'legacy');
  const onBar = s.comments.find((c) => c.id === 'c-bar');
  assert.ok(onBar);
  assert.equal(s.nodes.find((n) => n.id === onBar.anchor.node).component, 'k-masthead', 'on the masthead that stands for the title bar');
  const onCell = s.comments.find((c) => c.id === 'c-cell');
  assert.deepEqual(onCell.anchor, { x: 40, y: 18 });
  assert.equal(onCell.resolved, true);
  // The resolved comments of the reviews are there, once each.
  assert.equal(C.findComponent(doc.components, 'k-titlebar'), null);
  const tb = C.findComponent(doc.components, 'k-masthead');
  assert.equal(tb.comments.filter((c) => c.thread[0].text === 'Remove the gradient stripe.').length, 1);
  // Every other screen of broom draws as broom does.
  for (const cap of window.BROOM_CAPTURES) {
    if (cap.name === '02-review') continue;
    const x = screen(doc, cap.name);
    assert.deepEqual(C.diffGrids(C.parseAnsi(cap.ansi, cap.cols, cap.rows), C.render(x, { lib: doc.components, assets: doc.assets }).grid), [], cap.name);
  }
});

test('a design of version 1 opens too', () => {
  const v1 = { format: 'broom-design', version: 1, title: 'old', theme: 'dark', screens: [
    { id: 's1', name: 'mine', cols: 80, rows: 24, elements: [
      { id: 'e1', type: 'logo', name: 'Logo', x: 0, y: 0, w: 10, h: 3, props: {} },
      { id: 'e2', type: 'text', name: 'Hello', x: 2, y: 4, w: 10, h: 1, props: { text: 'HELLO', style: 'title' } },
    ], comments: [{ id: 'c1', anchor: { element: 'e1' }, resolved: false, thread: [{ id: 'm1', author: 'A', text: 'logo?', at: '2026-12-13T21:00:00.000Z' }] }] },
  ], assets: {} };
  const doc = C.load(v1);
  const s = doc.screens.find((x) => x.name === 'mine');
  assert.match(text(doc, s), /HELLO/);
  assert.equal(s.comments.length, 1);
  assert.deepEqual(s.comments[0].anchor, { x: 0, y: 0 });
});

test('update to current broom keeps the owner’s overrides, blocks and comments', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  C.moveBy(byDef(doc, s, 'status'), -2, 0, 'instance', s);
  s.nodes.push(C.node('text', { id: 'own', text: 'OWN', x: 3, y: 16 }));
  s.comments.push({ id: 'c9', anchor: { node: '02-review-1/top/right/status' }, resolved: false, thread: [{ id: 'm9', author: 'A', text: 'x', at: '2026-12-14T15:00:00.000Z' }] });
  doc.base = 'older';
  const res = C.update(doc);
  const u = screen(res.doc, '02-review');
  assert.match(text(res.doc, u), /OWN/);
  assert.equal(byDef(res.doc, u, 'status').rect.x, byDef(doc, s, 'status').rect.x);
  assert.ok(u.comments.some((c) => c.id === 'c9' && c.anchor.node === '02-review-1/top/right/status'));
  assert.equal(res.doc.base, C.shippedBase());
});

test('the brief names the Go code of every changed block, with offsets and anchors in cells', () => {
  const doc = C.shippedDoc();
  const s = screen(doc, '02-review');
  C.moveBy(byDef(doc, s, 'status'), -3, 0, 'master', s);
  C.anchorAt(byDef(doc, s, 'sandbox'), 'left', 'master', s);
  C.moveBy(byDef(doc, s, 'brand'), 0, 0, 'instance', s);
  C.setProps(byDef(doc, s, 'brand'), { style: 'hot' }, 'instance', s);
  const md = C.brief(doc);
  assert.match(md, /### Change Masthead \(`internal\/shell\/frame\.go: App\.masthead`\): affects 41 screens/);
  assert.match(md, /\*\*Status \(`status`\)\*\*, drawn by `internal\/shell\/frame\.go: App\.topRow — th\.Muted\.Render\(th\.Upper\(screen\.Status\(\)\)\)`: offset −3,±0 cells/);
  assert.match(md, /Masthead \(instance `02-review-1`\), \*\*Brand chip \(`brand`\)\*\*, drawn by `[^`]+Band[^`]+`: `style` `band` → `hot` \(this screen only\)/);
  const tree = C.exportTree(doc);
  assert.equal(tree.screens.length, doc.screens.length);
  const bar = tree.components.find((c) => c.id === 'k-masthead');
  assert.equal(bar.status, 'changed');
  assert.ok(bar.tree[0].lipgloss.length > 0);
});

test('the comments of the reviews ship answered and resolved', () => {
  const doc = C.shippedDoc();
  const bar = C.findComponent(doc.components, 'k-masthead');
  assert.ok(bar.comments.length >= 1 && bar.comments.every((c) => c.resolved && c.thread.length === 2));
  const scan = screen(doc, '18-scanning');
  assert.equal(scan.comments.length, 2);
  assert.ok(scan.comments.every((c) => c.resolved));
});
