// The model of the screen designer, without a page: the design file,
// a tree of blocks per screen and per component, how the tree lays out
// and draws into a grid of terminal cells, the import of captured
// screens, and the brief. The page (app.js) and the tests
// (test/*.test.js, run with node) both use it; the page draws on its
// canvas exactly the grid render() returns, cell for cell.
//
// The blocks:
//   text       a run of text in one style of the theme, or several
//              ({muted:words} marks words in another); one line or more.
//   container  a box of blocks: absolute (each child at a cell offset
//              from the edge it is anchored to) or a stack (a row or a
//              column, lipgloss.JoinHorizontal / JoinVertical), with a
//              gap, padding, a border and a fill (a band of the brand
//              gradient, as Theme.Band draws one under its text).
//   instance   a component placed on a screen: the component's tree,
//              with the screen's own text (content, as broom drew it)
//              and what the owner changed on this screen only
//              (overrides).
//   legacy     an element of a design of version 4 or older, drawn as
//              that designer drew it (legacy.js).
//   capture    the captured screen itself, a hidden layer to compare.
(function (root) {
  'use strict';

  var THEME = root.BROOM_THEME;
  var FORMAT = 'broom-design';
  var VERSION = 6;

  // ---------------------------------------------------------------
  // Text measure: cells per character as a terminal counts them.

  var segmenter = typeof Intl !== 'undefined' && Intl.Segmenter ? new Intl.Segmenter('en', { granularity: 'grapheme' }) : null;

  function graphemes(s) {
    if (!s) return [];
    if (segmenter) {
      var out = [];
      for (var it of segmenter.segment(s)) out.push(it.segment);
      return out;
    }
    return Array.from(s);
  }

  function isWide(cp) {
    return (cp >= 0x1100 && cp <= 0x115f) || (cp >= 0x2e80 && cp <= 0x303e) || (cp >= 0x3041 && cp <= 0x33ff) ||
      (cp >= 0x3400 && cp <= 0x4dbf) || (cp >= 0x4e00 && cp <= 0x9fff) || (cp >= 0xa000 && cp <= 0xa4cf) ||
      (cp >= 0xac00 && cp <= 0xd7a3) || (cp >= 0xf900 && cp <= 0xfaff) || (cp >= 0xfe30 && cp <= 0xfe4f) ||
      (cp >= 0xff00 && cp <= 0xff60) || (cp >= 0xffe0 && cp <= 0xffe6) || (cp >= 0x1f300 && cp <= 0x1f64f) ||
      (cp >= 0x1f900 && cp <= 0x1f9ff) || (cp >= 0x20000 && cp <= 0x3fffd);
  }

  function charWidth(g) {
    var cp = g.codePointAt(0);
    if (cp === undefined || cp < 32) return 0;
    return isWide(cp) ? 2 : 1;
  }

  function textWidth(s) {
    var w = 0;
    graphemes(s).forEach(function (g) { w += charWidth(g); });
    return w;
  }

  function repeat(s, n) { return n > 0 ? new Array(n + 1).join(s) : ''; }
  function clone(o) { return o === undefined ? undefined : JSON.parse(JSON.stringify(o)); }
  function clamp(v, lo, hi) { return Math.max(lo, Math.min(hi, v)); }

  // ---------------------------------------------------------------
  // Styles: the named styles of the theme (internal/ui/theme.go), and
  // the ones it draws with methods: Grad, Band, BandLight, Chip. A name
  // may end in +b or -b: the style in bold, or not.

  var EXTRA_STYLES = {
    plain: { fg: null, bold: false, note: 'the terminal default color' },
    grad: { fg: 'gradient', bold: true, note: 'the brand gradient (Theme.Grad, Theme.Heading)' },
    band: { fg: 'gradient', bold: true, reverse: true, note: 'a band in the gradient (Theme.Band, Theme.Selected)' },
    bandLight: { fg: 'gradient', bold: false, reverse: true, note: 'a band in regular weight (Theme.BandLight)' },
    chip: { fg: 'text', bold: true, reverse: true, note: 'a key as a reversed chip (Theme.Chip)' },
    term: { fg: '#E5E5E5', bold: false, note: 'the terminal’s own white (ANSI 37): the prompt of a text input (bubbles textinput)' },
    termCursor: { fg: '#E5E5E5', bold: false, reverse: true, note: 'the cursor of a text input (bubbles textinput)' },
  };

  function styleNames() {
    return Object.keys(THEME.styles).concat(Object.keys(EXTRA_STYLES));
  }

  function baseName(name) { return String(name || 'text').replace(/[+-]b$/, ''); }

  // A style may also be a color of its own, #RRGGBB, with +b (bold) and
  // +r (reversed): what a capture shows that the theme has no name for.
  var LITERAL = /^(#[0-9A-Fa-f]{6})(\+b)?(\+r)?$/;

  function knownStyle(name) {
    if (LITERAL.test(name || '')) return true;
    var b = baseName(name);
    return !!(THEME.styles[b] || EXTRA_STYLES[b]);
  }

  function styleDef(name) {
    var lit = LITERAL.exec(name || '');
    if (lit) return { fg: lit[1].toUpperCase(), bold: !!lit[2], reverse: !!lit[3], note: 'a color of its own' };
    var b = baseName(name);
    var d = THEME.styles[b] || EXTRA_STYLES[b] || THEME.styles.text;
    var out = { fg: d.fg, bold: !!d.bold, reverse: !!d.reverse, note: d.note };
    if (/\+b$/.test(name || '')) out.bold = true;
    if (/-b$/.test(name || '')) out.bold = false;
    return out;
  }

  // style is the attributes of a cell drawn in a style.
  function style(name) {
    var d = styleDef(name);
    return { fg: d.fg, bold: d.bold, reverse: d.reverse, name: name || 'text' };
  }

  function isGradient(name) { return styleDef(name).fg === 'gradient'; }

  function palette(mode) { return THEME[mode === 'light' ? 'light' : 'dark']; }

  // gradientIndex is ui.gradient's pick on the ramp for the cell at col
  // of a text total cells wide: a triangle wave over the ramp, shifted by
  // phase, so that a moving gradient has no seam.
  var RAMP_SPAN = 0.8;
  function gradientColor(mode, col, total, phase) {
    var ramp = palette(mode).ramp;
    var x = (col / Math.max(total, 1)) * RAMP_SPAN + (phase || 0);
    x = x - Math.floor(x); // math.Mod of a positive number
    x = 1 - Math.abs(2 * x - 1);
    return ramp[Math.floor(x * (ramp.length - 1))];
  }

  // The background a terminal is drawn on: not part of the theme.
  var GROUND = { dark: '#16130F', light: '#FBF8F3' };

  function resolveColor(fg, mode) {
    if (!fg) return null;
    if (fg.charAt(0) === '#') return fg;
    return palette(mode).colors[fg] || null;
  }

  // ---------------------------------------------------------------
  // Markup: {style:words} draws words in another style; {{ and }} are
  // braces. parseRuns splits a line into runs of one style.

  function parseRuns(line, base) {
    var runs = [];
    var i = 0, buf = '';
    while (i < line.length) {
      var c = line.charAt(i);
      if (c === '{' && line.charAt(i + 1) === '{') { buf += '{'; i += 2; continue; }
      if (c === '}' && line.charAt(i + 1) === '}') { buf += '}'; i += 2; continue; }
      if (c === '{') {
        var m = /^\{([A-Za-z]+(?:[+-]b)?|#[0-9A-Fa-f]{6}(?:\+b)?(?:\+r)?):/.exec(line.slice(i));
        if (m && knownStyle(m[1])) {
          var end = line.indexOf('}', i + m[0].length);
          while (end >= 0 && line.charAt(end + 1) === '}') end = line.indexOf('}', end + 2);
          if (end >= 0) {
            if (buf) { runs.push({ text: buf, style: base }); buf = ''; }
            runs.push({ text: line.slice(i + m[0].length, end).replace(/\{\{/g, '{').replace(/\}\}/g, '}'), style: m[1] });
            i = end + 1;
            continue;
          }
        }
      }
      buf += c;
      i++;
    }
    if (buf) runs.push({ text: buf, style: base });
    return runs;
  }

  function escapeMarkup(s) { return String(s).replace(/\{/g, '{{').replace(/\}/g, '}}'); }

  function plainOf(text) {
    return String(text || '').split('\n').map(function (l) { return parseRuns(l, 'text').map(function (r) { return r.text; }).join(''); }).join('\n');
  }

  // cellsOf lays a line of markup out as cells: [{g, w, st, fg}], with
  // the color of each cell of a gradient picked as ui.gradient picks
  // it, along its own run (one call of Theme.Grad), shifted by phase.
  // Blanks of a gradient that is not a band are left plain, as Go
  // writes them.
  function cellsOf(line, base, mode, phase) {
    var out = [];
    parseRuns(line, base).forEach(function (r) {
      var st = style(r.style);
      var grad = st.fg === 'gradient';
      var total = Math.max(textWidth(r.text), 1);
      var col = 0;
      graphemes(r.text).forEach(function (g) {
        var w = charWidth(g);
        if (w === 0) return;
        if (grad && g === ' ' && !st.reverse) { out.push({ g: ' ', w: 1, st: null, fg: null }); col += 1; return; }
        out.push({ g: g, w: w, st: st, fg: grad ? gradientColor(mode, col, total, phase) : resolveColor(st.fg, mode) });
        col += w;
      });
    });
    return out;
  }

  // ---------------------------------------------------------------
  // The grid: cols by rows cells. A wide character takes its cell and
  // the next, which holds ''.

  function blankCell() { return { ch: ' ', fg: null, bg: null, bold: false, dim: false, underline: false, reverse: false }; }

  function makeGrid(cols, rows) {
    var cells = new Array(cols * rows);
    for (var i = 0; i < cells.length; i++) cells[i] = blankCell();
    return { cols: cols, rows: rows, cells: cells };
  }

  function gridText(grid) {
    var lines = [];
    for (var y = 0; y < grid.rows; y++) {
      var s = '';
      for (var x = 0; x < grid.cols; x++) s += grid.cells[y * grid.cols + x].ch;
      lines.push(s.replace(/\s+$/, ''));
    }
    while (lines.length && lines[lines.length - 1] === '') lines.pop();
    return lines.join('\n');
  }

  // visible tells whether a cell shows anything: a blank without a
  // background, reverse or underline shows the terminal's ground alone,
  // whatever its color and weight.
  function visible(c) { return c.ch !== ' ' || !!c.bg || !!c.reverse || !!c.underline; }

  // sameCell compares two cells as a terminal shows them: the
  // character, and for what shows, its colors, weight and attributes.
  function sameCell(a, b) {
    if (a.ch !== b.ch) return false;
    if (!visible(a) && !visible(b)) return true;
    return (a.fg || null) === (b.fg || null) && (a.bg || null) === (b.bg || null) && !!a.bold === !!b.bold &&
      !!a.dim === !!b.dim && !!a.reverse === !!b.reverse && !!a.underline === !!b.underline;
  }

  // diffGrids lists the cells where two grids differ: [{x, y, want, got}].
  function diffGrids(want, got) {
    var out = [];
    for (var y = 0; y < want.rows; y++) {
      for (var x = 0; x < want.cols; x++) {
        var a = want.cells[y * want.cols + x];
        var b = y < got.rows && x < got.cols ? got.cells[y * got.cols + x] : blankCell();
        if (!sameCell(a, b)) out.push({ x: x, y: y, want: a, got: b });
      }
    }
    return out;
  }

  // ---------------------------------------------------------------
  // Captured screens: ANSI text as tmux or the tests write it.

  var BASIC = ['#000000', '#CD0000', '#00CD00', '#CDCD00', '#0000EE', '#CD00CD', '#00CDCD', '#E5E5E5',
    '#7F7F7F', '#FF0000', '#00FF00', '#FFFF00', '#5C5CFF', '#FF00FF', '#00FFFF', '#FFFFFF'];

  function hex2(n) { return (n < 16 ? '0' : '') + n.toString(16).toUpperCase(); }
  function rgb(r, g, b) { return '#' + hex2(r) + hex2(g) + hex2(b); }

  function xterm256(n) {
    if (n < 16) return BASIC[n];
    if (n >= 232) { var v = 8 + (n - 232) * 10; return rgb(v, v, v); }
    n -= 16;
    var steps = [0, 95, 135, 175, 215, 255];
    return rgb(steps[Math.floor(n / 36)], steps[Math.floor(n / 6) % 6], steps[n % 6]);
  }

  function sgr(st, params) {
    var p = params === '' ? [0] : params.split(/[;:]/).map(function (n) { return n === '' ? 0 : +n; });
    for (var i = 0; i < p.length; i++) {
      var n = p[i];
      if (n === 0) { st.fg = null; st.bg = null; st.bold = false; st.dim = false; st.underline = false; st.reverse = false; }
      else if (n === 1) st.bold = true;
      else if (n === 2) st.dim = true;
      else if (n === 22) { st.bold = false; st.dim = false; }
      else if (n === 4) st.underline = true;
      else if (n === 24) st.underline = false;
      else if (n === 7) st.reverse = true;
      else if (n === 27) st.reverse = false;
      else if (n === 39) st.fg = null;
      else if (n === 49) st.bg = null;
      else if (n >= 30 && n <= 37) st.fg = BASIC[n - 30];
      else if (n >= 90 && n <= 97) st.fg = BASIC[n - 90 + 8];
      else if (n >= 40 && n <= 47) st.bg = BASIC[n - 40];
      else if (n >= 100 && n <= 107) st.bg = BASIC[n - 100 + 8];
      else if (n === 38 || n === 48) {
        var color = null;
        if (p[i + 1] === 2) { color = rgb(p[i + 2] | 0, p[i + 3] | 0, p[i + 4] | 0); i += 4; }
        else if (p[i + 1] === 5) { color = xterm256(p[i + 2] | 0); i += 2; }
        if (n === 38) st.fg = color; else st.bg = color;
      }
    }
  }

  // parseAnsi reads captured text into a grid of cols by rows.
  function parseAnsi(text, cols, rows) {
    var lines = String(text || '').replace(/\r/g, '').split('\n');
    if (!rows) rows = lines.length;
    if (!cols) {
      cols = 0;
      lines.forEach(function (l) { cols = Math.max(cols, textWidth(l.replace(/\x1b\[[0-9;:?]*[A-Za-z]/g, '').replace(/\t/g, '        '))); });
    }
    var grid = makeGrid(cols, rows);
    var st = { fg: null, bg: null, bold: false, dim: false, underline: false, reverse: false };
    var set = function (x, y, ch) {
      if (x >= grid.cols || y >= grid.rows) return;
      var c = grid.cells[y * grid.cols + x];
      c.ch = ch; c.fg = st.fg; c.bg = st.bg; c.bold = st.bold; c.dim = st.dim; c.underline = st.underline; c.reverse = st.reverse;
    };
    lines.slice(0, rows).forEach(function (line, y) {
      var x = 0, i = 0;
      while (i < line.length) {
        var c = line.charAt(i);
        if (c === '\x1b') {
          var m = /^\x1b\[([0-9;:?]*)([A-Za-z])/.exec(line.slice(i));
          if (m) { if (m[2] === 'm') sgr(st, m[1]); i += m[0].length; continue; }
          var osc = /^\x1b\][^\x07\x1b]*(\x07|\x1b\\)/.exec(line.slice(i));
          i += osc ? osc[0].length : 1;
          continue;
        }
        if (c === '\t') {
          var to = Math.min((Math.floor(x / 8) + 1) * 8, cols);
          while (x < to) { set(x, y, ' '); x++; }
          i++;
          continue;
        }
        var g = graphemes(line.slice(i, i + 8))[0];
        var esc = g.indexOf('\x1b');
        if (esc > 0) g = g.slice(0, esc);
        var w = charWidth(g);
        if (w > 0) { set(x, y, g); if (w === 2) set(x + 1, y, ''); x += w; }
        i += g.length;
      }
    });
    return grid;
  }

  // ---------------------------------------------------------------
  // Blocks. A block is a plain object; these are its fields and their
  // defaults. x and y are the block's place: in an absolute container
  // the cells from the edge it is anchored to (left, right or centre)
  // and from the top; in a stack, a nudge from where the stack puts it.

  // anchor and anchorV are the block's constraints in its parent, as
  // Figma has them: horizontally left, right, center, leftRight (it
  // stretches and keeps both margins, x and xr) or scale (it keeps its
  // share of refW, the parent's width it was set in); vertically top,
  // bottom, center, topBottom (margins y and yb) or scale (of refH).
  var COMMON_DEFAULTS = { name: '', x: 0, y: 0, w: 1, h: 1, sizeW: 'fit', sizeH: 'fit', anchor: 'left', anchorV: 'top', xr: 0, yb: 0, refW: 0, refH: 0, hidden: false, locked: false };

  var H_CONSTRAINTS = ['left', 'right', 'leftRight', 'center', 'scale'];
  var V_CONSTRAINTS = ['top', 'bottom', 'topBottom', 'center', 'scale'];

  var TYPE_DEFAULTS = {
    text: { text: '', style: 'text', phase: 0, align: 'left', repeat: false, collapse: true, slot: '' },
    container: { layout: 'absolute', gap: 0, padding: [0, 0, 0, 0], justify: 'start', align: 'start', border: 'none', borderStyle: 'muted', fill: '', fillPhase: 0, children: [], repeat: false, items: [] },
    instance: { component: '', content: {}, items: {}, overrides: {}, extra: {} },
    legacy: { el: null },
    capture: { asset: '', dim: true },
  };

  var TYPE_LABELS = { text: 'Text', container: 'Container', instance: 'Instance', legacy: 'Element of an older design', capture: 'Captured screen' };

  // The props the panel edits and an override may change, by type.
  var EDITABLE = {
    common: ['name', 'x', 'y', 'w', 'h', 'sizeW', 'sizeH', 'anchor', 'anchorV', 'xr', 'yb', 'refW', 'refH', 'hidden', 'locked', 'deleted'],
    text: ['text', 'style', 'phase', 'align', 'repeat', 'collapse', 'slot'],
    container: ['layout', 'gap', 'padding', 'justify', 'align', 'border', 'borderStyle', 'fill', 'fillPhase'],
    instance: [],
    legacy: [],
    capture: ['dim'],
  };

  var BORDERS = {
    normal: '┌─┐│┘─└│',
    rounded: '╭─╮│╯─╰│',
    thick: '┏━┓┃┛━┗┃',
    double: '╔═╗║╝═╚║',
  };

  var uidCounter = 0;
  function uid(prefix) {
    uidCounter++;
    return (prefix || 'n') + Date.now().toString(36).slice(-4) + Math.random().toString(36).slice(2, 5) + uidCounter.toString(36);
  }

  // node makes a block of a type with fields over its defaults.
  function node(type, fields) {
    var n = Object.assign({ id: uid('n'), type: type }, clone(COMMON_DEFAULTS), clone(TYPE_DEFAULTS[type] || {}), fields || {});
    if (!n.name) n.name = TYPE_LABELS[type] || type;
    return n;
  }

  // fill puts the defaults into a block read from a file, and into its
  // children.
  function fillNode(n) {
    var d = Object.assign({}, COMMON_DEFAULTS, TYPE_DEFAULTS[n.type] || {});
    Object.keys(d).forEach(function (k) { if (n[k] === undefined) n[k] = clone(d[k]); });
    if (!n.name) n.name = TYPE_LABELS[n.type] || n.type;
    if (n.type === 'container') n.children.forEach(fillNode);
    if (n.type === 'instance') Object.keys(n.extra || {}).forEach(function (k) { n.extra[k].forEach(fillNode); });
    return n;
  }

  // walk calls fn on a block and every block in it (a container's
  // children, the blocks an instance adds), with its parent.
  function walk(n, fn, parent) {
    if (fn(n, parent) === false) return;
    if (n.type === 'container') n.children.forEach(function (c) { walk(c, fn, n); });
    if (n.type === 'instance') Object.keys(n.extra || {}).forEach(function (k) { n.extra[k].forEach(function (c) { walk(c, fn, n); }); });
  }

  // ---------------------------------------------------------------
  // Resolving: an instance becomes its component's tree, with the
  // screen's content and the owner's overrides put in; a container
  // that repeats becomes one copy of a kind of its children per item.
  //
  // Every resolved block knows where it comes from:
  //   path   where it is on the screen: ids from the top, '/' between;
  //          an item of a repeating container is id[i].
  //   def    the block of the file that defines it (on the screen, or
  //          in a component).
  //   owner  'screen', or the id of the component def is in.
  //   chain  the instances it is inside, outermost first: {inst, rel},
  //          rel being its path inside that instance.

  var MAX_DEPTH = 8;

  function findComponent(lib, id) {
    for (var i = 0; i < (lib || []).length; i++) if (lib[i].id === id) return lib[i];
    return null;
  }

  // apply puts props over a resolved block.
  function apply(r, props) {
    if (!props) return;
    Object.keys(props).forEach(function (k) { if (k !== 'id' && k !== 'type' && k !== 'children') r[k] = clone(props[k]); });
  }

  // prefixed is the entries of a map whose keys start with prefix, the
  // prefix taken off.
  function prefixed(map, prefix) {
    var out = {};
    Object.keys(map || {}).forEach(function (k) { if (k.indexOf(prefix) === 0) out[k.slice(prefix.length)] = map[k]; });
    return out;
  }

  // resolveTree resolves a list of blocks (a screen's, or a
  // component's root alone) into resolved blocks.
  function resolveTree(nodes, lib, owner) {
    var ctx = { lib: lib, owner: owner, ov: {}, content: {}, items: {}, extra: {}, base: '', chain: [], depth: 0 };
    return nodes.map(function (n) { return resolveNode(n, ctx, ''); }).filter(Boolean);
  }

  function resolveNode(n, ctx, parentPath, ownPath) {
    var rel = ctx.base + n.id;
    var path = ownPath || (parentPath ? parentPath + '/' : '') + n.id;
    var r = {};
    Object.keys(n).forEach(function (k) { if (k !== 'children' && k !== 'items' && k !== 'content' && k !== 'overrides' && k !== 'extra') r[k] = n[k]; });
    r.path = path;
    r.rel = rel;
    r.def = n;
    r.owner = ctx.owner;
    r.chain = ctx.chain;
    r.content = ctx.content[rel] || null;
    r.override = ctx.ov[rel] || null;
    apply(r, r.content);
    apply(r, r.override);
    if (r.deleted) return null;
    if (n.type === 'instance') return resolveInstance(n, r, ctx, parentPath);
    r.kids = [];
    if (n.type === 'container') {
      if (n.repeat) {
        var items = ctx.items[rel] || n.items || [];
        r.itemsFrom = ctx.items[rel] ? 'content' : 'component';
        var kinds = n.children.filter(function (c) { return !c.once; });
        items.forEach(function (item, i) {
          var kind = kinds.filter(function (c) { return c.id === item.kind; })[0] || kinds[0];
          if (!kind) return;
          var ibase = rel + '[' + i + ']/';
          var sub = Object.assign({}, ctx, {
            base: ibase,
            content: Object.assign({}, ctx.content, keyed(item.content || {}, ibase)),
          });
          var k = resolveNode(kind, sub, path, path + '[' + i + ']');
          if (k) { k.item = i; k.kindOf = n; r.kids.push(k); }
        });
        // Blocks added to a repeating container itself are drawn once,
        // after its rows: they are not kinds of row.
        n.children.forEach(function (c) { if (!c.once) return; var k = resolveNode(c, ctx, path); if (k) r.kids.push(k); });
      } else {
        n.children.forEach(function (c) { var k = resolveNode(c, ctx, path); if (k) r.kids.push(k); });
      }
      (ctx.extra[rel] || []).forEach(function (c) {
        var k = resolveNode(c, Object.assign({}, ctx, { owner: 'screen', chain: ctx.chain.concat([{ added: true }]) }), path);
        if (k) { k.added = true; r.kids.push(k); }
      });
    }
    return r;
  }

  function keyed(map, base) {
    var out = {};
    Object.keys(map).forEach(function (k) { out[base + k] = map[k]; });
    return out;
  }

  // resolveInstance resolves an instance: its component's root, placed
  // where the instance is, with the instance's content, items and
  // overrides, and those of the instances around it for what is in it.
  function resolveInstance(n, r, ctx, parentPath) {
    var comp = findComponent(ctx.lib, n.component);
    if (!comp || ctx.depth > MAX_DEPTH) return null;
    var rel = r.rel;
    var pre = rel + '/';
    var inner = {
      lib: ctx.lib,
      owner: comp.id,
      // The outer instance's say comes last: it wins.
      ov: Object.assign({}, n.overrides || {}, prefixed(ctx.ov, pre)),
      content: Object.assign({}, n.content || {}, prefixed(ctx.content, pre)),
      items: Object.assign({}, n.items || {}, prefixed(ctx.items, pre)),
      extra: Object.assign({}, n.extra || {}, prefixed(ctx.extra, pre)),
      base: '',
      chain: ctx.chain.concat([{ inst: n, rel: rel, path: r.path, comp: comp.id }]),
      depth: ctx.depth + 1,
    };
    // The root takes the instance's place and size, and its path; its
    // own content and overrides are under the key of the root's id.
    var root = resolveNode(comp.root, inner, parentPath, r.path);
    if (!root) return null;
    ['x', 'y', 'w', 'h', 'sizeW', 'sizeH', 'anchor', 'anchorV', 'xr', 'yb', 'refW', 'refH', 'hidden', 'locked'].forEach(function (k) { root[k] = r[k]; });
    root.name = n.name || comp.name;
    root.instance = n;
    root.instRel = rel;
    root.comp = comp.id;
    root.outerChain = ctx.chain;
    root.instOverride = r.override;
    root.instContent = r.content;
    return root;
  }

  // ---------------------------------------------------------------
  // Layout: each resolved block gets rect {x, y, w, h} in cells.

  function padOf(r) {
    var p = r.padding || [0, 0, 0, 0];
    var b = r.border && r.border !== 'none' && BORDERS[r.border] ? 1 : 0;
    return { t: (p[0] | 0) + b, r: (p[1] | 0) + b, b: (p[2] | 0) + b, l: (p[3] | 0) + b };
  }

  function shown(k) { return !k.hidden; }

  // measure is a block's natural size: what it needs.
  function measure(r) {
    if (r.measured) return r.measured;
    var w = 0, h = 0;
    if (r.type === 'text') {
      var lines = String(r.text || '').split('\n');
      lines.forEach(function (l) { w = Math.max(w, textWidth(plainOf(l))); });
      h = lines.length;
      if (r.repeat) w = Math.min(w, 1);
      if (r.text === '' && r.collapse) { w = 0; h = 1; }
      else {
        if (r.sizeW === 'fixed') w = r.w | 0;
        if (r.sizeH === 'fixed') h = r.h | 0;
      }
    } else if (r.type === 'container') {
      var p = padOf(r);
      var kids = r.kids.filter(shown);
      if (r.layout === 'row' || r.layout === 'column') {
        var row = r.layout === 'row';
        var main = 0, cross = 0;
        kids.forEach(function (k, i) {
          var m = measure(k);
          var fill = row ? k.sizeW === 'fill' : k.sizeH === 'fill';
          main += (fill ? 0 : row ? m.w : m.h) + (i ? r.gap | 0 : 0);
          cross = Math.max(cross, row ? m.h : m.w);
        });
        w = (row ? main : cross) + p.l + p.r;
        h = (row ? cross : main) + p.t + p.b;
      } else {
        kids.forEach(function (k) {
          var m = measure(k);
          w = Math.max(w, (k.x | 0) + m.w);
          h = Math.max(h, (k.y | 0) + m.h);
        });
        w += p.l + p.r;
        h += p.t + p.b;
      }
      if (r.sizeW === 'fixed') w = r.w | 0;
      if (r.sizeH === 'fixed') h = r.h | 0;
    } else {
      w = r.w | 0;
      h = r.h | 0;
    }
    r.measured = { w: Math.max(w, 0), h: Math.max(h, 0) };
    return r.measured;
  }

  function arrange(r, x, y, w, h) {
    r.rect = { x: x, y: y, w: Math.max(w, 0), h: Math.max(h, 0) };
    if (r.type !== 'container') return;
    var p = padOf(r);
    var ix = x + p.l, iy = y + p.t, iw = Math.max(w - p.l - p.r, 0), ih = Math.max(h - p.t - p.b, 0);
    var kids = r.kids.filter(shown);
    if (r.layout === 'row' || r.layout === 'column') {
      var row = r.layout === 'row';
      var gap = r.gap | 0;
      var room = row ? iw : ih;
      var used = 0, fills = 0;
      kids.forEach(function (k, i) {
        var m = measure(k);
        var fill = row ? k.sizeW === 'fill' : k.sizeH === 'fill';
        if (fill) fills++; else used += row ? m.w : m.h;
        if (i) used += gap;
      });
      var free = Math.max(room - used, 0);
      var share = fills ? Math.floor(free / fills) : 0, spare = fills ? free - share * fills : 0;
      var at = 0, between = 0, extra = 0;
      if (!fills) {
        if (r.justify === 'end') at = free;
        else if (r.justify === 'center') at = Math.floor(free / 2);
        else if (r.justify === 'between' && kids.length > 1) { between = Math.floor(free / (kids.length - 1)); extra = free - between * (kids.length - 1); }
      }
      kids.forEach(function (k, i) {
        var m = measure(k);
        var fill = row ? k.sizeW === 'fill' : k.sizeH === 'fill';
        var main = fill ? share + (spare-- > 0 ? 1 : 0) : row ? m.w : m.h;
        // Across the stack the child's constraint aligns or stretches
        // it; top or left (the default) leaves it to the stack's align.
        var cmode = row ? k.anchorV || 'top' : k.anchor || 'left';
        var stretch = cmode === 'topBottom' || cmode === 'leftRight' || cmode === 'scale';
        var calign = cmode === 'bottom' || cmode === 'right' ? 'end' : cmode === 'center' ? 'center' : r.align;
        var crossFill = (row ? k.sizeH === 'fill' : k.sizeW === 'fill') || stretch;
        var crossRoom = row ? ih : iw;
        var cross = crossFill ? crossRoom : row ? m.h : m.w;
        var off = calign === 'end' ? crossRoom - cross : calign === 'center' ? Math.floor((crossRoom - cross) / 2) : 0;
        if (i) at += gap + between + (i === kids.length - 1 ? extra : 0);
        if (row) arrange(k, ix + at + (k.x | 0), iy + off + (k.y | 0), main, cross);
        else arrange(k, ix + off + (k.x | 0), iy + at + (k.y | 0), cross, main);
        at += main;
      });
      return;
    }
    kids.forEach(function (k) {
      var m = measure(k);
      var kx = k.x | 0, ky = k.y | 0;
      var kw = k.sizeW === 'fill' ? iw - Math.abs(kx) : m.w;
      var kh = k.sizeH === 'fill' ? ih - ky : m.h;
      var hx = constrain(k.anchor, kx, k.xr | 0, kw, ix, iw, k.refW | 0);
      var vy = constrain(k.anchorV, ky, k.yb | 0, kh, iy, ih, k.refH | 0);
      arrange(k, hx[0], vy[0], hx[1], vy[1]);
    });
  }

  // constrain places a block along one axis of an absolute parent whose
  // inner box starts at start and is room cells long: where it starts and
  // how long it is, by its constraint (anchor or anchorV), its offset
  // from the edge it keeps, its far margin (when it stretches), its size,
  // and for scale the parent's length it was set in.
  function constrain(mode, off, far, size, start, room, ref) {
    switch (mode) {
      case 'right': case 'bottom': return [start + room - size - off, size];
      case 'center': return [start + Math.floor((room - size) / 2) + off, size];
      case 'leftRight': case 'topBottom': return [start + off, Math.max(room - off - far, 0)];
      case 'scale':
        if (!(ref > 0)) return [start + off, size];
        return [start + Math.round(off * room / ref), Math.max(Math.round(size * room / ref), 1)];
      default: return [start + off, size];
    }
  }

  // ---------------------------------------------------------------
  // Painting into the grid.

  function inside(clip, x, y) { return x >= clip.x && y >= clip.y && x < clip.x + clip.w && y < clip.y + clip.h; }

  function intersect(a, b) {
    var x = Math.max(a.x, b.x), y = Math.max(a.y, b.y);
    return { x: x, y: y, w: Math.max(Math.min(a.x + a.w, b.x + b.w) - x, 0), h: Math.max(Math.min(a.y + a.h, b.y + b.h) - y, 0) };
  }

  // put writes a character with its style into a cell. Under a fill
  // (a band), the cell keeps the fill's colors and takes the character
  // alone, as Theme.Selected draws a row's text in the band.
  function put(grid, clip, band, x, y, g, w, st, fg, mode) {
    if (!inside(clip, x, y) || x + w > clip.x + clip.w) return;
    if (x < 0 || y < 0 || x + w > grid.cols || y >= grid.rows) return;
    var cell = grid.cells[y * grid.cols + x];
    if (band && inside(band.rect, x, y)) {
      cell.ch = g;
      if (w === 2 && x + 1 < grid.cols) { var nx = grid.cells[y * grid.cols + x + 1]; nx.ch = ''; nx.fg = cell.fg; nx.reverse = cell.reverse; nx.bold = cell.bold; }
      return;
    }
    cell.ch = g;
    cell.fg = st ? fg : null;
    cell.bg = null;
    cell.bold = !!(st && st.bold);
    cell.reverse = !!(st && st.reverse);
    cell.dim = false;
    cell.underline = false;
    if (w === 2 && x + 1 < grid.cols) {
      var next = grid.cells[y * grid.cols + x + 1];
      next.ch = ''; next.fg = cell.fg; next.bg = null; next.bold = cell.bold; next.reverse = cell.reverse; next.dim = false; next.underline = false;
    }
  }

  function paint(r, grid, clip, band, ctx) {
    if (r.hidden || !r.rect) return;
    var rect = r.rect;
    var mode = ctx.mode;
    if (r.type === 'text') {
      var lines = String(r.text || '').split('\n');
      lines.forEach(function (line, i) {
        var y = rect.y + i;
        if (i >= rect.h) return;
        var cells = cellsOf(line, r.style || 'text', mode, +r.phase || 0);
        if (r.repeat && cells.length) {
          var unit = cells.slice();
          var line2 = [];
          var ww = 0;
          while (ww < rect.w) { var c = unit[line2.length % unit.length]; if (ww + c.w > rect.w) break; line2.push(c); ww += c.w; }
          cells = line2;
          if (isGradient(r.style)) cells = cellsOf(line2.map(function (c) { return c.g; }).join(''), r.style, mode, +r.phase || 0);
        }
        var width = 0;
        cells.forEach(function (c) { width += c.w; });
        var x = rect.x;
        if (r.align === 'right') x += Math.max(rect.w - width, 0);
        else if (r.align === 'center') x += Math.max(Math.floor((rect.w - width) / 2), 0);
        var lineClip = intersect(clip, rect);
        cells.forEach(function (c) {
          put(grid, lineClip, band, x, y, c.g, c.w, c.st, c.fg, mode);
          x += c.w;
        });
      });
      return;
    }
    if (r.type === 'container') {
      // What is in a container is not cut at its edges: a block nudged
      // out of its stack shows where it is put. A fill and a border
      // stay in the container's box.
      var cclip = clip;
      var fclip = intersect(clip, rect);
      var myBand = band;
      // A stack, or a box with a border or padding, is opaque, as
      // lipgloss draws one: its blanks (a gap, padding) cover what is
      // under it. A plain absolute container only groups its blocks.
      var opaque = r.layout !== 'absolute' || (r.border && r.border !== 'none') || (r.padding || []).some(Boolean);
      if (opaque && !r.fill && !band) {
        for (var oy = fclip.y; oy < fclip.y + fclip.h && oy < grid.rows; oy++) {
          for (var ox = fclip.x; ox < fclip.x + fclip.w && ox < grid.cols; ox++) {
            var oc = grid.cells[oy * grid.cols + ox];
            oc.ch = ' '; oc.fg = null; oc.bg = null; oc.bold = false; oc.dim = false; oc.underline = false; oc.reverse = false;
          }
        }
      }
      if (r.fill) {
        var fst = style(r.fill);
        for (var fy = rect.y; fy < rect.y + rect.h; fy++) {
          for (var fx = rect.x; fx < rect.x + rect.w; fx++) {
            if (!inside(fclip, fx, fy) || fx >= grid.cols || fy >= grid.rows) continue;
            var cell = grid.cells[fy * grid.cols + fx];
            cell.ch = ' ';
            cell.bg = null;
            cell.dim = false;
            cell.underline = false;
            cell.bold = fst.bold;
            cell.reverse = fst.reverse;
            cell.fg = fst.fg === 'gradient' ? gradientColor(mode, fx - rect.x, rect.w, +r.fillPhase || 0) : resolveColor(fst.fg, mode);
          }
        }
        myBand = { rect: fclip };
      }
      if (r.border && BORDERS[r.border] && rect.w >= 2 && rect.h >= 2) {
        var b = BORDERS[r.border];
        var bs = style(r.borderStyle || 'muted');
        var edge = function (x, y, ch, col, total) { put(grid, fclip, myBand, x, y, ch, 1, bs, bs.fg === 'gradient' ? gradientColor(mode, col, total, 0) : resolveColor(bs.fg, mode), mode); };
        for (var bx = 0; bx < rect.w; bx++) {
          edge(rect.x + bx, rect.y, bx === 0 ? b[0] : bx === rect.w - 1 ? b[2] : b[1], bx, rect.w);
          edge(rect.x + bx, rect.y + rect.h - 1, bx === 0 ? b[6] : bx === rect.w - 1 ? b[4] : b[5], bx, rect.w);
        }
        // The sides of a frame in the gradient are a turn of it apart,
        // as Theme.Buttons draws them (phase and phase+half).
        var side = function (x, y, ch, ph) { put(grid, fclip, myBand, x, y, ch, 1, bs, bs.fg === 'gradient' ? gradientColor(mode, 0, 1, ph) : resolveColor(bs.fg, mode), mode); };
        for (var by = 1; by < rect.h - 1; by++) { side(rect.x, rect.y + by, b[7], 0); side(rect.x + rect.w - 1, rect.y + by, b[3], 0.5); }
      }
      r.kids.forEach(function (k) { paint(k, grid, cclip, myBand, ctx); });
      return;
    }
    if (r.type === 'legacy' && root.BroomLegacy && r.el) {
      var L = root.BroomLegacy;
      var el = Object.assign({}, clone(r.el), { x: 0, y: 0, w: rect.w, h: rect.h, hidden: false });
      var g = L.render({ cols: Math.max(rect.w, 1), rows: Math.max(rect.h, 1), elements: [el] }, { mode: mode, assets: ctx.assets, lib: L.defaultLib() });
      copyGrid(g, grid, rect.x, rect.y, intersect(clip, rect), el.props && el.props.opaque === false);
      return;
    }
    if (r.type === 'capture') {
      var a = ctx.assets && ctx.assets[r.asset];
      if (!a || !a.ansi) return;
      var cg = parseAnsi(a.ansi, a.cols, a.rows);
      copyGrid(cg, grid, rect.x, rect.y, intersect(clip, rect), false, r.dim && ctx.dimCaptures !== false);
    }
  }

  function copyGrid(from, to, x0, y0, clip, clear, dim) {
    for (var y = 0; y < from.rows; y++) {
      for (var x = 0; x < from.cols; x++) {
        var c = from.cells[y * from.cols + x];
        var ax = x0 + x, ay = y0 + y;
        if (!inside(clip, ax, ay) || ax >= to.cols || ay >= to.rows) continue;
        if (clear && !visible(c)) continue;
        var d = to.cells[ay * to.cols + ax];
        d.ch = c.ch; d.fg = c.fg; d.bg = c.bg; d.bold = !!c.bold; d.reverse = !!c.reverse; d.underline = !!c.underline; d.dim = !!c.dim || !!dim;
      }
    }
  }

  // layoutScreen resolves and lays out a screen (or a component, as a
  // screen of its own): its blocks, in their rects.
  function layoutScreen(screen, lib) {
    var tops = resolveTree(screen.nodes || [], lib, screen.owner || 'screen');
    var page = { type: 'container', layout: 'absolute', kids: tops, padding: [0, 0, 0, 0], path: '', sizeW: 'fixed', sizeH: 'fixed', w: screen.cols, h: screen.rows };
    measure(page);
    arrange(page, 0, 0, screen.cols, screen.rows);
    return tops;
  }

  // render draws a screen into a grid of cells; boxes are the resolved
  // blocks with their rects, top first, for the page to pick from.
  // opts: mode, lib, assets, dimCaptures.
  function render(screen, opts) {
    opts = opts || {};
    var lib = opts.lib || defaultLib();
    var grid = makeGrid(screen.cols, screen.rows);
    var tops = layoutScreen(screen, lib);
    var all = { x: 0, y: 0, w: screen.cols, h: screen.rows };
    var ctx = { mode: opts.mode || 'dark', assets: opts.assets || {}, dimCaptures: opts.dimCaptures };
    tops.forEach(function (r) { paint(r, grid, all, null, ctx); });
    return { grid: grid, tops: tops };
  }

  // flatten lists resolved blocks, each before what is in it.
  function flatten(tops) {
    var out = [];
    var go = function (r, depth, parent) { r.depth = depth; r.parent = parent || null; out.push(r); (r.kids || []).forEach(function (k) { go(k, depth + 1, r); }); };
    tops.forEach(function (r) { go(r, 0, null); });
    return out;
  }

  // ---------------------------------------------------------------
  // Components: the library is made by the import (component.js-free:
  // see the recognizers below), from the captures that ship.

  var shippedLib = null;
  function defaultLib() { return shippedLib || (shippedLib = library()); }

  var api = {
    FORMAT: FORMAT, VERSION: VERSION, GROUND: GROUND, BORDERS: BORDERS, EXTRA_STYLES: EXTRA_STYLES,
    TYPE_DEFAULTS: TYPE_DEFAULTS, TYPE_LABELS: TYPE_LABELS, EDITABLE: EDITABLE, H_CONSTRAINTS: H_CONSTRAINTS, V_CONSTRAINTS: V_CONSTRAINTS, constrain: constrain,
    graphemes: graphemes, textWidth: textWidth, charWidth: charWidth, repeat: repeat, clone: clone, clamp: clamp, uid: uid,
    styleNames: styleNames, styleDef: styleDef, style: style, knownStyle: knownStyle, isGradient: isGradient, palette: palette,
    resolveColor: resolveColor, gradientColor: gradientColor,
    parseRuns: parseRuns, escapeMarkup: escapeMarkup, plainOf: plainOf, cellsOf: cellsOf,
    makeGrid: makeGrid, gridText: gridText, sameCell: sameCell, visible: visible, diffGrids: diffGrids, parseAnsi: parseAnsi,
    node: node, fillNode: fillNode, walk: walk, findComponent: findComponent,
    resolveTree: resolveTree, measure: measure, arrange: arrange, layoutScreen: layoutScreen, render: render, flatten: flatten,
    defaultLib: defaultLib,
  };
  root.BroomCore = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;

  // The rest of the model is in the files that follow (import.js,
  // library.js, doc.js, edit.js, brief.js); each adds to BroomCore.
  function library() { return api.library ? api.library() : []; }
})(typeof window !== 'undefined' ? window : globalThis);
