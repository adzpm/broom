// The designer used as a person uses it (test/browser/use.js): opened from
// file:// in Chrome, driven by the mouse and the keys only.
// Moving and structure: a click then a drag, wrapping and unwrapping, the
// layers, a component of one's own, Enter, Esc, Delete and undo.
// go test ./tools/designer runs them when node and Chrome are there (on CI
// they must be); by hand: node --test tools/designer/test/browser/use-move.test.js
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { C, pg, skip, fresh, at, clickOn, cell, clickCell, tab, saved, status, selection, allIds, drawn, screen, newIds } = require('./use.js');

test('a click then a drag at once moves the block (not a double click)', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('02-review');
  await clickCell(4, 14, { wait: 50 });
  const a = await cell(4, 14), b = await cell(10, 16);
  await pg.drag(a.x, a.y, b.x, b.y);
  const doc = await saved();
  const s = screen(doc, '02-review');
  const rs = C.flatten(C.layoutScreen(s, doc.components));
  const n = s.nodes.find((x) => /System junk/.test(x.text || ''));
  assert.deepEqual([rs.find((r) => r.def === n).rect.x, rs.find((r) => r.def === n).rect.y], [8, 15]);
});

test('an instance and a block of the screen wrap in a container and unwrap, drawn as before', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('08-confirm');
  await clickCell(4, 9);
  const head = await cell(4, 3);
  await pg.click(head.x, head.y, { modifiers: 8 });
  assert.equal((await selection()).length, 2);
  const before = await saved();
  const text0 = C.gridText(C.render(screen(before, '08-confirm'), { lib: before.components }).grid);
  await pg.key('g', ['Meta']);
  let doc = await saved();
  const box = screen(doc, '08-confirm').nodes.find((n) => n.type === 'container');
  assert.ok(box, 'wrapped: ' + await status());
  assert.equal(box.children.length, 2);
  assert.ok(box.children.some((n) => n.type === 'instance' && n.component === 'k-headline'), 'the instance itself, not its component');
  assert.deepEqual(doc.components, before.components);
  assert.equal(C.gridText(C.render(screen(doc, '08-confirm'), { lib: doc.components }).grid), text0);
  await pg.key('g', ['Meta', 'Shift']);
  doc = await saved();
  assert.equal(screen(doc, '08-confirm').nodes.filter((n) => n.type === 'container').length, 0, 'unwrapped');
  assert.equal(C.gridText(C.render(screen(doc, '08-confirm'), { lib: doc.components }).grid), text0);
});

test('an instance drags in the layers', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('01-home');
  const names = () => pg.eval("[...document.querySelectorAll('#layers li .name')].map((e) => e.textContent)");
  assert.deepEqual((await names()).slice(0, 3), ['Key hints', 'Module menu', 'Masthead']);
  const a = await at('#layers li', 'Masthead');
  const top = await pg.eval("(() => { const r = document.querySelector('#layers li').getBoundingClientRect(); return { x: r.left + 60, y: r.top + 3 }; })()");
  assert.ok(await pg.dragDrop(a.x, a.y, top.x, top.y), 'the layer can be dragged');
  assert.deepEqual((await names()).slice(0, 3), ['Masthead', 'Key hints', 'Module menu']);
});

test('a component of your own: made, placed on another screen, its master edited, one block added', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('02-review');
  await clickOn('#palette button', 'Row (stack)');
  await pg.key('k', ['Meta', 'Alt']);
  let doc = await saved();
  const mine = doc.components.find((c) => !c.builtin);
  assert.ok(mine, 'made: ' + await status());
  await tab('03-details');
  const li = await at('#components li', mine.name);
  const add = await pg.eval(`(() => { const li = [...document.querySelectorAll('#components li')].find((l) => l.textContent.includes(${JSON.stringify(mine.name)})); const b = li.querySelector('.add'); const r = b.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; })()`);
  await pg.mouse('mouseMoved', li.x, li.y, { buttons: 0 });
  await pg.click(add.x, add.y);
  doc = await saved();
  assert.equal(C.usage(doc, mine.id).length, 2, 'on two screens');
  await clickOn('#components li .name', mine.name);
  const before = allIds(doc);
  await clickOn('#palette button', 'Text');
  doc = await saved();
  const made = new Set(newIds(before, allIds(doc)));
  assert.equal(made.size, 1);
  for (const name of ['02-review', '03-details']) assert.equal(drawn(doc, screen(doc, name), made), 1, name);
  assert.deepEqual(pg.errors, []);
});

test('Enter goes into a block, Esc comes out, Delete and undo', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('02-review');
  await clickCell(30, 1);
  assert.deepEqual(await selection(), ['Masthead']);
  await pg.key('Enter');
  assert.equal((await selection()).length, 1);
  assert.notDeepEqual(await selection(), ['Masthead']);
  await pg.key('Escape');
  assert.deepEqual(await selection(), ['Masthead']);
  await clickCell(4, 14);
  await pg.key('Backspace');
  let doc = await saved();
  assert.equal(screen(doc, '02-review').nodes.filter((n) => /System junk/.test(n.text || '')).length, 0);
  await pg.key('z', ['Meta']);
  doc = await saved();
  assert.equal(screen(doc, '02-review').nodes.filter((n) => /System junk/.test(n.text || '')).length, 1);
});
