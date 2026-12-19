// The designer used as a person uses it (test/browser/use.js): opened from
// file:// in Chrome, driven by the mouse and the keys only.
// Cut, copy and paste in other ways: a container with what it holds, a
// multi-selection, the menus, a paste into a repeating row, ⌘C after a
// list of the panel.
// go test ./tools/designer runs them when node and Chrome are there (on CI
// they must be); by hand: node --test tools/designer/test/browser/use-edit.test.js
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { C, pg, skip, fresh, clickOn, rightClickOn, cell, clickCell, dblCell, tab, saved, status, selection, allIds, drawn, screen, comp, masterPlace, newIds, copy, paste } = require('./use.js');

test('a container of the screen, cut, pastes on another screen with all it holds', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('02-review');
  await clickOn('#palette button', 'Row (stack)');
  let doc = await saved();
  const row = screen(doc, '02-review').nodes.find((n) => n.type === 'container' && n.layout === 'row');
  assert.ok(row && row.children.length === 2);
  await pg.key('x', ['Meta']);
  doc = await saved();
  assert.equal(screen(doc, '02-review').nodes.filter((n) => n.type === 'container').length, 0, 'cut');
  await tab('03-details');
  await paste('Meta');
  doc = await saved();
  const there = screen(doc, '03-details').nodes.filter((n) => n.type === 'container' && n.layout === 'row');
  assert.equal(there.length, 1);
  assert.equal(there[0].children.length, 2);
  assert.notEqual(there[0].id, row.id);
});

test('a multi-selection keeps its blocks where they were to each other', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('08-confirm');
  await clickCell(4, 9);
  const second = await cell(6, 11);
  await pg.click(second.x, second.y, { modifiers: 8 });
  assert.equal((await selection()).length, 2);
  await copy('Meta');
  await tab('10-summary');
  await paste('Meta');
  const doc = await saved();
  const s = screen(doc, '10-summary');
  const rs = C.flatten(C.layoutScreen(s, doc.components));
  const made = s.nodes.filter((n) => /Removed permanently|5\.2 MB/.test(n.text || '') && rs.find((r) => r.def === n));
  assert.equal(made.length >= 2, true);
  const pts = made.map((n) => rs.find((r) => r.def === n).rect);
  const a = pts.find((r) => r.y === 9), b = pts.find((r) => r.y === 11);
  assert.ok(a && b, 'the rows of the copy: ' + JSON.stringify(pts));
});

test('the right-click menu and the Edit menu copy and paste', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('02-review');
  const p = await cell(4, 14);
  await pg.click(p.x, p.y, { button: 'right', buttons: 2 });
  assert.ok(await pg.eval("!!document.querySelector('#ctx-menu')"));
  await clickOn('#ctx-menu button', 'Copy');
  await clickOn('.menu-button', 'Edit');
  await clickOn('#menu-edit button', 'Paste');
  let doc = await saved();
  assert.equal(screen(doc, '02-review').nodes.filter((n) => /System junk/.test(n.text || '')).length, 2);
  await rightClickOn('#layers li', 'Totals');
  assert.ok(await pg.eval("!!document.querySelector('#ctx-menu')"));
  await clickOn('#ctx-menu button', 'Duplicate');
  doc = await saved();
  assert.equal(screen(doc, '02-review').nodes.filter((n) => n.component === 'k-totals').length, 2);
  assert.deepEqual(pg.errors, []);
});

test('a paste into a row of a repeating component draws once', async (t) => {
  if (skip(t)) return;
  await fresh();
  await clickOn('#components li .name', 'Key hints');
  // A key chip: a double click goes into its row.
  await clickCell(2, 0);
  await dblCell(2, 0);
  await dblCell(2, 0);
  const doc0 = await saved();
  const before = allIds(doc0);
  await pg.eval("(() => { const d = new DataTransfer(); d.setData('text/plain', 'NEW'); document.dispatchEvent(new ClipboardEvent('paste', { clipboardData: d, bubbles: true })); })()");
  const doc = await saved();
  const made = new Set(newIds(before, allIds(doc)));
  assert.equal(made.size, 1);
  assert.equal(drawn(doc, masterPlace(comp(doc, 'Key hints')), made), 1);
});

test('after a list of the panel, ⌘C copies the selected block', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('02-review');
  await clickCell(4, 14);
  await clickOn('#panel-props select');
  await pg.key('Escape');
  await copy('Meta');
  assert.match(await status(), /Copied \(1\)/);
});
