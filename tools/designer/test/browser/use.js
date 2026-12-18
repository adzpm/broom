// What the tests of the designer used as a person uses it share (the
// files test/browser/use-*.test.js): the designer opened from file:// in
// Chrome, driven by the mouse and the keys only (test/browser/cdp.js),
// checked by what it saves and draws. Each file that requires this one
// starts a Chrome of its own, with a profile of its own, and runs its
// tests one after another on one page of it; the files run at the same
// time (node --test runs each in a process of its own), as their tests
// share nothing but this code: every test starts with fresh().
'use strict';

const test = require('node:test');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { launch, chromePath, sleep } = require('./cdp.js');

const C = require('../load.js')();
const URL = pathToFileURL(path.join(__dirname, '..', '..', 'index.html')).href;

let browser = null;
let page = null;
// pg is the page of this file's Chrome, once test.before has opened it.
const pg = new Proxy({}, { get: (_, key) => page[key] });

test.before(async () => {
  if (!chromePath()) return;
  browser = await launch();
  page = await browser.newPage();
  page.events.length = 0;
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
// copy and paste copy the selection with a modifier and paste it.
async function copy(mod) { await pg.key('c', [mod]); await sleep(150); }
async function paste(mod) { await pg.key('v', [mod]); await sleep(300); }

module.exports = {
  C, URL, pg, sleep, skip, fresh, at, clickOn, rightClickOn, cell, clickCell, dblCell, tab, saved, status, selection,
  ids, allIds, drawn, screen, comp, masterPlace, newIds, copy, paste,
};
