// The page of the screen designer: the canvas, the panels, the mouse
// and the keys, undo, comments, files. The model is core.js.
(function () {
  'use strict';

  var C = window.BroomCore;
  var I = window.BroomI18n;
  var t = I.t;

  var STORE = 'broom-designer.doc';
  var AUTHOR = 'broom-designer.author';
  var SCREEN = 'broom-designer.screen';
  var LATER = 'broom-designer.update-later';
  // The size of a cell at 100%: a terminal's, about twice as high as wide.
  var CW = 9, CH = 18, FONT = 14;
  var FONTS = 'Menlo, "SF Mono", Monaco, "Cascadia Mono", Consolas, "DejaVu Sans Mono", monospace';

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

  // ---------------------------------------------------------------
  // State.

  var state = {
    doc: null,
    screenId: null,
    sel: [],
    tool: 'select',
    zoom: 1,
    preview: false,
    fileHandle: null,
    fileName: null,
    savedFile: true,
    panel: 'props',
    activeComment: null,
    draft: null,
    commentFilter: 'open',
    allScreens: false,
    hoverCell: null,
    hoverId: null,
    gesture: null,
    flashPin: null,
    // comp is the parent being edited: the canvas shows it instead of a
    // screen. hoverComp is the one the pointer is over in Components.
    comp: null,
    hoverComp: null,
  };
  var history = { undo: [], redo: [], last: null };

  function doc() { return state.doc; }
  function lib() { return doc().components; }
  function compById(id) { return lib().filter(function (c) { return c.id === id; })[0] || null; }

  // compScreen is a parent as a screen, for the canvas and the panels:
  // its parts are the elements, its box the screen, its comments the
  // screen's. What is changed on it is changed on the parent.
  function compScreen(c) {
    var s = { id: 'comp:' + c.id, isComponent: true, component: c };
    var prop = function (k, get, set) { Object.defineProperty(s, k, { enumerable: true, get: get, set: set }); };
    prop('elements', function () { return c.parts; }, function (v) { c.parts = v; });
    prop('comments', function () { return c.comments || (c.comments = []); }, function (v) { c.comments = v; });
    prop('cols', function () { return c.w; }, function (v) { c.w = v; });
    prop('rows', function () { return c.h; }, function (v) { c.h = v; });
    prop('name', function () { return c.name; }, function (v) { c.name = v; });
    return s;
  }

  function screen() {
    var d = doc();
    if (state.comp) {
      var c = compById(state.comp);
      if (c) return compScreen(c);
      state.comp = null;
    }
    return d.screens.filter(function (s) { return s.id === state.screenId; })[0] || d.screens[0];
  }

  // places are where comments live: the screens, then the parents.
  function places() { return doc().screens.concat(lib().map(compScreen)); }
  function byId(id, s) { return ((s || screen()).elements.filter(function (e) { return e.id === id; })[0]) || null; }
  function selected() { return state.sel.map(function (id) { return byId(id); }).filter(Boolean); }

  // ---------------------------------------------------------------
  // Undo: every change is a snapshot of the design before it. The
  // captures (assets) never change, so they stay out of it.

  function snapshot() {
    var d = doc();
    return JSON.stringify({ title: d.title, theme: d.theme, created: d.created, modified: d.modified, base: d.base, components: d.components, screens: d.screens });
  }

  function restore(snap) {
    var o = JSON.parse(snap);
    var d = doc();
    d.title = o.title; d.theme = o.theme; d.created = o.created; d.modified = o.modified; d.base = o.base; d.screens = o.screens; d.components = o.components;
    if (state.comp && !compById(state.comp)) state.comp = null;
    if (!d.screens.some(function (s) { return s.id === state.screenId; })) state.screenId = d.screens[0].id;
    state.sel = state.sel.filter(function (id) { return byId(id); });
  }

  // change runs fn as one step that undo takes back. Steps with the
  // same coalesce key close together (typing, nudging) are one step.
  function change(fn, opts) {
    opts = opts || {};
    var before = snapshot();
    fn();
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
    d.screens.forEach(function (s) { s.elements.forEach(function (e) { if (e.type === 'capture') used[e.props.asset] = true; }); });
    // Undo may bring back a screen whose capture is gone from the file;
    // keep what history still names.
    history.undo.concat(history.redo).forEach(function (snap) {
      var m = snap.match(/"asset":"([^"]+)"/g) || [];
      m.forEach(function (x) { used[x.slice(9, -1)] = true; });
    });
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
    if (state.fileName) el.textContent = state.savedFile ? t('status.savedFile', { name: state.fileName }) : t('status.saved') + ' · ' + t('status.unsaved');
    else el.textContent = t('status.saved') + ' · ' + t('status.unsaved');
  }

  var statusTimer = null;
  function status(msg) {
    var el = $('#status-msg');
    el.textContent = msg;
    clearTimeout(statusTimer);
    statusTimer = setTimeout(function () { el.textContent = ''; }, 6000);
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
      } catch (e) {
        if (e && e.name === 'AbortError') return;
      }
    }
    download(name, new Blob([fileText()], { type: 'application/json' }));
    state.fileName = name;
    state.savedFile = true;
    setSaveStatus();
    status(t('status.exported', { name: name }));
  }

  async function save() {
    if (state.fileHandle) {
      try { await writeHandle(state.fileHandle); return; } catch (e) { /* fall through to a new file */ }
    }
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
      status(t('status.opened', { name: name }));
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
      } catch (e) {
        if (e && e.name === 'AbortError') return;
      }
    }
    $('#file-open').click();
  }

  function setDoc(d) {
    state.doc = d;
    state.screenId = d.screens[0] ? d.screens[0].id : null;
    state.comp = null;
    state.sel = [];
    state.draft = null;
    state.activeComment = null;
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

  // importText adds a captured screen from a file, as tmux writes one
  // (with or without its colors).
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
      state.sel = [];
    });
    zoomFit();
    status(t('status.imported', { name: fileName }));
  }

  function importShipped(cap) {
    change(function () {
      var s = C.importCapture(doc(), cap);
      doc().screens.push(s);
      state.screenId = s.id;
      state.sel = [];
    });
    zoomFit();
    status(t('status.imported', { name: cap.name }));
  }

  // ---------------------------------------------------------------
  // Drawing the grid: block and box characters are drawn as shapes, so
  // that big digits, bars and frames join up as in a terminal.

  var QUADS = { '█': 15, '▀': 3, '▄': 12, '▌': 5, '▐': 10, '▜': 11, '▛': 7, '▙': 13, '▟': 14, '▖': 4, '▗': 8, '▘': 1, '▝': 2, '▚': 9, '▞': 6 };
  // Lines: left, right, up, down; 1 light, 2 heavy, 3 double.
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
      var hw = w / 2, hh = hgt / 2;
      if (q & 1) ctx.fillRect(x, y, Math.ceil(hw), Math.ceil(hh));
      if (q & 2) ctx.fillRect(x + Math.floor(hw), y, Math.ceil(hw), Math.ceil(hh));
      if (q & 4) ctx.fillRect(x, y + Math.floor(hh), Math.ceil(hw), Math.ceil(hh));
      if (q & 8) ctx.fillRect(x + Math.floor(hw), y + Math.floor(hh), Math.ceil(hw), Math.ceil(hh));
      return;
    }
    if (ch === '▔') { ctx.fillRect(x, y, w, Math.max(1, Math.round(hgt / 8))); return; }
    var left = '▏▎▍▌▋▊▉'.indexOf(ch);
    if (left >= 0) { ctx.fillRect(x, y, Math.max(1, Math.round(w * (left + 1) / 8)), hgt); return; }
    if (ch === '▁') { var b = Math.max(1, Math.round(hgt / 8)); ctx.fillRect(x, y + hgt - b, w, b); return; }
    var light = Math.max(1, Math.round(s)), heavy = Math.max(2, Math.round(s * 2.4));
    var L = LINES[ch];
    var cx = Math.round(x + w / 2), cy = Math.round(y + hgt / 2);
    if (L) {
      var seg = function (weight, x0, y0, x1, y1, horizontal) {
        if (!weight) return;
        var th = weight === 2 ? heavy : light;
        if (weight === 3) {
          var off = light + 1;
          if (horizontal) { ctx.fillRect(Math.min(x0, x1), cy - off - Math.floor(light / 2), Math.abs(x1 - x0), light); ctx.fillRect(Math.min(x0, x1), cy + off - Math.floor(light / 2), Math.abs(x1 - x0), light); }
          else { ctx.fillRect(cx - off - Math.floor(light / 2), Math.min(y0, y1), light, Math.abs(y1 - y0)); ctx.fillRect(cx + off - Math.floor(light / 2), Math.min(y0, y1), light, Math.abs(y1 - y0)); }
          return;
        }
        if (horizontal) ctx.fillRect(Math.min(x0, x1), cy - Math.floor(th / 2), Math.abs(x1 - x0), th);
        else ctx.fillRect(cx - Math.floor(th / 2), Math.min(y0, y1), th, Math.abs(y1 - y0));
      };
      var ext = function (wgt) { return wgt === 2 ? Math.ceil(heavy / 2) : wgt === 3 ? light + 1 + light : Math.ceil(light / 2); };
      seg(L[0], x, cy, cx + ext(Math.max(L[2], L[3])), cy, true);
      seg(L[1], cx - ext(Math.max(L[2], L[3])), cy, x + w, cy, true);
      seg(L[2], cx, y, cx, cy + ext(Math.max(L[0], L[1])), false);
      seg(L[3], cx, cy - ext(Math.max(L[0], L[1])), cx, y + hgt, false);
      return;
    }
    var R = ROUND[ch];
    if (R) {
      ctx.save();
      ctx.lineWidth = light;
      ctx.strokeStyle = ctx.fillStyle;
      ctx.beginPath();
      var ex = R[0] ? x : x + w, ey = R[1] ? y + hgt : y;
      ctx.moveTo(ex, cy);
      ctx.arcTo(cx, cy, cx, ey, Math.min(w, hgt) / 2);
      ctx.lineTo(cx, ey);
      ctx.stroke();
      ctx.restore();
      return;
    }
    if (ch === '╲' || ch === '╱') {
      ctx.save();
      ctx.lineWidth = bold ? heavy * 0.8 : light;
      ctx.strokeStyle = ctx.fillStyle;
      ctx.beginPath();
      if (ch === '╲') { ctx.moveTo(x, y); ctx.lineTo(x + w, y + hgt); } else { ctx.moveTo(x, y + hgt); ctx.lineTo(x + w, y); }
      ctx.stroke();
      ctx.restore();
      return;
    }
    ctx.fillText(ch, x, cy + s * 0.5, w * 1.05);
  }

  // drawGrid paints a grid into a 2D context at scale s (device pixels
  // per CSS pixel times the zoom).
  function drawGrid(ctx, grid, s, mode) {
    var cw = CW * s, ch = CH * s;
    var ground = C.GROUND[mode];
    var text = C.palette(mode).colors.text;
    ctx.fillStyle = ground;
    ctx.fillRect(0, 0, grid.cols * cw, grid.rows * ch);
    ctx.textBaseline = 'middle';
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
        ctx.globalAlpha = c.dim ? 0.45 : 1;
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

  // ---------------------------------------------------------------
  // Preview: the main motions of broom, played on a copy of the screen.

  var previewState = { start: 0, rows: {}, last: 0, frame: null };

  function previewScreen(s, now) {
    var secs = (now - previewState.start) / 1000;
    var dt = Math.min((now - (previewState.last || now)) / 1000, 0.1);
    previewState.last = now;
    var copy = C.clone(s);
    // Instances play as what they draw.
    copy.elements = C.expand(copy.elements, lib());
    copy.elements.forEach(function (el) {
      var p = el.props;
      if (el.type === 'tree' && (p.items || '').split('\n').length > 1) {
        var rowsN = Math.min((p.items || '').split('\n').length, el.h);
        var per = 2 * (rowsN - 1), stp = Math.floor(secs / 0.75) % per;
        var goal = stp < rowsN ? stp : per - stp;
        var gl = previewState.rows[el.id] || (previewState.rows[el.id] = { pos: +p.cursor || 0 });
        gl.pos += (goal - gl.pos) * (1 - Math.exp(-dt * 14));
        p.cursor = Math.min(Math.max(Math.round(gl.pos), 0), rowsN - 1);
      }
      if (el.type === 'list' && p.cursorStyle !== 'none') {
        var lines = (p.items || '').split('\n');
        // In a menu the lines indented under an item are its description:
        // the cursor goes from item to item, and the description is
        // shown, in the band, for the item it is under.
        var menu = p.cursorStyle === 'pill';
        var isDesc = function (l, i) { return menu && i > 0 && /^ {4}/.test(l); };
        var entries = [];
        lines.forEach(function (l, i) { if (!isDesc(l, i)) entries.push(i); });
        var n = entries.length;
        if (n < 2) return;
        // The cursor walks down and back up; its band glides there on a
        // spring (ui.Glide), a row at a time as a terminal can.
        var period = 2 * (n - 1), step = Math.floor(secs / 0.75) % period;
        var target = step < n ? step : period - step;
        var st = previewState.rows[el.id] || (previewState.rows[el.id] = { pos: Math.max(entries.indexOf(p.cursor | 0), 0) });
        st.pos += (target - st.pos) * (1 - Math.exp(-dt * 14));
        var at = Math.min(Math.max(Math.round(st.pos), 0), n - 1);
        if (!menu) { p.cursor = entries[at]; return; }
        // Only the item under the cursor shows its description.
        var owner = -1, shown = [], cursor = 0;
        lines.forEach(function (l, i) {
          if (isDesc(l, i)) { if (owner === entries[at]) shown.push(l); return; }
          owner = i;
          if (i === entries[at]) cursor = shown.length;
          shown.push(l);
        });
        p.items = shown.join('\n');
        p.cursor = cursor;
      }
      if (el.type === 'progress') {
        p.fraction = Math.min((secs % 4.5) / 4, 1);
      }
      if (el.type === 'buttons') p.phase = secs / 3;
    });
    return copy;
  }

  function previewLoop(now) {
    if (!state.preview) return;
    drawCanvas(previewScreen(screen(), now));
    previewState.frame = requestAnimationFrame(previewLoop);
  }

  function togglePreview(on) {
    state.preview = on === undefined ? !state.preview : on;
    $('[data-action=preview]').classList.toggle('on', state.preview);
    $('#preview-label').textContent = t(state.preview ? 'preview.stop' : 'preview.play');
    $('#stage').classList.toggle('preview', state.preview);
    if (state.preview) {
      previewState = { start: performance.now(), rows: {}, last: 0, frame: null };
      status(t('status.previewing'));
      previewState.frame = requestAnimationFrame(previewLoop);
    } else {
      cancelAnimationFrame(previewState.frame);
      refresh();
    }
    renderOverlay();
  }

  // ---------------------------------------------------------------
  // The canvas and what lies over it.

  function cellPx() { return { w: CW * state.zoom, h: CH * state.zoom }; }

  function drawCanvas(s) {
    s = s || screen();
    var canvas = $('#screen');
    var dpr = window.devicePixelRatio || 1;
    var scale = state.zoom * dpr;
    var wpx = Math.round(s.cols * CW * scale), hpx = Math.round(s.rows * CH * scale);
    if (canvas.width !== wpx) canvas.width = wpx;
    if (canvas.height !== hpx) canvas.height = hpx;
    canvas.style.width = (s.cols * CW * state.zoom) + 'px';
    canvas.style.height = (s.rows * CH * state.zoom) + 'px';
    var grid = C.render(s, { mode: doc().theme, assets: doc().assets, lib: lib() });
    drawGrid(canvas.getContext('2d'), grid, scale, doc().theme);
  }

  function groupIds(el) {
    if (!el.group) return [el.id];
    return screen().elements.filter(function (e) { return e.group === el.group; }).map(function (e) { return e.id; });
  }

  function renderOverlay() {
    var ov = $('#overlay');
    ov.innerHTML = '';
    if (state.preview) return;
    var c = cellPx();
    var s = screen();
    var box = function (el, cls) {
      return h('div', { class: 'box ' + cls, style: 'left:' + el.x * c.w + 'px;top:' + el.y * c.h + 'px;width:' + el.w * c.w + 'px;height:' + el.h * c.h + 'px' });
    };
    if (state.hoverId && state.sel.indexOf(state.hoverId) < 0) {
      var hv = byId(state.hoverId);
      if (hv) ov.appendChild(box(hv, 'hover'));
    }
    // The instances of the lit parent.
    var lit = litComp();
    if (lit && !s.isComponent) {
      s.elements.forEach(function (e) {
        if (e.hidden || state.sel.indexOf(e.id) >= 0 || e.type === 'capture') return;
        if (C.uses({ elements: [e] }, lib())[lit]) ov.appendChild(box(e, 'lit'));
      });
    }
    var sel = selected();
    // Groups in the selection get a frame of their own.
    var groups = {};
    sel.forEach(function (el) { if (el.group) groups[el.group] = true; });
    Object.keys(groups).forEach(function (g) {
      var b = bounds(s.elements.filter(function (e) { return e.group === g; }));
      ov.appendChild(box(b, 'group'));
    });
    sel.forEach(function (el) {
      var b = box(el, 'sel' + (el.locked ? ' locked' : ''));
      if (sel.length === 1) b.appendChild(h('span', { class: 'label', text: (el.type === 'instance' ? '◇ ' : '') + el.name + ' · ' + el.x + ',' + el.y + ' · ' + el.w + '×' + el.h }));
      ov.appendChild(b);
    });
    if (sel.length === 1 && !sel[0].locked) {
      var el = sel[0];
      var x0 = el.x * c.w, y0 = el.y * c.h, x1 = (el.x + el.w) * c.w, y1 = (el.y + el.h) * c.h;
      var xm = (x0 + x1) / 2, ym = (y0 + y1) / 2;
      [['nw', x0, y0], ['n', xm, y0], ['ne', x1, y0], ['e', x1, ym], ['se', x1, y1], ['s', xm, y1], ['sw', x0, y1], ['w', x0, ym]].forEach(function (hd) {
        var cursor = { n: 'ns', s: 'ns', e: 'ew', w: 'ew', ne: 'nesw', sw: 'nesw', nw: 'nwse', se: 'nwse' }[hd[0]] + '-resize';
        var hEl = h('div', { class: 'handle', 'data-handle': hd[0], style: 'left:' + (hd[1] - 5) + 'px;top:' + (hd[2] - 5) + 'px;cursor:' + cursor });
        ov.appendChild(hEl);
      });
    }
    if (state.gesture && state.gesture.kind === 'marquee' && state.gesture.rect) {
      var r = state.gesture.rect;
      ov.appendChild(h('div', { class: 'marquee', style: 'left:' + r.x * c.w + 'px;top:' + r.y * c.h + 'px;width:' + r.w * c.w + 'px;height:' + r.h * c.h + 'px' }));
    }
    // Comment pins.
    s.comments.forEach(function (cm, i) {
      if (cm.resolved && state.commentFilter === 'open' && state.activeComment !== cm.id) return;
      var at = pinAt(cm, s);
      var pin = h('div', {
        class: 'pin' + (cm.resolved ? ' resolved' : '') + (state.activeComment === cm.id ? ' active' : '') + (state.flashPin === cm.id ? ' flash' : ''),
        style: 'left:' + at.x + 'px;top:' + at.y + 'px', text: String(i + 1), 'data-comment': cm.id, title: (cm.thread[0] || {}).text || '',
      });
      ov.appendChild(pin);
      if (state.activeComment === cm.id && !cm.anchor.element) {
        ov.appendChild(h('div', { class: 'cellmark', style: 'left:' + cm.anchor.x * c.w + 'px;top:' + cm.anchor.y * c.h + 'px;width:' + c.w + 'px;height:' + c.h + 'px' }));
      }
    });
    if (state.draft && state.draft.screenId === s.id) {
      var dat = pinAt({ anchor: state.draft.anchor }, s);
      ov.appendChild(h('div', { class: 'pin draft', style: 'left:' + dat.x + 'px;top:' + dat.y + 'px', text: '+' }));
    }
  }

  function pinAt(cm, s) {
    var c = cellPx();
    var el = cm.anchor.element ? byId(cm.anchor.element, s) : null;
    if (el) return { x: Math.min(el.x + el.w, s.cols) * c.w - 4, y: el.y * c.h + 4 };
    return { x: (cm.anchor.x + 1) * c.w, y: cm.anchor.y * c.h };
  }

  function bounds(els) {
    var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    els.forEach(function (e) { x0 = Math.min(x0, e.x); y0 = Math.min(y0, e.y); x1 = Math.max(x1, e.x + e.w); y1 = Math.max(y1, e.y + e.h); });
    return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
  }

  function cellAt(evt) {
    var r = $('#screen').getBoundingClientRect();
    var c = cellPx();
    return { x: Math.floor((evt.clientX - r.left) / c.w), y: Math.floor((evt.clientY - r.top) / c.h), fx: (evt.clientX - r.left) / c.w, fy: (evt.clientY - r.top) / c.h };
  }

  // hit is the element on top at a cell, leaving out what is locked or
  // hidden (the layers pick those).
  function hit(cell) {
    var els = screen().elements;
    for (var i = els.length - 1; i >= 0; i--) {
      var e = els[i];
      if (e.hidden || e.locked) continue;
      if (cell.x >= e.x && cell.x < e.x + e.w && cell.y >= e.y && cell.y < e.y + e.h) return e;
    }
    return null;
  }

  function onPointerDown(evt) {
    if (state.preview || evt.button !== 0) return;
    var target = evt.target;
    if (target.dataset.comment) { openComment(target.dataset.comment, false); evt.stopPropagation(); return; }
    var cell = cellAt(evt);
    if (target.dataset.handle) {
      var el = selected()[0];
      state.gesture = { kind: 'resize', dir: target.dataset.handle, start: cell, orig: { x: el.x, y: el.y, w: el.w, h: el.h }, before: snapshot(), id: el.id };
      $('#overlay').setPointerCapture(evt.pointerId);
      evt.preventDefault();
      return;
    }
    if (state.tool === 'comment') {
      // Keep the focus in the comment the draft opens.
      evt.preventDefault();
      startDraft(cell, hit(cell));
      return;
    }
    var e = hit(cell);
    if (e) {
      var ids = evt.detail >= 2 ? [e.id] : groupIds(e);
      if (evt.shiftKey || evt.metaKey || evt.ctrlKey) {
        var all = ids.every(function (id) { return state.sel.indexOf(id) >= 0; });
        state.sel = all ? state.sel.filter(function (id) { return ids.indexOf(id) < 0; }) : state.sel.concat(ids.filter(function (id) { return state.sel.indexOf(id) < 0; }));
      } else if (state.sel.indexOf(e.id) < 0 || evt.detail >= 2) {
        state.sel = ids;
      }
      var orig = {};
      selected().forEach(function (s) { orig[s.id] = { x: s.x, y: s.y }; });
      state.gesture = { kind: 'move', start: cell, orig: orig, before: snapshot() };
    } else {
      if (!evt.shiftKey) state.sel = [];
      state.gesture = { kind: 'marquee', start: cell, base: state.sel.slice() };
    }
    $('#overlay').setPointerCapture(evt.pointerId);
    refresh(['overlay', 'layers', 'panel']);
  }

  function onPointerMove(evt) {
    var cell = cellAt(evt);
    var s = screen();
    var inside = cell.x >= 0 && cell.y >= 0 && cell.x < s.cols && cell.y < s.rows;
    $('#status-cell').textContent = inside ? t('status.cell', { x: cell.x, y: cell.y }) : '';
    var g = state.gesture;
    if (!g) {
      var hv = inside && !state.preview ? hit(cell) : null;
      var id = hv ? hv.id : null;
      if (id !== state.hoverId) { state.hoverId = id; renderOverlay(); }
      return;
    }
    if (g.kind === 'move') {
      var dx = cell.x - g.start.x, dy = cell.y - g.start.y;
      if (evt.shiftKey) { if (Math.abs(dx) > Math.abs(dy)) dy = 0; else dx = 0; }
      selected().forEach(function (el) {
        if (el.locked || !g.orig[el.id]) return;
        el.x = g.orig[el.id].x + dx;
        el.y = g.orig[el.id].y + dy;
      });
      g.moved = true;
      refresh(['canvas', 'overlay']);
    } else if (g.kind === 'resize') {
      var el = byId(g.id);
      var o = g.orig;
      var ddx = Math.round(cell.fx - g.start.fx), ddy = Math.round(cell.fy - g.start.fy);
      var x = o.x, y = o.y, w = o.w, hh = o.h;
      if (g.dir.indexOf('e') >= 0) w = Math.max(1, o.w + ddx);
      if (g.dir.indexOf('s') >= 0) hh = Math.max(1, o.h + ddy);
      if (g.dir.indexOf('w') >= 0) { var nx = Math.min(o.x + ddx, o.x + o.w - 1); w = o.w + (o.x - nx); x = nx; }
      if (g.dir.indexOf('n') >= 0) { var ny = Math.min(o.y + ddy, o.y + o.h - 1); hh = o.h + (o.y - ny); y = ny; }
      el.x = x; el.y = y; el.w = w; el.h = hh;
      g.moved = true;
      refresh(['canvas', 'overlay']);
    } else if (g.kind === 'marquee') {
      var x0 = Math.min(g.start.x, cell.x), y0 = Math.min(g.start.y, cell.y);
      var rect = { x: x0, y: y0, w: Math.abs(cell.x - g.start.x) + 1, h: Math.abs(cell.y - g.start.y) + 1 };
      g.rect = rect;
      var picked = s.elements.filter(function (e) {
        return !e.hidden && !e.locked && e.x < rect.x + rect.w && e.x + e.w > rect.x && e.y < rect.y + rect.h && e.y + e.h > rect.y;
      }).map(function (e) { return e.id; });
      state.sel = g.base.concat(picked.filter(function (id) { return g.base.indexOf(id) < 0; }));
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
    }
    refresh(['overlay', 'layers', 'panel']);
  }

  function onDoubleClick(evt) {
    if (state.preview || state.tool !== 'select') return;
    var e = hit(cellAt(evt));
    if (!e) return;
    state.sel = [e.id];
    setPanel('props');
    refresh(['overlay', 'layers', 'panel']);
    var first = $('#panel-props textarea, #panel-props [data-main]');
    if (first) { first.focus(); if (first.select) first.select(); }
  }

  // ---------------------------------------------------------------
  // Editing.

  // addElement adds what a palette entry stands for (a preset, see
  // C.PRESETS), at a cell or where there is room.
  function addElement(preset, cell) {
    var s = screen();
    var el = C.newFromPreset(preset, 0, 0);
    var type = el.type;
    if (['header', 'separator', 'keyhints', 'list', 'tree'].indexOf(type) >= 0) el.w = s.cols;
    if (type === 'progress') el.w = Math.min(s.cols - 4, 72);
    el.name = t('preset.' + preset);
    place(el, cell);
  }

  // ---------------------------------------------------------------
  // Components: the parents, and their instances on the screens.

  // litComp is the parent whose screens and instances are lit: the one
  // the pointer is over in Components, else the one being edited, else
  // the parent of the selected instance.
  function litComp() {
    if (state.hoverComp) return state.hoverComp;
    if (state.comp) return state.comp;
    var sel = selected();
    return sel.length === 1 && sel[0].type === 'instance' ? sel[0].props.component : null;
  }

  // screenUses counts, for each parent, the screens that use it.
  function screenUses() {
    var n = {};
    doc().screens.forEach(function (s) { Object.keys(C.uses(s, lib())).forEach(function (k) { n[k] = (n[k] || 0) + 1; }); });
    return n;
  }

  function renderComponents() {
    var ul = $('#components');
    ul.innerHTML = '';
    var counts = screenUses();
    var lit = litComp();
    lib().forEach(function (c) {
      var n = counts[c.id] || 0;
      var li = h('li', { class: (state.comp === c.id ? 'editing ' : '') + (lit === c.id ? 'lit ' : '') + (c.role === 'badge' ? 'badge-comp' : ''), title: (c.code ? c.code + ' · ' : '') + usesText(n), 'data-comp': c.id, draggable: 'true' }, [
        h('span', { class: 'kind', text: c.role === 'badge' ? '▪' : '◇' }),
        h('span', { class: 'name', text: c.name }),
        h('span', { class: 'uses', text: n ? String(n) : '·' }),
        h('button', { class: 'add', text: '＋', title: t('comp.add'), onclick: function (e) { e.stopPropagation(); addInstance(c.id); } }),
      ]);
      li.addEventListener('click', function () { editComponent(c.id); });
      li.addEventListener('mouseenter', function () { state.hoverComp = c.id; lightUp(); });
      li.addEventListener('mouseleave', function () { if (state.hoverComp === c.id) { state.hoverComp = null; lightUp(); } });
      li.addEventListener('dragstart', function (e) { e.dataTransfer.setData('text/plain', 'comp:' + c.id); e.dataTransfer.effectAllowed = 'copy'; });
      ul.appendChild(li);
    });
  }

  // lightUp marks the screens that use the lit parent, its entry in
  // Components and its instances on the canvas.
  function lightUp() {
    var lit = litComp();
    markTabs();
    $$('#components li').forEach(function (li) { li.classList.toggle('lit', li.dataset.comp === lit); });
    renderOverlay();
  }

  function editComponent(id) {
    if (!compById(id)) return;
    togglePreview(false);
    state.comp = id;
    state.sel = [];
    state.hoverId = null;
    state.draft = null;
    setPanel('props');
    refresh();
    zoomFit();
  }

  function leaveComponent() {
    if (!state.comp) return;
    state.comp = null;
    state.sel = [];
    refresh();
    zoomFit();
  }

  function deleteComponent(id) {
    var inUse = doc().screens.some(function (s) { return s.elements.some(function (e) { return e.type === 'instance' && e.props.component === id; }); }) ||
      lib().some(function (c) { return c.parts.some(function (p) { return p.type === 'instance' && p.props.component === id; }); });
    if (inUse) { status(t('status.cantDelete')); return; }
    change(function () {
      doc().components = lib().filter(function (c) { return c.id !== id; });
      if (state.comp === id) { state.comp = null; state.sel = []; }
    });
    zoomFit();
  }

  // place puts a new element where it covers nothing, or at a cell.
  function place(el, cell) {
    var s = screen();
    var type = el.type;
    if (cell) { el.x = cell.x; el.y = cell.y; } else {
      // The first place where it covers nothing: the frame goes to its
      // edge, the rest from the top down, two cells in.
      var free = function (x, y) {
        return !s.elements.some(function (e) {
          return !e.hidden && e.type !== 'capture' && e.x < x + el.w && e.x + e.w > x && e.y < y + el.h && e.y + e.h > y;
        });
      };
      var x0 = el.w >= s.cols ? 0 : 2;
      var spot = null;
      var top = type === 'header' || (type === 'instance' && /^k-(titlebar|masthead)$/.test(el.props.component));
      var foot = type === 'keyhints' || (type === 'instance' && el.props.component === 'k-keyhints');
      if (top) spot = free(0, 0) ? [0, 0] : null;
      else if (foot) spot = free(0, s.rows - el.h) ? [0, s.rows - el.h] : null;
      for (var y = 0; !spot && y + el.h <= s.rows; y++) if (free(x0, y)) spot = [x0, y];
      if (!spot) { var n = s.elements.length % 8; spot = [x0 + n, Math.max(Math.min(3 + n * 2, s.rows - el.h), 0)]; }
      el.x = spot[0]; el.y = spot[1];
    }
    el.x = Math.max(0, Math.min(el.x, s.cols - 1));
    el.y = Math.max(0, Math.min(el.y, s.rows - 1));
    change(function () { s.elements.push(el); state.sel = [el.id]; });
    setPanel('props');
  }

  // addInstance puts an instance of a parent on the screen; a parent as
  // wide as a screen of 80 columns spans the screen.
  function addInstance(id, cell) {
    var comp = compById(id);
    if (!comp) return;
    var s = screen();
    var el = C.newInstance(comp, 0, 0, comp.w >= 80 && !state.comp ? s.cols : comp.w, comp.h);
    // A parent cannot hold itself.
    if (state.comp && (id === state.comp || C.uses({ elements: [el] }, lib())[state.comp])) return;
    place(el, cell);
  }

  function makeComponentOfSelection() {
    var sel = selected().filter(function (e) { return e.type !== 'capture'; });
    if (!sel.length) return;
    var made = null;
    var name = sel.length === 1 ? sel[0].name : t('comp.editing') + ' ' + (lib().length + 1);
    change(function () {
      made = C.makeComponent(doc(), screen(), sel.map(function (e) { return e.id; }), name);
      if (made) state.sel = [made.instance.id];
    });
    if (made) status(t('status.made', { name: made.component.name }));
  }

  function detachSelected() {
    var sel = selected().filter(function (e) { return e.type === 'instance'; });
    if (!sel.length) return;
    var names = [];
    change(function () {
      var ids = [];
      sel.forEach(function (e) {
        var c = compById(e.props.component);
        names.push(c ? c.name : e.props.component);
        C.detach(doc(), screen(), e.id).forEach(function (m) { ids.push(m.id); });
      });
      state.sel = ids;
    });
    status(t('status.detached', { name: names.join(', ') }));
  }

  function deleteSelected() {
    var ids = selected().filter(function (e) { return !e.locked; }).map(function (e) { return e.id; });
    if (!ids.length) return;
    change(function () {
      var s = screen();
      // Comments on what goes stay where it was.
      s.comments.forEach(function (c) {
        if (c.anchor.element && ids.indexOf(c.anchor.element) >= 0) {
          var el = byId(c.anchor.element);
          c.anchor = { x: el.x, y: el.y, was: el.name };
        }
      });
      s.elements = s.elements.filter(function (e) { return ids.indexOf(e.id) < 0; });
      state.sel = [];
    });
  }

  function duplicateSelected() {
    var sel = selected();
    if (!sel.length) return;
    change(function () {
      var s = screen();
      var groups = {};
      var copies = sel.map(function (el) {
        var c = C.clone(el);
        c.id = C.uid('e');
        c.x += 1; c.y += 1;
        c.locked = false;
        if (c.group) c.group = groups[c.group] || (groups[c.group] = C.uid('g'));
        return c;
      });
      s.elements = s.elements.concat(copies);
      state.sel = copies.map(function (c) { return c.id; });
    });
  }

  function nudge(dx, dy) {
    var sel = selected().filter(function (e) { return !e.locked; });
    if (!sel.length) return;
    change(function () { sel.forEach(function (e) { e.x += dx; e.y += dy; }); }, { coalesce: 'nudge', parts: ['canvas', 'overlay', 'panel'] });
  }

  function arrange(how) {
    var s = screen();
    var ids = state.sel;
    if (!ids.length) return;
    change(function () {
      var els = s.elements;
      var isSel = function (e) { return ids.indexOf(e.id) >= 0; };
      if (how === 'front') s.elements = els.filter(function (e) { return !isSel(e); }).concat(els.filter(isSel));
      else if (how === 'back') s.elements = els.filter(isSel).concat(els.filter(function (e) { return !isSel(e); }));
      else if (how === 'forward') {
        for (var i = els.length - 2; i >= 0; i--) if (isSel(els[i]) && !isSel(els[i + 1])) { var a = els[i]; els[i] = els[i + 1]; els[i + 1] = a; }
      } else if (how === 'backward') {
        for (var j = 1; j < els.length; j++) if (isSel(els[j]) && !isSel(els[j - 1])) { var b = els[j]; els[j] = els[j - 1]; els[j - 1] = b; }
      }
    });
  }

  function group(on) {
    var sel = selected();
    if (on && sel.length < 2) return;
    change(function () {
      var g = on ? C.uid('g') : null;
      sel.forEach(function (e) { e.group = g; });
    });
  }

  // align moves the selection: one element (or one group) to the
  // screen, several to the box around them.
  function align(how) {
    var sel = selected().filter(function (e) { return !e.locked; });
    if (!sel.length) return;
    var s = screen();
    // Units: a group moves as one.
    var units = [], seen = {};
    sel.forEach(function (e) {
      if (e.group) { if (!seen[e.group]) { seen[e.group] = true; units.push(sel.filter(function (x) { return x.group === e.group; })); } }
      else units.push([e]);
    });
    var area = units.length === 1 ? { x: 0, y: 0, w: s.cols, h: s.rows } : bounds(sel);
    change(function () {
      units.forEach(function (u) {
        var b = bounds(u), dx = 0, dy = 0;
        if (how === 'left') dx = area.x - b.x;
        if (how === 'center') dx = area.x + Math.floor((area.w - b.w) / 2) - b.x;
        if (how === 'right') dx = area.x + area.w - b.w - b.x;
        if (how === 'top') dy = area.y - b.y;
        if (how === 'middle') dy = area.y + Math.floor((area.h - b.h) / 2) - b.y;
        if (how === 'bottom') dy = area.y + area.h - b.h - b.y;
        u.forEach(function (e) { e.x += dx; e.y += dy; });
      });
    });
  }

  function toggleFlag(flag, ids) {
    var els = (ids || state.sel).map(function (id) { return byId(id); }).filter(Boolean);
    if (!els.length) return;
    var to = !els.every(function (e) { return e[flag]; });
    change(function () { els.forEach(function (e) { e[flag] = to; }); });
  }

  // ---------------------------------------------------------------
  // Screens.

  function addScreen() {
    var cur = state.comp ? null : screen();
    state.comp = null;
    change(function () {
      var s = C.newScreen(t('screen.new'), cur ? cur.cols : 80, cur ? cur.rows : 24);
      doc().screens.push(s);
      state.screenId = s.id;
      state.sel = [];
    });
    zoomFit();
  }

  function duplicateScreen() {
    if (state.comp) return;
    var cur = screen();
    change(function () {
      var s = C.clone(cur);
      s.id = C.uid('s');
      s.name = t('screen.copy', { name: cur.name });
      var ids = {};
      s.elements.forEach(function (e) { var n = C.uid('e'); ids[e.id] = n; e.id = n; });
      s.comments.forEach(function (c) { c.id = C.uid('c'); if (c.anchor.element) c.anchor.element = ids[c.anchor.element] || c.anchor.element; });
      var d = doc();
      d.screens.splice(d.screens.indexOf(cur) + 1, 0, s);
      state.screenId = s.id;
      state.sel = [];
    });
  }

  function deleteScreen() {
    if (state.comp) return;
    var d = doc();
    if (d.screens.length < 2) { status(t('status.lastScreen')); return; }
    var cur = screen();
    change(function () {
      var i = d.screens.indexOf(cur);
      d.screens.splice(i, 1);
      state.screenId = d.screens[Math.max(i - 1, 0)].id;
      state.sel = [];
    });
    status(t('status.deletedScreen'));
  }

  function switchScreen(id) {
    if (state.screenId === id && !state.comp) return;
    state.comp = null;
    state.screenId = id;
    try { localStorage.setItem(SCREEN, id); } catch (e) { /* private mode */ }
    state.sel = [];
    state.hoverId = null;
    refresh();
    zoomFit();
  }

  // markTabs marks the tabs of the screens that use the lit parent.
  function markTabs() {
    var lit = litComp();
    $$('#tabs .tab[data-id]').forEach(function (tab) {
      var s = doc().screens.filter(function (x) { return x.id === tab.dataset.id; })[0];
      tab.classList.toggle('uses', !!(lit && s && C.uses(s, lib())[lit]));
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
        h('span', { class: 'size', text: c.w + '×' + c.h }),
        h('button', { class: 'close', text: '×', title: t('comp.back'), onclick: function (e) { e.stopPropagation(); leaveComponent(); } }),
      ]));
    }
    d.screens.forEach(function (s, i) {
      var tab = h('div', { class: 'tab' + (s.id === screen().id ? ' active' : ''), draggable: 'true', title: t('screen.rename'), 'data-id': s.id }, [
        h('span', { class: 'name', text: s.name }),
        h('span', { class: 'size', text: s.cols + '×' + s.rows }),
      ]);
      tab.addEventListener('click', function () { switchScreen(s.id); });
      tab.addEventListener('dblclick', function () {
        var input = h('input', { type: 'text', value: s.name });
        tab.replaceChild(input, tab.firstChild);
        input.focus();
        input.select();
        var done = function (keep) {
          if (keep && input.value.trim() && input.value !== s.name) change(function () { s.name = input.value.trim(); });
          else renderTabs();
        };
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
        change(function () {
          var moved = d.screens.splice(from, 1)[0];
          d.screens.splice(from < i ? i - 1 : i, 0, moved);
        });
      });
      tab.addEventListener('dragend', function () { dragging = null; });
      nav.appendChild(tab);
    });
    markTabs();
    var active = $('.tab.active', nav);
    if (active && active.scrollIntoView) active.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    var actions = $('#tab-actions');
    actions.innerHTML = '';
    [
      h('button', { title: t('screen.add'), text: '+', onclick: addScreen }),
      h('button', { title: t('screen.duplicate'), text: '⎘', onclick: duplicateScreen }),
      h('button', { title: t('screen.delete'), text: '🗑', onclick: deleteScreen }),
    ].forEach(function (b) { actions.appendChild(b); });
  }

  // ---------------------------------------------------------------
  // The left panel: the elements to add, and the layers.

  var GLYPH = { header: '▀▀', text: 'Aa', list: '▌≡', tree: '▾≡', row: '◻▸', badge: '▪', instance: '◇', progress: '━─', buttons: '┏┓', bignum: '█▀', box: '╭╮', separator: '──', keyhints: '⌨', checkbox: '◼', capture: '▦' };
  // Glyphs of the entries that are not the first of their type.
  var PRESET_GLYPH = { masthead: '▀ ', menu: '▌▌', lane: '█▁', share: '━─' };

  // presetOf says which palette entry an element is: a title bar and a
  // masthead are both headers, a menu is a list with the two-row band.
  function presetOf(el) {
    if (el.type === 'header') return el.props.variant === 'masthead' ? 'masthead' : 'titlebar';
    if (el.type === 'list') return el.props.cursorStyle === 'pill' ? 'menu' : 'list';
    if (el.type === 'progress') return el.props.variant === 'bar' ? 'share' : 'lane';
    return el.type;
  }

  function typeTitle(el) {
    if (el.type === 'instance') { var c = compById(el.props.component); return '◇ ' + (c ? c.name : el.props.component); }
    if (el.type === 'capture') return t('type.capture');
    var s = t('preset.' + presetOf(el));
    return s === 'preset.' + presetOf(el) ? el.type : s;
  }

  function renderPalette() {
    var p = $('#palette');
    p.innerHTML = '';
    C.PRESETS.forEach(function (pr) {
      var b = h('button', { draggable: 'true', title: t('preset.' + pr.id) }, [h('span', { class: 'glyph', text: PRESET_GLYPH[pr.id] || GLYPH[pr.type] }), t('preset.' + pr.id)]);
      b.addEventListener('click', function () { addElement(pr.id); });
      b.addEventListener('dragstart', function (e) { e.dataTransfer.setData('text/plain', 'broom:' + pr.id); e.dataTransfer.effectAllowed = 'copy'; });
      p.appendChild(b);
    });
  }

  function renderLayers() {
    var ul = $('#layers');
    ul.innerHTML = '';
    var els = screen().elements.slice().reverse();
    els.forEach(function (el) {
      var li = h('li', { class: (state.sel.indexOf(el.id) >= 0 ? 'sel ' : '') + (el.group ? 'grouped ' : '') + (el.hidden ? 'off' : ''), title: typeTitle(el) }, [
        h('span', { class: 'kind', text: PRESET_GLYPH[presetOf(el)] || GLYPH[el.type] || '?' }),
        h('span', { class: 'name', text: el.name }),
        h('button', { class: el.hidden ? '' : 'on', title: t('arrange.hide'), text: el.hidden ? '◌' : '●', onclick: function (e) { e.stopPropagation(); toggleFlag('hidden', [el.id]); } }),
        h('button', { class: el.locked ? 'on' : '', title: t('arrange.lock'), text: el.locked ? '🔒' : '🔓', onclick: function (e) { e.stopPropagation(); toggleFlag('locked', [el.id]); } }),
      ]);
      li.addEventListener('click', function (e) {
        if (e.shiftKey || e.metaKey) state.sel = state.sel.indexOf(el.id) >= 0 ? state.sel.filter(function (x) { return x !== el.id; }) : state.sel.concat([el.id]);
        else state.sel = [el.id];
        setPanel('props');
        refresh(['overlay', 'layers', 'panel']);
      });
      ul.appendChild(li);
    });
  }

  // ---------------------------------------------------------------
  // The properties.

  function field(label, input, cls) {
    return h('div', { class: 'field ' + (cls || '') }, [label ? h('label', { text: label }) : null, input]);
  }

  function styleSwatch(name) {
    var d = C.styleDef(name);
    var sw = h('span', { class: 'swatch' + (d.fg === 'gradient' ? ' gradient' : '') });
    if (d.fg && d.fg !== 'gradient') sw.style.background = C.resolveColor(d.fg, doc().theme);
    if (!d.fg) sw.style.background = C.palette(doc().theme).colors.text;
    if (d.reverse && d.fg !== 'gradient') sw.style.outline = '2px solid ' + C.GROUND[doc().theme];
    return sw;
  }

  function styleSelect(value, onchange) {
    var sel = h('select');
    C.styleNames().forEach(function (n) {
      var d = C.styleDef(n);
      var o = h('option', { value: n, text: n + (d.fg && d.fg !== 'gradient' && d.fg !== n ? ' (' + d.fg + (d.bold ? ', bold' : '') + ')' : d.bold && d.fg !== 'gradient' ? ' (bold)' : '') });
      if (n === value) o.selected = true;
      sel.appendChild(o);
    });
    var sw = styleSwatch(value);
    var note = h('div', { class: 'style-note', text: C.styleDef(value).note || '' });
    sel.addEventListener('change', function () {
      onchange(sel.value);
      sw.replaceWith(sw = styleSwatch(sel.value));
      note.textContent = C.styleDef(sel.value).note || '';
    });
    return h('div', {}, [h('div', { class: 'style-row' }, [sw, sel]), note]);
  }

  function numberInput(value, onchange, attrs) {
    var i = h('input', Object.assign({ type: 'number', value: String(value) }, attrs || {}));
    i.addEventListener('input', function () { if (i.value !== '' && !isNaN(+i.value)) onchange(+i.value); });
    return i;
  }

  function setGeom(el, key, value) {
    change(function () { el[key] = key === 'w' || key === 'h' ? Math.max(1, Math.round(value)) : Math.round(value); }, { coalesce: 'geom:' + el.id + ':' + key, parts: ['canvas', 'overlay'] });
  }

  // label names a property as the panel shows it; the brief and the
  // file use the key.
  function label(key) {
    var s = t('field.' + key);
    return s === 'field.' + key ? key : s;
  }

  // optionLabel names a choice of a select; the file keeps its value.
  function optionLabel(key, o) {
    var s = t('opt.' + key + '.' + o);
    return s === 'opt.' + key + '.' + o ? o : s;
  }

  var HINTS = { text: 'props.markupHint', items: 'props.itemsHint', keys: 'props.keysHint', facts: 'props.factsHint' };

  // renderFields puts the fields of a type into the panel, for props:
  // set(key, value, typing) changes one. For an instance, over(key)
  // tells a property it overrides, and reset(key) gives it back to the
  // parent.
  function renderFields(panel, type, props, set, o) {
    o = o || {};
    var mainSet = false;
    var mark = function (key, node) {
      if (!o.over || !o.over(key)) return node;
      node.classList.add('over');
      var lab = node.querySelector('label');
      var btn = h('button', { class: 'reset', text: '↺', title: t('inst.resetOne'), onclick: function (e) { e.preventDefault(); e.stopPropagation(); o.reset(key); } });
      if (lab) lab.appendChild(btn); else node.insertBefore(btn, node.firstChild);
      return node;
    };
    C.TYPES[type].fields.forEach(function (f) {
      var key = f[0], kind = f[1], v = props[key];
      // Some fields are for one variant only: a masthead has no brand.
      if (f[3] && props[f[3][0]] !== f[3][1]) return;
      var input;
      if (kind === 'textarea' || kind === 'string') {
        input = h(kind === 'textarea' ? 'textarea' : 'input', { type: 'text', value: v || '', rows: kind === 'textarea' ? Math.min(Math.max(String(v || '').split('\n').length, 3), 14) : null, spellcheck: 'false' });
        if (kind === 'textarea') input.value = v || '';
        // Lines of a list, keys and facts are lines of the screen: no wrapping.
        if (key === 'items' || key === 'keys' || key === 'facts' || key === 'item') input.setAttribute('wrap', 'off');
        if (!mainSet) { input.setAttribute('data-main', ''); mainSet = true; }
        input.addEventListener('keydown', function (e) {
          // A tab in a list, a row or facts is part of the text.
          if (e.key === 'Tab' && (key === 'items' || key === 'facts' || key === 'item')) {
            e.preventDefault();
            var s0 = input.selectionStart;
            input.value = input.value.slice(0, s0) + '\t' + input.value.slice(input.selectionEnd);
            input.selectionStart = input.selectionEnd = s0 + 1;
            set(key, input.value, true);
          }
        });
        input.addEventListener('input', function () { set(key, input.value, true); });
        var hint = type === 'tree' && key === 'items' ? 'props.treeHint' : HINTS[key];
        var wrap = h('div', {}, [input, hint ? h('div', { class: 'style-note', text: t(hint) }) : null]);
        panel.appendChild(mark(key, field(label(key), wrap)));
      } else if (kind === 'number') {
        input = numberInput(v, function (n) { set(key, n, true); }, { step: key === 'fraction' || key === 'phase' ? '0.05' : '1' });
        panel.appendChild(mark(key, field(label(key), input)));
      } else if (kind === 'bool') {
        input = h('input', { type: 'checkbox', checked: !!v });
        input.addEventListener('change', function () { set(key, input.checked); });
        panel.appendChild(mark(key, h('div', { class: 'field check' }, [h('label', {}, [input, label(key)])])));
      } else if (kind === 'select') {
        input = h('select');
        f[2].forEach(function (op) { var x = h('option', { value: op, text: optionLabel(key, op) }); if (op === v) x.selected = true; input.appendChild(x); });
        input.addEventListener('change', function () { set(key, input.value); });
        panel.appendChild(mark(key, field(label(key), input)));
      } else if (kind === 'style') {
        panel.appendChild(mark(key, field(label(key), styleSelect(v, function (n) { set(key, n); }))));
      } else if (kind === 'readonly') {
        panel.appendChild(field(label(key), h('div', { class: 'style-note', text: String(v || '') })));
      }
    });
    if (type !== 'capture' && type !== 'instance') {
      var pd = props.padding || [0, 0, 0, 0];
      panel.appendChild(mark('padding', field(t('props.padding'), h('div', { class: 'row' }, [0, 1, 2, 3].map(function (k) {
        return numberInput(pd[k] || 0, function (n) {
          var q = (props.padding || [0, 0, 0, 0]).slice();
          q[k] = Math.max(0, Math.round(n));
          set('padding', q, true);
        }, { min: 0 });
      })))));
      var opaque = h('input', { type: 'checkbox', checked: props.opaque !== false });
      opaque.addEventListener('change', function () { set('opaque', opaque.checked); });
      panel.appendChild(mark('opaque', h('div', { class: 'field check' }, [h('label', {}, [opaque, t('props.opaque')])])));
    }
  }

  function geometryFields(panel, el) {
    var name = h('input', { type: 'text', value: el.name });
    name.addEventListener('input', function () { change(function () { el.name = name.value; }, { coalesce: 'name:' + el.id, parts: ['overlay', 'layers'] }); });
    panel.appendChild(field(t('props.name'), name));
    panel.appendChild(field(t('props.position'), h('div', { class: 'row' }, [
      numberInput(el.x, function (v) { setGeom(el, 'x', v); }), numberInput(el.y, function (v) { setGeom(el, 'y', v); }),
    ])));
    panel.appendChild(field(t('props.size'), h('div', { class: 'row' }, [
      numberInput(el.w, function (v) { setGeom(el, 'w', v); }, { min: 1 }), numberInput(el.h, function (v) { setGeom(el, 'h', v); }, { min: 1 }),
    ])));
  }

  function flagFields(panel, el) {
    ['locked', 'hidden'].forEach(function (flag) {
      var cb = h('input', { type: 'checkbox', checked: el[flag] });
      cb.addEventListener('change', function () { change(function () { el[flag] = cb.checked; }); });
      panel.appendChild(h('div', { class: 'field check' }, [h('label', {}, [cb, t('props.' + flag)])]));
    });
  }

  function renderProps() {
    var panel = $('#panel-props');
    panel.innerHTML = '';
    var sel = selected();
    if (!sel.length) {
      if (state.comp) renderComponentProps(panel, compById(state.comp));
      else renderScreenProps(panel);
      return;
    }
    if (sel.length > 1) {
      panel.appendChild(h('h2', { text: t('props.many', { n: sel.length }) }));
      panel.appendChild(arrangeButtons());
      panel.appendChild(h('p', { class: 'hint', text: t('align.toScreen') }));
      return;
    }
    var el = sel[0];
    if (el.type === 'instance') { renderInstanceProps(panel, el); return; }
    panel.appendChild(h('h2', {}, [h('span', { class: 'kind-tag', text: (PRESET_GLYPH[presetOf(el)] || GLYPH[el.type]) + ' ' }), typeTitle(el)]));
    geometryFields(panel, el);
    renderFields(panel, el.type, el.props, function (key, value, typing) {
      change(function () { el.props[key] = value; }, { coalesce: typing ? 'prop:' + el.id + ':' + key : null, parts: ['canvas', 'overlay', 'layers'] });
    });
    flagFields(panel, el);
    panel.appendChild(h('h2', { text: t('arrange.title') }));
    panel.appendChild(arrangeButtons());
    panel.appendChild(h('p', { class: 'hint', text: t('props.styleHint') }));
  }

  // renderInstanceProps shows an instance: its parent, and the fields of
  // each part with what the instance overrides marked; a change here is
  // an override, ↺ gives the parent's value back.
  function renderInstanceProps(panel, el) {
    var comp = compById(el.props.component);
    panel.appendChild(h('h2', {}, [h('span', { class: 'kind-tag comp', text: '◇ ' }), t('inst.of', { name: comp ? comp.name : el.props.component })]));
    if (!comp) { panel.appendChild(h('p', { class: 'notice', text: t('inst.missing') })); flagFields(panel, el); return; }
    if (comp.code) panel.appendChild(h('div', { class: 'code-note', text: comp.code }));
    var ov = el.props.overrides || {};
    var n = 0;
    Object.keys(ov).forEach(function (k) { n += Object.keys(ov[k]).length; });
    panel.appendChild(h('div', { class: 'buttons-row inst-acts' }, [
      h('button', { text: t('inst.edit'), onclick: function () { editComponent(comp.id); } }),
      h('button', { text: t('inst.reset') + (n ? ' (' + n + ')' : ''), disabled: !n, onclick: function () { resetOverrides(el); } }),
      h('button', { text: t('inst.detach'), onclick: function () { detachSelected(); } }),
    ]));
    geometryFields(panel, el);
    comp.parts.forEach(function (p) {
      var type = C.partType(lib(), p);
      if (comp.parts.length > 1) panel.appendChild(h('h3', { text: t('inst.part', { name: p.name }) }));
      var mine = ov[p.id] || {};
      var props = C.partProps(lib(), comp, p, mine);
      renderFields(panel, type, props, function (key, value, typing) {
        setOverride(el, p.id, key, value, typing);
      }, {
        over: function (key) { return key in mine; },
        reset: function (key) { resetOverride(el, p.id, key); },
      });
    });
    flagFields(panel, el);
    panel.appendChild(h('h2', { text: t('arrange.title') }));
    panel.appendChild(arrangeButtons());
  }

  function setOverride(el, pid, key, value, typing) {
    change(function () {
      var comp = compById(el.props.component);
      var p = comp && comp.parts.filter(function (x) { return x.id === pid; })[0];
      var base = p ? C.partProps(lib(), comp, p, {}) : {};
      var ov = el.props.overrides || (el.props.overrides = {});
      var o = ov[pid] || (ov[pid] = {});
      // A value the parent has is no override.
      if (JSON.stringify(base[key]) === JSON.stringify(value)) delete o[key];
      else o[key] = value;
      if (!Object.keys(o).length) delete ov[pid];
    }, { coalesce: typing ? 'over:' + el.id + ':' + pid + ':' + key : null, parts: typing ? ['canvas', 'overlay', 'components'] : ['canvas', 'overlay', 'panel', 'components'] });
  }

  function resetOverride(el, pid, key) {
    change(function () {
      var ov = el.props.overrides || {};
      if (ov[pid]) { delete ov[pid][key]; if (!Object.keys(ov[pid]).length) delete ov[pid]; }
    });
  }

  function resetOverrides(el) {
    change(function () { el.props.overrides = {}; });
    status(t('status.reset'));
  }

  // renderComponentProps shows the parent being edited, with nothing
  // of it selected: its name, its code, its size and where it is used.
  function renderComponentProps(panel, comp) {
    panel.appendChild(h('h2', {}, [h('span', { class: 'kind-tag comp', text: '◇ ' }), t('comp.editing')]));
    panel.appendChild(h('p', { class: 'hint', text: t('comp.pageHint') }));
    var name = h('input', { type: 'text', value: comp.name });
    name.addEventListener('input', function () { change(function () { comp.name = name.value; }, { coalesce: 'cname:' + comp.id, parts: ['tabs', 'components'] }); });
    panel.appendChild(field(t('comp.name'), name));
    var code = h('input', { type: 'text', value: comp.code || '', spellcheck: 'false' });
    code.addEventListener('input', function () { change(function () { comp.code = code.value; }, { coalesce: 'ccode:' + comp.id, parts: [] }); });
    panel.appendChild(field(t('comp.code'), code));
    if (comp.role === 'badge') panel.appendChild(h('p', { class: 'hint', text: t('comp.badgeNote', { word: comp.match }) }));
    else if (comp.role) panel.appendChild(h('p', { class: 'hint', text: t('comp.roleNote', { role: t('comp.role.' + comp.role) }) }));
    panel.appendChild(field(t('comp.size'), h('div', { class: 'row' }, [
      numberInput(comp.w, function (v) { resize(v, comp.h); }, { min: 1, max: 400 }), h('span', { class: 'times', text: '×' }),
      numberInput(comp.h, function (v) { resize(comp.w, v); }, { min: 1, max: 200 }),
    ])));
    var used = C.usage(doc(), comp.id);
    panel.appendChild(h('h2', { text: t('comp.usedOn') + ' · ' + usesText(used.length) }));
    var list = h('div', { class: 'used-on' });
    used.forEach(function (s) {
      list.appendChild(h('button', { text: s.name, onclick: function () { state.comp = null; switchScreen(s.id, true); } }));
    });
    panel.appendChild(list);
    panel.appendChild(h('div', { class: 'buttons-row' }, [
      h('button', { text: '← ' + t('comp.back'), onclick: function () { leaveComponent(); } }),
      h('button', { text: t('comp.delete'), onclick: function () { deleteComponent(comp.id); } }),
    ]));
  }

  function usesText(n) { return n === 0 ? t('comp.usesNone') : n === 1 ? t('comp.usesOne') : t('comp.usesN', { n: n }); }

  function arrangeButtons() {
    var b = function (action, label, title) { return h('button', { text: label, title: t(title), onclick: function () { act(action); } }); };
    return h('div', { class: 'buttons-row' }, [
      b('front', '⤒', 'arrange.front'), b('forward', '△', 'arrange.forward'), b('backward', '▽', 'arrange.backward'), b('back', '⤓', 'arrange.back'),
      b('duplicate', '⎘', 'arrange.duplicate'), b('group', '⧉', 'arrange.group'), b('ungroup', '⧈', 'arrange.ungroup'),
      b('lock', '🔒', 'arrange.lock'), b('hide', '◌', 'arrange.hide'), b('component', '◇', 'arrange.component'), b('delete', '⌫', 'arrange.delete'),
    ]);
  }

  function renderScreenProps(panel) {
    var s = screen(), d = doc();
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
  }

  function resize(cols, rows) {
    // A parent may be as small as a cell; a screen is a terminal.
    var lo = state.comp ? [1, 1] : [10, 5];
    cols = Math.max(lo[0], Math.min(400, Math.round(cols)));
    rows = Math.max(lo[1], Math.min(200, Math.round(rows)));
    var s = screen();
    change(function () { s.cols = cols; s.rows = rows; }, { coalesce: 'size:' + s.id, parts: ['canvas', 'overlay', 'tabs', 'sizebar'] });
  }

  function renderSizeBar() {
    var s = screen();
    var key = s.cols + 'x' + s.rows;
    var preset = $('#size-preset');
    preset.value = ['80x24', '100x30', '120x40'].indexOf(key) >= 0 ? key : 'custom';
    if (document.activeElement !== $('#size-cols')) $('#size-cols').value = s.cols;
    if (document.activeElement !== $('#size-rows')) $('#size-rows').value = s.rows;
  }

  // ---------------------------------------------------------------
  // Comments.

  function author() { return ($('#author').value || '').trim(); }

  function startDraft(cell, el) {
    var s = screen();
    if (cell.x < 0 || cell.y < 0 || cell.x >= s.cols || cell.y >= s.rows) return;
    var anchor = el && el.type !== 'capture' ? { element: el.id } : { x: cell.x, y: cell.y };
    state.draft = { screenId: s.id, anchor: anchor };
    state.activeComment = null;
    setPanel('comments');
    refresh(['overlay', 'comments']);
    var ta = $('#panel-comments .draft textarea');
    if (ta) ta.focus();
  }

  function openComment(id, flash) {
    var found = null;
    places().forEach(function (s) { s.comments.forEach(function (c) { if (c.id === id) found = { s: s, c: c }; }); });
    if (!found) return;
    if (found.s.isComponent) {
      if (state.comp !== found.s.component.id) { state.comp = found.s.component.id; state.sel = []; zoomFit(); }
    } else if (found.s.id !== state.screenId || state.comp) { state.comp = null; state.screenId = found.s.id; state.sel = []; zoomFit(); }
    state.activeComment = id;
    if (found.c.anchor.element && byId(found.c.anchor.element)) state.sel = [found.c.anchor.element];
    if (flash) {
      state.flashPin = id;
      setTimeout(function () { if (state.flashPin === id) { state.flashPin = null; } }, 1900);
    }
    setPanel('comments');
    refresh();
    // Bring the pin into view.
    var pin = $('.pin[data-comment="' + id + '"]');
    if (pin && pin.scrollIntoView) pin.scrollIntoView({ block: 'center', inline: 'center', behavior: 'smooth' });
  }

  function anchorLabel(s, c) {
    if (c.anchor.element) {
      var el = byId(c.anchor.element, s);
      return el ? t('comments.onElement', { name: el.name }) : t('comments.onGone');
    }
    return t('comments.onCell', { x: c.anchor.x, y: c.anchor.y }) + (c.anchor.was ? ' (' + c.anchor.was + ')' : '');
  }

  function when(iso) {
    try { return new Date(iso).toLocaleString(I.lang(), { dateStyle: 'short', timeStyle: 'short' }); } catch (e) { return iso; }
  }

  function renderComments() {
    var panel = $('#panel-comments');
    panel.innerHTML = '';
    var d = doc();
    var open = 0;
    places().forEach(function (s) { s.comments.forEach(function (c) { if (!c.resolved) open++; }); });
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

    if (state.draft && state.draft.screenId === screen().id) {
      var ta = h('textarea', { placeholder: t('comments.write') });
      var post = function () {
        var text = ta.value.trim();
        if (!text) return;
        if (!author()) { $('#author').focus(); renderComments(); return; }
        var draft = state.draft;
        var c = { id: C.uid('c'), anchor: draft.anchor, resolved: false, thread: [{ id: C.uid('m'), author: author(), text: text, at: new Date().toISOString() }] };
        state.draft = null;
        state.activeComment = c.id;
        change(function () { screen().comments.push(c); });
      };
      ta.addEventListener('keydown', function (e) { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) post(); if (e.key === 'Escape') { state.draft = null; refresh(['overlay', 'comments']); } });
      panel.appendChild(h('div', { class: 'thread draft active' }, [
        h('div', { class: 'where' }, [h('span', { class: 'badge', text: '+' }), anchorLabel(screen(), state.draft)]),
        ta,
        h('div', { class: 'acts' }, [
          h('button', { class: 'on', text: t('comments.send'), onclick: post }),
          h('button', { text: t('comments.cancel'), onclick: function () { state.draft = null; refresh(['overlay', 'comments']); } }),
        ]),
      ]));
    }

    var shown = 0;
    places().forEach(function (s) {
      if (!state.allScreens && s.id !== screen().id) return;
      s.comments.forEach(function (c, i) {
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
          h('div', { class: 'where' }, [
            h('span', { class: 'badge', text: String(i + 1) }),
            h('span', { text: anchorLabel(s, c) }),
            state.allScreens ? h('span', { class: 'screen-tag', text: '· ' + (s.isComponent ? t('comments.onComponent', { name: s.name }) : s.name) }) : null,
          ]),
        ].concat(c.thread.map(function (m) {
          return h('div', { class: 'msg' }, [h('span', { class: 'who', text: m.author || t('comments.someone') }), h('span', { class: 'when', text: when(m.at) }), h('div', { class: 'text', text: m.text })]);
        })).concat([
          state.activeComment === c.id ? reply : null,
          h('div', { class: 'acts' }, [
            state.activeComment === c.id ? h('button', { text: t('comments.sendReply'), onclick: function (e) { e.stopPropagation(); sendReply(); } }) : null,
            h('button', { text: t(c.resolved ? 'comments.reopen' : 'comments.resolve'), onclick: function (e) { e.stopPropagation(); change(function () { c.resolved = !c.resolved; }); } }),
            h('button', { text: t('comments.delete'), onclick: function (e) { e.stopPropagation(); change(function () { s.comments = s.comments.filter(function (x) { return x.id !== c.id; }); }); } }),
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
    state.zoom = Math.max(0.4, Math.min(3, Math.round(z * 20) / 20));
    $('#zoom-label').textContent = Math.round(state.zoom * 100) + '%';
    refresh(['canvas', 'overlay']);
  }

  function zoomFit() {
    var vp = $('#viewport');
    var s = screen();
    if (!s || !vp.clientWidth) return;
    var z = Math.min((vp.clientWidth - 64) / (s.cols * CW), (vp.clientHeight - 64) / (s.rows * CH));
    setZoom(Math.min(Math.max(z, 0.4), 2));
  }

  // refresh draws again what changed; parts names which (all when not
  // given). The panel the user types in is left alone while typing.
  function refresh(parts) {
    if (!state.doc) return;
    var all = !parts;
    var has = function (p) { return all || parts.indexOf(p) >= 0; };
    if (has('tabs')) renderTabs();
    if (has('canvas') && !state.preview) drawCanvas();
    if (has('overlay')) renderOverlay();
    if (has('layers')) renderLayers();
    if (has('components')) renderComponents();
    else if (has('panel')) { markTabs(); $$('#components li').forEach(function (li) { li.classList.toggle('lit', li.dataset.comp === litComp()); }); }
    if (has('panel') || all) renderProps();
    if (has('comments') || all) renderComments();
    if (has('sizebar') || all) renderSizeBar();
    $('[data-action=undo]').disabled = !history.undo.length;
    $('[data-action=redo]').disabled = !history.redo.length;
    $('#theme-button').textContent = t(doc().theme === 'light' ? 'theme.light' : 'theme.dark');
    $$('.tool').forEach(function (b) { b.classList.toggle('on', b.dataset.tool === state.tool); });
    $('#stage').classList.toggle('commenting', state.tool === 'comment');
    if (all) renderNotice();
    setSaveStatus();
  }

  function applyLanguage() {
    document.documentElement.lang = I.lang();
    $$('[data-t]').forEach(function (el) { el.textContent = t(el.dataset.t); });
    $$('[data-title]').forEach(function (el) { el.title = t(el.dataset.title); });
    $('#author').placeholder = t('author.placeholder');
    $('#lang-button').textContent = t('lang.switch');
    $('#preview-label').textContent = t(state.preview ? 'preview.stop' : 'preview.play');
    renderPalette();
    renderShipped();
    refresh();
  }

  function renderShipped() {
    var box = $('#shipped-list');
    box.innerHTML = '';
    (window.BROOM_CAPTURES || []).forEach(function (cap) {
      box.appendChild(h('button', { text: cap.name, onclick: function () { closeMenus(); importShipped(cap); } }));
    });
  }

  function closeMenus() { $$('.menu').forEach(function (m) { m.classList.remove('open'); }); }

  // ---------------------------------------------------------------
  // Export.

  function exportBrief() {
    var name = slug(doc().title) + '-brief.md';
    download(name, new Blob([C.brief(doc())], { type: 'text/markdown' }));
    status(t('status.exported', { name: name }));
  }

  function exportPNG() {
    var s = screen();
    var scale = 2;
    var canvas = document.createElement('canvas');
    canvas.width = Math.round(s.cols * CW * scale);
    canvas.height = Math.round(s.rows * CH * scale);
    var grid = C.render(s, { mode: doc().theme, assets: doc().assets, lib: lib() });
    drawGrid(canvas.getContext('2d'), grid, scale, doc().theme);
    var name = slug(s.name) + '.png';
    canvas.toBlob(function (blob) { download(name, blob); status(t('status.exported', { name: name })); });
  }

  // ---------------------------------------------------------------
  // Commands and keys.

  // ---------------------------------------------------------------
  // A design made from what the designer shipped before: it says so,
  // and offers today's screens and components.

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
      // The captures of before stay while undo may bring them back.
      d.assets = Object.assign({}, d.assets, u.assets);
      state.comp = null;
      state.sel = [];
      state.draft = null;
      state.activeComment = null;
      if (!d.screens.some(function (s) { return s.id === state.screenId; })) state.screenId = d.screens[0].id;
    });
    zoomFit();
    status(t('status.updated', res.report));
  }

  function act(action) {
    closeMenus();
    switch (action) {
      case 'update-broom': updateToBroom(); break;
      case 'update-later':
        try { localStorage.setItem(LATER, laterKey()); } catch (e) { /* private mode */ }
        renderNotice();
        break;
      case 'new-broom': setDoc(fromBroom()); state.fileHandle = null; state.fileName = null; touched(); break;
      case 'new-blank': setDoc(blankDoc()); state.fileHandle = null; state.fileName = null; touched(); break;
      case 'open': open(); break;
      case 'save': save(); break;
      case 'save-as': saveAs(); break;
      case 'import-file': $('#file-import').click(); break;
      case 'export-brief': exportBrief(); break;
      case 'export-png': exportPNG(); break;
      case 'undo': undo(); break;
      case 'redo': redo(); break;
      case 'preview': togglePreview(); break;
      case 'theme': change(function () { doc().theme = doc().theme === 'light' ? 'dark' : 'light'; }); break;
      case 'lang': I.set(I.lang() === 'ru' ? 'en' : 'ru'); applyLanguage(); break;
      case 'zoom-in': setZoom(state.zoom + 0.1); break;
      case 'zoom-out': setZoom(state.zoom - 0.1); break;
      case 'zoom-fit': zoomFit(); break;
      case 'forward': case 'backward': case 'front': case 'back': arrange(action); break;
      case 'group': group(true); break;
      case 'ungroup': group(false); break;
      case 'duplicate': duplicateSelected(); break;
      case 'delete': deleteSelected(); break;
      case 'lock': toggleFlag('locked'); break;
      case 'component': makeComponentOfSelection(); break;
      case 'detach': detachSelected(); break;
      case 'hide': toggleFlag('hidden'); break;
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
    if (mod && e.altKey && e.code === 'KeyK') { e.preventDefault(); makeComponentOfSelection(); return; }
    if (mod && e.altKey && e.code === 'KeyB') { e.preventDefault(); detachSelected(); return; }
    if (mod && (k === 'g' || k === 'G')) { e.preventDefault(); group(!e.shiftKey); return; }
    if (mod && k === 'a') { e.preventDefault(); state.sel = screen().elements.filter(function (x) { return !x.hidden && !x.locked; }).map(function (x) { return x.id; }); refresh(['overlay', 'layers', 'panel']); return; }
    if (mod && (k === ']' || k === '}')) { e.preventDefault(); arrange(e.altKey ? 'front' : 'forward'); return; }
    if (mod && (k === '[' || k === '{')) { e.preventDefault(); arrange(e.altKey ? 'back' : 'backward'); return; }
    if (mod) return;
    if (k === 'Escape') {
      if (state.preview) togglePreview(false);
      else if (state.draft) { state.draft = null; refresh(['overlay', 'comments']); }
      else if (state.comp && !state.sel.length) leaveComponent();
      else { state.sel = []; state.activeComment = null; state.tool = 'select'; refresh(['overlay', 'layers', 'panel', 'comments']); }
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
    if (k === 'p' || k === 'P') { togglePreview(); return; }
    if (k === '+' || k === '=') { setZoom(state.zoom + 0.1); return; }
    if (k === '-') { setZoom(state.zoom - 0.1); return; }
    if (k === '0') { zoomFit(); }
  }

  function bind() {
    document.addEventListener('keydown', onKey);
    $$('[data-action]').forEach(function (b) { b.addEventListener('click', function () { act(b.dataset.action); }); });
    $$('[data-align]').forEach(function (b) { b.addEventListener('click', function () { align(b.dataset.align); }); });
    $$('.tool').forEach(function (b) { b.addEventListener('click', function () { state.tool = b.dataset.tool; refresh(['overlay']); }); });
    $$('.panel-tabs button').forEach(function (b) { b.addEventListener('click', function () { setPanel(b.dataset.panel); }); });
    $$('.menu-button').forEach(function (b) {
      b.addEventListener('click', function (e) {
        e.stopPropagation();
        var m = b.parentNode, was = m.classList.contains('open');
        closeMenus();
        if (!was) m.classList.add('open');
      });
    });
    document.addEventListener('click', function (e) { if (!e.target.closest('.menu')) closeMenus(); });

    var ov = $('#overlay');
    ov.addEventListener('pointerdown', onPointerDown);
    ov.addEventListener('pointermove', onPointerMove);
    ov.addEventListener('pointerup', onPointerUp);
    ov.addEventListener('pointercancel', onPointerUp);
    ov.addEventListener('dblclick', onDoubleClick);
    ov.addEventListener('pointerleave', function () { if (state.hoverId && !state.gesture) { state.hoverId = null; renderOverlay(); } $('#status-cell').textContent = ''; });

    var stage = $('#stage');
    stage.addEventListener('dragover', function (e) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy'; });
    stage.addEventListener('drop', function (e) {
      var data = e.dataTransfer.getData('text/plain') || '';
      if (data.indexOf('comp:') === 0) { e.preventDefault(); addInstance(data.slice(5), cellAt(e)); return; }
      if (data.indexOf('broom:') !== 0) return;
      e.preventDefault();
      addElement(data.slice(6), cellAt(e));
    });

    $('#author').addEventListener('input', function () {
      try { localStorage.setItem(AUTHOR, author()); } catch (e) { /* private mode */ }
      renderComments();
    });

    $('#file-open').addEventListener('change', function (e) {
      var f = e.target.files[0];
      if (!f) return;
      f.text().then(function (text) { loadText(text, f.name, null); });
      e.target.value = '';
    });
    $('#file-import').addEventListener('change', function (e) {
      var f = e.target.files[0];
      if (!f) return;
      f.text().then(function (text) { importText(text, f.name); });
      e.target.value = '';
    });

    $('#size-preset').addEventListener('change', function () {
      var v = $('#size-preset').value;
      if (v === 'custom') { $('#size-cols').focus(); return; }
      var p = v.split('x');
      resize(+p[0], +p[1]);
      zoomFit();
    });
    $('#size-cols').addEventListener('change', function () { resize(+$('#size-cols').value, screen().rows); });
    $('#size-rows').addEventListener('change', function () { resize(screen().cols, +$('#size-rows').value); });
    window.addEventListener('resize', function () { zoomFit(); });
    window.addEventListener('beforeunload', function () { clearTimeout(autosaveTimer); autosave(); });
  }

  // ---------------------------------------------------------------
  // Start: the design of last time, or broom's screens.

  function start() {
    I.init();
    try { $('#author').value = localStorage.getItem(AUTHOR) || ''; } catch (e) { /* private mode */ }
    bind();
    var restored = false;
    try {
      var saved = localStorage.getItem(STORE);
      if (saved) { state.doc = C.load(saved); restored = true; }
    } catch (e) {
      state.doc = null;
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
    if (restored) status(t('status.restored'));
    else autosave();
    // For tests and the curious: the page's state.
    window.BroomDesigner = { state: state, history: history, change: change, refresh: refresh, act: act, importText: importText, loadText: loadText, fileText: fileText,
      updateToBroom: updateToBroom, editComponent: editComponent, leaveComponent: leaveComponent, addInstance: addInstance, switchScreen: switchScreen, screen: screen, undo: undo, redo: redo, brief: function () { return C.brief(doc()); } };
  }

  start();
})();
