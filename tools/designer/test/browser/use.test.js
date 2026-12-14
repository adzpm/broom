// The designer used as a person uses it: opened from file:// in Chrome,
// driven by the mouse and the keys only (test/browser/cdp.js), checked by
// what it saves and draws. These are the regression tests of what the
// owner broke in the first minute: adding one block to a component added
// four, and ⌘C ⌘V of a block pasted it into the component on every screen.
// go test ./tools/designer runs them when node and Chrome are there (on CI
// they must be); by hand: node --test tools/designer/test/browser/use.test.js
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { launch, chromePath, sleep } = require('./cdp.js');

const C = require('../load.js')();
const URL = pathToFileURL(path.join(__dirname, '..', '..', 'index.html')).href;

let browser = null;
let pg = null;

test.before(async () => {
  if (!chromePath()) return;
  browser = await launch();
  pg = await browser.newPage();
  pg.events.length = 0;
});

test.after(async () => { if (browser) await browser.close(); });

const skip = (t) => { if (!browser) { t.skip('no Chrome'); return true; } return false; };

// fresh opens the designer as on a first visit: broom's screens.
// The designer saves when it is left: its storage is cleared from
// another page of file://, where nothing writes it back.
const BLANK = pathToFileURL(path.join(__dirname, '..', '..', 'design.schema.json')).href;
async function fresh() {
  await pg.goto(BLANK);
  await pg.eval("localStorage.clear(); localStorage.setItem('broom-designer.lang', 'en'); localStorage.setItem('broom-designer.author', 'Tester'); true");
  await pg.goto(URL);
}

// at is the middle of the first element of selector whose text has text.
async function at(selector, text) {
  const r = await pg.eval(`(() => { const el = [...document.querySelectorAll(${JSON.stringify(selector)})].find((e) => ${JSON.stringify(text || '')} === '' || e.textContent.includes(${JSON.stringify(text || '')}));
    if (!el) return null; el.scrollIntoView({ block: 'nearest' }); const b = el.getBoundingClientRect(); return { x: b.left + b.width / 2, y: b.top + b.height / 2 }; })()`);
  if (!r) throw new Error('nothing like ' + selector + ' ' + (text || ''));
  return r;
}
async function clickOn(selector, text, opts) { const p = await at(selector, text); await pg.click(p.x, p.y, opts); }
async function rightClickOn(selector, text) { const p = await at(selector, text); await pg.click(p.x, p.y, { button: 'right', buttons: 2 }); }

// cell is the middle of a cell of the canvas.
async function cell(x, y) {
  return pg.eval(`(() => { const c = document.querySelector('#screen'); const b = c.getBoundingClientRect();
    return { x: b.left + (${x} + 0.5) * b.width / +c.dataset.cols, y: b.top + (${y} + 0.5) * b.height / +c.dataset.rows }; })()`);
}
async function clickCell(x, y, opts) { const p = await cell(x, y); await pg.click(p.x, p.y, opts); }
async function dblCell(x, y) { const p = await cell(x, y); await pg.dblclick(p.x, p.y); }
async function tab(name) { await clickOn('#tabs .tab .name', name); await sleep(200); }
// saved is the design as the page keeps it, once it has written the last
// change (it writes 400 ms after a change; a slow runner takes longer).
async function saved() {
  await sleep(460);
  let last = await pg.eval("localStorage.getItem('broom-designer.doc')");
  for (let i = 0; i < 12; i++) {
    await sleep(250);
    const now = await pg.eval("localStorage.getItem('broom-designer.doc')");
    if (now === last) break;
    last = now;
  }
  return JSON.parse(last);
}
const status = () => pg.eval("document.querySelector('#status-msg').textContent");
const selection = () => pg.eval("[...document.querySelectorAll('#layers li.sel .name')].map((e) => e.textContent)");

function ids(n) { const out = []; C.walk(n, (m) => { out.push(m.id); }); return out; }
function allIds(doc) { const out = new Set(); doc.screens.forEach((s) => s.nodes.forEach((n) => ids(n).forEach((i) => out.add(s.id + ':' + i)))); doc.components.forEach((c) => ids(c.root).forEach((i) => out.add(c.id + ':' + i))); return out; }
// drawn counts how many times the blocks of ids are drawn in a place.
function drawn(doc, place, idSet) { return C.flatten(C.layoutScreen(place, doc.components)).filter((r) => r.def && idSet.has(r.def.id) && !r.hidden).length; }
const screen = (doc, name) => doc.screens.find((s) => s.name === name);
const comp = (doc, name) => doc.components.find((c) => c.name === name);
const masterPlace = (c) => { const p = C.compPlace(c); p.cols = Math.max(c.root.w || 80, 80); p.rows = 40; return p; };
const newIds = (before, after) => [...after].filter((i) => !before.has(i)).map((i) => i.split(':').pop());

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

// copyPaste copies the selection with a modifier and pastes it.
async function copy(mod) { await pg.key('c', [mod]); await sleep(150); }
async function paste(mod) { await pg.key('v', [mod]); await sleep(300); }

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
  const made = s.nodes.filter((n) => /Removed permanently|12 MB/.test(n.text || '') && rs.find((r) => r.def === n));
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
