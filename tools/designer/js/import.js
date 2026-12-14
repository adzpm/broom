// The import of a captured screen: the cells broom drew become blocks.
// What broom draws with one of its components becomes an instance of
// it, with the screen's own words as its content; the rest becomes
// text. Every block is checked against the capture, cell for cell: a
// component that would not draw exactly what was captured is not
// used, and its cells stay text. So the designer opens with broom's
// screens as broom drew them, and the tests check it (test/cells.test.js).
(function (root) {
  'use strict';

  var C = root.BroomCore;
  var THEME = root.BROOM_THEME;

  // ---------------------------------------------------------------
  // Reading cells: styles by name, text as markup.

  var PREFER = ['text', 'title', 'muted', 'faint', 'hot', 'accent', 'warn', 'good', 'bad', 'rule', 'key', 'current', 'brand'];

  // styleOf names the style a captured cell is drawn in: a style of the
  // theme (with +b or -b where only the weight differs), chip, term, or
  // the color itself.
  function styleOf(c, mode) {
    if (!c.fg && !c.reverse) return c.bold ? 'plain+b' : 'plain';
    if (c.fg === '#E5E5E5') return c.reverse ? 'termCursor' : 'term';
    var pal = C.palette(mode).colors;
    var tokens = Object.keys(pal).filter(function (k) { return pal[k] === c.fg; });
    if (c.reverse) {
      if (tokens.indexOf('text') >= 0 && c.bold) return 'chip';
      return null;
    }
    if (tokens.length) {
      var exact = null, other = null;
      PREFER.forEach(function (n) {
        var d = THEME.styles[n];
        if (!d || tokens.indexOf(d.fg) < 0) return;
        if (!!d.bold === !!c.bold && !exact) exact = n;
        if (!other) other = n;
      });
      if (exact) return exact;
      if (other) return other + (c.bold ? '+b' : '-b');
    }
    return null;
  }

  function inRamp(fg, mode) { return !!fg && C.palette(mode).ramp.indexOf(fg) >= 0; }

  // pureRamp is a color of the gradient that no style of the theme has.
  function pureRamp(fg, mode) {
    if (!inRamp(fg, mode)) return false;
    var pal = C.palette(mode).colors;
    return !Object.keys(pal).some(function (k) { return pal[k] === fg; });
  }

  function literal(c) { return c.fg + (c.bold ? '+b' : '') + (c.reverse ? '+r' : ''); }

  // gradFits tells whether cells x0..x1 of a row are text drawn by one
  // call of Theme.Grad (or Band) over total cells, at phase.
  function gradFits(row, x0, x1, total, phase, mode, reverse) {
    for (var x = x0; x < x1; x++) {
      var c = row[x];
      if (c.ch === '') continue;
      if (c.ch === ' ' && !reverse) { if (c.fg && !c.reverse && c.fg !== null && inRamp(c.fg, mode)) return false; continue; }
      if (!!c.reverse !== !!reverse) return false;
      if (c.fg !== C.gradientColor(mode, x - x0, total, phase)) return false;
    }
    return true;
  }

  // runsOf reads cells x0..x1 of a row as runs of one style each:
  // [{x0, x1, style}], blanks without a style between runs left out.
  // A run of the gradient is one call of Theme.Grad: it may hold
  // blanks, and its colors are checked.
  function runsOf(row, x0, x1, mode, split) {
    var runs = [];
    var x = x0;
    while (x < x1) {
      var c = row[x];
      if (c.ch === '' ) { x++; continue; }
      if (c.ch === ' ' && !c.reverse && !c.bg) { x++; continue; }
      if (inRamp(c.fg, mode) && styleOf(c, mode) !== 'chip') {
        // The longest run from here that one gradient draws.
        var end = x;
        for (var k = x; k < x1; k++) {
          var d = row[k];
          if (d.ch === '') continue;
          if (d.ch === ' ' && !d.reverse && !c.reverse) continue;
          if (!inRamp(d.fg, mode) || !!d.reverse !== !!c.reverse || !!d.bold !== !!c.bold) break;
          end = k + C.charWidth(d.ch || ' ');
        }
        var found = null;
        for (var e = end; e > x && !found; e--) {
          if (row[e - 1].ch === ' ' && !c.reverse) continue;
          for (var t = 0; t <= 2 && !found; t++) {
            if (t && (e + t > x1 || [].slice.call(row, e, e + t).some(function (z) { return z.ch !== ' ' || z.reverse; }))) break;
            [0, 0.5].forEach(function (ph) { if (!found && gradFits(row, x, e, e - x + t, ph, mode, c.reverse)) found = { e: e, t: t, ph: ph }; });
          }
        }
        var visibleN = 0, pure = false;
        if (found) for (var q = x; q < found.e; q++) if (row[q].ch.trim()) { visibleN++; if (pureRamp(row[q].fg, mode)) pure = true; }
        if (found && found.ph === 0 && (pure || visibleN >= 2)) {
          var st = c.reverse ? (c.bold ? 'band' : 'bandLight') : (c.bold ? 'grad' : 'grad-b');
          runs.push({ x0: x, x1: found.e, pad: found.t, style: st });
          x = found.e;
          continue;
        }
      }
      var name = styleOf(c, mode) || literal(c);
      var x2 = x + C.charWidth(c.ch);
      // Blanks in the same style, or plain between two cells of it.
      while (x2 < x1) {
        var n = row[x2];
        if (n.ch === '') { x2++; continue; }
        var nn = n.ch === ' ' && !n.reverse ? null : (pureRamp(n.fg, mode) && !n.reverse ? '~' : styleOf(n, mode) || literal(n));
        if (nn === name) { x2 += C.charWidth(n.ch); continue; }
        if (nn === null && !split) {
          var k2 = x2;
          while (k2 < x1 && row[k2].ch === ' ' && !row[k2].reverse) k2++;
          var after = k2 < x1 ? row[k2] : null;
          var an = after && !(pureRamp(after.fg, mode) && !after.reverse) ? styleOf(after, mode) || literal(after) : '~';
          if (after && an === name && name !== 'plain') { x2 = k2; continue; }
        }
        break;
      }
      runs.push({ x0: x, x1: x2, style: name });
      x = x2;
    }
    return runs;
  }

  function cellsText(row, x0, x1) {
    var s = '';
    for (var x = x0; x < x1; x++) s += row[x].ch;
    return s;
  }

  // markupOf writes cells x0..x1 of a row as markup in base style,
  // with leading blanks kept (the text starts at x0).
  function markupOf(row, x0, x1, base, mode) {
    var runs = runsOf(row, x0, x1, mode);
    var out = '';
    var at = x0;
    runs.forEach(function (r) {
      out += C.repeat(' ', r.x0 - at);
      var text = C.escapeMarkup(cellsText(row, r.x0, r.x1)) + C.repeat(' ', r.pad || 0);
      out += r.style === base ? text : '{' + r.style + ':' + text + '}';
      at = r.x1 + (r.pad || 0);
    });
    return out;
  }

  function commonStyle(row, x0, x1, mode) {
    var count = {};
    runsOf(row, x0, x1, mode).forEach(function (r) {
      var d = C.styleDef(r.style);
      if (d.reverse || d.fg === 'gradient' || /^#/.test(r.style)) return;
      count[r.style] = (count[r.style] || 0) + (r.x1 - r.x0);
    });
    var best = 'text', n = 0;
    Object.keys(count).forEach(function (k) { if (count[k] > n) { n = count[k]; best = k; } });
    return best;
  }

  // ---------------------------------------------------------------
  // The screen being read.

  function reader(grid, mode) {
    var rows = [];
    for (var y = 0; y < grid.rows; y++) rows.push(grid.cells.slice(y * grid.cols, (y + 1) * grid.cols));
    var claimed = [];
    for (var y2 = 0; y2 < grid.rows; y2++) claimed.push(new Array(grid.cols).fill(false));
    var S = {
      grid: grid, mode: mode, rows: rows, cols: grid.cols, height: grid.rows, claimed: claimed,
      text: function (y, x0, x1) { return cellsText(rows[y], x0 || 0, x1 === undefined ? grid.cols : x1); },
      blank: function (y) { return !rows[y].some(C.visible); },
      first: function (y, from) { for (var x = from || 0; x < grid.cols; x++) if (C.visible(rows[y][x])) return x; return -1; },
      last: function (y) { for (var x = grid.cols - 1; x >= 0; x--) if (C.visible(rows[y][x]) || rows[y][x].ch === '') return x; return -1; },
      free: function (y) { return !claimed[y].some(Boolean); },
      claim: function (x, y, w, h) { for (var yy = y; yy < Math.min(y + h, grid.rows); yy++) for (var xx = Math.max(x, 0); xx < Math.min(x + w, grid.cols); xx++) claimed[yy][xx] = true; },
      runs: function (y, x0, x1, split) { return runsOf(rows[y], x0 || 0, x1 === undefined ? grid.cols : x1, mode, split); },
      markup: function (y, x0, x1, base) { return markupOf(rows[y], x0, x1, base, mode); },
    };
    return S;
  }

  // ---------------------------------------------------------------
  // Checking a block against the capture: drawn alone, it must give
  // the captured cells in its box, and draw nothing outside it.

  function drawsExactly(S, nodes, lib, box) {
    var out = C.render({ cols: S.cols, rows: S.height, nodes: nodes }, { mode: S.mode, lib: lib }).grid;
    for (var y = 0; y < S.height; y++) {
      for (var x = 0; x < S.cols; x++) {
        var a = S.grid.cells[y * S.cols + x], b = out.cells[y * S.cols + x];
        var inBox = x >= box.x && x < box.x + box.w && y >= box.y && y < box.y + box.h;
        if (inBox) { if (!C.sameCell(a, b)) return false; }
        else if (C.visible(b)) return false;
      }
    }
    return true;
  }

  // ---------------------------------------------------------------
  // Text: what no component draws. A block of rows that start at the
  // same column is one text block.

  function textNodes(S, ids) {
    var out = [];
    var open = null;
    var flush = function () {
      if (!open) return;
      var lines = open.lines;
      var counts = {};
      lines.forEach(function (l) { var b = commonStyle(S.rows[l.y], l.x0, l.x1, S.mode); counts[b] = (counts[b] || 0) + (l.x1 - l.x0); });
      var base = 'text', n = 0;
      Object.keys(counts).forEach(function (k) { if (counts[k] > n) { n = counts[k]; base = k; } });
      var text = lines.map(function (l) { return S.markup(l.y, open.x, l.x1, base); }).join('\n');
      var w = 0;
      lines.forEach(function (l) { w = Math.max(w, l.x1 - open.x); });
      out.push(C.node('text', { id: ids(), name: nameOf(C.plainOf(text)), x: open.x, y: open.y, text: text, style: base, sizeW: 'fit', sizeH: 'fit' }));
      open = null;
    };
    for (var y = 0; y < S.height; y++) {
      // The cells of the row that no block has taken, in stretches set
      // apart by four blanks or more.
      var segs = [];
      var x = 0;
      while (x < S.cols) {
        if (S.claimed[y][x] || !C.visible(S.rows[y][x])) { x++; continue; }
        var s = x, e = x + 1, gap = 0;
        for (var k = x + 1; k < S.cols; k++) {
          if (S.claimed[y][k]) break;
          var c = S.rows[y][k];
          if (C.visible(c) || c.ch === '') { e = k + 1; gap = 0; } else if (++gap >= 4) break;
        }
        if (S.rows[y][e - 1] && S.rows[y][e] && S.rows[y][e].ch === '') e++;
        segs.push({ y: y, x0: s, x1: e });
        x = e;
      }
      if (segs.length !== 1) { flush(); segs.forEach(function (sg) { open = { x: sg.x0, y: y, lines: [sg] }; flush(); }); continue; }
      var seg = segs[0];
      if (open && seg.x0 === open.x && open.y + open.lines.length === y) open.lines.push(seg);
      else { flush(); open = { x: seg.x0, y: y, lines: [seg] }; }
    }
    flush();
    return out;
  }

  function nameOf(text) {
    var t = String(text || '').split('\n')[0].trim().replace(/\s+/g, ' ');
    return t.length > 28 ? t.slice(0, 27) + '…' : t || 'Text';
  }

  // ---------------------------------------------------------------
  // Components. Each is a tree of blocks with the ids its content is
  // given by (the Go code that draws each block is in `code`); `read`
  // finds it in a capture and says what the screen puts in it.

  var R = root.BroomRecognizers = root.BroomRecognizers || [];

  // importGrid turns a captured grid into blocks: components first, in
  // the order they are tried, then text.
  function importGrid(grid, opts) {
    opts = opts || {};
    var mode = opts.mode || 'dark';
    var lib = opts.lib || C.defaultLib();
    var S = reader(grid, mode);
    var n = 0;
    var ids = opts.ids || function () { return 'e' + (++n); };
    var nodes = [];
    R.forEach(function (rec) {
      var comp = C.findComponent(lib, rec.id);
      if (!comp) return;
      rec.find(S).forEach(function (hit) {
        for (var yy = hit.y; yy < hit.y + hit.h; yy++) for (var xx = hit.x; xx < hit.x + hit.w; xx++) if (S.claimed[yy] && S.claimed[yy][xx]) return;
        var inst = C.instanceFrom(comp, hit, ids());
        if (!drawsExactly(S, [inst], lib, { x: hit.x, y: hit.y, w: hit.w, h: hit.h })) return;
        S.claim(hit.x, hit.y, hit.w, hit.h);
        nodes.push(inst);
      });
    });
    var texts = textNodes(S, ids);
    // Text under the components, as the screen is drawn top down.
    return { nodes: texts.concat(nodes.sort(function (a, b) { return a.y - b.y || a.x - b.x; })), mode: mode };
  }

  Object.assign(C, {
    styleOf: styleOf, runsOf: runsOf, markupOf: markupOf, reader: reader, importGrid: importGrid, drawsExactly: drawsExactly, textNodes: textNodes,
  });
})(typeof window !== 'undefined' ? window : globalThis);
