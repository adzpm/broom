// The page of the screen designer: the canvas, the panels, the mouse
// and the keys, undo, comments, files. The model is core.js and the
// files after it; the canvas draws exactly the grid C.render returns.
(function () {
  'use strict';

  var C = window.BroomCore;
  var I = window.BroomI18n;
  var t = I.t;

  var STORE = 'broom-designer.doc';
  var BACKUP = 'broom-designer.doc.before-v5';
  var AUTHOR = 'broom-designer.author';
  var SCREEN = 'broom-designer.screen';
  var LATER = 'broom-designer.update-later';
  var MODE = 'broom-designer.mode';

  // The font of the terminal: SF Mono (ui-monospace in Safari and
  // Chrome on macOS), else Menlo. The cell is the font's own advance
  // and its line height, as a terminal makes it, measured below.
  var FONTS = 'ui-monospace, "SF Mono", SFMono-Regular, Menlo, Monaco, monospace';
  var FONT = 13;
  var CW = 8, CH = 16, ASCENT = 12;

  var $ = function (sel, el) { return (el || document).querySelector(sel); };
  var $$ = function (sel, el) { return Array.prototype.slice.call((el || document).querySelectorAll(sel)); };

  function h(tag, attrs, kids) {
    var el = document.createElement(tag);
    if (attrs) Object.keys(attrs).forEach(function (k) {
      var v = attrs[k];
      if (v === undefined || v === null || v === false) return;
      if (k === 'text') el.textContent = v;
      else if (k === 'class') el.className = v;
      else if (k.slice(0, 2) === 'on') el.addEventListener(k.slice(2), v);
      else if (k === 'value') el.value = v;
      else if (k === 'checked') el.checked = !!v;
      else el.setAttribute(k, v === true ? '' : v);
    });
    (kids || []).forEach(function (k) { if (k) el.appendChild(typeof k === 'string' ? document.createTextNode(k) : k); });
    return el;
  }

  // measureCell finds the cell of the terminal font as Terminal.app
  // makes it: the advance of a character and the height of a line
  // (ascent and descent, no gap), each rounded up to a whole point. SF
  // Mono at 11 points gives 7 by 14 there. The browser rounds the
  // ascent and descent it reports, so for the fonts a terminal on a Mac
  // uses the line comes from their own tables (units of the ascender
  // and the descender per em).
  var LINE = { sfmono: (1950 + 494) / 2048, menlo: (1901 + 483) / 2048 };
  function measureCell() {
    var ctx = document.createElement('canvas').getContext('2d');
    ctx.font = FONT + 'px ' + FONTS;
    var m = ctx.measureText('M');
    var adv = m.width || FONT * 0.6;
    var asc = m.fontBoundingBoxAscent, desc = m.fontBoundingBoxDescent;
    if (!(asc > 0)) { asc = FONT * 0.95; desc = FONT * 0.25; }
    var per = adv / FONT;
    var line = Math.abs(per - 1254 / 2048) < 0.002 ? LINE.sfmono : Math.abs(per - 1233 / 2048) < 0.002 ? LINE.menlo : (asc + desc) / FONT;
    CW = Math.ceil(adv - 0.001);
    CH = Math.ceil(FONT * line - 0.001);
    // The line's room beyond the font's own goes half above, half below.
    ASCENT = asc + (CH - asc - desc) / 2;
  }

  // ---------------------------------------------------------------
  // State.

  var state = {
    doc: null, screenId: null, comp: null,
    sel: [], scope: '', mode: 'master', tool: 'select', zoom: 1,
    fileHandle: null, fileName: null, savedFile: true,
    panel: 'props', activeComment: null, draft: null, commentFilter: 'open', allScreens: false,
    hover: null, gesture: null, flashPin: null, hoverComp: null, open: {}, L: null,
  };
  var history = { undo: [], redo: [], last: null };

  function doc() { return state.doc; }
  function lib() { return doc().components; }
  function compById(id) { return C.findComponent(lib(), id); }

  // place is what the canvas shows: a screen, or a component being
  // edited, as a screen of its own as large as it draws.
  function place() {
    if (state.comp) {
      var c = compById(state.comp);
      if (c) {
        var p = C.compPlace(c);
        var r = C.resolveTree([c.root], lib(), c.id)[0];
        var m = r ? C.measure(r) : { w: 1, h: 1 };
        p.cols = Math.max(m.w, c.root.sizeW === 'fixed' ? c.root.w : 1, 1);
        p.rows = Math.max(m.h, c.root.sizeH === 'fixed' ? c.root.h : 1, 1);
        // Large enough to show what stands out of the component's box: a
        // block added after its rows, one moved beyond its edge.
        var tops = C.layoutScreen(p, lib());
        C.flatten(tops).forEach(function (q) { if (q.rect && !q.hidden) { p.cols = Math.max(p.cols, q.rect.x + q.rect.w); p.rows = Math.max(p.rows, q.rect.y + q.rect.h); } });
        p.cols = Math.min(p.cols, 400); p.rows = Math.min(p.rows, 200);
        return p;
      }
      state.comp = null;
    }
    var s = realScreen();
    if (state.previewSize && s) {
      // A preview of another size: the same screen, drawn larger or
      // smaller; its own size does not change.
      var v = Object.create(s);
      v.cols = state.previewSize.cols;
      v.rows = state.previewSize.rows;
      v.isPreview = true;
      return v;
    }
    return s;
  }

  function realScreen() {
    var d = doc();
    return d.screens.filter(function (s) { return s.id === state.screenId; })[0] || d.screens[0];
  }

  function placeComments(p) { return p.isComponent ? (p.component.comments = p.component.comments || []) : (p.comments = p.comments || []); }
  function places() { return doc().screens.concat(lib().map(C.compPlace)); }

  // layout lays the place out: the grid it draws and every block.
  function layout() {
    var p = place();
    var out = C.render(p, { mode: doc().theme, assets: doc().assets, lib: lib() });
    var flat = C.flatten(out.tops);
    var byPath = {};
    flat.forEach(function (r) { byPath[r.path] = r; });
    state.L = { place: p, grid: out.grid, tops: out.tops, flat: flat, byPath: byPath };
    return state.L;
  }

  function L() { return state.L || layout(); }
  function rOf(path) { return L().byPath[path] || null; }
  function selected() { return state.sel.map(rOf).filter(Boolean); }

  // ---------------------------------------------------------------
  // Undo: a snapshot of the design before each change.

  function snapshot() {
    var d = doc();
    return JSON.stringify({ title: d.title, theme: d.theme, created: d.created, modified: d.modified, base: d.base, components: d.components, screens: d.screens });
  }

  function restore(snap) {
    var o = JSON.parse(snap);
    var d = doc();
    ['title', 'theme', 'created', 'modified', 'base', 'screens', 'components'].forEach(function (k) { d[k] = o[k]; });
    if (state.comp && !compById(state.comp)) state.comp = null;
    if (!d.screens.some(function (s) { return s.id === state.screenId; })) state.screenId = d.screens[0].id;
    state.L = null;
    state.sel = state.sel.filter(function (p) { return rOf(p); });
  }

  function change(fn, opts) {
    opts = opts || {};
    var before = snapshot();
    fn();
    state.L = null;
    var after = snapshot();
    if (after === before) { refresh(opts.parts); return; }
    var now = Date.now();
    var merge = opts.coalesce && history.last && history.last.key === opts.coalesce && now - history.last.at < 1500;
    if (!merge) {
      history.undo.push(before);
      if (history.undo.length > 300) history.undo.shift();
    }
    history.last = { key: opts.coalesce || null, at: now };
    history.redo = [];
    touched();
    refresh(opts.parts);
  }

  function undo() {
    if (!history.undo.length) return;
    history.redo.push(snapshot());
    restore(history.undo.pop());
    history.last = null;
    touched();
    refresh();
  }

  function redo() {
    if (!history.redo.length) return;
    history.undo.push(snapshot());
    restore(history.redo.pop());
    history.last = null;
    touched();
    refresh();
  }

  // ---------------------------------------------------------------
  // Saving in the browser, and files.

  var autosaveTimer = null;

  function touched() {
    doc().modified = new Date().toISOString();
    state.savedFile = false;
    clearTimeout(autosaveTimer);
    autosaveTimer = setTimeout(autosave, 400);
  }

  function prunedDoc() {
    var d = doc();
    var used = {};
    var mark = function (n) { C.walk(n, function (m) { if (m.type === 'capture') used[m.asset] = true; }); };
    d.screens.forEach(function (s) { s.nodes.forEach(mark); });
    history.undo.concat(history.redo).forEach(function (snap) { (snap.match(/"asset":"([^"]+)"/g) || []).forEach(function (x) { used[x.slice(9, -1)] = true; }); });
    var assets = {};
    Object.keys(d.assets).forEach(function (k) { if (used[k]) assets[k] = d.assets[k]; });
    return Object.assign({}, d, { assets: assets });
  }

  function autosave() {
    try {
      localStorage.setItem(STORE, C.save(prunedDoc()));
      localStorage.setItem(SCREEN, state.screenId || '');
      setSaveStatus();
    } catch (e) {
      status(t('status.storageFull'));
    }
  }

  function setSaveStatus() {
    var el = $('#status-save');
    if (state.fileName && state.savedFile) el.textContent = t('status.savedFile', { name: state.fileName });
    else el.textContent = t('status.saved') + ' · ' + t('status.unsaved');
  }

  var statusTimer = null;
  function status(msg) {
    var el = $('#status-msg');
    el.textContent = msg;
    clearTimeout(statusTimer);
    statusTimer = setTimeout(function () { el.textContent = ''; }, 7000);
  }

  function download(name, blob) {
    var a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = name;
    document.body.appendChild(a);
    a.click();
    setTimeout(function () { URL.revokeObjectURL(a.href); a.remove(); }, 2000);
  }

  function slug(s) { return String(s || 'design').toLowerCase().replace(/[^a-z0-9а-яё]+/gi, '-').replace(/^-|-$/g, '') || 'design'; }
  function fileText() { return C.save(prunedDoc()); }

  async function writeHandle(handle) {
    var w = await handle.createWritable();
    await w.write(fileText());
    await w.close();
    state.fileHandle = handle;
    state.fileName = handle.name;
    state.savedFile = true;
    setSaveStatus();
    status(t('status.savedFile', { name: handle.name }));
  }

  async function saveAs() {
    var name = slug(doc().title) + '.broom.json';
    if (window.showSaveFilePicker) {
      try {
        var handle = await window.showSaveFilePicker({ suggestedName: name, types: [{ description: 'broom design', accept: { 'application/json': ['.json'] } }] });
        await writeHandle(handle);
        return;
      } catch (e) { if (e && e.name === 'AbortError') return; }
    }
    download(name, new Blob([fileText()], { type: 'application/json' }));
    state.fileName = name;
    state.savedFile = true;
    setSaveStatus();
    status(t('status.exported', { name: name }));
  }

  async function save() {
    if (state.fileHandle) { try { await writeHandle(state.fileHandle); return; } catch (e) { /* a new file */ } }
    await saveAs();
  }

  function loadText(text, name, handle) {
    try {
      var d = C.load(text);
      setDoc(d);
      state.fileHandle = handle || null;
      state.fileName = name;
      state.savedFile = true;
      autosave();
      setSaveStatus();
      status(d.migrated ? t('status.migrated', Object.assign({ name: name }, d.migrated)) : t('status.opened', { name: name }));
    } catch (e) {
      status(t('status.loadFailed', { error: e.message }));
    }
  }

  async function open() {
    if (window.showOpenFilePicker) {
      try {
        var handles = await window.showOpenFilePicker({ types: [{ description: 'broom design', accept: { 'application/json': ['.json'] } }] });
        var file = await handles[0].getFile();
        loadText(await file.text(), file.name, handles[0]);
        return;
      } catch (e) { if (e && e.name === 'AbortError') return; }
    }
    $('#file-open').click();
  }

  function setDoc(d) {
    state.doc = d;
    state.screenId = d.screens[0] ? d.screens[0].id : null;
    state.comp = null;
    state.sel = [];
    state.scope = '';
    state.draft = null;
    state.activeComment = null;
    state.L = null;
    history.undo = [];
    history.redo = [];
    history.last = null;
    refresh();
    zoomFit();
  }

  function fromBroom() {
    var d = C.shippedDoc();
    if (!d.screens.length) d.screens.push(C.newScreen(t('screen.new'), 80, 24));
    return d;
  }

  function blankDoc() {
    var d = C.newDoc();
    d.screens.push(C.newScreen(t('screen.new'), 80, 24));
    return d;
  }

  function importText(text, fileName) {
    var lines = text.replace(/\n+$/, '').split('\n');
    var widest = 0;
    lines.forEach(function (l) { widest = Math.max(widest, C.textWidth(l.replace(/\x1b\[[0-9;:?]*[A-Za-z]/g, '').replace(/\t/g, '        '))); });
    var cols = [80, 100, 120, 140, 160].filter(function (w) { return w >= widest; })[0] || widest;
    var name = fileName.replace(/\.(ans|txt)$/i, '');
    change(function () {
      var s = C.importCapture(doc(), { name: name, ansi: text, cols: cols, rows: Math.max(lines.length, 5), source: fileName });
      doc().screens.push(s);
      state.screenId = s.id;
      state.comp = null;
      state.sel = [];
      state.scope = '';
    });
    zoomFit();
    status(t('status.imported', { name: fileName }));
  }

  function importShipped(cap) {
    change(function () {
      var s = C.importCapture(doc(), cap);
      doc().screens.push(s);
      state.screenId = s.id;
      state.comp = null;
      state.sel = [];
      state.scope = '';
    });
    zoomFit();
    status(t('status.imported', { name: cap.name }));
  }

  // ---------------------------------------------------------------
  // Drawing the grid: every cell at its place, its background over the
  // whole cell; block and box characters as shapes that fill the cell
  // edge to edge, so that ▀ █ ▄ join without seams, as in a terminal.

  var QUADS = { '█': 15, '▀': 3, '▄': 12, '▌': 5, '▐': 10, '▜': 11, '▛': 7, '▙': 13, '▟': 14, '▖': 4, '▗': 8, '▘': 1, '▝': 2, '▚': 9, '▞': 6 };
  var LINES = {
    '─': [1, 1, 0, 0], '━': [2, 2, 0, 0], '│': [0, 0, 1, 1], '┃': [0, 0, 2, 2],
    '┌': [0, 1, 0, 1], '┐': [1, 0, 0, 1], '└': [0, 1, 1, 0], '┘': [1, 0, 1, 0],
    '┏': [0, 2, 0, 2], '┓': [2, 0, 0, 2], '┗': [0, 2, 2, 0], '┛': [2, 0, 2, 0],
    '├': [0, 1, 1, 1], '┤': [1, 0, 1, 1], '┬': [1, 1, 0, 1], '┴': [1, 1, 1, 0], '┼': [1, 1, 1, 1],
    '═': [3, 3, 0, 0], '║': [0, 0, 3, 3], '╔': [0, 3, 0, 3], '╗': [3, 0, 0, 3], '╚': [0, 3, 3, 0], '╝': [3, 0, 3, 0],
    '╸': [2, 0, 0, 0], '╺': [0, 2, 0, 0], '╴': [1, 0, 0, 0], '╶': [0, 1, 0, 0],
  };
  var ROUND = { '╭': [0, 1], '╮': [1, 1], '╰': [0, 0], '╯': [1, 0] };

  function drawGlyph(ctx, ch, x, y, w, hgt, s, bold) {
    var q = QUADS[ch];
    if (q !== undefined) {
      var hw = Math.round(w / 2), hh = Math.round(hgt / 2);
      if (q & 1) ctx.fillRect(x, y, hw, hh);
      if (q & 2) ctx.fillRect(x + hw, y, w - hw, hh);
      if (q & 4) ctx.fillRect(x, y + hh, hw, hgt - hh);
      if (q & 8) ctx.fillRect(x + hw, y + hh, w - hw, hgt - hh);
      return;
    }
    if (ch === '▔') { ctx.fillRect(x, y, w, Math.max(1, Math.round(hgt / 8))); return; }
    if (ch === '▁') { var b = Math.max(1, Math.round(hgt / 8)); ctx.fillRect(x, y + hgt - b, w, b); return; }
    var left = '▏▎▍▌▋▊▉'.indexOf(ch);
    if (left >= 0) { ctx.fillRect(x, y, Math.max(1, Math.round(w * (left + 1) / 8)), hgt); return; }
    if (ch === '░' || ch === '▒' || ch === '▓') {
      ctx.save(); ctx.globalAlpha *= ch === '░' ? 0.25 : ch === '▒' ? 0.5 : 0.75; ctx.fillRect(x, y, w, hgt); ctx.restore(); return;
    }
    var light = Math.max(1, Math.round(s)), heavy = Math.max(2, Math.round(s * 2.2));
    var L0 = LINES[ch];
    var cx = x + Math.floor(w / 2), cy = y + Math.floor(hgt / 2);
    if (L0) {
      var seg = function (weight, x0, y0, x1, y1, horizontal) {
        if (!weight) return;
        var th = weight === 2 ? heavy : light;
        if (weight === 3) {
          var off = light + 1;
          if (horizontal) { ctx.fillRect(Math.min(x0, x1), cy - off, Math.abs(x1 - x0), light); ctx.fillRect(Math.min(x0, x1), cy + off, Math.abs(x1 - x0), light); }
          else { ctx.fillRect(cx - off, Math.min(y0, y1), light, Math.abs(y1 - y0)); ctx.fillRect(cx + off, Math.min(y0, y1), light, Math.abs(y1 - y0)); }
          return;
        }
        if (horizontal) ctx.fillRect(Math.min(x0, x1), cy - Math.floor(th / 2), Math.abs(x1 - x0), th);
        else ctx.fillRect(cx - Math.floor(th / 2), Math.min(y0, y1), th, Math.abs(y1 - y0));
      };
      var ext = function (wgt) { return wgt === 2 ? Math.ceil(heavy / 2) : wgt === 3 ? light + 1 + light : Math.ceil(light / 2); };
      seg(L0[0], x, cy, cx + ext(Math.max(L0[2], L0[3])), cy, true);
      seg(L0[1], cx - ext(Math.max(L0[2], L0[3])), cy, x + w, cy, true);
      seg(L0[2], cx, y, cx, cy + ext(Math.max(L0[0], L0[1])), false);
      seg(L0[3], cx, cy - ext(Math.max(L0[0], L0[1])), cx, y + hgt, false);
      return;
    }
    var R = ROUND[ch];
    if (R) {
      ctx.save();
      ctx.lineWidth = light;
      ctx.strokeStyle = ctx.fillStyle;
      ctx.beginPath();
      var ex = R[0] ? x : x + w, ey = R[1] ? y + hgt : y;
      ctx.moveTo(ex, cy + 0.5);
      ctx.arcTo(cx + 0.5, cy + 0.5, cx + 0.5, ey, Math.min(w, hgt) / 2);
      ctx.lineTo(cx + 0.5, ey);
      ctx.stroke();
      ctx.restore();
      return;
    }
    var cw = ctx.measureText(ch).width;
    ctx.fillText(ch, x, y + ASCENT * s, cw > w * 1.02 ? w : undefined);
    void bold;
  }

  // drawGrid paints a grid at scale s (device pixels per CSS pixel times
  // the zoom): each cell at round(x * cell), so that cells meet.
  function drawGrid(ctx, grid, s, mode) {
    var cw = CW * s, ch = CH * s;
    var ground = C.GROUND[mode];
    var text = C.palette(mode).colors.text;
    ctx.fillStyle = ground;
    ctx.fillRect(0, 0, Math.round(grid.cols * cw), Math.round(grid.rows * ch));
    ctx.textBaseline = 'alphabetic';
    var fontN = FONT * s + 'px ' + FONTS, fontB = '700 ' + FONT * s + 'px ' + FONTS;
    for (var y = 0; y < grid.rows; y++) {
      for (var x = 0; x < grid.cols; x++) {
        var c = grid.cells[y * grid.cols + x];
        if (c.ch === '') continue;
        var wide = x + 1 < grid.cols && grid.cells[y * grid.cols + x + 1].ch === '' ? 2 : 1;
        var fg = c.fg || text, bg = c.bg;
        if (c.reverse) { bg = c.fg || text; fg = c.bg || ground; }
        var px = Math.round(x * cw), py = Math.round(y * ch);
        var pw = Math.round((x + wide) * cw) - px, ph = Math.round((y + 1) * ch) - py;
        ctx.globalAlpha = c.dim ? 0.5 : 1;
        if (bg) { ctx.fillStyle = bg; ctx.fillRect(px, py, pw, ph); }
        if (c.ch !== ' ') {
          ctx.fillStyle = fg;
          ctx.font = c.bold ? fontB : fontN;
          drawGlyph(ctx, c.ch, px, py, pw, ph, s, c.bold);
        }
        if (c.underline) { ctx.fillStyle = fg; ctx.fillRect(px, py + ph - Math.max(1, Math.round(s * 2)), pw, Math.max(1, Math.round(s))); }
      }
    }
    ctx.globalAlpha = 1;
  }

  function cellPx() { return { w: CW * state.zoom, h: CH * state.zoom }; }

  function drawCanvas() {
    var lay = layout();
    var p = lay.place;
    var canvas = $('#screen');
    var dpr = window.devicePixelRatio || 1;
    var scale = state.zoom * dpr;
    var wpx = Math.round(p.cols * CW * scale), hpx = Math.round(p.rows * CH * scale);
    if (canvas.width !== wpx) canvas.width = wpx;
    if (canvas.height !== hpx) canvas.height = hpx;
    canvas.style.width = (wpx / dpr) + 'px';
    // What the canvas shows, for whoever reads the page (and the tests).
    canvas.dataset.cols = p.cols;
    canvas.dataset.rows = p.rows;
    canvas.style.height = (hpx / dpr) + 'px';
    drawGrid(canvas.getContext('2d'), lay.grid, scale, doc().theme);
  }

  // ---------------------------------------------------------------
  // Picking blocks. The canvas picks among the children of the scope
  // (the container or instance the owner went into); a double-click or
  // Enter goes in, Esc comes out.

  function parentPath(r) { return r.parent ? r.parent.path : ''; }

  function pickable(r) {
    if (r.hidden || r.type === 'capture') return false;
    for (var p = r; p; p = p.parent) if (p.locked) return false;
    return true;
  }

  function contains(r, cell) { return r.rect && cell.x >= r.rect.x && cell.x < r.rect.x + r.rect.w && cell.y >= r.rect.y && cell.y < r.rect.y + r.rect.h; }

  // hitIn is the top block under a cell among the children of scope.
  function hitIn(scope, cell) {
    var flat = L().flat;
    for (var i = flat.length - 1; i >= 0; i--) {
      var r = flat[i];
      if (parentPath(r) !== scope || !pickable(r)) continue;
      if (contains(r, cell)) return r;
    }
    return null;
  }

  // hit picks at the scope, and if nothing is there, at the scopes
  // around it.
  function hit(cell) {
    var scope = state.scope;
    for (;;) {
      var r = hitIn(scope, cell);
      if (r) return { r: r, scope: scope };
      if (!scope) return null;
      var sr = rOf(scope);
      scope = sr && sr.parent ? sr.parent.path : '';
    }
  }

  // deepest is the innermost block under a cell, for a double-click.
  function deepest(cell, under) {
    var flat = L().flat;
    var best = null;
    flat.forEach(function (r) {
      if (!pickable(r) || !contains(r, cell)) return;
      if (under && r.path.indexOf(under + '/') !== 0 && r.path.indexOf(under + '[') !== 0) return;
      if (!best || r.depth >= best.depth) best = r;
    });
    return best;
  }

  function enterScope(r) {
    if (!r || !(r.kids && r.kids.length)) return false;
    state.scope = r.path;
    return true;
  }

  function cellAt(evt) {
    var rc = $('#screen').getBoundingClientRect();
    var c = cellPx();
    return { x: Math.floor((evt.clientX - rc.left) / c.w), y: Math.floor((evt.clientY - rc.top) / c.h), fx: (evt.clientX - rc.left) / c.w, fy: (evt.clientY - rc.top) / c.h };
  }

  // ---------------------------------------------------------------
  // What a block is in: its instance, its component, where edits go.

  function inInstance(r) { return (r.chain || []).some(function (c) { return c.inst; }) || !!(r.instance && (r.outerChain || []).some(function (c) { return c.inst; })); }
  function compOf(r) { var c = r.comp ? r.comp : r.owner !== 'screen' && r.owner !== (L().place.owner || 'screen') ? r.owner : null; return c ? compById(c) : null; }
  function modeFor(r) { return inInstance(r) || (r.instance && r.comp) ? state.mode : 'master'; }

  // ---------------------------------------------------------------
  // The overlay: frames of the selection, the hover, the scope, the
  // instances of a lit component, comment pins.

  function boxDiv(rect, cls) {
    var c = cellPx();
    return h('div', { class: 'box ' + cls, style: 'left:' + rect.x * c.w + 'px;top:' + rect.y * c.h + 'px;width:' + Math.max(rect.w, 0.3) * c.w + 'px;height:' + Math.max(rect.h, 1) * c.h + 'px' });
  }

  function renderOverlay() {
    var ov = $('#overlay');
    ov.innerHTML = '';
    var lay = L();
    if (state.scope && rOf(state.scope)) ov.appendChild(boxDiv(rOf(state.scope).rect, 'scopebox'));
    var lit = litComp();
    if (lit && !lay.place.isComponent) {
      lay.tops.forEach(function (r) {
        if (r.comp === lit || (r.kids && C.flatten([r]).some(function (k) { return k.comp === lit; }))) ov.appendChild(boxDiv(r.rect, 'lit'));
      });
    }
    if (state.hover && state.sel.indexOf(state.hover) < 0 && rOf(state.hover)) {
      var hv = rOf(state.hover);
      ov.appendChild(boxDiv(hv.rect, 'hover' + (inInstance(hv) ? ' in-inst' : '')));
    }
    var sel = selected();
    sel.forEach(function (r) {
      var over = C.overridden(r);
      var cls = 'sel' + (r.locked ? ' locked' : '') + (inInstance(r) ? (state.mode === 'master' ? ' master' : ' override') : '') + (over ? ' overridden' : '');
      var b = boxDiv(r.rect, cls);
      if (sel.length === 1) {
        var where = inInstance(r) ? (state.mode === 'master' ? ' · ◇ ' + t('mode.masterShort') : ' · ' + t('mode.instanceShort')) : '';
        b.appendChild(h('span', { class: 'label', text: (r.instance ? '◇ ' : '') + r.name + ' · ' + r.rect.x + ',' + r.rect.y + ' · ' + r.rect.w + '×' + r.rect.h + where + (over ? ' · ' + t('ov.mark') : '') }));
      }
      ov.appendChild(b);
    });
    if (sel.length === 1 && !sel[0].locked) {
      var c = cellPx();
      var rr = sel[0].rect;
      var x0 = rr.x * c.w, y0 = rr.y * c.h, x1 = (rr.x + rr.w) * c.w, y1 = (rr.y + rr.h) * c.h;
      var xm = (x0 + x1) / 2, ym = (y0 + y1) / 2;
      [['e', x1, ym], ['s', xm, y1], ['se', x1, y1], ['w', x0, ym], ['n', xm, y0]].forEach(function (hd) {
        var cursor = { n: 'ns', s: 'ns', e: 'ew', w: 'ew', se: 'nwse' }[hd[0]] + '-resize';
        ov.appendChild(h('div', { class: 'handle', 'data-handle': hd[0], style: 'left:' + (hd[1] - 5) + 'px;top:' + (hd[2] - 5) + 'px;cursor:' + cursor }));
      });
    }
    if (state.gesture && state.gesture.kind === 'marquee' && state.gesture.rect) ov.appendChild(boxDiv(state.gesture.rect, 'marquee'));
    if (sel.length === 1 && !state.gesture) pinLines(ov, sel[0]);
    // The edges of the screen: drag them to see it at another size.
    if (!lay.place.isComponent) {
      var cp = cellPx();
      var W = lay.place.cols * cp.w, Hh = lay.place.rows * cp.h;
      [['e', W, Hh / 2], ['s', W / 2, Hh], ['se', W, Hh]].forEach(function (f) {
        ov.appendChild(h('div', { class: 'frame-handle fh-' + f[0], 'data-frame': f[0], title: t('preview.drag'), style: 'left:' + f[1] + 'px;top:' + f[2] + 'px' }));
      });
      if (state.gesture && state.gesture.kind === 'frame') ov.appendChild(h('div', { class: 'frame-size', style: 'left:' + (W + 8) + 'px;top:' + (Hh + 8) + 'px', text: lay.place.cols + ' × ' + lay.place.rows }));
    }
    var comments = placeComments(lay.place);
    comments.forEach(function (cm, i) {
      if (cm.resolved && state.commentFilter === 'open' && state.activeComment !== cm.id) return;
      var at = pinAt(cm);
      ov.appendChild(h('div', {
        class: 'pin' + (cm.resolved ? ' resolved' : '') + (state.activeComment === cm.id ? ' active' : '') + (state.flashPin === cm.id ? ' flash' : ''),
        style: 'left:' + at.x + 'px;top:' + at.y + 'px', text: String(i + 1), 'data-comment': cm.id, title: (cm.thread[0] || {}).text || '',
      }));
    });
    if (state.draft && state.draft.placeId === lay.place.id) {
      var dat = pinAt({ anchor: state.draft.anchor });
      ov.appendChild(h('div', { class: 'pin draft', style: 'left:' + dat.x + 'px;top:' + dat.y + 'px', text: '+' }));
    }
  }

  // pinLines shows how the selected block is held in its parent: a dashed
  // line from each edge it is pinned to (to its distance in cells), a
  // line through the middle where it is centred, dotted where it scales.
  function pinLines(ov, r) {
    if (!r.rect || C.inStack(r)) return;
    var inn = C.constraintInner(r, L().place);
    var c = cellPx();
    var R = r.rect;
    var my = (R.y + R.h / 2) * c.h, mx = (R.x + R.w / 2) * c.w;
    var line = function (x0, y0, x1, y1, cls, n) {
      var horiz = y0 === y1;
      var el = h('div', { class: 'pin-line ' + (horiz ? 'ph ' : 'pv ') + cls, style: 'left:' + Math.min(x0, x1) + 'px;top:' + Math.min(y0, y1) + 'px;' + (horiz ? 'width:' + Math.abs(x1 - x0) + 'px' : 'height:' + Math.abs(y1 - y0) + 'px') });
      if (n !== undefined && n !== null) el.appendChild(h('span', { class: 'pin-n', text: String(n) }));
      ov.appendChild(el);
    };
    var hm = r.anchor || 'left', vm = r.anchorV || 'top';
    var sc = function (m) { return m === 'scale' ? 'scale' : ''; };
    if (hm === 'left' || hm === 'leftRight' || hm === 'scale') line(inn.x * c.w, my, R.x * c.w, my, sc(hm), R.x - inn.x);
    if (hm === 'right' || hm === 'leftRight' || hm === 'scale') line((R.x + R.w) * c.w, my, (inn.x + inn.w) * c.w, my, sc(hm), inn.x + inn.w - R.x - R.w);
    if (hm === 'center') line((inn.x + inn.w / 2) * c.w, R.y * c.h - 6, (inn.x + inn.w / 2) * c.w, (R.y + R.h) * c.h + 6, 'center', null);
    if (vm === 'top' || vm === 'topBottom' || vm === 'scale') line(mx, inn.y * c.h, mx, R.y * c.h, sc(vm), R.y - inn.y);
    if (vm === 'bottom' || vm === 'topBottom' || vm === 'scale') line(mx, (R.y + R.h) * c.h, mx, (inn.y + inn.h) * c.h, sc(vm), inn.y + inn.h - R.y - R.h);
    if (vm === 'center') line(R.x * c.w - 6, (inn.y + inn.h / 2) * c.h, (R.x + R.w) * c.w + 6, (inn.y + inn.h / 2) * c.h, 'center', null);
  }

  function pinAt(cm) {
    var c = cellPx();
    var p = L().place;
    var r = cm.anchor && cm.anchor.node !== undefined ? rOf(cm.anchor.node) : null;
    if (r && r.rect) return { x: Math.min(r.rect.x + Math.max(r.rect.w, 1), p.cols) * c.w - 4, y: r.rect.y * c.h + 4 };
    var a = cm.anchor || {};
    return { x: ((a.x | 0) + 1) * c.w, y: (a.y | 0) * c.h };
  }

  // ---------------------------------------------------------------
  // Pointer and keys on the canvas.

  function onPointerDown(evt) {
    // A field of the panel gives up the keys when the canvas is clicked:
    // ⌘C, ⌘V and the arrows then act on the blocks.
    var ae = document.activeElement;
    if (ae && ae !== document.body && ae.blur && !evt.target.closest('#ctx-menu')) ae.blur();
    if (evt.button !== 0) return;
    var target = evt.target;
    if (target.dataset.comment) { openComment(target.dataset.comment, false); evt.stopPropagation(); return; }
    var cell = cellAt(evt);
    if (target.dataset.frame) {
      var real = realScreen();
      // The canvas moves as it grows: the size follows the pointer's own way.
      state.gesture = { kind: 'frame', dir: target.dataset.frame, px: { x: evt.clientX, y: evt.clientY }, orig: { cols: place().cols, rows: place().rows }, own: { cols: real.cols, rows: real.rows } };
      $('#overlay').setPointerCapture(evt.pointerId);
      evt.preventDefault();
      return;
    }
    if (target.dataset.handle) {
      var r0 = selected()[0];
      state.gesture = { kind: 'resize', dir: target.dataset.handle, start: cell, path: r0.path, orig: { x: r0.rect.x, y: r0.rect.y, w: r0.rect.w, h: r0.rect.h }, applied: { x: 0, y: 0, w: 0, h: 0 }, before: snapshot() };
      $('#overlay').setPointerCapture(evt.pointerId);
      evt.preventDefault();
      return;
    }
    if (state.tool === 'comment') { evt.preventDefault(); startDraft(cell, hit(cell)); return; }
    var got = hit(cell);
    if (got) {
      var r = got.r;
      if (got.scope !== state.scope) state.scope = got.scope;
      if (evt.shiftKey || evt.metaKey || evt.ctrlKey) {
        state.sel = state.sel.indexOf(r.path) >= 0 ? state.sel.filter(function (p) { return p !== r.path; }) : state.sel.filter(function (p) { var q = rOf(p); return q && parentPath(q) === parentPath(r); }).concat([r.path]);
      } else if (state.sel.indexOf(r.path) < 0) state.sel = [r.path];
      state.gesture = { kind: 'move', start: cell, applied: { x: 0, y: 0 }, before: snapshot() };
    } else {
      if (!evt.shiftKey) { state.sel = []; state.scope = ''; }
      state.gesture = { kind: 'marquee', start: cell, base: state.sel.slice() };
    }
    $('#overlay').setPointerCapture(evt.pointerId);
    refresh(['overlay', 'layers', 'panel']);
  }

  function onPointerMove(evt) {
    var cell = cellAt(evt);
    var p = L().place;
    var inside = cell.x >= 0 && cell.y >= 0 && cell.x < p.cols && cell.y < p.rows;
    $('#status-cell').textContent = inside ? t('status.cell', { x: cell.x, y: cell.y }) : '';
    var g = state.gesture;
    if (!g) {
      var got = inside ? hit(cell) : null;
      var id = got ? got.r.path : null;
      if (id !== state.hover) { state.hover = id; renderOverlay(); }
      return;
    }
    if (g.kind === 'move') {
      var dx = cell.x - g.start.x, dy = cell.y - g.start.y;
      if (evt.shiftKey) { if (Math.abs(dx) > Math.abs(dy)) dy = 0; else dx = 0; }
      var ddx = dx - g.applied.x, ddy = dy - g.applied.y;
      if (!ddx && !ddy) return;
      moveSelection(ddx, ddy);
      g.applied = { x: dx, y: dy };
      g.moved = true;
      state.L = null;
      refresh(['canvas', 'overlay']);
    } else if (g.kind === 'resize') {
      var o = g.orig;
      var rx = Math.round(cell.fx - g.start.fx), ry = Math.round(cell.fy - g.start.fy);
      var w = o.w, hh = o.h, mx = 0, my = 0;
      if (g.dir.indexOf('e') >= 0) w = Math.max(1, o.w + rx);
      if (g.dir.indexOf('s') >= 0) hh = Math.max(1, o.h + ry);
      if (g.dir === 'w') { mx = Math.min(rx, o.w - 1); w = o.w - mx; }
      if (g.dir === 'n') { my = Math.min(ry, o.h - 1); hh = o.h - my; }
      var r = rOf(g.path);
      if (!r) return;
      var m = modeFor(r);
      C.resizeTo(r, w, hh, m, L().place);
      state.L = null;
      if (mx - g.applied.x || my - g.applied.y) { var r2 = rOf(g.path); if (r2) C.moveBy(r2, mx - g.applied.x, my - g.applied.y, m, L().place); g.applied = { x: mx, y: my }; }
      g.moved = true;
      state.L = null;
      refresh(['canvas', 'overlay']);
    } else if (g.kind === 'frame') {
      // Whole cells, at least the smallest terminal broom draws in.
      var cpx = cellPx();
      var ncols = g.orig.cols + (g.dir.indexOf('e') >= 0 ? Math.round((evt.clientX - g.px.x) / cpx.w) : 0);
      var nrows = g.orig.rows + (g.dir.indexOf('s') >= 0 ? Math.round((evt.clientY - g.px.y) / cpx.h) : 0);
      ncols = Math.max(10, Math.min(400, ncols));
      nrows = Math.max(5, Math.min(200, nrows));
      if (!state.previewSize || state.previewSize.cols !== ncols || state.previewSize.rows !== nrows) preview(ncols, nrows);
    } else if (g.kind === 'marquee') {
      var x0 = Math.min(g.start.x, cell.x), y0 = Math.min(g.start.y, cell.y);
      var rect = { x: x0, y: y0, w: Math.abs(cell.x - g.start.x) + 1, h: Math.abs(cell.y - g.start.y) + 1 };
      g.rect = rect;
      var picked = L().flat.filter(function (r) {
        return parentPath(r) === state.scope && pickable(r) && r.rect && r.rect.x < rect.x + rect.w && r.rect.x + r.rect.w > rect.x && r.rect.y < rect.y + rect.h && r.rect.y + r.rect.h > rect.y;
      }).map(function (r) { return r.path; });
      state.sel = g.base.concat(picked.filter(function (p) { return g.base.indexOf(p) < 0; }));
      refresh(['overlay']);
    }
  }

  function onPointerUp() {
    var g = state.gesture;
    state.gesture = null;
    if (!g) return;
    if ((g.kind === 'move' || g.kind === 'resize') && g.moved && snapshot() !== g.before) {
      history.undo.push(g.before);
      history.redo = [];
      history.last = null;
      touched();
      if (g.kind === 'move') reportEdit(selected()[0]);
    }
    state.L = null;
    if (g.kind === 'frame') { zoomFit(); return; }
    refresh(['canvas', 'overlay', 'layers', 'panel']);
  }

  // reportEdit says in the status bar where an edit went.
  function reportEdit(r) {
    if (!r) return;
    if (inInstance(r) && state.mode === 'master') {
      var c = compOf(r) || compById(r.owner);
      var n = c ? C.usage(doc(), c.id).length : 0;
      status(t('status.inMaster', { name: c ? c.name : '', n: n }));
    } else if (inInstance(r)) status(t('status.inInstance'));
  }

  function onDoubleClick(evt) {
    if (state.tool !== 'select') return;
    var cell = cellAt(evt);
    var got = hit(cell);
    if (!got) return;
    var r = got.r;
    if (r.kids && r.kids.length) {
      // Go into it, and pick what is under the pointer there.
      state.scope = r.path;
      var inner = hitIn(r.path, cell);
      state.sel = inner ? [inner.path] : [r.path];
      if (inner && evt.altKey) { var d = deepest(cell, r.path); if (d) { state.sel = [d.path]; state.scope = parentPath(d); } }
    } else {
      state.sel = [r.path];
      setPanel('props');
      refresh(['overlay', 'layers', 'panel']);
      var ta = $('#panel-props textarea[data-main]');
      if (ta) { ta.focus(); ta.select(); }
      return;
    }
    refresh(['overlay', 'layers', 'panel']);
  }

  function moveSelection(dx, dy) {
    var p = L().place;
    var paths = state.sel.slice();
    paths.forEach(function (path) {
      var r = rOf(path);
      if (!r || r.locked) return;
      C.moveBy(r, dx, dy, modeFor(r), p);
    });
    state.L = null;
  }

  function nudge(dx, dy) {
    if (!state.sel.length) return;
    change(function () { moveSelection(dx, dy); }, { coalesce: 'nudge:' + state.sel.join(','), parts: ['canvas', 'overlay', 'panel'] });
    reportEdit(selected()[0]);
  }

  // ---------------------------------------------------------------
  // Editing.

  function setProp(r, props, opts) {
    var res = null;
    change(function () { res = C.setProps(r, props, modeFor(r), L().place); }, Object.assign({ coalesce: 'prop:' + r.path + ':' + Object.keys(props).join(','), parts: ['canvas', 'overlay', 'layers'] }, opts || {}));
    return res;
  }

  function deleteSelected() {
    var rs = selected();
    if (!rs.length) return;
    change(function () {
      rs.forEach(function (r) { var q = rOf(r.path); if (q) C.remove(doc(), L().place, q, modeFor(q)); state.L = null; });
      state.sel = [];
    });
  }

  function toggleFlag(flag, rs) {
    rs = rs || selected();
    if (!rs.length) return;
    var on = !rs.every(function (r) { return r[flag]; });
    change(function () { rs.forEach(function (r) { var q = rOf(r.path); if (q) C.setProps(q, makeProp(flag, on), modeFor(q), L().place); state.L = null; }); });
  }

  function makeProp(k, v) { var o = {}; o[k] = v; return o; }

  // addBlock adds a text or a container to the scope (or the selected
  // container), in the middle of its box.
  function addBlock(kind, cell) {
    var sel = selected();
    var parent = sel.length === 1 && sel[0].type === 'container' ? sel[0] : state.scope ? rOf(state.scope) : null;
    var n;
    if (kind === 'text') n = C.node('text', { name: t('add.textName'), text: t('add.textSample'), style: 'text' });
    else n = C.node('container', { name: t('add.boxName'), layout: kind === 'row' ? 'row' : kind === 'column' ? 'column' : 'absolute', sizeW: 'fixed', sizeH: 'fixed', w: 20, h: kind === 'row' ? 1 : 4, gap: kind === 'row' ? 1 : 0, border: kind === 'box' ? 'normal' : 'none' });
    if (kind === 'row' || kind === 'column') n.children = [C.node('text', { name: t('add.textName'), text: 'one', style: 'text' }), C.node('text', { name: t('add.textName'), text: 'two', style: 'muted' })];
    if (kind === 'row' || kind === 'column') { n.sizeW = 'fit'; n.sizeH = 'fit'; }
    var p = L().place;
    // Where the block goes: the container, or the component's own root;
    // out of a row of a repeating container, as addChild puts it.
    var host = parent || (p.isComponent ? rOf(p.component.root.id) : null);
    for (var q = host; q; q = q.parent) if (q.item !== undefined && q.item !== null && q.parent && q.parent.repeat) host = q.parent;
    var at = cell || { x: Math.floor(p.cols / 2) - 5, y: Math.floor(p.rows / 2) };
    if (host && host.rect) {
      var inner = C.innerRect(host);
      n.x = Math.max(at.x - inner.x, 0); n.y = Math.max(at.y - inner.y, 0);
      // In a stack, the stack places it: after what is there.
      if (host.layout !== 'absolute') { n.x = 0; n.y = 0; }
    } else { n.x = at.x; n.y = at.y; }
    var made = null;
    change(function () {
      made = parent ? C.addChild(doc(), p, parent, n, modeFor(parent)) : (p.isComponent ? C.addChild(doc(), p, rOf(p.component.root.id), n, 'master') : (p.nodes.push(n), 'own'));
    });
    var found = L().flat.filter(function (r) { return r.def === n; })[0];
    if (found) { state.sel = [found.path]; state.scope = parentPath(found); }
    refresh(['overlay', 'layers', 'panel']);
    if (made === 'master') status(t('status.addedMaster'));
  }

  function wrapSelected(layoutMode) {
    var rs = selected();
    if (!rs.length) return;
    var c = null;
    change(function () { c = C.wrap(doc(), L().place, rs, layoutMode || 'absolute'); });
    if (!c) { status(t('status.cantWrap')); return; }
    var found = L().flat.filter(function (r) { return r.def === c; })[0];
    if (found) { state.sel = [found.path]; state.scope = parentPath(found); }
    refresh(['overlay', 'layers', 'panel']);
  }

  function unwrapSelected() {
    var rs = selected();
    if (rs.length !== 1) return;
    var kids = null;
    change(function () { kids = C.unwrap(doc(), L().place, rs[0]); });
    if (!kids) { status(t('status.cantUnwrap')); return; }
    state.sel = L().flat.filter(function (r) { return kids.indexOf(r.def) >= 0; }).map(function (r) { return r.path; });
    refresh(['overlay', 'layers', 'panel']);
  }

  function makeComponentOfSelection() {
    var rs = selected();
    if (!rs.length) return;
    var name = window.prompt ? window.prompt(t('comp.namePrompt'), t('comp.newName')) : t('comp.newName');
    if (name === null) return;
    var res = null;
    change(function () { res = C.makeComponent(doc(), L().place, rs, name || t('comp.newName')); });
    if (!res) { status(t('status.cantComponent')); return; }
    var found = L().flat.filter(function (r) { return r.instance === res.instance; })[0];
    state.sel = found ? [found.path] : [];
    refresh();
    status(t('status.made', { name: res.component.name }));
  }

  function detachSelected() {
    var rs = selected().filter(function (r) { return r.instance; });
    if (rs.length !== 1) return;
    var n = null;
    change(function () { n = C.detach(doc(), L().place, rs[0]); });
    if (n) { state.sel = [n.id]; status(t('status.detached', { name: rs[0].name })); }
    refresh();
  }

  function resetSelected() {
    var rs = selected();
    change(function () {
      rs.forEach(function (r) {
        (C.overridden(r) || []).forEach(function (o) { C.resetOverride(o.inst, o.key); });
        if (r.instance && !inInstanceOuter(r)) C.resetInstance(r.instance);
      });
    });
    status(t('status.reset'));
  }

  function inInstanceOuter(r) { return (r.outerChain || []).some(function (c) { return c.inst; }); }

  // ---------------------------------------------------------------
  // Copy, cut, paste, duplicate. The payload goes on the system
  // clipboard as JSON (C.copyBlocks), so it goes between tabs and windows
  // of the designer; the last one is kept here too, for a browser that
  // does not let the page read the clipboard from a menu.

  // CLIP keeps the last copy for the keys that send no paste event (Ctrl+V
  // on a Mac) and the menus: the page then needs no permission to read
  // the clipboard, and another tab of the designer reads it too.
  var CLIP = 'broom-designer.clip';
  var clip = { last: '', paths: [], placeId: null };

  function remember(text) {
    clip.last = text;
    clip.paths = state.sel.slice();
    clip.placeId = L().place.id;
    try { localStorage.setItem(CLIP, text); } catch (e) { /* the page keeps it */ }
  }

  function storedClip() {
    try { return localStorage.getItem(CLIP) || clip.last; } catch (e) { return clip.last; }
  }

  function selectionText() {
    var rs = selected();
    if (!rs.length) return '';
    return C.serializeClip(C.copyBlocks(doc(), L().place, rs));
  }

  function copySelection(evt) {
    var text = selectionText();
    if (!text) { status(t('status.nothingToCopy')); return false; }
    if (evt && evt.clipboardData) { evt.clipboardData.setData('text/plain', text); evt.preventDefault(); }
    else {
      try { if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(text).catch(function () {}); } catch (e) { /* kept below */ }
    }
    remember(text);
    status(t('status.copied', { n: state.sel.length }));
    return true;
  }

  function cutSelection(evt) {
    if (!copySelection(evt)) return;
    var n = state.sel.length;
    deleteSelected();
    status(t('status.cut', { n: n }));
  }

  // outsideInstances is where a block of the screen goes instead of into
  // a container of an instance: the nearest container around it that is
  // the screen's own, or the screen.
  function outsideInstances(c) {
    while (c && (inInstance(c) || c.instance)) c = c.parent;
    return c || null;
  }

  // pasteTarget is where a paste goes. In a component (its own view):
  // into the selected container, else into the one you are in. On a
  // screen: into the selected container or the one you are in when it is
  // the screen's own; into a container of an instance only when it is
  // selected and edits go to this screen only (an override); never into a
  // component for every screen by itself. What was copied and is still
  // selected gets the copy next to it, not inside it.
  function pasteTarget() {
    var p = L().place;
    var sel = selected();
    var explicit = sel.length === 1 && sel[0].type === 'container' && !sel[0].locked ? sel[0] : null;
    if (explicit && clip.placeId === p.id && clip.paths.indexOf(explicit.path) >= 0) explicit = null;
    var c = explicit || (state.scope ? rOf(state.scope) : null);
    if (!c && sel.length === 1 && clip.paths.indexOf(sel[0].path) >= 0) c = sel[0].parent || null;
    if (p.isComponent || !c) return c;
    if (explicit && c === explicit && state.mode === 'instance') return c;
    return outsideInstances(c);
  }

  function pasteText(text, into, shift) {
    var payload = C.parseClip(text);
    if (!payload) { status(t('status.clipEmpty')); return; }
    if (payload.error === 'newer') { status(t('status.pasteNewer', { version: payload.version })); return; }
    if (into === undefined) into = pasteTarget();
    var p = L().place;
    var mode = into ? modeFor(into) : 'master';
    var res = null;
    change(function () { res = C.pasteBlocks(doc(), p, payload, into, mode, shift === undefined ? 'auto' : shift); });
    if (!res || res.error) { status(t(res && res.error === 'self' ? 'status.pasteSelf' : 'status.cantPaste')); return; }
    var made = res.made;
    var found = L().flat.filter(function (r) { return made.indexOf(r.def) >= 0 && !r.instance || made.indexOf(r.instance) >= 0; });
    // The root of an instance and its def are both found: keep the top one of each.
    var paths = [];
    found.forEach(function (r) { if (!paths.some(function (q) { return r.path.indexOf(q + '/') === 0 || r.path === q; })) paths.push(r.path); });
    state.sel = paths;
    state.scope = found[0] ? parentPath(found[0]) : state.scope;
    refresh(['overlay', 'layers', 'panel']);
    var where = into && inInstance(into) ? (mode === 'master' ? t('status.pastedMaster') : t('status.pastedInstance')) : p.isComponent ? t('status.pastedMaster') : '';
    status(t('status.pasted', { n: made.length }) + (where ? ' ' + where : ''));
  }

  // pasteStored pastes the designer's last copy: for Ctrl+V, which sends
  // no paste event on a Mac, and for the menus, which have no clipboard
  // event either. Reading the system clipboard there would ask the
  // browser for a permission on every paste.
  function pasteStored() {
    var text = storedClip();
    if (text) { pasteText(text); return; }
    try {
      if (navigator.clipboard && navigator.clipboard.readText) {
        navigator.clipboard.readText().then(function (x) { if (x) pasteText(x); else status(t('status.clipEmpty')); }, function () { status(t('status.clipEmpty')); });
        return;
      }
    } catch (e) { /* nothing to read */ }
    status(t('status.clipEmpty'));
  }

  // duplicateSelected pastes a copy of the selection next to it, a cell
  // right and down: in the same container, but on a screen, as a paste,
  // never into a component for every screen by itself.
  function duplicateSelected() {
    var rs = selected();
    if (!rs.length) return;
    var text = C.serializeClip(C.copyBlocks(doc(), L().place, rs));
    var parent = rs[0].parent || null;
    if (!L().place.isComponent && parent && (inInstance(parent) || parent.instance) && state.mode !== 'instance') parent = outsideInstances(parent);
    pasteText(text, parent, 'auto');
  }

  // The menu of a right click, on the canvas and in the layers.
  function closeContext() { var m = $('#ctx-menu'); if (m) m.remove(); }

  function openContext(x, y) {
    closeContext();
    var has = state.sel.length > 0;
    var item = function (key, keys, fn, off) {
      return h('button', { disabled: off, onclick: function (e) { e.stopPropagation(); closeContext(); fn(); } }, [h('span', { text: t(key) }), h('span', { class: 'keys', text: keys })]);
    };
    var m = h('div', { class: 'ctx-menu', id: 'ctx-menu', role: 'menu' }, [
      item('edit.copy', '⌘C', function () { copySelection(); }, !has),
      item('edit.cut', '⌘X', function () { cutSelection(); }, !has),
      item('edit.paste', '⌘V', pasteStored, false),
      item('edit.duplicate', '⌘D', duplicateSelected, !has),
      h('hr'),
      item('edit.delete', '⌫', deleteSelected, !has),
    ]);
    document.body.appendChild(m);
    var w = m.offsetWidth, hh = m.offsetHeight;
    m.style.left = Math.min(x, window.innerWidth - w - 4) + 'px';
    m.style.top = Math.min(y, window.innerHeight - hh - 4) + 'px';
  }

  function typingIn(el) {
    var tag = (el && el.tagName || '').toLowerCase();
    return tag === 'input' || tag === 'textarea' || (el && el.isContentEditable);
  }

  // The page's own text (a comment, the panel) copies as text.
  function pageTextSelected() { var s = window.getSelection ? String(window.getSelection()) : ''; return s.length > 0; }

  // ---------------------------------------------------------------
  // Components: the panel, editing a master, placing an instance.

  function litComp() {
    if (state.hoverComp) return state.hoverComp;
    if (state.comp) return state.comp;
    var sel = selected();
    if (sel.length === 1) { var c = compOf(sel[0]); if (c) return c.id; }
    return null;
  }

  function renderComponents() {
    var ul = $('#components');
    ul.innerHTML = '';
    lib().forEach(function (c) {
      var n = C.usage(doc(), c.id).length;
      var li = h('li', { class: (state.comp === c.id ? 'editing ' : '') + (litComp() === c.id ? 'lit ' : '') + (c.builtin ? 'builtin' : 'own'), 'data-comp': c.id, draggable: 'true', title: c.code || t('comp.own') }, [
        h('span', { class: 'kind', text: c.builtin ? '◇' : '◆' }),
        h('span', { class: 'name', text: c.name }),
        h('span', { class: 'count', text: String(n), title: usesText(n) }),
        h('button', { class: 'add', text: '＋', title: t('comp.add'), onclick: function (e) { e.stopPropagation(); addInstance(c.id); } }),
      ]);
      li.addEventListener('click', function () { editComponent(c.id); });
      li.addEventListener('mouseenter', function () { state.hoverComp = c.id; markTabs(); renderOverlay(); });
      li.addEventListener('mouseleave', function () { state.hoverComp = null; markTabs(); renderOverlay(); });
      li.addEventListener('dragstart', function (e) { e.dataTransfer.setData('text/plain', 'comp:' + c.id); e.dataTransfer.effectAllowed = 'copy'; });
      ul.appendChild(li);
    });
  }

  function usesText(n) { return n === 0 ? t('comp.usesNone') : n === 1 ? t('comp.usesOne') : t('comp.usesN', { n: n }); }

  function editComponent(id) {
    if (!compById(id)) return;
    state.comp = id;
    state.sel = [];
    state.scope = '';
    state.hover = null;
    state.L = null;
    refresh();
    zoomFit();
  }

  function leaveComponent() {
    state.comp = null;
    state.sel = [];
    state.scope = '';
    state.L = null;
    refresh();
    zoomFit();
  }

  function addInstance(id, cell) {
    var c = compById(id);
    if (!c) return;
    var p = L().place;
    if (p.isComponent && p.component.id === id) { status(t('status.selfInstance')); return; }
    var inst = C.newInstance(c, cell ? cell.x : 0, cell ? cell.y : 0);
    var r = C.resolveTree([c.root], lib(), c.id)[0];
    var m = r ? C.measure(r) : { w: 10, h: 1 };
    inst.w = c.root.sizeW === 'fixed' ? Math.min(c.root.w, p.cols) : m.w;
    inst.h = c.root.sizeH === 'fixed' ? c.root.h : m.h;
    // A component of broom as wide as its screen is as wide as this one.
    if (c.builtin && c.root.sizeW === 'fixed' && c.root.w === 80) inst.w = p.cols;
    if (!cell) { inst.x = 0; inst.y = Math.max(0, Math.floor((p.rows - inst.h) / 2)); }
    change(function () {
      if (p.isComponent) C.addChild(doc(), p, rOf(p.component.root.id), inst, 'master');
      else p.nodes.push(inst);
    });
    var found = L().flat.filter(function (q) { return q.instance === inst; })[0];
    state.sel = found ? [found.path] : [];
    state.scope = found ? parentPath(found) : '';
    refresh();
  }

  function renameComponent(c) {
    var name = window.prompt(t('comp.namePrompt'), c.name);
    if (!name) return;
    change(function () { c.name = name; });
  }

  function deleteComponent(c) {
    if (C.usage(doc(), c.id).length || lib().some(function (k) { var used = false; C.walk(k.root, function (m) { if (m.type === 'instance' && m.component === c.id) used = true; }); return used; })) { status(t('status.cantDelete')); return; }
    change(function () { doc().components = lib().filter(function (k) { return k !== c; }); if (state.comp === c.id) state.comp = null; });
  }

  // ---------------------------------------------------------------
  // Screens.

  function addScreen() {
    var cur = state.comp ? null : realScreen();
    state.comp = null;
    change(function () {
      var s = C.newScreen(t('screen.new'), cur ? cur.cols : 80, cur ? cur.rows : 24);
      doc().screens.push(s);
      state.screenId = s.id;
      state.sel = [];
      state.scope = '';
    });
    zoomFit();
  }

  function duplicateScreen() {
    if (state.comp) return;
    var cur = realScreen();
    change(function () {
      var s = C.clone(cur);
      s.id = C.uid('s');
      s.name = t('screen.copy', { name: cur.name });
      s.source = '';
      s.comments.forEach(function (c) { c.id = C.uid('c'); });
      var d = doc();
      d.screens.splice(d.screens.indexOf(cur) + 1, 0, s);
      state.screenId = s.id;
      state.sel = [];
      state.scope = '';
    });
  }

  function deleteScreen() {
    if (state.comp) return;
    var d = doc();
    if (d.screens.length < 2) { status(t('status.lastScreen')); return; }
    var cur = realScreen();
    change(function () {
      var i = d.screens.indexOf(cur);
      d.screens.splice(i, 1);
      state.screenId = d.screens[Math.max(i - 1, 0)].id;
      state.sel = [];
      state.scope = '';
    });
    status(t('status.deletedScreen'));
  }

  function switchScreen(id) {
    if (state.screenId === id && !state.comp) return;
    state.comp = null;
    state.screenId = id;
    state.previewSize = null;
    try { localStorage.setItem(SCREEN, id); } catch (e) { /* private mode */ }
    state.sel = [];
    state.scope = '';
    state.hover = null;
    state.L = null;
    refresh();
    zoomFit();
  }

  function markTabs() {
    var lit = litComp();
    $$('#tabs .tab[data-id]').forEach(function (tab) {
      var s = doc().screens.filter(function (x) { return x.id === tab.dataset.id; })[0];
      tab.classList.toggle('uses', !!(lit && s && C.usage({ screens: [s], components: lib() }, lit).length));
    });
  }

  function renderTabs() {
    var nav = $('#tabs');
    nav.innerHTML = '';
    var d = doc();
    var dragging = null;
    if (state.comp) {
      var c = compById(state.comp);
      nav.appendChild(h('div', { class: 'tab comp active', title: c.code || '' }, [
        h('span', { class: 'name', text: '◇ ' + c.name }),
        h('button', { class: 'close', text: '×', title: t('comp.back'), onclick: function (e) { e.stopPropagation(); leaveComponent(); } }),
      ]));
    }
    d.screens.forEach(function (s, i) {
      var tab = h('div', { class: 'tab' + (!state.comp && s.id === place().id ? ' active' : ''), draggable: 'true', title: t('screen.rename'), 'data-id': s.id }, [
        h('span', { class: 'name', text: s.name }),
        h('span', { class: 'size', text: s.cols + '×' + s.rows }),
      ]);
      tab.addEventListener('click', function () { switchScreen(s.id); });
      tab.addEventListener('dblclick', function () {
        var input = h('input', { type: 'text', value: s.name });
        tab.replaceChild(input, tab.firstChild);
        input.focus();
        input.select();
        var done = function (keep) { if (keep && input.value.trim() && input.value !== s.name) change(function () { s.name = input.value.trim(); }); else renderTabs(); };
        input.addEventListener('keydown', function (e) { if (e.key === 'Enter') done(true); if (e.key === 'Escape') done(false); e.stopPropagation(); });
        input.addEventListener('blur', function () { done(true); });
      });
      tab.addEventListener('dragstart', function (e) { dragging = i; e.dataTransfer.setData('text/plain', 'screen:' + i); e.dataTransfer.effectAllowed = 'move'; });
      tab.addEventListener('dragover', function (e) { if (dragging === null) return; e.preventDefault(); tab.classList.add('drop-before'); });
      tab.addEventListener('dragleave', function () { tab.classList.remove('drop-before'); });
      tab.addEventListener('drop', function (e) {
        e.preventDefault();
        var from = dragging;
        dragging = null;
        if (from === null || from === i) { renderTabs(); return; }
        change(function () { var moved = d.screens.splice(from, 1)[0]; d.screens.splice(from < i ? i - 1 : i, 0, moved); });
      });
      nav.appendChild(tab);
    });
    markTabs();
    var active = $('.tab.active', nav);
    if (active && active.scrollIntoView) active.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    var actions = $('#tab-actions');
    actions.innerHTML = '';
    [h('button', { title: t('screen.add'), text: '+', onclick: addScreen }), h('button', { title: t('screen.duplicate'), text: '⎘', onclick: duplicateScreen }), h('button', { title: t('screen.delete'), text: '🗑', onclick: deleteScreen })].forEach(function (b) { actions.appendChild(b); });
  }

  // ---------------------------------------------------------------
  // Layers: the tree of the place, nested as the blocks are.

  var GLYPH = { text: 'Aa', container: '▢', instance: '◇', legacy: '▤', capture: '▦' };

  function glyphOf(r) {
    if (r.instance) return '◇';
    if (r.type === 'container') return r.fill ? '▆' : r.layout === 'row' ? '⇥' : r.layout === 'column' ? '⇩' : '▢';
    return GLYPH[r.type] || '?';
  }

  function renderLayers() {
    var ul = $('#layers');
    ul.innerHTML = '';
    var lay = L();
    var openPaths = {};
    // What holds the selection is open.
    state.sel.concat([state.scope]).forEach(function (p) { var r = rOf(p); while (r) { openPaths[r.path] = true; r = r.parent; } });
    var dragging = null;
    var row = function (r, depth) {
      var hasKids = r.kids && r.kids.length;
      var isOpen = hasKids && (state.open[r.path] !== undefined ? state.open[r.path] : openPaths[r.path] || (!inInstance(r) && !r.instance && depth < 1));
      var ov = C.overridden(r);
      var editableNode = C.editable(r, lay.place);
      var li = h('li', { class: (state.sel.indexOf(r.path) >= 0 ? 'sel ' : '') + (r.hidden ? 'off ' : '') + (inInstance(r) ? 'in-inst ' : '') + (ov ? 'overridden ' : ''), style: 'padding-left:' + (4 + depth * 12) + 'px', draggable: editableNode && (!inInstance(r) || (r.instance && !inInstanceOuter(r))) ? 'true' : 'false', title: (r.def && r.def.code) || '' }, [
        h('span', { class: 'twisty', text: hasKids ? (isOpen ? '▾' : '▸') : ' ', onclick: function (e) { e.stopPropagation(); state.open[r.path] = !isOpen; renderLayers(); } }),
        h('span', { class: 'kind', text: glyphOf(r) }),
        h('span', { class: 'name', text: r.name + (r.item !== undefined && r.item !== null ? ' ' + (r.item + 1) : '') }),
        ov ? h('span', { class: 'ovdot', title: t('ov.mark') }) : null,
        h('button', { class: r.hidden ? '' : 'on', title: t('arrange.hide'), text: r.hidden ? '◌' : '●', onclick: function (e) { e.stopPropagation(); toggleFlag('hidden', [r]); } }),
        h('button', { class: r.locked ? 'on' : '', title: t('arrange.lock'), text: r.locked ? '🔒' : '🔓', onclick: function (e) { e.stopPropagation(); toggleFlag('locked', [r]); } }),
      ]);
      li.addEventListener('click', function (e) {
        if (e.shiftKey || e.metaKey) state.sel = state.sel.indexOf(r.path) >= 0 ? state.sel.filter(function (x) { return x !== r.path; }) : state.sel.concat([r.path]);
        else state.sel = [r.path];
        state.scope = parentPath(r);
        setPanel('props');
        refresh(['overlay', 'layers', 'panel']);
      });
      li.addEventListener('contextmenu', function (e) {
        e.preventDefault();
        if (state.sel.indexOf(r.path) < 0) { state.sel = [r.path]; state.scope = parentPath(r); refresh(['overlay', 'layers', 'panel']); }
        openContext(e.clientX, e.clientY);
      });
      li.addEventListener('dblclick', function (e) {
        e.stopPropagation();
        var name = window.prompt(t('layers.rename'), r.name);
        if (name) setProp(r, { name: name }, { parts: null });
      });
      li.addEventListener('dragstart', function (e) { dragging = r; e.dataTransfer.setData('text/plain', 'layer:' + r.path); e.dataTransfer.effectAllowed = 'move'; e.stopPropagation(); });
      li.addEventListener('dragover', function (e) {
        if (!dragging) return;
        e.preventDefault();
        var rc = li.getBoundingClientRect();
        var y = (e.clientY - rc.top) / rc.height;
        li.classList.toggle('drop-into', r.type === 'container' && y > 0.3 && y < 0.7);
        li.classList.toggle('drop-before', !(r.type === 'container' && y > 0.3 && y < 0.7) && y <= 0.5);
        li.classList.toggle('drop-after', !(r.type === 'container' && y > 0.3 && y < 0.7) && y > 0.5);
      });
      li.addEventListener('dragleave', function () { li.classList.remove('drop-into', 'drop-before', 'drop-after'); });
      li.addEventListener('drop', function (e) {
        e.preventDefault();
        var into = li.classList.contains('drop-into'), after = li.classList.contains('drop-after');
        li.classList.remove('drop-into', 'drop-before', 'drop-after');
        var from = dragging;
        dragging = null;
        if (!from || from === r) return;
        dropLayer(from, r, into, after);
      });
      ul.appendChild(li);
      if (isOpen) r.kids.forEach(function (k) { row(k, depth + 1); });
    };
    // Top first, as the screen covers: the last drawn is on top.
    lay.tops.slice().reverse().forEach(function (r) { row(r, 0); });
  }

  // dropLayer moves a block in the layers: into a container, or before
  // or after another block (layers list the top first, so before in the
  // list is after in drawing order).
  function dropLayer(from, to, into, after) {
    var p = L().place;
    var n = C.editable(from, p);
    if (from.instance && !inInstanceOuter(from)) n = from.instance;
    var dest = into ? C.editable(to, p) : null;
    if (!n) { status(t('status.cantMove')); return; }
    var ok = false;
    change(function () {
      if (into) {
        if (!dest || dest.type !== 'container' || dest.repeat) return;
        ok = C.moveTo(doc(), p, n, dest.children, dest.children.length);
        if (ok && dest.layout === 'absolute' && from.rect && to.rect) { var inner = C.innerRect(to); n.x = from.rect.x - inner.x; n.y = from.rect.y - inner.y; n.anchor = 'left'; }
        else if (ok) { n.x = 0; n.y = 0; }
        return;
      }
      var tn = to.instance && !inInstanceOuter(to) ? to.instance : C.editable(to, p);
      if (!tn) return;
      var where = C.parentOf(C.listsOf(doc()).concat([p.nodes]), tn);
      if (!where) return;
      var idx = where.list.indexOf(tn) + (after ? 0 : 1);
      ok = C.moveTo(doc(), p, n, where.list, idx);
    });
    if (!ok) status(t('status.cantMove'));
  }

  // ---------------------------------------------------------------
  // The properties of the selection.

  function field(label, input, cls, ovProp, r) {
    var mark = null;
    if (ovProp && r) {
      var ov = C.overridden(r);
      var hit2 = ov && ov.filter(function (o) { return o.props.indexOf(ovProp) >= 0; })[0];
      if (hit2) {
        mark = h('span', { class: 'ov' }, [h('span', { class: 'ovdot', title: t('ov.mark') }), h('button', { class: 'reset', text: '↺', title: t('ov.resetOne'), onclick: function () { change(function () { C.resetOverride(hit2.inst, hit2.key, ovProp); }); } })]);
      }
    }
    return h('div', { class: 'field ' + (cls || '') }, [label ? h('label', {}, [h('span', { text: label }), mark]) : null, input]);
  }

  function styleSwatch(name) {
    var d = C.styleDef(name);
    var sw = h('span', { class: 'swatch' + (d.fg === 'gradient' ? ' gradient' : '') });
    if (d.fg && d.fg !== 'gradient') sw.style.background = C.resolveColor(d.fg, doc().theme);
    if (!d.fg) sw.style.background = C.palette(doc().theme).colors.text;
    return sw;
  }

  function styleSelect(value, onchange, allowNone) {
    var sel = h('select');
    var names = C.styleNames();
    if (allowNone) names = [''].concat(names);
    if (value && names.indexOf(value) < 0) names = names.concat([value]);
    names.forEach(function (n) {
      var d = C.styleDef(n);
      sel.appendChild(h('option', { value: n, text: n ? n + (d.fg && d.fg !== 'gradient' && d.fg !== n ? ' (' + d.fg + (d.bold ? ', bold' : '') + ')' : d.bold && d.fg !== 'gradient' ? ' (bold)' : '') : t('opt.none'), selected: n === value }));
    });
    var sw = styleSwatch(value);
    var note = h('div', { class: 'style-note', text: value ? C.styleDef(value).note || '' : '' });
    sel.addEventListener('change', function () { onchange(sel.value); });
    return h('div', {}, [h('div', { class: 'style-row' }, [sw, sel]), note]);
  }

  function select(value, options, onchange) {
    var s = h('select');
    options.forEach(function (o) { s.appendChild(h('option', { value: o, text: optLabel(o), selected: o === value })); });
    s.addEventListener('change', function () { onchange(s.value); });
    return s;
  }

  function optLabel(o) { var s = t('opt.' + o); return s === 'opt.' + o ? o : s; }

  function numberInput(value, onchange, attrs) {
    var i = h('input', Object.assign({ type: 'number', value: String(value) }, attrs || {}));
    i.addEventListener('input', function () { if (i.value !== '' && !isNaN(+i.value)) onchange(+i.value); });
    return i;
  }

  function modeSwitch(r) {
    var c = compOf(r);
    var n = c ? C.usage(doc(), c.id).length : 0;
    return h('div', { class: 'mode-switch' }, [
      h('div', { class: 'mode-title', text: t('mode.title') }),
      h('div', { class: 'seg' }, [
        h('button', { class: state.mode === 'master' ? 'on master' : '', text: t('mode.master', { n: n }), onclick: function () { setMode('master'); } }),
        h('button', { class: state.mode === 'instance' ? 'on instance' : '', text: t('mode.instance'), onclick: function () { setMode('instance'); } }),
      ]),
      h('div', { class: 'hint', text: state.mode === 'master' ? t('mode.masterHint', { name: c ? c.name : '', n: n }) : t('mode.instanceHint') }),
    ]);
  }

  function setMode(m) {
    state.mode = m;
    try { localStorage.setItem(MODE, m); } catch (e) { /* private mode */ }
    refresh(['overlay', 'panel', 'canvasbar']);
  }

  function renderProps() {
    var panel = $('#panel-props');
    panel.innerHTML = '';
    var sel = selected();
    var p = L().place;
    if (!sel.length) { if (p.isComponent) renderComponentProps(panel, p.component); else renderScreenProps(panel); return; }
    if (sel.length > 1) {
      panel.appendChild(h('h2', { text: t('props.many', { n: sel.length }) }));
      if (sel.some(inInstance)) panel.appendChild(modeSwitch(sel[0]));
      panel.appendChild(h('p', { class: 'hint', text: t('props.manyHint') }));
      panel.appendChild(constraintWidget(sel));
      panel.appendChild(actionsRow(sel));
      return;
    }
    var r = sel[0];
    var mode = modeFor(r);
    var set = function (props, o) { setProp(r, props, o); };
    var comp = compOf(r);

    // Where it is and where an edit goes.
    var crumbs = [];
    for (var q = r; q; q = q.parent) crumbs.unshift(q.name + (q.item !== undefined && q.item !== null ? ' ' + (q.item + 1) : ''));
    panel.appendChild(h('div', { class: 'crumbs', text: (p.isComponent ? '◇ ' + p.component.name + ' › ' : p.name + ' › ') + crumbs.join(' › ') }));
    var name = h('input', { type: 'text', value: r.name });
    name.addEventListener('input', function () { set({ name: name.value }, { parts: ['layers', 'overlay'] }); });
    panel.appendChild(field(t('props.name'), name));
    panel.appendChild(h('div', { class: 'type', text: typeText(r) }));
    if (inInstance(r) || (r.instance && inInstanceOuter(r))) panel.appendChild(modeSwitch(r));

    // Overrides of this block, and of the whole instance.
    var ov = C.overridden(r);
    if (ov) {
      var props = [];
      ov.forEach(function (o) { props = props.concat(o.props); });
      panel.appendChild(h('div', { class: 'overrides' }, [
        h('span', { class: 'ovdot' }), h('span', { text: t('ov.list', { props: props.join(', ') }) }),
        h('button', { text: t('ov.resetBlock'), onclick: function () { change(function () { ov.forEach(function (o) { C.resetOverride(o.inst, o.key); }); }); status(t('status.reset')); } }),
      ]));
    }
    if (r.instance && !inInstanceOuter(r)) renderInstanceBox(panel, r);
    if (r.content && Object.keys(r.content).length && inInstance(r)) panel.appendChild(h('p', { class: 'hint', text: t('props.content') }));

    // The Go code.
    var code = (r.def && r.def.code) || (comp && r.instance ? comp.code : '');
    if (code) panel.appendChild(field(t('props.code'), h('div', { class: 'code', text: code })));
    var lg = r.def && r.def.lipgloss;
    if (lg) panel.appendChild(field(t('props.lipgloss'), h('div', { class: 'code', text: lg })));

    // Place and size.
    panel.appendChild(h('h2', { text: t('props.place') }));
    var stack = r.parent && r.parent.type === 'container' && r.parent.layout !== 'absolute';
    panel.appendChild(constraintWidget([r]));
    panel.appendChild(field(stack ? t('props.nudge') : t('props.offset'), h('div', { class: 'row' }, [
      h('span', { class: 'axis', text: 'x' }), numberInput(r.x | 0, function (v) { set({ x: Math.round(v) }); }),
      h('span', { class: 'axis', text: 'y' }), numberInput(r.y | 0, function (v) { set({ y: Math.round(v) }); }),
    ]), '', 'x', r));
    if (!stack && (r.anchor === 'leftRight' || r.anchorV === 'topBottom')) {
      panel.appendChild(field(t('props.margins'), h('div', { class: 'row' }, [
        r.anchor === 'leftRight' ? h('span', { class: 'axis', text: t('props.right') }) : null,
        r.anchor === 'leftRight' ? numberInput(r.xr | 0, function (v) { set({ xr: Math.round(v) }); }) : null,
        r.anchorV === 'topBottom' ? h('span', { class: 'axis', text: t('props.bottom') }) : null,
        r.anchorV === 'topBottom' ? numberInput(r.yb | 0, function (v) { set({ yb: Math.round(v) }); }) : null,
      ]), '', 'xr', r));
    }
    panel.appendChild(h('div', { class: 'style-note', text: t('props.drawnAt', { x: r.rect.x, y: r.rect.y, w: r.rect.w, h: r.rect.h }) }));
    panel.appendChild(field(t('props.width'), h('div', { class: 'row' }, [
      select(r.sizeW || 'fit', ['fit', 'fixed', 'fill'], function (v) { set({ sizeW: v, w: r.rect.w }); }),
      numberInput(r.sizeW === 'fixed' ? r.w : r.rect.w, function (v) { set({ sizeW: 'fixed', w: Math.max(0, Math.round(v)) }); }, { min: 0 }),
    ]), '', 'w', r));
    panel.appendChild(field(t('props.height'), h('div', { class: 'row' }, [
      select(r.sizeH || 'fit', ['fit', 'fixed', 'fill'], function (v) { set({ sizeH: v, h: r.rect.h }); }),
      numberInput(r.sizeH === 'fixed' ? r.h : r.rect.h, function (v) { set({ sizeH: 'fixed', h: Math.max(1, Math.round(v)) }); }, { min: 1 }),
    ]), '', 'h', r));

    if (r.type === 'text') {
      panel.appendChild(h('h2', { text: t('props.text') }));
      var ta = h('textarea', { 'data-main': '1', rows: Math.min(Math.max(String(r.text).split('\n').length, 2), 8) });
      ta.value = r.text;
      ta.addEventListener('input', function () { set({ text: ta.value }, { parts: ['canvas', 'overlay'] }); });
      panel.appendChild(field(t('props.textLabel'), ta, '', 'text', r));
      panel.appendChild(h('p', { class: 'hint', text: t('props.markup') }));
      panel.appendChild(field(t('props.style'), styleSelect(r.style, function (v) { set({ style: v }); }), '', 'style', r));
      panel.appendChild(field(t('props.align'), select(r.align || 'left', ['left', 'center', 'right'], function (v) { set({ align: v }); }), '', 'align', r));
      var rep = h('input', { type: 'checkbox', checked: !!r.repeat });
      rep.addEventListener('change', function () { set({ repeat: rep.checked }); });
      panel.appendChild(field(t('props.repeat'), rep, 'inline', 'repeat', r));
      if (C.isGradient(r.style)) panel.appendChild(field(t('props.phase'), numberInput(r.phase || 0, function (v) { set({ phase: v }); }, { step: 0.1 }), '', 'phase', r));
      if (!inInstance(r) || state.mode === 'master') {
        var slot = h('input', { type: 'text', value: r.slot || '', placeholder: t('props.slotHint') });
        slot.addEventListener('input', function () { set({ slot: slot.value }, { parts: [] }); });
        panel.appendChild(field(t('props.slot'), slot));
      }
    }
    if (r.type === 'container') {
      panel.appendChild(h('h2', { text: t('props.container') }));
      if (r.repeat) panel.appendChild(h('p', { class: 'hint', text: t('props.repeats', { n: r.kids.length }) }));
      panel.appendChild(field(t('props.layout'), select(r.layout, ['absolute', 'row', 'column'], function (v) { set({ layout: v }); }), '', 'layout', r));
      if (r.layout !== 'absolute') {
        panel.appendChild(field(t('props.gap'), numberInput(r.gap | 0, function (v) { set({ gap: Math.max(0, Math.round(v)) }); }, { min: 0 }), '', 'gap', r));
        panel.appendChild(field(t('props.justify'), select(r.justify || 'start', ['start', 'center', 'end', 'between'], function (v) { set({ justify: v }); }), '', 'justify', r));
        panel.appendChild(field(t('props.alignItems'), select(r.align || 'start', ['start', 'center', 'end'], function (v) { set({ align: v }); }), '', 'align', r));
      }
      var pad = r.padding || [0, 0, 0, 0];
      panel.appendChild(field(t('props.padding'), h('div', { class: 'row pad' }, [0, 1, 2, 3].map(function (i) {
        return numberInput(pad[i] | 0, function (v) { var np = pad.slice(); np[i] = Math.max(0, Math.round(v)); set({ padding: np }); }, { min: 0, title: ['top', 'right', 'bottom', 'left'][i] });
      })), '', 'padding', r));
      panel.appendChild(field(t('props.border'), select(r.border || 'none', ['none', 'normal', 'rounded', 'thick', 'double'], function (v) { set({ border: v }); }), '', 'border', r));
      if (r.border && r.border !== 'none') panel.appendChild(field(t('props.borderStyle'), styleSelect(r.borderStyle || 'muted', function (v) { set({ borderStyle: v }); }), '', 'borderStyle', r));
      panel.appendChild(field(t('props.fill'), styleSelect(r.fill || '', function (v) { set({ fill: v }); }, true), '', 'fill', r));
      panel.appendChild(h('p', { class: 'hint', text: t('props.fillHint') }));
    }
    if (r.type === 'legacy') panel.appendChild(h('p', { class: 'hint', text: t('props.legacy', { type: r.el && r.el.type }) }));
    panel.appendChild(actionsRow([r]));
  }

  // constraintWidget is the square of the constraints: a toggle on each
  // side pins the selection to that edge of its parent, both opposite
  // sides stretch it, the lines through the middle centre it; the two
  // lists say the same, with scale. A value the selection does not share
  // shows as mixed.
  function constraintWidget(rs) {
    var p = L().place;
    var stacks = rs.map(function (r) { return C.inStack(r) ? r.parent.layout : ''; });
    var hv = C.mixedValue(rs.map(function (r) { return r.anchor || 'left'; }));
    var vv = C.mixedValue(rs.map(function (r) { return r.anchorV || 'top'; }));
    // In a row the stack places blocks along it: only the vertical is
    // theirs; in a column only the horizontal.
    var hOff = stacks.some(function (x) { return x === 'row'; });
    var vOff = stacks.some(function (x) { return x === 'column'; });
    var apply = function (h0, v0) {
      change(function () {
        rs.map(function (r) { return r.path; }).forEach(function (path) {
          var r = rOf(path);
          if (!r) return;
          C.setConstraints(r, h0 || r.anchor || 'left', v0 || r.anchorV || 'top', modeFor(r), p);
          state.L = null;
        });
      }, { parts: ['canvas', 'overlay', 'panel', 'layers'] });
    };
    var hp = hv === 'mixed' ? { start: false, end: false } : C.pins(hv, 'h');
    var vp = vv === 'mixed' ? { start: false, end: false } : C.pins(vv, 'v');
    var side = function (name, on, off, mixed) {
      return h('button', { class: 'cw-side cw-' + name + (on ? ' on' : '') + (mixed ? ' mixed' : ''), disabled: off, title: t('cw.' + name), 'aria-label': t('cw.' + name), 'aria-pressed': on ? 'true' : 'false',
        onclick: function () {
          var axisH = name === 'left' || name === 'right';
          var cur = axisH ? (hv === 'mixed' ? 'left' : hv) : (vv === 'mixed' ? 'top' : vv);
          var next = C.toggleSide(cur, name);
          apply(axisH ? next : null, axisH ? null : next);
        } });
    };
    var mid = function (axis, on, off) {
      return h('button', { class: 'cw-mid cw-mid-' + axis + (on ? ' on' : ''), disabled: off, title: t('cw.center' + axis), 'aria-label': t('cw.center' + axis),
        onclick: function () { apply(axis === 'h' ? 'center' : null, axis === 'v' ? 'center' : null); } });
    };
    var square = h('div', { class: 'cw-box' }, [
      h('div', { class: 'cw-inner' }),
      mid('h', hv === 'center', hOff), mid('v', vv === 'center', vOff),
      side('top', vp.start, vOff, vv === 'mixed'), side('bottom', vp.end, vOff, vv === 'mixed'),
      side('left', hp.start, hOff, hv === 'mixed'), side('right', hp.end, hOff, hv === 'mixed'),
    ]);
    var list = function (axis, value, off) {
      var opts = (axis === 'h' ? C.H_CONSTRAINTS : C.V_CONSTRAINTS).slice();
      var sel = h('select', { disabled: off });
      if (value === 'mixed') sel.appendChild(h('option', { value: 'mixed', text: t('cw.mixed'), selected: true }));
      opts.forEach(function (o) { sel.appendChild(h('option', { value: o, text: t('cw.opt.' + o), selected: o === value })); });
      sel.addEventListener('change', function () { if (sel.value !== 'mixed') apply(axis === 'h' ? sel.value : null, axis === 'v' ? sel.value : null); });
      return sel;
    };
    var one = rs.length === 1 ? rs[0] : null;
    var notes = [];
    if (hOff) notes.push(t('cw.inRow'));
    if (vOff) notes.push(t('cw.inColumn'));
    if (one && !one.parent && !p.isComponent) notes.push(t('cw.inScreen'));
    var why = one && ((one.instance && one.instance.why) || (one.def && one.def.why));
    return h('div', { class: 'cwidget' }, [
      h('h2', { text: t('cw.title') }),
      h('div', { class: 'cw-row' }, [
        square,
        h('div', { class: 'cw-lists' }, [
          field(t('cw.h'), list('h', hv, hOff), '', 'anchor', one),
          field(t('cw.v'), list('v', vv, vOff), '', 'anchorV', one),
        ]),
      ]),
      notes.length ? h('p', { class: 'hint', text: notes.join(' ') }) : null,
      why ? h('p', { class: 'hint why', text: t('cw.broom', { why: why }) }) : null,
    ]);
  }

  function anchorOfGroup(r) {
    for (var q = r.parent; q; q = q.parent) if (!q.parent || q.parent.layout === 'absolute') return q.anchor || 'left';
    return 'left';
  }

  function typeText(r) {
    if (r.instance) { var c = compById(r.comp); return t('type.instance', { name: c ? c.name : r.comp }); }
    var s = t('type.' + r.type);
    if (r.type === 'container') s += ' · ' + optLabel(r.layout);
    return s;
  }

  function actionsRow(rs) {
    var one = rs.length === 1 ? rs[0] : null;
    var btn = function (key, fn, show) { return show === false ? null : h('button', { text: t(key), onclick: fn }); };
    return h('div', { class: 'acts props-acts' }, [
      btn('act.hide', function () { toggleFlag('hidden'); }),
      btn('act.delete', deleteSelected),
      btn('act.addText', function () { addBlock('text'); }, !!one && one.type === 'container'),
      btn('act.addBox', function () { addBlock('box'); }, !!one && one.type === 'container'),
      btn('act.wrap', function () { wrapSelected('absolute'); }),
      btn('act.wrapRow', function () { wrapSelected('row'); }),
      btn('act.unwrap', unwrapSelected, !!one && one.type === 'container' && !one.instance),
      btn('act.component', makeComponentOfSelection, !rs.some(inInstance)),
      btn('act.detach', detachSelected, !!one && !!one.instance && !inInstanceOuter(one)),
    ]);
  }

  function renderInstanceBox(panel, r) {
    var c = compById(r.comp);
    var inst = r.instance;
    var nOv = Object.keys(inst.overrides || {}).length + Object.keys(inst.extra || {}).length;
    panel.appendChild(h('div', { class: 'instance-box' }, [
      h('div', {}, [h('span', { class: 'kind', text: '◇ ' }), t('inst.of', { name: c ? c.name : r.comp })]),
      h('div', { class: 'acts' }, [
        h('button', { text: t('inst.edit'), onclick: function () { editComponent(r.comp); } }),
        h('button', { text: t('inst.resetAll', { n: nOv }), disabled: !nOv, onclick: function () { change(function () { C.resetInstance(inst); }); status(t('status.reset')); } }),
      ]),
    ]));
    // The slots the component exposes: text an instance fills.
    var slots = c ? C.slotsOf(doc(), c) : [];
    if (slots.length) {
      panel.appendChild(h('h2', { text: t('props.slots') }));
      var flat = C.flatten([r]);
      slots.forEach(function (sn) {
        var sr = flat.filter(function (k) { return k.def === sn && (k.item === undefined || k.item === null); })[0];
        if (!sr) return;
        var inp = h('input', { type: 'text', value: C.plainOf(sr.text) === sr.text ? sr.text : sr.text });
        inp.addEventListener('input', function () { change(function () { C.setProps(rOf(sr.path) || sr, { text: inp.value }, 'instance', L().place); }, { coalesce: 'slot:' + sr.path, parts: ['canvas', 'overlay'] }); });
        panel.appendChild(field(sn.slot, inp, '', 'text', sr));
      });
    }
  }

  function renderComponentProps(panel, c) {
    panel.appendChild(h('h2', { text: t('comp.editing') }));
    panel.appendChild(h('p', { class: 'hint', text: t('comp.pageHint') }));
    var name = h('input', { type: 'text', value: c.name });
    name.addEventListener('input', function () { change(function () { c.name = name.value; }, { coalesce: 'cname:' + c.id, parts: ['tabs', 'components'] }); });
    panel.appendChild(field(t('comp.name'), name));
    if (c.code) panel.appendChild(field(t('comp.code'), h('div', { class: 'code', text: c.code })));
    var used = C.usage(doc(), c.id);
    panel.appendChild(field(t('comp.usedOn'), h('div', { class: 'used' }, used.length ? used.map(function (s) { return h('button', { class: 'chip', text: s.name, onclick: function () { switchScreen(s.id); } }); }) : [h('span', { class: 'hint', text: t('comp.usesNone') })])));
    panel.appendChild(h('div', { class: 'acts' }, [
      h('button', { text: t('comp.rename'), onclick: function () { renameComponent(c); } }),
      h('button', { text: t('comp.duplicate'), onclick: function () { var k = null; change(function () { k = C.duplicateComponent(doc(), c); }); if (k) editComponent(k.id); } }),
      c.builtin ? null : h('button', { text: t('comp.delete'), onclick: function () { deleteComponent(c); } }),
      h('button', { text: t('comp.back'), onclick: leaveComponent }),
    ]));
  }

  function renderScreenProps(panel) {
    var s = realScreen(), d = doc();
    panel.appendChild(h('p', { class: 'hint', text: t('props.none') }));
    panel.appendChild(h('h2', { text: t('props.screen') }));
    var name = h('input', { type: 'text', value: s.name });
    name.addEventListener('input', function () { change(function () { s.name = name.value; }, { coalesce: 'sname:' + s.id, parts: ['tabs'] }); });
    panel.appendChild(field(t('screen.name'), name));
    panel.appendChild(field(t('screen.size'), h('div', { class: 'row' }, [
      numberInput(s.cols, function (v) { resize(v, s.rows); }, { min: 10, max: 400 }), h('span', { class: 'times', text: '×' }),
      numberInput(s.rows, function (v) { resize(s.cols, v); }, { min: 5, max: 200 }),
    ])));
    if (s.source) panel.appendChild(field(t('screen.source'), h('div', { class: 'style-note', text: s.source })));
    panel.appendChild(h('h2', { text: t('props.design') }));
    var title = h('input', { type: 'text', value: d.title });
    title.addEventListener('input', function () { change(function () { d.title = title.value; }, { coalesce: 'title', parts: [] }); });
    panel.appendChild(field(t('props.designTitle'), title));
    panel.appendChild(h('h2', { text: t('props.howTo') }));
    panel.appendChild(h('ul', { class: 'howto' }, ['howto.1', 'howto.2', 'howto.3', 'howto.4', 'howto.5'].map(function (k) { return h('li', { text: t(k) }); })));
  }

  // resize changes the size of the screen itself; every block follows its
  // constraints.
  function resize(cols, rows) {
    if (state.comp) return;
    cols = Math.max(10, Math.min(400, Math.round(cols)));
    rows = Math.max(5, Math.min(200, Math.round(rows)));
    var s = realScreen();
    state.previewSize = null;
    change(function () { s.cols = cols; s.rows = rows; }, { coalesce: 'size:' + s.id, parts: null });
  }

  // QUICK are the sizes to preview a screen at: broom's usual ones, and
  // the smallest it draws (internal/shell/shell.go: minWidth, minHeight).
  var QUICK = [[80, 24], [100, 30], [120, 36], [160, 48], [50, 12]];

  // preview draws the screen at another size without changing it: every
  // block follows its constraints. Keep makes it the screen's size.
  function preview(cols, rows) {
    var s = realScreen();
    if (!s || state.comp) return;
    cols = Math.max(10, Math.min(400, Math.round(cols)));
    rows = Math.max(5, Math.min(200, Math.round(rows)));
    state.previewSize = cols === s.cols && rows === s.rows ? null : { cols: cols, rows: rows };
    state.L = null;
    refresh(['canvas', 'overlay', 'panel']);
  }

  function keepPreview() {
    if (!state.previewSize) return;
    var ps = state.previewSize;
    resize(ps.cols, ps.rows);
    zoomFit();
  }

  function renderCanvasBar() {
    var s = place();
    var real = state.comp ? s : realScreen();
    if (document.activeElement !== $('#size-cols')) $('#size-cols').value = real.cols;
    if (document.activeElement !== $('#size-rows')) $('#size-rows').value = real.rows;
    $('#size-cols').disabled = $('#size-rows').disabled = !!state.comp;
    var quick = $('#quick-sizes');
    quick.innerHTML = '';
    if (!state.comp) {
      QUICK.forEach(function (q) {
        var on = s.cols === q[0] && s.rows === q[1];
        quick.appendChild(h('button', { class: on ? 'on' : '', text: q[0] + '×' + q[1], title: q[0] === 50 ? t('preview.smallest') : t('preview.at', { size: q[0] + '×' + q[1] }), onclick: function () { preview(q[0], q[1]); zoomFit(); } }));
      });
    }
    var bar = $('#preview-bar');
    bar.hidden = !state.previewSize || !!state.comp;
    if (!bar.hidden) {
      bar.innerHTML = '';
      bar.appendChild(h('span', { text: t('preview.showing', { size: state.previewSize.cols + '×' + state.previewSize.rows, own: real.cols + '×' + real.rows }) }));
      bar.appendChild(h('button', { text: t('preview.keep'), onclick: keepPreview }));
      bar.appendChild(h('button', { text: t('preview.back', { own: real.cols + '×' + real.rows }), onclick: function () { preview(real.cols, real.rows); zoomFit(); } }));
    }
    $$('#mode-bar button').forEach(function (b) { b.classList.toggle('on', b.dataset.mode === state.mode); });
    var sc = state.scope ? rOf(state.scope) : null;
    var crumbs = $('#scope');
    crumbs.innerHTML = '';
    crumbs.appendChild(h('button', { text: s.isComponent ? '◇ ' + s.component.name : s.name, onclick: function () { state.scope = ''; state.sel = []; refresh(['overlay', 'layers', 'panel', 'canvasbar']); } }));
    var chain = [];
    for (var q = sc; q; q = q.parent) chain.unshift(q);
    chain.forEach(function (q) {
      crumbs.appendChild(h('span', { class: 'sep', text: '›' }));
      crumbs.appendChild(h('button', { text: q.name + (q.item !== undefined && q.item !== null ? ' ' + (q.item + 1) : ''), onclick: function () { state.scope = q.path; state.sel = []; refresh(['overlay', 'layers', 'panel', 'canvasbar']); } }));
    });
  }

  // ---------------------------------------------------------------
  // Comments: pinned to a block (by its path) or a cell.

  function author() { return ($('#author').value || '').trim(); }

  function startDraft(cell, got) {
    var p = L().place;
    if (cell.x < 0 || cell.y < 0 || cell.x >= p.cols || cell.y >= p.rows) return;
    var anchor = got && got.r.type !== 'capture' ? { node: got.r.path } : { x: cell.x, y: cell.y };
    state.draft = { placeId: p.id, anchor: anchor };
    state.activeComment = null;
    setPanel('comments');
    refresh(['overlay', 'comments']);
    var ta = $('#panel-comments .draft textarea');
    if (ta) ta.focus();
  }

  function openComment(id, flash) {
    var found = null;
    places().forEach(function (s) { (s.comments || []).forEach(function (c) { if (c.id === id) found = { s: s, c: c }; }); });
    if (!found) return;
    if (found.s.isComponent) { if (state.comp !== found.s.component.id) { state.comp = found.s.component.id; state.sel = []; state.scope = ''; state.L = null; zoomFit(); } }
    else if (found.s.id !== state.screenId || state.comp) { state.comp = null; state.screenId = found.s.id; state.sel = []; state.scope = ''; state.L = null; zoomFit(); }
    state.activeComment = id;
    var a = found.c.anchor || {};
    if (a.node !== undefined && rOf(a.node)) { state.sel = [a.node]; state.scope = parentPath(rOf(a.node)); }
    if (flash) { state.flashPin = id; setTimeout(function () { if (state.flashPin === id) state.flashPin = null; }, 1900); }
    setPanel('comments');
    refresh();
    var pin = $('.pin[data-comment="' + id + '"]');
    if (pin && pin.scrollIntoView) pin.scrollIntoView({ block: 'center', inline: 'center', behavior: 'smooth' });
  }

  function anchorLabel(s, c) {
    var a = c.anchor || {};
    if (a.node !== undefined) {
      var r = s === L().place || (s.id === L().place.id) ? rOf(a.node) : null;
      return r ? t('comments.onElement', { name: r.name }) : t('comments.onPath', { path: a.node });
    }
    return t('comments.onCell', { x: a.x, y: a.y });
  }

  function when(iso) { try { return new Date(iso).toLocaleString(I.lang(), { dateStyle: 'short', timeStyle: 'short' }); } catch (e) { return iso; } }

  function renderComments() {
    var panel = $('#panel-comments');
    panel.innerHTML = '';
    var open = 0;
    places().forEach(function (s) { (s.comments || []).forEach(function (c) { if (!c.resolved) open++; }); });
    $('#comment-count').textContent = open ? String(open) : '';
    var filters = h('div', { class: 'filters' });
    [['open', 'comments.open'], ['resolved', 'comments.resolved'], ['all', 'comments.all']].forEach(function (f) {
      filters.appendChild(h('button', { class: state.commentFilter === f[0] ? 'on' : '', text: t(f[1]), onclick: function () { state.commentFilter = f[0]; refresh(['comments', 'overlay']); } }));
    });
    var all = h('input', { type: 'checkbox', checked: state.allScreens });
    all.addEventListener('change', function () { state.allScreens = all.checked; renderComments(); });
    filters.appendChild(h('label', {}, [all, t('comments.allScreens')]));
    panel.appendChild(filters);
    if (!author()) panel.appendChild(h('div', { class: 'notice', text: t('comments.needName') }));
    var cur = L().place;
    if (state.draft && state.draft.placeId === cur.id) {
      var ta = h('textarea', { placeholder: t('comments.write') });
      var post = function () {
        var text = ta.value.trim();
        if (!text) return;
        if (!author()) { $('#author').focus(); renderComments(); return; }
        var draft = state.draft;
        var c = { id: C.uid('c'), anchor: draft.anchor, resolved: false, thread: [{ id: C.uid('m'), author: author(), text: text, at: new Date().toISOString() }] };
        state.draft = null;
        state.activeComment = c.id;
        change(function () { placeComments(place()).push(c); });
      };
      ta.addEventListener('keydown', function (e) { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) post(); if (e.key === 'Escape') { state.draft = null; refresh(['overlay', 'comments']); } });
      panel.appendChild(h('div', { class: 'thread draft active' }, [
        h('div', { class: 'where' }, [h('span', { class: 'badge', text: '+' }), anchorLabel(cur, state.draft)]),
        ta,
        h('div', { class: 'acts' }, [h('button', { class: 'on', text: t('comments.send'), onclick: post }), h('button', { text: t('comments.cancel'), onclick: function () { state.draft = null; refresh(['overlay', 'comments']); } })]),
      ]));
    }
    var shown = 0;
    places().forEach(function (s) {
      if (!state.allScreens && s.id !== cur.id) return;
      (s.comments || []).forEach(function (c, i) {
        if (state.commentFilter === 'open' && c.resolved) return;
        if (state.commentFilter === 'resolved' && !c.resolved) return;
        shown++;
        var reply = h('textarea', { placeholder: t('comments.reply') });
        var sendReply = function () {
          var text = reply.value.trim();
          if (!text) return;
          if (!author()) { $('#author').focus(); return; }
          change(function () { c.thread.push({ id: C.uid('m'), author: author(), text: text, at: new Date().toISOString() }); });
        };
        reply.addEventListener('keydown', function (e) { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) sendReply(); });
        reply.addEventListener('click', function (e) { e.stopPropagation(); });
        var box = h('div', { class: 'thread' + (c.resolved ? ' resolved' : '') + (state.activeComment === c.id ? ' active' : ''), 'data-thread': c.id }, [
          h('div', { class: 'where' }, [h('span', { class: 'badge', text: String(i + 1) }), h('span', { text: anchorLabel(s, c) }), state.allScreens ? h('span', { class: 'screen-tag', text: '· ' + (s.isComponent ? t('comments.onComponent', { name: s.component.name }) : s.name) }) : null]),
        ].concat(c.thread.map(function (m) { return h('div', { class: 'msg' }, [h('span', { class: 'who', text: m.author || t('comments.someone') }), h('span', { class: 'when', text: when(m.at) }), h('div', { class: 'text', text: m.text })]); })).concat([
          state.activeComment === c.id ? reply : null,
          h('div', { class: 'acts' }, [
            state.activeComment === c.id ? h('button', { text: t('comments.sendReply'), onclick: function (e) { e.stopPropagation(); sendReply(); } }) : null,
            h('button', { text: t(c.resolved ? 'comments.reopen' : 'comments.resolve'), onclick: function (e) { e.stopPropagation(); change(function () { c.resolved = !c.resolved; }); } }),
            h('button', { text: t('comments.delete'), onclick: function (e) { e.stopPropagation(); change(function () { var list = s.isComponent ? s.component.comments : s.comments; list.splice(list.indexOf(c), 1); }); } }),
          ]),
        ]));
        box.addEventListener('click', function () { if (state.activeComment !== c.id) openComment(c.id, true); });
        panel.appendChild(box);
      });
    });
    if (!shown && !state.draft) panel.appendChild(h('p', { class: 'hint', text: t('comments.empty') }));
  }

  // ---------------------------------------------------------------
  // Panels, zoom, refresh.

  function setPanel(p) {
    state.panel = p;
    $$('.panel-tabs button').forEach(function (b) { b.classList.toggle('on', b.dataset.panel === p); });
    $('#panel-props').classList.toggle('on', p === 'props');
    $('#panel-comments').classList.toggle('on', p === 'comments');
  }

  function setZoom(z) {
    state.zoom = Math.max(0.3, Math.min(4, Math.round(z * 20) / 20));
    $('#zoom-label').textContent = Math.round(state.zoom * 100) + '%';
    refresh(['canvas', 'overlay']);
  }

  function zoomFit() {
    var vp = $('#viewport');
    var p = place();
    if (!p || !vp.clientWidth) return;
    var z = Math.min((vp.clientWidth - 64) / (p.cols * CW), (vp.clientHeight - 64) / (p.rows * CH));
    setZoom(Math.min(Math.max(z, 0.3), 3));
  }

  function refresh(parts) {
    if (!state.doc) return;
    var all = !parts;
    var has = function (p) { return all || parts.indexOf(p) >= 0; };
    if (has('canvas') || all || !state.L) drawCanvas();
    if (has('tabs')) renderTabs();
    if (has('overlay')) renderOverlay();
    if (has('layers')) renderLayers();
    if (has('components')) renderComponents();
    else if (has('panel')) { markTabs(); $$('#components li').forEach(function (li) { li.classList.toggle('lit', li.dataset.comp === litComp()); }); }
    if (has('panel')) renderProps();
    if (has('comments') || all) renderComments();
    renderCanvasBar();
    $('[data-action=undo]').disabled = !history.undo.length;
    $('[data-action=redo]').disabled = !history.redo.length;
    $('#theme-button').textContent = t(doc().theme === 'light' ? 'theme.light' : 'theme.dark');
    $$('.tool').forEach(function (b) { b.classList.toggle('on', b.dataset.tool === state.tool); });
    $('#stage').classList.toggle('commenting', state.tool === 'comment');
    $('#stage').classList.toggle('mode-instance', state.mode === 'instance');
    if (all) renderNotice();
    setSaveStatus();
  }

  function applyLanguage() {
    document.documentElement.lang = I.lang();
    $$('[data-t]').forEach(function (el) { el.textContent = t(el.dataset.t); });
    $$('[data-title]').forEach(function (el) { el.title = t(el.dataset.title); });
    $('#author').placeholder = t('author.placeholder');
    $('#lang-button').textContent = t('lang.switch');
    renderShipped();
    refresh();
  }

  function renderShipped() {
    var box = $('#shipped-list');
    box.innerHTML = '';
    (window.BROOM_CAPTURES || []).forEach(function (cap) { box.appendChild(h('button', { text: cap.name, onclick: function () { closeMenus(); importShipped(cap); } })); });
  }

  function closeMenus() { $$('.menu').forEach(function (m) { m.classList.remove('open'); }); }

  // ---------------------------------------------------------------
  // Export.

  function exportBrief() {
    var name = slug(doc().title) + '-brief.md';
    download(name, new Blob([C.brief(doc())], { type: 'text/markdown' }));
    status(t('status.exported', { name: name }));
  }

  function exportTree() {
    var name = slug(doc().title) + '-tree.json';
    download(name, new Blob([JSON.stringify(C.exportTree(doc()), null, 1)], { type: 'application/json' }));
    status(t('status.exported', { name: name }));
  }

  function exportPNG() {
    var lay = L();
    var p = lay.place;
    var scale = 2;
    var canvas = document.createElement('canvas');
    canvas.width = Math.round(p.cols * CW * scale);
    canvas.height = Math.round(p.rows * CH * scale);
    drawGrid(canvas.getContext('2d'), lay.grid, scale, doc().theme);
    var name = slug(p.name || (p.component && p.component.name)) + '.png';
    canvas.toBlob(function (blob) { download(name, blob); status(t('status.exported', { name: name })); });
  }

  // ---------------------------------------------------------------
  // Today's broom.

  function laterKey() { return C.shippedBase() + '|' + (doc().created || ''); }

  function renderNotice() {
    var later = null;
    try { later = localStorage.getItem(LATER); } catch (e) { /* private mode */ }
    $('#update-notice').hidden = !C.outdated(doc()) || later === laterKey();
  }

  function updateToBroom() {
    var res = C.update(doc());
    change(function () {
      var d = doc(), u = res.doc;
      d.base = u.base;
      d.components = u.components;
      d.screens = u.screens;
      d.assets = Object.assign({}, d.assets, u.assets);
      state.comp = null;
      state.sel = [];
      state.scope = '';
      state.draft = null;
      state.activeComment = null;
      if (!d.screens.some(function (s) { return s.id === state.screenId; })) state.screenId = d.screens[0].id;
    });
    zoomFit();
    status(t('status.updated', res.report));
  }

  // ---------------------------------------------------------------
  // Commands and keys.

  function act(action) {
    closeMenus();
    switch (action) {
      case 'update-broom': updateToBroom(); break;
      case 'update-later': try { localStorage.setItem(LATER, laterKey()); } catch (e) { /* private mode */ } renderNotice(); break;
      case 'new-broom': setDoc(fromBroom()); state.fileHandle = null; state.fileName = null; touched(); break;
      case 'new-blank': setDoc(blankDoc()); state.fileHandle = null; state.fileName = null; touched(); break;
      case 'open': open(); break;
      case 'save': save(); break;
      case 'save-as': saveAs(); break;
      case 'import-file': $('#file-import').click(); break;
      case 'export-brief': exportBrief(); break;
      case 'export-tree': exportTree(); break;
      case 'export-png': exportPNG(); break;
      case 'undo': undo(); break;
      case 'redo': redo(); break;
      case 'theme': change(function () { doc().theme = doc().theme === 'light' ? 'dark' : 'light'; }); break;
      case 'lang': I.set(I.lang() === 'ru' ? 'en' : 'ru'); applyLanguage(); break;
      case 'zoom-in': setZoom(state.zoom + 0.1); break;
      case 'zoom-out': setZoom(state.zoom - 0.1); break;
      case 'zoom-fit': zoomFit(); break;
      case 'add-text': addBlock('text'); break;
      case 'add-box': addBlock('box'); break;
      case 'add-row': addBlock('row'); break;
      case 'add-column': addBlock('column'); break;
      case 'wrap': wrapSelected('absolute'); break;
      case 'unwrap': unwrapSelected(); break;
      case 'duplicate': duplicateSelected(); break;
      case 'copy': copySelection(); break;
      case 'cut': cutSelection(); break;
      case 'paste': pasteStored(); break;
      case 'delete': deleteSelected(); break;
      case 'component': makeComponentOfSelection(); break;
      case 'detach': detachSelected(); break;
      case 'reset': resetSelected(); break;
      case 'hide': toggleFlag('hidden'); break;
      case 'lock': toggleFlag('locked'); break;
    }
  }

  function onKey(e) {
    var tag = (e.target.tagName || '').toLowerCase();
    var typing = tag === 'input' || tag === 'textarea' || tag === 'select';
    var mod = e.metaKey || e.ctrlKey;
    var k = e.key;
    if (mod && (k === 's' || k === 'S')) { e.preventDefault(); if (e.shiftKey) saveAs(); else save(); return; }
    if (mod && k === 'o') { e.preventDefault(); open(); return; }
    if (typing) return;
    if (mod && (k === 'z' || k === 'Z')) { e.preventDefault(); if (e.shiftKey) redo(); else undo(); return; }
    if (mod && k === 'y') { e.preventDefault(); redo(); return; }
    if (mod && k === 'd') { e.preventDefault(); duplicateSelected(); return; }
    // ⌘C, ⌘X and ⌘V come as the copy, cut and paste events (bind); where
    // a browser sends none (nothing of the page's own text is selected),
    // they act a moment later all the same.
    if (mod && !e.shiftKey && !e.altKey && (k === 'c' || k === 'x' || k === 'v') && !pageTextSelected()) {
      clip.pending = k;
      setTimeout(function () {
        if (clip.pending !== k) return;
        clip.pending = null;
        if (k === 'c') copySelection(); else if (k === 'x') cutSelection(); else pasteStored();
      }, 60);
      return;
    }
    if (mod && e.altKey && e.code === 'KeyK') { e.preventDefault(); makeComponentOfSelection(); return; }
    if (mod && e.altKey && e.code === 'KeyB') { e.preventDefault(); detachSelected(); return; }
    if (mod && e.altKey && e.code === 'KeyG') { e.preventDefault(); wrapSelected('row'); return; }
    if (mod && (k === 'g' || k === 'G')) { e.preventDefault(); if (e.shiftKey) unwrapSelected(); else wrapSelected('absolute'); return; }
    if (mod && k === 'a') {
      e.preventDefault();
      state.sel = L().flat.filter(function (r) { return parentPath(r) === state.scope && pickable(r); }).map(function (r) { return r.path; });
      refresh(['overlay', 'layers', 'panel']);
      return;
    }
    if (mod) return;
    if (k === 'Escape') {
      if (state.draft) { state.draft = null; refresh(['overlay', 'comments']); return; }
      if (state.sel.length) {
        // Out one level: the container the selection is in.
        var r = selected()[0];
        var up = r && r.parent ? r.parent : null;
        state.sel = up ? [up.path] : [];
        state.scope = up ? parentPath(up) : '';
      } else if (state.scope) {
        var sc = rOf(state.scope);
        state.sel = sc ? [sc.path] : [];
        state.scope = sc ? parentPath(sc) : '';
      } else if (state.comp) { leaveComponent(); return; }
      state.tool = 'select';
      refresh(['overlay', 'layers', 'panel']);
      return;
    }
    if (k === 'Enter') {
      var cur = selected()[0];
      if (cur && cur.kids && cur.kids.length) { state.scope = cur.path; state.sel = [cur.kids[0].path]; refresh(['overlay', 'layers', 'panel']); e.preventDefault(); }
      else if (cur && cur.type === 'text') { var ta = $('#panel-props textarea[data-main]'); if (ta) { e.preventDefault(); ta.focus(); ta.select(); } }
      return;
    }
    if (k === 'Delete' || k === 'Backspace') { e.preventDefault(); deleteSelected(); return; }
    var step = e.shiftKey ? 5 : 1;
    if (k === 'ArrowLeft') { e.preventDefault(); nudge(-step, 0); return; }
    if (k === 'ArrowRight') { e.preventDefault(); nudge(step, 0); return; }
    if (k === 'ArrowUp') { e.preventDefault(); nudge(0, -step); return; }
    if (k === 'ArrowDown') { e.preventDefault(); nudge(0, step); return; }
    if (k === 'c' || k === 'C') { state.tool = state.tool === 'comment' ? 'select' : 'comment'; refresh(['overlay']); return; }
    if (k === 'v' || k === 'V') { state.tool = 'select'; refresh(['overlay']); return; }
    if (k === 'm' || k === 'M') { setMode(state.mode === 'master' ? 'instance' : 'master'); return; }
    if (k === 't' || k === 'T') { addBlock('text'); return; }
    if (k === 'h' || k === 'H') { toggleFlag('hidden'); return; }
    if (k === '+' || k === '=') { setZoom(state.zoom + 0.1); return; }
    if (k === '-') { setZoom(state.zoom - 0.1); return; }
    if (k === '0') zoomFit();
  }

  function bind() {
    document.addEventListener('keydown', onKey);
    document.addEventListener('copy', function (e) { if (typingIn(e.target) || typingIn(document.activeElement) || pageTextSelected()) return; clip.pending = null; copySelection(e); });
    document.addEventListener('cut', function (e) { if (typingIn(e.target) || typingIn(document.activeElement) || pageTextSelected()) return; clip.pending = null; if (state.sel.length) cutSelection(e); });
    document.addEventListener('paste', function (e) {
      if (typingIn(e.target) || typingIn(document.activeElement)) return;
      clip.pending = null;
      var text = e.clipboardData ? e.clipboardData.getData('text/plain') : '';
      e.preventDefault();
      pasteText(text || storedClip());
    });
    document.addEventListener('pointerdown', function (e) { if (!e.target.closest('#ctx-menu')) closeContext(); }, true);
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && $('#ctx-menu')) { closeContext(); e.stopImmediatePropagation(); } }, true);
    window.addEventListener('blur', closeContext);
    $('#overlay').addEventListener('contextmenu', function (e) {
      e.preventDefault();
      var got = hit(cellAt(e));
      if (got && state.sel.indexOf(got.r.path) < 0) { state.sel = [got.r.path]; state.scope = got.scope; refresh(['overlay', 'layers', 'panel']); }
      openContext(e.clientX, e.clientY);
    });
    $$('[data-action]').forEach(function (b) { b.addEventListener('click', function () { act(b.dataset.action); }); });
    $$('[data-mode]').forEach(function (b) { b.addEventListener('click', function () { setMode(b.dataset.mode); }); });
    $$('.tool').forEach(function (b) { b.addEventListener('click', function () { state.tool = b.dataset.tool; refresh(['overlay']); }); });
    $$('.panel-tabs button').forEach(function (b) { b.addEventListener('click', function () { setPanel(b.dataset.panel); }); });
    $$('.menu-button').forEach(function (b) {
      b.addEventListener('click', function (e) { e.stopPropagation(); var m = b.parentNode, was = m.classList.contains('open'); closeMenus(); if (!was) m.classList.add('open'); });
    });
    document.addEventListener('click', function (e) { if (!e.target.closest('.menu')) closeMenus(); });
    var ov = $('#overlay');
    ov.addEventListener('pointerdown', onPointerDown);
    // A double click goes in: the mouse counts the clicks (detail), so a
    // click soon followed by a drag stays a drag.
    ov.addEventListener('mousedown', function (evt) {
      if (evt.button !== 0 || evt.detail < 2 || state.tool !== 'select' || evt.shiftKey) return;
      if (evt.target.dataset.handle || evt.target.dataset.frame || evt.target.dataset.comment) return;
      state.gesture = null;
      onDoubleClick(evt);
    });
    ov.addEventListener('pointermove', onPointerMove);
    ov.addEventListener('pointerup', onPointerUp);
    ov.addEventListener('pointercancel', onPointerUp);
    ov.addEventListener('pointerleave', function () { if (state.hover && !state.gesture) { state.hover = null; renderOverlay(); } $('#status-cell').textContent = ''; });
    var stage = $('#stage');
    stage.addEventListener('dragover', function (e) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; });
    stage.addEventListener('drop', function (e) {
      var data = e.dataTransfer.getData('text/plain') || '';
      if (data.indexOf('comp:') === 0) { e.preventDefault(); addInstance(data.slice(5), cellAt(e)); }
    });
    $('#author').addEventListener('input', function () { try { localStorage.setItem(AUTHOR, author()); } catch (e) { /* private mode */ } renderComments(); });
    $('#file-open').addEventListener('change', function (e) { var f = e.target.files[0]; if (!f) return; f.text().then(function (text) { loadText(text, f.name, null); }); e.target.value = ''; });
    $('#file-import').addEventListener('change', function (e) { var f = e.target.files[0]; if (!f) return; f.text().then(function (text) { importText(text, f.name); }); e.target.value = ''; });
    $('#size-cols').addEventListener('change', function () { resize(+$('#size-cols').value, realScreen().rows); });
    $('#size-rows').addEventListener('change', function () { resize(realScreen().cols, +$('#size-rows').value); });
    window.addEventListener('resize', function () { zoomFit(); });
    window.addEventListener('beforeunload', function () { clearTimeout(autosaveTimer); autosave(); });
  }

  // ---------------------------------------------------------------
  // Start: the design of last time (of any older version too, brought
  // up to this one, its old text kept aside), or broom's screens.

  function start() {
    I.init();
    measureCell();
    try { $('#author').value = localStorage.getItem(AUTHOR) || ''; } catch (e) { /* private mode */ }
    try { state.mode = localStorage.getItem(MODE) === 'instance' ? 'instance' : 'master'; } catch (e) { /* private mode */ }
    bind();
    var restored = false, migrated = null;
    try {
      var saved = localStorage.getItem(STORE);
      if (saved) {
        var old = JSON.parse(saved);
        if (old && old.version < C.VERSION) {
          // Keep the old design as it was, before anything is written over it.
          if (!localStorage.getItem(BACKUP)) localStorage.setItem(BACKUP, saved);
        }
        state.doc = C.load(saved);
        migrated = state.doc.migrated || null;
        restored = true;
      }
    } catch (e) {
      state.doc = null;
      status(t('status.loadFailed', { error: e.message }));
    }
    if (!state.doc) state.doc = fromBroom();
    state.screenId = state.doc.screens[0].id;
    try {
      var last = localStorage.getItem(SCREEN);
      if (restored && state.doc.screens.some(function (x) { return x.id === last; })) state.screenId = last;
    } catch (e) { /* private mode */ }
    setPanel('props');
    applyLanguage();
    zoomFit();
    if (migrated) { autosave(); status(t('status.migratedAutosave', migrated)); }
    else if (restored) status(t('status.restored'));
    else autosave();
    window.BroomDesigner = {
      state: state, history: history, change: change, refresh: refresh, act: act, importText: importText, loadText: loadText, fileText: fileText,
      updateToBroom: updateToBroom, editComponent: editComponent, leaveComponent: leaveComponent, addInstance: addInstance, switchScreen: switchScreen,
      place: place, layout: layout, undo: undo, redo: redo, setMode: setMode, cell: function () { return { w: CW, h: CH }; },
      brief: function () { return C.brief(doc()); }, tree: function () { return C.exportTree(doc()); },
    };
  }

  start();
})();
