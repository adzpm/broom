// The designer used as a person uses it (test/browser/use.js): opened from
// file:// in Chrome, driven by the mouse and the keys only.
// Adding blocks to a component: one block added is one block, in the
// component's own view, and on every screen it is on, or on one only.
// go test ./tools/designer runs them when node and Chrome are there (on CI
// they must be); by hand: node --test tools/designer/test/browser/use-add.test.js
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { C, pg, skip, fresh, clickOn, clickCell, dblCell, tab, saved, allIds, drawn, screen, comp, masterPlace, newIds } = require('./use.js');

test('adding one block to a component adds one, in its own view and for every kind of block', async (t) => {
  if (skip(t)) return;
  await fresh();
  for (const name of ['Masthead', 'Key hints', 'Big buttons', 'Cursor band']) {
    await clickOn('#components li .name', name);
    for (const kind of ['Text', 'Container', 'Row (stack)', 'Column (stack)']) {
      const before = allIds(await saved());
      await clickOn('#palette button', kind);
      const doc = await saved();
      const made = new Set(newIds(before, allIds(doc)));
      assert.ok(made.size >= 1, name + ' ' + kind + ': nothing added');
      const tops = [...made].filter((id) => !C.findComponent(doc.components, comp(doc, name).id) || true);
      // The block itself (not what a row or column holds) is drawn once.
      const rootIds = new Set(tops.filter((id) => { let parentIsNew = false; C.walk(comp(doc, name).root, (m) => { if (m.children && made.has(m.id) && m.children.some((k) => k.id === id)) parentIsNew = true; }); return !parentIsNew; }));
      assert.equal(rootIds.size, 1, name + ' ' + kind + ': one block in the file');
      assert.equal(drawn(doc, masterPlace(comp(doc, name)), rootIds), 1, name + ' ' + kind + ': drawn once');
    }
    await pg.key('Escape');
  }
  assert.deepEqual(pg.errors, []);
});

test('adding a block to a component entered on a screen: once per screen, or on this screen only', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('01-home');
  // The masthead: a click selects it, a double click goes in (to its
  // top row, on every screen).
  await clickCell(3, 1);
  await dblCell(3, 1);
  let before = allIds(await saved());
  await clickOn('#palette button', 'Text');
  let doc = await saved();
  let made = new Set(newIds(before, allIds(doc)));
  assert.equal(made.size, 1);
  for (const name of ['01-home', 'dupes-01-home', '16-confirm-wide', 'settings-08-wide', '02-review']) {
    assert.equal(drawn(doc, screen(doc, name), made), 1, name + ': the masthead has it once');
  }
  // This screen only.
  await clickOn('#mode-bar button', 'This screen only');
  await clickCell(3, 1);
  await dblCell(3, 1);
  before = allIds(await saved());
  await clickOn('#palette button', 'Text');
  doc = await saved();
  const inst = screen(doc, '01-home').nodes.find((n) => n.component === 'k-masthead');
  const extra = Object.values(inst.extra || {}).flat();
  assert.equal(extra.length, 1, 'one block added on this instance');
  const one = new Set([extra[0].id]);
  assert.equal(drawn(doc, screen(doc, '01-home'), one), 1);
  assert.equal(drawn(doc, screen(doc, 'dupes-01-home'), one), 0);
  await clickOn('#mode-bar button', 'Component');
  assert.deepEqual(pg.errors, []);
});
