// The designer used as a person uses it (test/browser/use.js): opened from
// file:// in Chrome, driven by the mouse and the keys only.
// Copy and paste with ⌘ and with Ctrl: a block inside the masthead pastes
// onto the screen, never into the component; an instance pastes linked.
// go test ./tools/designer runs them when node and Chrome are there (on CI
// they must be); by hand: node --test tools/designer/test/browser/use-paste.test.js
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { C, URL, pg, skip, fresh, cell, clickCell, dblCell, tab, saved, status, selection, screen, copy, paste } = require('./use.js');

for (const mod of ['Meta', 'Control']) {
  const keyName = mod === 'Meta' ? '⌘' : 'Ctrl';
  test(`${keyName}C ${keyName}V of a block inside the masthead pastes it onto the screen, never into the component`, async (t) => {
    if (skip(t)) return;
    await fresh();
    await tab('02-review');
    // The masthead, its top row, its right group, the status.
    await clickCell(60, 1);
    await dblCell(60, 1);
    await dblCell(60, 1);
    await dblCell(60, 1);
    assert.deepEqual(await selection(), ['Status']);
    const before = await saved();
    await copy(mod);
    await paste(mod);
    let doc = await saved();
    assert.deepEqual(doc.components, before.components, 'the components are untouched');
    const pasted = () => screen(doc, '02-review').nodes.filter((n) => n.type === 'text' && n.text === 'SCANNED IN 0.0S');
    assert.equal(pasted().length, 1, 'one copy, on the screen: ' + JSON.stringify(pasted()) + ' ' + await status());
    let rs = C.flatten(C.layoutScreen(screen(doc, '02-review'), doc.components));
    assert.deepEqual([rs.find((r) => r.def === pasted()[0]).rect.x, rs.find((r) => r.def === pasted()[0]).rect.y], [52, 2], 'a cell right and down of the original');
    assert.notDeepEqual(await pg.eval('BroomDesigner.state.sel'), ['02-review-1/top/right/status'], 'what is pasted is selected');
    assert.equal((await selection()).length, 1);
    await paste(mod);
    doc = await saved();
    assert.equal(pasted().length, 2, 'a second paste, a second copy');
    rs = C.flatten(C.layoutScreen(screen(doc, '02-review'), doc.components));
    assert.deepEqual(pasted().map((n) => rs.find((r) => r.def === n).rect.y).sort(), [2, 3], 'not over the first');
    await tab('05-help');
    await paste(mod);
    doc = await saved();
    assert.equal(screen(doc, '05-help').nodes.filter((n) => n.text === 'SCANNED IN 0.0S').length, 1, 'onto another screen');
    assert.deepEqual(doc.components, before.components);
    for (let i = 0; i < 3; i++) await pg.key('z', [mod]);
    doc = await saved();
    assert.equal(screen(doc, '05-help').nodes.filter((n) => n.text === 'SCANNED IN 0.0S').length, 0, 'undo, a step a paste');
    assert.equal(screen(doc, '02-review').nodes.filter((n) => n.text === 'SCANNED IN 0.0S').length, 0);
    await pg.key('z', [mod, 'Shift']);
    await pg.goto(URL);
    doc = await saved();
    assert.equal(screen(doc, '02-review').nodes.filter((n) => n.text === 'SCANNED IN 0.0S').length, 1, 'redo, and it is there after a reload');
    assert.deepEqual(pg.errors, []);
  });
}

test('an instance copied and pasted while selected goes next to it, linked', async (t) => {
  if (skip(t)) return;
  await fresh();
  await tab('02-review');
  await clickCell(30, 20);
  assert.deepEqual(await selection(), ['Totals']);
  const before = await saved();
  await copy('Meta');
  await paste('Meta');
  const doc = await saved();
  const totals = screen(doc, '02-review').nodes.filter((n) => n.type === 'instance' && n.component === 'k-totals');
  assert.equal(totals.length, 2, 'a second Totals, an instance of the same component');
  assert.deepEqual(doc.components, before.components);
  assert.match(await status(), /Pasted \(1\)/);
});
