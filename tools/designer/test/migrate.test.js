// Designs saved by older designers (test/fixtures, made by the designer
// of then: version 4 over the captures of its time, version 6 as the
// page kept it, version 5 as 6 less the constraints) open as today's,
// their Title bar the Masthead's top row, with every comment, override,
// block, component and screen of the owner's own: run with
// `node --test tools/designer/test/` (go test ./tools/designer runs it).
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const C = require('./load.js')();

const fixture = (name) => fs.readFileSync(path.join(__dirname, 'fixtures', name), 'utf8');
const flat = (doc, s) => C.flatten(C.layoutScreen(s, doc.components));
const screen = (doc, name) => doc.screens.find((s) => s.name === name);
const text = (doc, s) => C.gridText(C.render(s, { lib: doc.components, assets: doc.assets }).grid);
const byDef = (doc, s, id) => flat(doc, s).find((r) => r.def && r.def.id === id);

// paths are the blocks a comment can be pinned to: on a screen, or in a
// component edited on its own.
const paths = (doc, place) => new Set(flat(doc, place).map((r) => r.path));
const comp = (doc, id) => C.findComponent(doc.components, id);

// texts are the words of every comment and reply of a design.
function texts(doc) {
  const out = [];
  const add = (c) => c.thread.forEach((m) => out.push(m.text));
  doc.components.forEach((c) => (c.comments || []).forEach(add));
  doc.screens.forEach((s) => (s.comments || []).forEach(add));
  return out.sort();
}

// pinned checks that every comment of a design is pinned to a block that
// is there, or to a cell.
function pinned(doc) {
  doc.screens.forEach((s) => {
    const there = paths(doc, s);
    (s.comments || []).forEach((c) => {
      if (c.anchor.node !== undefined) assert.ok(there.has(c.anchor.node), `${s.name}: ${c.id} on ${c.anchor.node}`);
      else assert.ok(c.anchor.x >= 0 && c.anchor.y >= 0, `${s.name}: ${c.id}`);
    });
  });
  doc.components.forEach((k) => {
    const there = paths(doc, C.compPlace(k));
    (k.comments || []).forEach((c) => {
      if (c.anchor.node !== undefined) assert.ok(there.has(c.anchor.node), `${k.id}: ${c.id} on ${c.anchor.node}`);
    });
  });
}

// asBroom checks that broom's screens the owner did not touch draw as
// broom draws them today.
function asBroom(doc, except) {
  for (const cap of window.BROOM_CAPTURES) {
    const s = screen(doc, cap.name);
    if (!s || except.includes(cap.name)) continue;
    assert.deepEqual(C.diffGrids(C.parseAnsi(cap.ansi, cap.cols, cap.rows), C.render(s, { lib: doc.components, assets: doc.assets }).grid), [], cap.name);
  }
}

function v6() { return JSON.parse(fixture('design-v6.json')); }

// v5 is the design of version 6 as the designer of 5 kept it: an anchor
// and a place from the top, no more.
function v5() {
  const d = v6();
  d.version = 5;
  const strip = (n) => {
    ['anchorV', 'xr', 'yb', 'refW', 'refH', 'why'].forEach((k) => delete n[k]);
    (n.children || []).forEach(strip);
    Object.values(n.extra || {}).forEach((l) => l.forEach(strip));
  };
  d.screens.forEach((s) => s.nodes.forEach(strip));
  d.components.forEach((c) => strip(c.root));
  return d;
}

for (const [version, make] of [[6, v6], [5, v5]]) {
  test(`a design of version ${version} with a Title bar opens with the Masthead in its place, and keeps everything of its own`, () => {
    const old = make();
    assert.equal(old.version, version);
    assert.ok(old.components.some((c) => c.id === 'k-titlebar'), 'the fixture has the Title bar');
    const before = texts(old);
    const doc = C.load(old);
    assert.equal(doc.version, C.VERSION);
    assert.equal(comp(doc, 'k-titlebar'), null, 'the Title bar is gone');
    assert.deepEqual(texts(doc), before, 'every comment and reply is kept');
    pinned(doc);

    // The comments on the Title bar are on the Masthead, on the same blocks.
    const mast = comp(doc, 'k-masthead');
    const on = (t) => mast.comments.find((c) => c.thread[0].text === t).anchor.node;
    assert.equal(on('Бейдж как чип'), 'mast/top/right/sandbox');
    assert.equal(on('Шапка целиком'), 'mast');

    // On a screen of broom: the override and the comments of its top row.
    const review = screen(doc, '02-review');
    const bar = review.nodes.find((n) => n.component === 'k-masthead');
    assert.deepEqual(bar.overrides, { status: { x: -2 } });
    assert.equal(bar.content.facts.hidden, true, 'a title bar had no facts');
    const pin = (id) => review.comments.find((c) => c.id === id).anchor.node;
    assert.equal(pin('c-status'), '02-review-1/top/right/status');
    assert.equal(pin('c-badge'), '02-review-1/top/right/sandbox');
    assert.match(text(doc, review), /OWNER NOTE/);

    // The owner's component holds the Masthead now, with its words.
    const own = doc.components.find((c) => !c.builtin);
    assert.equal(own.name, 'Owner header');
    const inner = [];
    C.walk(own.root, (n) => { if (n.type === 'instance') inner.push(n.component); return true; });
    assert.deepEqual(inner, ['k-masthead']);
    assert.match(own.comments[0].anchor.node, /\/top\/left\/title$/);
    assert.match(text(doc, screen(doc, '03-details')), /MY HEADER/);

    // The owner's screen: its words, its override, its comment.
    const mine = screen(doc, 'owner screen');
    const mb = mine.nodes.find((n) => n.id === 'mine-bar');
    assert.equal(mb.component, 'k-masthead');
    assert.deepEqual(mb.overrides, { sandbox: { style: 'hot' } });
    assert.equal(byDef(doc, mine, 'sandbox').style, 'hot');
    assert.match(text(doc, mine), /OWNER SCREEN +DRAFT/);
    assert.equal(mine.comments[0].anchor.node, 'mine-bar/top/right/sandbox');

    // It saves as version 7 and opens again as it is.
    const again = C.load(C.save(doc));
    assert.equal(again.version, C.VERSION);
    assert.equal(text(again, mine), text(doc, mine));
  });

  test(`a design of version ${version} is brought up to today’s broom, and keeps everything of its own`, () => {
    const doc = C.load(make());
    const before = texts(doc);
    assert.ok(C.outdated(doc), 'the page offers today’s broom');
    const { doc: up } = C.update(doc);
    assert.equal(comp(up, 'k-titlebar'), null);
    assert.equal(up.base, C.shippedBase());
    pinned(up);
    // Every comment is there (the answers of the reviews come along).
    const after = texts(up);
    before.forEach((t) => assert.ok(after.includes(t), t));

    const review = screen(up, '02-review');
    assert.deepEqual(review.nodes.find((n) => n.component === 'k-masthead').overrides, { status: { x: -2 } }, 'the override follows the top row a row down');
    assert.equal(review.comments.find((c) => c.id === 'c-status').anchor.node, '02-review-1/top/right/status');
    assert.equal(review.comments.find((c) => c.id === 'c-badge').anchor.node, '02-review-1/top/right/sandbox');
    assert.match(text(up, review), /OWNER NOTE/);
    assert.match(text(up, screen(up, '03-details')), /MY HEADER/);
    assert.match(text(up, screen(up, 'owner screen')), /OWNER SCREEN +DRAFT/);
    assert.ok(up.components.some((c) => c.name === 'Owner header'));
    asBroom(up, ['02-review', '03-details']);
  });
}

test('a design of version 4 with a title bar opens as today’s broom, with its comments on the Masthead', () => {
  const old = JSON.parse(fixture('design-v4.json'));
  assert.equal(old.version, 4);
  const doc = C.load(old);
  assert.equal(doc.version, C.VERSION);
  assert.equal(comp(doc, 'k-titlebar'), null);
  pinned(doc);
  const review = screen(doc, '02-review');
  const c4 = review.comments.find((c) => c.id === 'c4-bar');
  assert.equal(review.nodes.find((n) => n.id === c4.anchor.node).component, 'k-masthead');
  assert.match(text(doc, review), /MY NOTE 4/);
  assert.ok(comp(doc, 'k-masthead').comments.some((c) => c.thread[0].text === 'Компонент шапки'));
  asBroom(doc, ['02-review']);
});

test('blocks copied in an older designer paste with the Masthead in place of the Title bar', () => {
  const old = v6();
  const review = old.screens.find((s) => s.name === '02-review');
  const bar = review.nodes.find((n) => n.component === 'k-titlebar');
  const p = C.parseClip(JSON.stringify({ marker: 'broom-designer', format: 'broom-design', version: 6, kind: 'blocks', from: 's', blocks: [{ node: bar, rect: { x: 0, y: 0, w: 80, h: 1 } }], components: [] }));
  assert.equal(p.blocks[0].node.component, 'k-masthead');
  assert.deepEqual(p.blocks[0].node.overrides, { status: { x: -2 } });
  const doc = C.shippedDoc();
  const s = C.newScreen('paste', 80, 24);
  doc.screens.push(s);
  C.pasteBlocks(doc, s, p, null, 'master');
  assert.match(text(doc, s), /JUNK CLEANUP/);
});
