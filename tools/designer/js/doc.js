// The design file: a new design of broom's screens, loading and
// saving, migrating the files of older versions (and the autosave of
// the page) without losing what they hold, and bringing a design up to
// the broom of today.
(function (root) {
  'use strict';

  var C = root.BroomCore;
  var clone = C.clone;

  // ---------------------------------------------------------------
  // Screens.

  function newScreen(name, cols, rows) {
    return { id: C.uid('s'), name: name || 'Screen', cols: cols || 80, rows: rows || 24, source: '', nodes: [], comments: [] };
  }

  // gridAnsi writes a grid as ANSI text, a line a row: the form the
  // captures are kept in.
  function gridAnsi(grid) {
    var lines = [];
    for (var y = 0; y < grid.rows; y++) {
      var out = '', cur = '';
      for (var x = 0; x < grid.cols; x++) {
        var c = grid.cells[y * grid.cols + x];
        if (c.ch === '') continue;
        var codes = [];
        if (c.bold) codes.push(1);
        if (c.dim) codes.push(2);
        if (c.underline) codes.push(4);
        if (c.reverse) codes.push(7);
        var hex = function (h, p) { return [p, 2, parseInt(h.slice(1, 3), 16), parseInt(h.slice(3, 5), 16), parseInt(h.slice(5, 7), 16)].join(';'); };
        if (c.fg) codes.push(hex(c.fg, 38));
        if (c.bg) codes.push(hex(c.bg, 48));
        var sgr = codes.join(';');
        if (sgr !== cur) { out += '\x1b[m' + (sgr ? '\x1b[' + sgr + 'm' : ''); cur = sgr; }
        out += c.ch;
      }
      if (cur) out += '\x1b[m';
      lines.push(out.replace(/^\x1b\[m/, ''));
    }
    return lines.join('\n');
  }

  // importCapture makes a screen of a captured screen: the blocks the
  // import finds, over the capture itself, a hidden, locked layer to
  // compare with. The ids are the screen's name and a number, the same
  // every time.
  function importCapture(doc, cap) {
    var grid = C.parseAnsi(cap.ansi || cap.text || '', cap.cols, cap.rows);
    var screen = newScreen(cap.name, grid.cols, grid.rows);
    var used = {};
    doc.screens.forEach(function (s) { (s.nodes || []).forEach(function (n) { used[n.id] = true; }); });
    var base = String(cap.name || 'screen').replace(/[^A-Za-z0-9]+/g, '-'), k = 0;
    var ids = function () { var id; do { id = base + '-' + (++k); } while (used[id]); used[id] = true; return id; };
    var got = C.importGrid(grid, { ids: ids, lib: doc.components });
    var asset = 'a-' + base;
    while (doc.assets[asset] && doc.assets[asset].ansi !== (cap.ansi || '')) asset += '-';
    doc.assets[asset] = { cols: grid.cols, rows: grid.rows, source: cap.source || cap.name, ansi: gridAnsi(grid) };
    var layer = C.node('capture', { id: base + '-capture', name: 'Capture: ' + (cap.source || cap.name), x: 0, y: 0, w: grid.cols, h: grid.rows, sizeW: 'fixed', sizeH: 'fixed', hidden: true, locked: true, asset: asset, dim: true });
    screen.nodes = [layer].concat(got.nodes);
    screen.source = cap.source || cap.name;
    // The constraints broom's layout gives each part (constraints.js).
    if (C.broomDefaults) C.broomDefaults(screen, doc.components);
    return screen;
  }

  // ---------------------------------------------------------------
  // The comments of the reviews that a change to broom has answered:
  // they ship resolved, each with its answer (see docs/DESIGNER.md).

  var REVIEWER = 'Designer check';
  var ANSWERED_AT = '2026-12-14T12:00:00.000Z';
  var POINTER_GONE = 'Done since #27: in color the band alone shows the cursor, there is no arrow in the first cell. ' +
    'The arrow was in an old design the page kept (Update to current broom brings today’s screens). ' +
    'Only without colors (NO_COLOR) does the row of the cursor keep the arrow, as no band shows there.';
  // [component, when, the comment, the answer]
  var ANSWERED = [
    ['k-masthead', '2026-12-14T02:04:00.000Z', 'Remove the gradient stripe.',
      'Done: the brand rule under the title bar is gone; a line of air stands in its place, so the screens keep their rows.'],
    ['k-tree', '2026-12-14T02:04:00.000Z', 'Remove the arrow as the first character.', POINTER_GONE],
    ['k-cursor', '2026-12-14T02:03:00.000Z', 'No arrow as the first character here. We agreed last time to remove it.', POINTER_GONE],
    ['k-menu', '2026-12-14T02:06:00.000Z', 'When an item is selected its text must not move one cell to the right (move the items that are not selected one cell to the right). Remove the arrow at the start.',
      'Done since #27: the chosen module stands in the same column as the others (its number at the third cell, as theirs), and there is no arrow. ' +
      'The shift and the arrow were in an old design the page kept.'],
    ['k-settings', '2026-12-14T02:06:00.000Z', 'Remove the arrow as the first character.', POINTER_GONE],
    ['k-lane', '2026-12-14T02:07:00.000Z', 'Not underscores: grey blocks for the part not loaded yet.',
      'Done: the part still to come is a track of grey blocks. Without colors it is shaded (░), so the bar and the track still differ.'],
    ['k-buttons', '2026-12-14T02:08:00.000Z', 'Draw both buttons alike. No fill on CLEAN NOW. CLEAN NOW is primary (only its frame in the gradient), GO BACK secondary (as now). The same thickness of frame.',
      'Done: both buttons have the same thin frame. The one that acts has no fill: its frame is in the gradient, which breathes, and its label is bold; GO BACK is as it was. ' +
      'Every confirmation draws them so: junk cleanup, uninstall, duplicates, startup, undo, the settings and the wide screens.'],
    ['k-headline', '2026-12-14T02:09:00.000Z', 'Leave space between the digits and CLEAN 21 ITEMS...',
      'Done: a line of air between the headline and the big digits, on the confirmation and on the summary.'],
  ];

  var SCREEN_ANSWERED_AT = '2026-12-14T14:00:00.000Z';
  var KEYS_DOWN = 'Done: the keys are at the foot of every screen, in the line of key hints; the masthead keeps the facts alone (home, volume, last run, the configuration or what is open).';
  var ONE_LINE = 'Done: one line of air between the title bar and what follows, on every screen with a title bar.';
  var DOTS = 'Done: the parts of the title bar are set apart by a dot (BROOM · JUNK CLEANUP, SANDBOX · SCANNING), and so are those of the location in the masthead (~ · SANDBOX). Where a long title would lose room to the dots, the blanks of before stay.';
  // [screen, component of the instance, author, when, the comment, the answer]
  var SCREEN_ANSWERED = [
    ['01-home', 'k-masthead', 'Aleksei', '2026-12-14T10:35:00.000Z', 'Move the hot keys down; this goes for every screen.', KEYS_DOWN],
    ['18-scanning', 'k-masthead', 'Aleksei', '2026-12-14T10:36:00.000Z', 'An extra blank line between the title bar and the form.', ONE_LINE],
    ['18-scanning', 'k-masthead', 'Aleksei', '2026-12-14T10:37:00.000Z', 'In the title bar, let us use a dot as the delimiter instead of two blanks; this goes for every screen.', DOTS],
    ['05-help', 'k-masthead', 'Aleksei', '2026-12-14T10:46:00.000Z', 'Here again an extra blank line between the title bar and KEYS.', ONE_LINE],
  ];

  // ---------------------------------------------------------------
  // New designs.

  var baseStamp = null;
  // shippedBase is a stamp of what the designer ships now: its
  // components and its captures.
  function shippedBase() {
    if (baseStamp) return baseStamp;
    var text = JSON.stringify(C.library()) + JSON.stringify(SCREEN_ANSWERED) + JSON.stringify(ANSWERED) +
      (root.BROOM_CAPTURES || []).map(function (c) { return c.name + '\n' + c.ansi; }).join('\n');
    var h1 = 0x811c9dc5, h2 = 0x01000193 ^ 0x5bd1e995;
    for (var i = 0; i < text.length; i++) {
      var ch = text.charCodeAt(i);
      h1 = Math.imul(h1 ^ ch, 0x01000193) >>> 0;
      h2 = Math.imul(h2 ^ ch, 0x01000193) >>> 0;
    }
    var hex = function (n) { return ('0000000' + n.toString(16)).slice(-8); };
    baseStamp = hex(h1) + hex(h2);
    return baseStamp;
  }

  function newDoc() {
    var now = new Date().toISOString();
    var lib = C.library();
    ANSWERED.forEach(function (a, i) {
      var c = C.findComponent(lib, a[0]);
      if (!c) return;
      c.comments.push({ id: 'c-' + a[0] + '-' + i, anchor: { node: c.root.id }, resolved: true, thread: [
        { id: 'm-' + a[0] + '-' + i + '-1', author: REVIEWER, text: a[2], at: a[1] },
        { id: 'm-' + a[0] + '-' + i + '-2', author: 'broom', text: a[3], at: ANSWERED_AT },
      ] });
    });
    return { format: C.FORMAT, version: C.VERSION, title: 'broom screens', theme: 'dark', created: now, modified: now, base: shippedBase(), components: lib, screens: [], assets: {} };
  }

  // shippedDoc is a design of broom's own screens, as File → New makes it.
  function shippedDoc() {
    var d = newDoc();
    (root.BROOM_CAPTURES || []).forEach(function (cap) { d.screens.push(importCapture(d, cap)); });
    SCREEN_ANSWERED.forEach(function (a, i) {
      var s = d.screens.filter(function (x) { return x.name === a[0]; })[0];
      var on = s && s.nodes.filter(function (n) { return n.type === 'instance' && n.component === a[1]; })[0];
      if (!on) return;
      s.comments.push({ id: 'c-' + a[0].replace(/[^A-Za-z0-9]+/g, '-') + '-' + i, anchor: { node: on.id }, resolved: true, thread: [
        { id: 'm-s' + i + '-1', author: a[2], text: a[4], at: a[3] },
        { id: 'm-s' + i + '-2', author: 'broom', text: a[5], at: SCREEN_ANSWERED_AT },
      ] });
    });
    return d;
  }

  // ---------------------------------------------------------------
  // Checking a file.

  function validate(doc) {
    var errs = [];
    var err = function (path, msg) { errs.push(path + ': ' + msg); };
    if (!doc || typeof doc !== 'object') return ['the file is not a JSON object'];
    if (doc.format !== C.FORMAT) err('format', 'is not "' + C.FORMAT + '"');
    if (typeof doc.version !== 'number') err('version', 'is not a number');
    else if (doc.version > C.VERSION) err('version', doc.version + ' is newer than this designer (' + C.VERSION + ')');
    if (!Array.isArray(doc.screens)) err('screens', 'is not a list');
    if (errs.length || doc.version < 5) return errs;
    var comps = {};
    (doc.components || []).forEach(function (c, i) {
      var p = 'components[' + i + ']';
      if (!c || !c.id) { err(p + '.id', 'is missing'); return; }
      if (comps[c.id]) err(p + '.id', 'is used twice: ' + c.id);
      comps[c.id] = true;
      if (!c.root || !c.root.type) err(p + '.root', 'is not a block');
      else checkTree(c.root, p + '.root', err, {}, comps);
    });
    doc.screens.forEach(function (s, i) {
      var p = 'screens[' + i + ']';
      if (!s.id) err(p + '.id', 'is missing');
      if (!(s.cols >= 10 && s.cols <= 400)) err(p + '.cols', 'is not between 10 and 400');
      if (!(s.rows >= 5 && s.rows <= 200)) err(p + '.rows', 'is not between 5 and 200');
      if (!Array.isArray(s.nodes)) { err(p + '.nodes', 'is not a list'); return; }
      var ids = {};
      s.nodes.forEach(function (n, j) { checkTree(n, p + '.nodes[' + j + ']', err, ids, comps); });
      (s.comments || []).forEach(function (c, k) {
        var q = p + '.comments[' + k + ']';
        if (!c.anchor || (c.anchor.node === undefined && c.anchor.x === undefined)) err(q + '.anchor', 'is neither a block nor a cell');
        if (!Array.isArray(c.thread) || !c.thread.length) err(q + '.thread', 'has no messages');
      });
    });
    return errs;
  }

  function checkTree(n, path, err, ids, comps) {
    if (!n || !C.TYPE_DEFAULTS[n.type]) { err(path + '.type', 'is not a known type: ' + (n && n.type)); return; }
    if (!n.id) err(path + '.id', 'is missing');
    else if (ids[n.id]) err(path + '.id', 'is used twice: ' + n.id);
    ids[n.id] = true;
    ['x', 'y', 'w', 'h'].forEach(function (k) { if (n[k] !== undefined && (typeof n[k] !== 'number' || Math.floor(n[k]) !== n[k])) err(path + '.' + k, 'is not a whole number of cells'); });
    if (n.type === 'instance' && !comps[n.component] && !C.findComponent(C.defaultLib(), n.component)) err(path + '.component', 'names no component: ' + n.component);
    if (n.type === 'container') (n.children || []).forEach(function (c, i) { checkTree(c, path + '.children[' + i + ']', err, ids, comps); });
  }

  function normalize(doc) {
    doc.assets = doc.assets || {};
    doc.theme = doc.theme === 'light' ? 'light' : 'dark';
    doc.components = doc.components || C.library();
    doc.components.forEach(function (c) {
      c.name = c.name || c.id;
      c.code = c.code || '';
      c.comments = c.comments || [];
      C.fillNode(c.root);
      c.comments.forEach(function (m) { m.resolved = !!m.resolved; });
    });
    doc.screens.forEach(function (s) {
      s.comments = s.comments || [];
      s.nodes.forEach(C.fillNode);
      s.comments.forEach(function (c) { c.resolved = !!c.resolved; });
    });
    return doc;
  }

  // ---------------------------------------------------------------
  // Version 4 and older: through the designer of then (legacy.js),
  // then into blocks.

  // sameComment tells a comment that is a shipped one: the same id, or
  // the same minute.
  function sameComment(a, b) {
    if (a.id === b.id) return true;
    var x = a.thread[0], y = b.thread[0];
    return !!x && !!y && !!x.at && x.at.slice(0, 16) === (y.at || '').slice(0, 16);
  }

  var squeeze = function (t) { return String(t || '').replace(/\s+/g, ' ').trim(); };

  // mergeComments puts the comments of a design together with those
  // that ship: a design's comment that is a shipped one takes its
  // answers and whether it is resolved.
  function mergeComments(mine, shipped, report) {
    var out = [];
    var left = shipped.slice();
    mine.forEach(function (c) {
      var k = -1;
      left.forEach(function (sc, i) { if (k < 0 && sameComment(c, sc)) k = i; });
      if (k < 0) { out.push(c); return; }
      var sc = left.splice(k, 1)[0];
      if (sc.resolved && !c.resolved && report) report.resolved++;
      var have = c.thread.map(function (m) { return m.author + '\n' + squeeze(m.text); });
      sc.thread.slice(1).forEach(function (m) { if (have.indexOf(m.author + '\n' + squeeze(m.text)) < 0) c.thread.push(clone(m)); });
      c.resolved = c.resolved || sc.resolved;
      out.push(c);
    });
    return out.concat(left);
  }

  function overlap(a, b) {
    var w = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x), h = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
    return w > 0 && h > 0 ? w * h : 0;
  }

  // rectsOf are the places of a screen's top blocks, laid out.
  function rectsOf(screen, lib) {
    var tops = C.layoutScreen(screen, lib);
    return tops.map(function (r) { return { id: r.def === undefined ? r.path : r.path, comp: r.comp || null, rect: r.rect, type: r.type }; });
  }

  // standIn finds the block of a screen that stands for something that
  // was at rect (of a component, comp): the same component over most of
  // it, else what covers most of it.
  function standIn(rects, rect, comp) {
    var best = null, most = 0;
    rects.forEach(function (r) { if (r.type === 'capture') return; var o = overlap(r.rect, rect); if (comp && r.comp === comp && o > most) { best = r; most = o; } });
    if (best) return best.id;
    rects.forEach(function (r) { if (r.type === 'capture') return; var o = overlap(r.rect, rect); if (o > most) { best = r; most = o; } });
    return best && most * 2 >= rect.w * rect.h ? best.id : null;
  }

  // legacyNode keeps an element of an older design as it was, drawn as
  // that designer drew it.
  function legacyNode(e) {
    var el = clone(e);
    return C.node('legacy', { id: e.id, name: e.name || e.type, x: e.x, y: e.y, w: e.w, h: e.h, sizeW: 'fixed', sizeH: 'fixed', hidden: !!e.hidden, locked: !!e.locked, el: el });
  }

  function legacyAsset(L, v4, id) {
    var a = v4.assets && v4.assets[id];
    if (!a) return null;
    var el = { id: 'x', type: 'capture', x: 0, y: 0, w: a.cols, h: a.rows, hidden: false, props: { asset: id, dim: false } };
    var g = L.render({ cols: a.cols, rows: a.rows, elements: [el] }, { assets: v4.assets, dimCaptures: false });
    return { cols: a.cols, rows: a.rows, source: a.source || '', ansi: gridAnsi(g) };
  }

  // fromV4 turns a design of version 4 (or older, which legacy.js
  // brings to 4 first) into one of blocks. Broom's own screens become
  // today's, as Update to current broom made them; what is the
  // design's own (its elements, its screens, its components) stays as
  // it was, drawn as before; every comment stays, on what stands for
  // what it was on, or at its cell.
  function fromV4(v4in, report) {
    var L = root.BroomLegacy;
    report = report || { screens: 0, kept: 0, comments: 0, resolved: 0, from: v4in.version };
    var v4 = L.load(clone(v4in));
    // What the import of then made of the capture of then (the layer a
    // screen keeps to compare with, as the file holds it, before an
    // older version's migration took today's) is broom's, not the
    // design's: today's screen takes its place. The rest is the design's.
    var then = Object.assign({}, v4, { assets: Object.assign({}, v4.assets, clone(v4in.assets || {})) });
    var fromThen = {};
    v4.screens.forEach(function (s) {
      s.elements.forEach(function (e) {
        if (e.type === 'capture') return;
        try { if (L.fromCapture(then, s, e)) fromThen[s.id + '\n' + e.id] = true; } catch (err) { /* drawn by nothing known: the design's */ }
      });
    });
    var out = shippedDoc();
    out.title = v4.title || out.title;
    out.theme = v4.theme === 'light' ? 'light' : 'dark';
    out.created = v4.created || out.created;
    out.modified = v4.modified || out.modified;
    var lib = out.components;

    // The design's own components: parts kept as they were drawn.
    // The parents of version 4 that are parts of another component now.
    var V4_NOW = { 'k-row': 'k-tree', 'k-group': 'k-tree', 'k-bar': 'k-lane', 'k-titlebar': 'k-masthead' };
    (v4.components || []).forEach(function (c) {
      var shipped = C.findComponent(lib, V4_NOW[c.id] || (/^k-badge-/.test(c.id) ? 'k-tree' : c.id));
      if (shipped) {
        var moved = (c.comments || []).map(function (m) { report.comments++; var k = clone(m); k.anchor = { node: shipped.root.id }; return k; });
        shipped.comments = mergeComments(moved, shipped.comments || [], report);
        return;
      }
      if (L.findComponent(L.defaultLib(), c.id)) return;
      var parts = c.parts.map(function (p) { return legacyNode(p); });
      var rootN = C.node('container', { id: 'root', name: c.name, layout: 'absolute', sizeW: 'fixed', w: c.w, sizeH: 'fixed', h: c.h, children: parts });
      lib.push({ id: c.id, name: c.name, code: c.code || '', builtin: false, root: rootN, comments: (c.comments || []).map(function (m) {
        report.comments++;
        var k = clone(m);
        k.anchor = m.anchor && m.anchor.element ? { node: 'root/' + m.anchor.element } : { x: (m.anchor || {}).x | 0, y: (m.anchor || {}).y | 0 };
        return k;
      }) });
    });

    var screens = [];
    var used = [];
    v4.screens.forEach(function (s) {
      var prefix = String(s.name || 'screen').replace(/[^A-Za-z0-9]+/g, '-') + '-';
      var importId = function (e) { return e.id.indexOf(prefix) === 0 && /^\d+$/.test(e.id.slice(prefix.length)); };
      var now = s.source ? out.screens.filter(function (f) { return f.source === s.source && used.indexOf(f) < 0; })[0] : null;
      // Instances of the design's own parents and of broom's become the
      // elements they draw, so that they draw as they did.
      var own = [];
      s.elements.slice().forEach(function (e) {
        if (e.type === 'capture') return;
        if (now && (importId(e) || fromThen[s.id + '\n' + e.id] || standsForToday(e, now))) return;
        if (e.type === 'instance') {
          var made = L.detach(v4, { elements: [e], comments: [] }, e.id);
          made.forEach(function (m, i) { if (i === 0) m.id = e.id; own.push(m); });
          return;
        }
        own.push(e);
      });
      var screen;
      if (now) {
        used.push(now);
        report.screens++;
        screen = now;
        screen.id = s.id;
        screen.name = s.name;
      } else {
        screen = newScreen(s.name, s.cols, s.rows);
        screen.id = s.id;
        screen.source = s.source || '';
        s.elements.forEach(function (e) {
          if (e.type !== 'capture') return;
          var a = legacyAsset(L, v4, e.props.asset);
          if (!a) return;
          out.assets[e.props.asset] = a;
          screen.nodes.push(C.node('capture', { id: e.id, name: e.name, x: e.x, y: e.y, w: e.w, h: e.h, sizeW: 'fixed', sizeH: 'fixed', hidden: !!e.hidden, locked: !!e.locked, asset: e.props.asset, dim: e.props.dim !== false }));
        });
      }
      var taken = {};
      screen.nodes.forEach(function (n) { taken[n.id] = true; });
      own.forEach(function (e) {
        var n = legacyNode(e);
        if (taken[n.id]) n.id = C.uid('n');
        taken[n.id] = true;
        screen.nodes.push(n);
        report.kept++;
      });
      // Comments: on the element they were on, if it is kept; else on
      // what stands for it today; else at its cell.
      var rects = rectsOf(screen, lib);
      var mine = (s.comments || []).map(function (c) {
        report.comments++;
        var k = clone(c);
        if (c.anchor && c.anchor.element !== undefined) {
          var was = s.elements.filter(function (e) { return e.id === c.anchor.element; })[0];
          if (was && taken[was.id] && !importId(was)) k.anchor = { node: was.id };
          else if (was) {
            var kind = was.type === 'instance' ? (was.props || {}).component : LEGACY_KIND(was);
            var id = standIn(rects, was, kind) || nearest(rects, was, kind);
            k.anchor = id ? { node: id } : { x: C.clamp(was.x, 0, screen.cols - 1), y: C.clamp(was.y, 0, screen.rows - 1) };
          } else k.anchor = { x: 0, y: 0 };
        } else if (c.anchor) k.anchor = { x: C.clamp(c.anchor.x | 0, 0, screen.cols - 1), y: C.clamp(c.anchor.y | 0, 0, screen.rows - 1) };
        return k;
      });
      screen.comments = mergeComments(mine, screen.comments || [], report);
      screens.push(screen);
    });
    // broom's screens the design did not have come after its own.
    out.screens.forEach(function (f) { if (used.indexOf(f) < 0 && v4.screens.some(function (s) { return !!s.source; })) screens.push(f); });
    if (!v4.screens.some(function (s) { return !!s.source; })) out.assets = pruneAssets(out.assets, screens);
    out.screens = screens;
    out.assets = pruneAssets(out.assets, screens);
    out.migrated = report;
    return out;
  }

  // LEGACY_KIND is the component of today that draws what an element
  // of an older design drew.
  function LEGACY_KIND(e) {
    var P = e.props || {};
    return { header: 'k-masthead', progress: 'k-lane', tree: 'k-tree', row: 'k-tree', badge: 'k-tree', buttons: 'k-buttons', bignum: 'k-bignum', keyhints: 'k-keyhints',
      list: P.cursorStyle === 'pill' ? 'k-menu' : 'k-cursor', separator: 'k-rule' }[e.type] || null;
  }

  // nearest is the block of a component nearest to where something was.
  function nearest(rects, at, comp) {
    if (!comp) return null;
    var best = null, d0 = Infinity;
    rects.forEach(function (r) { if (r.comp !== comp) return; var d = Math.abs(r.rect.y - at.y) + Math.abs(r.rect.x - at.x) / 4; if (d < d0) { d0 = d; best = r; } });
    return best ? best.id : null;
  }

  // standsForToday tells an element of an older design that today's
  // screen of broom has in its place: a part of broom (a masthead, a
  // tree, a lane) where today's screen draws a block over most of it,
  // or a text whose words today's screen shows. What the import of then
  // made, and broom has changed since, is not the design's own.
  var PARTS = { header: 1, tree: 1, list: 1, progress: 1, buttons: 1, bignum: 1, keyhints: 1, separator: 1, row: 1, badge: 1 };
  function standsForToday(e, now) {
    if (e.type === 'instance') return true;
    var cap = (root.BROOM_CAPTURES || []).filter(function (c) { return (c.source || c.name) === now.source; })[0];
    if (PARTS[e.type]) {
      var rects = rectsOf(now, C.defaultLib());
      return rects.some(function (r) { return r.type !== 'capture' && overlap(r.rect, e) * 2 >= e.w * e.h; });
    }
    if (e.type === 'text' && cap) {
      var shown = C.gridText(C.parseAnsi(cap.ansi, cap.cols, cap.rows)).replace(/\s+/g, ' ');
      var words = String((e.props || {}).text || '').replace(/\{[a-zA-Z+-]+:|\}/g, '').replace(/\s+/g, ' ').trim();
      return !!words && shown.indexOf(words) >= 0;
    }
    return false;
  }

  function pruneAssets(assets, screens) {
    var keep = {};
    screens.forEach(function (s) { s.nodes.forEach(function (n) { C.walk(n, function (m) { if (m.type === 'capture' && assets[m.asset]) keep[m.asset] = assets[m.asset]; }); }); });
    return keep;
  }

  // migrate brings a file of any older version to this one.
  function migrate(doc) {
    if (doc.version < 5) return fromV4(doc);
    // 6: constraints in both axes. A block keeps its anchor (left, right,
    // center); it gets top. The blocks the import made of broom's
    // screens take the constraints broom's layout gives them (a title
    // bar stretches, the keys stay at the bottom), as an import of today
    // gives them; nothing else changes.
    if (doc.version < 6) {
      (doc.components || []).forEach(function (c) { if (c.root) C.fillNode(c.root); });
      doc.screens.forEach(function (s) {
        (s.nodes || []).forEach(C.fillNode);
        if (!shippedSource(s)) return;
        var mine = s.nodes.filter(function (n) { return !importedId(s, n); });
        var saved = mine.map(function (n) { return clone(n); });
        C.broomDefaults(s, doc.components || C.library());
        mine.forEach(function (n, i) { Object.keys(saved[i]).forEach(function (k) { n[k] = saved[i][k]; }); delete n.why; });
      });
    }
    // 7: the Title bar is gone; the Masthead is the top of every screen,
    // its top row what the Title bar drew. Every instance of the Title
    // bar becomes one of the Masthead, its facts hidden, with what the
    // design put in it; the comments on the Title bar go to the
    // Masthead, on the same block.
    if (doc.version < 7) titleBarToMasthead(doc);
    doc.version = C.VERSION;
    return doc;
  }

  // ---------------------------------------------------------------
  // Version 6 and older: the Title bar becomes the Masthead's top row,
  // and the Masthead of then (the facts alone) its facts.

  var TITLEBAR = 'k-titlebar', MASTHEAD = 'k-masthead';
  // The words of the Title bar of then (read from 02-review), for an
  // instance that took them from it.
  var BAR_WORDS = { sep1: ' · ', title: 'JUNK CLEANUP', sep2: ' · ', status: 'SCANNED IN 0.0S' };

  // The blocks of the Title bar and of the Masthead of then, by the key
  // an instance gives them (in content, overrides, extra, items), as
  // today's Masthead knows them.
  function barKey(k) {
    var m = /^([^\/\[]+)(.*)$/.exec(k);
    if (!m) return k;
    return ({ bar: 'mast', badge: 'sandbox' }[m[1]] || m[1]) + m[2];
  }

  function factsKey(k) {
    return /^mast\[/.test(k) ? 'facts' + k.slice(4) : k;
  }

  function rekey(map, fn) {
    var out = {};
    Object.keys(map || {}).forEach(function (k) { out[fn(k)] = map[k]; });
    return out;
  }

  // barPath is a path into a Title bar (what follows the instance or
  // the root) as a path into the Masthead.
  function barPath(rest) {
    var segs = rest ? rest.split('/') : [];
    if (segs.length && (segs[0] === 'left' || segs[0] === 'right')) segs.unshift('top');
    return segs.map(function (seg) { return seg === 'badge' ? 'sandbox' : seg; }).join('/');
  }

  // repath rewrites a path that runs through a block made over: an
  // instance of the Title bar (its id, then its blocks) or of the
  // Masthead of then (its id with the row, then the blocks of the row),
  // or the root of either.
  function repath(node, kinds) {
    var segs = node.split('/');
    for (var i = 0; i < segs.length; i++) {
      var m = /^(.*?)(\[\d+\])?$/.exec(segs[i]);
      var kind = kinds[m[1]];
      if (!kind) continue;
      var head = segs.slice(0, i).concat([m[1]]).join('/');
      var rest = segs.slice(i + 1).join('/');
      if (kind === TITLEBAR) rest = barPath(rest);
      else if (m[2]) rest = 'facts' + m[2] + (rest ? '/' + rest : '');
      return head + (rest ? '/' + rest : '');
    }
    return node;
  }

  // barInstance makes an instance of the Title bar one of the Masthead:
  // its top row with the words it showed, its facts hidden.
  function barInstance(n, words) {
    var content = rekey(n.content, barKey);
    Object.keys(BAR_WORDS).forEach(function (k) {
      if (!content[k] || content[k].text === undefined) content[k] = Object.assign({ text: words[k] }, content[k] || {});
    });
    // The badge of then is a chip now: padded, in the band.
    var chip = content.sandbox;
    if (chip) {
      delete chip.style;
      if (chip.text) chip.text = ' ' + chip.text.trim() + ' ';
    }
    content.facts = Object.assign({ hidden: true }, content.facts || {});
    n.component = MASTHEAD;
    n.content = content;
    n.overrides = rekey(n.overrides, barKey);
    n.extra = rekey(n.extra, barKey);
    n.items = rekey(n.items, barKey);
    if (n.name === 'Title bar') n.name = 'Masthead';
  }

  // factsInstance makes an instance of the Masthead of then one of
  // today's: its facts, without a top row.
  function factsInstance(n) {
    var items = {};
    Object.keys(n.items || {}).forEach(function (k) { items[k === 'mast' ? 'facts' : factsKey(k)] = n.items[k]; });
    n.items = items;
    n.content = rekey(n.content, factsKey);
    n.content.top = Object.assign({ hidden: true }, n.content.top || {});
    n.overrides = rekey(n.overrides, factsKey);
    n.extra = rekey(n.extra, function (k) { return k === 'mast' ? 'facts' : factsKey(k); });
  }

  // titleBarToMasthead makes over a design of an older designer (or
  // blocks on its clipboard: no screens, no components): every
  // instance of the Title bar, on a screen, in a container, in a
  // component of the design's own, becomes one of the Masthead, and so
  // does every instance of the Masthead of then; the Masthead is
  // today's. The comments follow, to the same blocks.
  function titleBarToMasthead(doc) {
    var comps = doc.components || [];
    var bar = C.findComponent(comps, TITLEBAR);
    var words = Object.assign({}, BAR_WORDS);
    if (bar && bar.root) C.walk(bar.root, function (n) { if (n.type === 'text' && words[n.id] !== undefined) words[n.id] = n.text; return true; });
    var kinds = {};
    var over = function (n) {
      C.walk(n, function (m) {
        if (m.type !== 'instance') return true;
        if (m.component === TITLEBAR) { barInstance(m, words); kinds[m.id] = TITLEBAR; }
        else if (m.component === MASTHEAD) { factsInstance(m); kinds[m.id] = MASTHEAD; }
        return true;
      });
    };
    comps.forEach(function (c) { if (c.root && c.id !== TITLEBAR && c.id !== MASTHEAD) over(c.root); });
    (doc.screens || []).forEach(function (s) { (s.nodes || []).forEach(over); });
    (doc.blocks || []).forEach(function (b) { if (b.node) over(b.node); });
    var move = function (m) { if (m.anchor && typeof m.anchor.node === 'string') m.anchor.node = repath(m.anchor.node, kinds); };
    comps.forEach(function (c) { if (c.id !== TITLEBAR && c.id !== MASTHEAD) (c.comments || []).forEach(move); });
    (doc.screens || []).forEach(function (s) { (s.comments || []).forEach(move); });
    if (!doc.components) return doc;
    // Today's Masthead, with the comments of both of then on its blocks.
    var mast = C.findComponent(C.library(), MASTHEAD);
    var old = C.findComponent(comps, MASTHEAD);
    var moved = [];
    [[bar, TITLEBAR], [old, MASTHEAD]].forEach(function (p) {
      if (!p[0]) return;
      var roots = {};
      roots[p[0].root ? p[0].root.id : ''] = p[1];
      (p[0].comments || []).forEach(function (m) {
        var k = clone(m);
        if (k.anchor && typeof k.anchor.node === 'string') {
          var at = repath(k.anchor.node, roots);
          k.anchor = { node: mast.root.id + at.slice(at.indexOf('/') < 0 ? at.length : at.indexOf('/')) };
        }
        moved.push(k);
      });
    });
    mast.comments = mergeComments(moved, mast.comments || [], null);
    var out = [];
    comps.forEach(function (c) {
      if (c.id === TITLEBAR) return;
      out.push(c.id === MASTHEAD ? mast : c);
    });
    if (!old) out.unshift(mast);
    doc.components = out;
    return doc;
  }

  function load(json) {
    var doc;
    try { doc = typeof json === 'string' ? JSON.parse(json) : clone(json); } catch (e) { throw new Error('not JSON: ' + e.message); }
    var errs = validate(doc);
    if (errs.length) throw new Error(errs.slice(0, 5).join('; '));
    return normalize(migrate(doc));
  }

  // save writes a design as JSON; the captures, long and never edited,
  // a line each at the end.
  function save(doc) {
    var head = { format: C.FORMAT, version: C.VERSION, title: doc.title, theme: doc.theme, created: doc.created, modified: doc.modified, base: doc.base, components: doc.components, screens: doc.screens };
    var assets = Object.keys(doc.assets || {}).map(function (k) { return '  ' + JSON.stringify(k) + ': ' + JSON.stringify(doc.assets[k]); });
    var text = JSON.stringify(head, null, 1);
    return text.slice(0, -2) + ',\n "assets": {' + (assets.length ? '\n' + assets.join(',\n') + '\n ' : '') + '}\n}\n';
  }

  // ---------------------------------------------------------------
  // Updating a design to the broom of today.

  function shippedSource(s) {
    return !!s.source && (root.BROOM_CAPTURES || []).some(function (c) { return (c.source || c.name) === s.source; });
  }

  function outdated(doc) {
    if (doc.base === shippedBase()) return false;
    return doc.screens.some(shippedSource) || doc.components.some(function (c) { return c.builtin; });
  }

  function importedId(s, n) {
    var prefix = String(s.name || 'screen').replace(/[^A-Za-z0-9]+/g, '-') + '-';
    return n.id.indexOf(prefix) === 0 && /^(\d+|capture)$/.test(n.id.slice(prefix.length));
  }

  // update takes today's screens and components of broom in place of
  // the ones the design was made of, and keeps what is the design's
  // own: its screens, its own blocks on broom's screens, what it
  // changed on an instance there (its overrides), its components and
  // its comments.
  function update(doc) {
    var fresh = shippedDoc();
    var out = clone(doc);
    var report = { screens: 0, kept: 0, added: 0, comments: 0, resolved: 0 };
    out.base = fresh.base;
    out.version = C.VERSION;
    var lib = fresh.components.map(function (c) {
      var mine = C.findComponent(doc.components, c.id);
      if (!mine) return c;
      c.comments = mergeComments((mine.comments || []).map(function (m) { report.comments++; return clone(m); }), c.comments || [], report);
      return c;
    });
    doc.components.forEach(function (c) { if (!C.findComponent(lib, c.id)) lib.push(clone(c)); });
    out.components = lib;
    var assets = {};
    var used = [];
    var screens = [];
    var hasShipped = doc.screens.some(shippedSource);
    doc.screens.forEach(function (s) {
      var now = hasShipped && shippedSource(s) ? fresh.screens.filter(function (f) { return f.source === s.source && used.indexOf(f) < 0; })[0] : null;
      if (!now) { screens.push(clone(s)); return; }
      used.push(now);
      report.screens++;
      // What the owner changed on an instance goes to the instance of
      // the same component that stands in its place today, or nearest
      // to it (the top of a screen moved a row down); so do the
      // comments on its blocks.
      var rects = rectsOf(now, lib);
      var instances = {};
      s.nodes.forEach(function (n) {
        if (importedId(s, n)) {
          if (n.type !== 'instance') return;
          var oldRect = rectsOf({ cols: s.cols, rows: s.rows, nodes: [n] }, doc.components)[0];
          var id = oldRect && (standIn(rects, oldRect.rect, n.component) || nearest(rects, oldRect.rect, n.component));
          var to = id && now.nodes.filter(function (m) { return m.id === id && m.type === 'instance' && m.component === n.component; })[0];
          if (!to) return;
          instances[n.id] = to.id;
          if (Object.keys(n.overrides || {}).length || Object.keys(n.extra || {}).length) { to.overrides = clone(n.overrides || {}); to.extra = clone(n.extra || {}); }
          return;
        }
        var c = clone(n);
        if (now.nodes.some(function (m) { return m.id === c.id; })) c.id = C.uid('n');
        now.nodes.push(c);
        report.kept++;
      });
      var ids = {};
      C.flatten(C.layoutScreen(now, lib)).forEach(function (r) { ids[r.path] = r; });
      var oldRects = {};
      C.flatten(C.layoutScreen(s, doc.components)).forEach(function (r) { oldRects[r.path] = r.rect; });
      var moved = (s.comments || []).map(function (c) {
        report.comments++;
        var k = clone(c);
        if (c.anchor && c.anchor.node !== undefined && !ids[c.anchor.node]) {
          var segs = String(c.anchor.node).split('/');
          var inst = instances[segs[0]];
          if (inst) {
            var same = [inst].concat(segs.slice(1)).join('/');
            k.anchor = { node: ids[same] ? same : inst };
            return k;
          }
          var was = oldRects[c.anchor.node];
          var id = was ? standIn(rects, was, null) : null;
          k.anchor = id ? { node: id } : { x: was ? was.x : 0, y: was ? was.y : 0 };
        }
        return k;
      });
      now.comments = mergeComments(moved, now.comments || [], report);
      now.id = s.id;
      now.name = s.name;
      screens.push(now);
    });
    if (hasShipped) fresh.screens.forEach(function (f) { if (used.indexOf(f) < 0) { screens.push(f); report.added++; } });
    out.screens = screens;
    Object.keys(fresh.assets).forEach(function (k) { assets[k] = fresh.assets[k]; });
    Object.keys(doc.assets || {}).forEach(function (k) { if (!assets[k]) assets[k] = doc.assets[k]; });
    out.assets = pruneAssets(assets, screens);
    out.modified = new Date().toISOString();
    return { doc: normalize(out), report: report };
  }

  Object.assign(C, {
    newScreen: newScreen, importCapture: importCapture, gridAnsi: gridAnsi, newDoc: newDoc, shippedDoc: shippedDoc, shippedBase: shippedBase,
    validate: validate, normalize: normalize, migrate: migrate, fromV4: fromV4, load: load, save: save, outdated: outdated, update: update,
    shippedSource: shippedSource, mergeComments: mergeComments, importedId: importedId, titleBarToMasthead: titleBarToMasthead,
  });
})(typeof window !== 'undefined' ? window : globalThis);
