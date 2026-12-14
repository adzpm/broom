// The model of the screen designer, without a page: the design file,
// the elements and how each draws into a grid of terminal cells, the
// import of captured screens, and the Markdown brief. The page
// (app.js) and the tests (test/core.test.js, run with node) both use it.
(function (root) {
  'use strict';

  var THEME = root.BROOM_THEME;
  var FORMAT = 'broom-design';
  var VERSION = 4;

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

  // width is the number of cells a grapheme takes.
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

  // ---------------------------------------------------------------
  // Styles: the named styles of the theme, and a few the theme draws
  // with methods (a gradient, the band of the cursor, a key chip).

  var EXTRA_STYLES = {
    plain: { fg: null, bold: false, note: 'the terminal default color' },
    grad: { fg: 'gradient', bold: true, note: 'the brand gradient (Theme.Grad, headings)' },
    band: { fg: 'gradient', bold: true, reverse: true, note: 'a solid band in the gradient (Theme.Band, the cursor)' },
    chip: { fg: 'text', bold: true, reverse: true, note: 'a key as a reversed chip (Theme.Chip)' },
  };

  function styleNames() {
    return Object.keys(THEME.styles).concat(Object.keys(EXTRA_STYLES));
  }

  function styleDef(name) {
    return THEME.styles[name] || EXTRA_STYLES[name] || THEME.styles.text;
  }

  // style turns a style name and overrides into the attributes of a cell.
  function style(name, over) {
    var d = styleDef(name);
    var s = { fg: d.fg, bold: !!d.bold, reverse: !!d.reverse, underline: false, name: name };
    if (over) {
      if (over.bold) s.bold = true;
      if (over.underline) s.underline = true;
    }
    return s;
  }

  function palette(mode) { return THEME[mode === 'light' ? 'light' : 'dark']; }

  // rampAt is the color of the gradient at x, 0..1, as ui.gradient
  // picks it: a triangle wave over the ramp, so that it has no seam.
  function rampAt(mode, x) {
    var ramp = palette(mode).ramp;
    x = ((x % 1) + 1) % 1;
    x = 1 - Math.abs(2 * x - 1);
    return ramp[Math.floor(x * (ramp.length - 1))];
  }

  // The background a terminal is drawn on: not part of the theme,
  // broom draws on whatever the terminal has.
  var GROUND = { dark: '#16130F', light: '#FBF8F3' };

  function resolveColor(fg, mode, gx) {
    if (!fg) return null;
    if (fg === 'gradient') return rampAt(mode, gx || 0);
    if (fg.charAt(0) === '#') return fg;
    return palette(mode).colors[fg] || null;
  }

  // ---------------------------------------------------------------
  // Markup: text holds {style:words} for words in another style than
  // the element's; {{ and }} are braces.

  // parseMarkup turns a line into styled characters: [{g, w, st, gx}].
  // A run in the gradient is colored along its own width, as one call
  // of Theme.Grad colors its text.
  function parseMarkup(line, base) {
    var runs = [];
    var i = 0, buf = '';
    var names = styleNames();
    while (i < line.length) {
      var c = line.charAt(i);
      if (c === '{' && line.charAt(i + 1) === '{') { buf += '{'; i += 2; continue; }
      if (c === '}' && line.charAt(i + 1) === '}') { buf += '}'; i += 2; continue; }
      if (c === '{') {
        var m = /^\{([a-z]+):/.exec(line.slice(i));
        if (m && names.indexOf(m[1]) >= 0) {
          var end = line.indexOf('}', i + m[0].length);
          while (end >= 0 && line.charAt(end + 1) === '}') end = line.indexOf('}', end + 2);
          if (end >= 0) {
            if (buf) { runs.push({ text: buf, st: base }); buf = ''; }
            var inner = line.slice(i + m[0].length, end).replace(/\{\{/g, '{').replace(/\}\}/g, '}');
            runs.push({ text: inner, st: style(m[1], { underline: base.underline }) });
            i = end + 1;
            continue;
          }
        }
      }
      buf += c;
      i++;
    }
    if (buf) runs.push({ text: buf, st: base });

    var out = [];
    runs.forEach(function (r) {
      var gs = graphemes(r.text);
      var measured = r.st.fg === 'gradient' && !r.st.reverse ? r.text.replace(/\s+$/, '') : r.text;
      var total = Math.max(textWidth(measured), 1);
      var col = 0;
      gs.forEach(function (g) {
        var w = charWidth(g);
        // A gradient leaves blanks alone unless it is a band.
        var st = r.st;
        if (g === ' ' && st.fg === 'gradient' && !st.reverse) st = style('plain');
        out.push({ g: g, w: w, st: st, gx: (col / total) * 0.8 });
        col += w;
      });
    });
    return out;
  }

  function plainOf(text) {
    return parseMarkup(text, style('text')).map(function (c) { return c.g; }).join('');
  }

  function escapeMarkup(s) { return s.replace(/\{/g, '{{').replace(/\}/g, '}}'); }

  function charsWidth(chars) {
    var w = 0;
    chars.forEach(function (c) { w += c.w; });
    return w;
  }

  // fitChars cuts styled characters to width, with an ellipsis, or
  // pads them with blanks of the given style.
  function fitChars(chars, width, pad) {
    var out = [], w = 0;
    var total = charsWidth(chars);
    if (total > width) {
      for (var i = 0; i < chars.length; i++) {
        if (w + chars[i].w > width - 1) break;
        out.push(chars[i]);
        w += chars[i].w;
      }
      if (width > 0) { out.push({ g: '…', w: 1, st: chars[Math.max(out.length - 1, 0)] ? chars[Math.max(out.length - 1, 0)].st : style('text') }); w++; }
    } else {
      out = chars.slice();
      w = total;
    }
    while (w < width) { out.push({ g: ' ', w: 1, st: pad || style('plain') }); w++; }
    return out;
  }

  // wrapChars breaks styled characters into lines of at most width.
  function wrapChars(chars, width) {
    if (width <= 0) return [];
    var lines = [], line = [], w = 0, lastSpace = -1;
    chars.forEach(function (c) {
      if (w + c.w > width) {
        if (lastSpace >= 0 && c.g !== ' ') {
          var rest = line.slice(lastSpace + 1);
          lines.push(line.slice(0, lastSpace));
          line = rest;
          w = charsWidth(line);
        } else {
          lines.push(line);
          line = [];
          w = 0;
        }
        lastSpace = -1;
        if (c.g === ' ' && line.length === 0) return;
      }
      if (c.g === ' ') lastSpace = line.length;
      line.push(c);
      w += c.w;
    });
    lines.push(line);
    return lines;
  }

  // ---------------------------------------------------------------
  // The grid: cols by rows cells. A wide character takes its cell and
  // the next, which holds ''.

  function blankCell() { return { ch: ' ', fg: null, bg: null, bold: false, underline: false, reverse: false, dim: false }; }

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

  // A painter draws into the box of one element, in cells relative to
  // it, and clips at its edges and at the screen's.
  function painter(grid, box, mode, dim, clear) {
    function put(x, y, g, w, st, gx) {
      if (x < 0 || y < 0 || x + w > box.w || y >= box.h) return;
      // An element that is not opaque lets what is under its blanks show.
      if (clear && g === ' ' && !st.reverse && !st.bg) return;
      var ax = box.x + x, ay = box.y + y;
      if (ax < 0 || ay < 0 || ax + w > grid.cols || ay >= grid.rows) return;
      var cell = grid.cells[ay * grid.cols + ax];
      var fg = resolveColor(st.fg, mode, gx);
      cell.ch = g;
      cell.fg = fg;
      cell.bg = st.bg ? resolveColor(st.bg, mode, gx) : null;
      cell.bold = !!st.bold;
      cell.underline = !!st.underline;
      cell.reverse = !!st.reverse;
      cell.dim = !!dim;
      if (w === 2 && ax + 1 < grid.cols) {
        var next = grid.cells[ay * grid.cols + ax + 1];
        next.ch = '';
        next.fg = fg; next.bg = cell.bg; next.reverse = cell.reverse; next.bold = cell.bold; next.underline = cell.underline; next.dim = cell.dim;
      }
    }
    return {
      box: box,
      mode: mode,
      chars: function (x, y, chars) {
        var col = x;
        chars.forEach(function (c) { put(col, y, c.g, c.w, c.st, c.gx); col += c.w; });
        return col;
      },
      text: function (x, y, text, st) {
        return this.chars(x, y, parseMarkup(text, st));
      },
      // grad draws text along the gradient, shifted by phase; light
      // draws it in regular weight.
      grad: function (x, y, text, phase, reverse, light) {
        var gs = graphemes(text);
        var total = Math.max(textWidth(text), 1);
        var col = 0;
        var st = { fg: 'gradient', bold: !light, reverse: !!reverse };
        gs.forEach(function (g) {
          var w = charWidth(g);
          if (g === ' ' && !reverse) { col += w; return; }
          put(x + col, y, g, w, st, (col / total) * 0.8 + (phase || 0));
          col += w;
        });
        return x + col;
      },
      cell: function (x, y, g, st, gx) { put(x, y, g, charWidth(g) || 1, st, gx); },
      clear: function () {
        for (var y = 0; y < box.h; y++) for (var x = 0; x < box.w; x++) put(x, y, ' ', 1, style('plain'));
      },
    };
  }

  // ---------------------------------------------------------------
  // Elements: what each draws, its defaults and its fields.

  function upper(s) { return (s || '').toLocaleUpperCase(); }

  function pad(el) {
    var p = el.props.padding || [0, 0, 0, 0];
    return { t: p[0] || 0, r: p[1] || 0, b: p[2] || 0, l: p[3] || 0 };
  }

  // inner is the box of an element less its padding.
  function inner(el) {
    var p = pad(el);
    return { x: p.l, y: p.t, w: Math.max(el.w - p.l - p.r, 0), h: Math.max(el.h - p.t - p.b, 0) };
  }

  function mainStyle(el, fallback) {
    return style(el.props.style || fallback || 'text', { bold: el.props.bold, underline: el.props.underline });
  }

  // paint draws plain text in one style of the theme: the gradient and
  // the band along the ramp, as Theme.Grad and Theme.Band do, the others
  // in their color. It returns the column after the text.
  function paint(p, x, y, text, name, phase, light) {
    if (name === 'grad' || name === 'band') return p.grad(x, y, text, phase || 0, name === 'band', light);
    return p.text(x, y, escapeMarkup(text), style(name || 'text'));
  }

  // drawLines draws lines of markup into the inner box, aligned and
  // wrapped as the element asks.
  function drawLines(p, el, lines, st, top) {
    var ib = inner(el);
    var y = ib.y + (top || 0);
    lines.forEach(function (line) {
      var chars = parseMarkup(line, st);
      var parts = el.props.wrap ? wrapChars(chars, ib.w) : [chars];
      parts.forEach(function (part) {
        if (y >= ib.y + ib.h) return;
        var w = charsWidth(part);
        if (!el.props.wrap && w > ib.w) part = fitChars(part, ib.w);
        w = charsWidth(part);
        var x = ib.x;
        if (el.props.align === 'center') x += Math.max(Math.floor((ib.w - w) / 2), 0);
        if (el.props.align === 'right') x += Math.max(ib.w - w, 0);
        p.chars(x, y, part);
        y++;
      });
    });
    return y;
  }

  // Lipgloss's borders.
  var BORDERS = {
    normal: '┌─┐│┘─└│',
    rounded: '╭─╮│╯─╰│',
    thick: '┏━┓┃┛━┗┃',
    double: '╔═╗║╝═╚║',
    block: '████████',
    hidden: '        ',
  };

  var KEY_SEP = /^(\S+)\s+(.*)$/;

  function keyItems(text) {
    return (text || '').split('\n').filter(function (l) { return l.trim() !== ''; }).map(function (l) {
      var m = KEY_SEP.exec(l.trim());
      return m ? { key: m[1], desc: m[2] } : { key: l.trim(), desc: '' };
    });
  }

  // splitRight splits an item of a list into its text and the part
  // set against the right edge, after a tab.
  function splitRight(item) {
    var i = item.indexOf('\t');
    return i < 0 ? [item, ''] : [item.slice(0, i), item.slice(i + 1)];
  }

  // upperChars puts styled characters in capitals, as Theme.Upper does
  // for a badge; a letter that would take more cells stays as it is.
  function upperChars(chars) {
    return chars.map(function (c) {
      var u = upper(c.g);
      return u !== c.g && charWidth(u) === c.w && graphemes(u).length === 1 ? { g: u, w: c.w, st: c.st, gx: c.gx } : c;
    });
  }

  // itemParts splits an item of a list: its text, its badge and the
  // measures on its right, set apart by tabs. With one tab, what
  // follows it is the measures; with two, the middle part is the badge.
  function itemParts(item) {
    var p = item.split('\t');
    if (p.length === 1) return { text: p[0], badge: '', right: '' };
    if (p.length === 2) return { text: p[0], badge: '', right: p[1] };
    return { text: p[0], badge: p[1], right: p.slice(2).join(' ') };
  }

  // listRow lays a row out as Tree.renderRow does: the label, then the
  // badge standing at the right edge of the room the measures leave,
  // against them (at least two cells from the label), then the
  // measures themselves at the edge.
  function listRow(el, item, st) {
    var ib = inner(el);
    var parts = itemParts(item);
    var left = parseMarkup(parts.text, st);
    var right = parts.right ? parseMarkup(parts.right, style(el.props.rightStyle || 'muted')) : [];
    var badge = parts.badge ? upperChars(parseMarkup(parts.badge, style('warn'))) : [];
    var sep = right.length ? 1 : 0;
    var room = ib.w - charsWidth(right) - sep;
    if (badge.length) {
      badge = fitChars(badge, Math.min(charsWidth(badge), Math.max(room - 2, 0)));
      var labelRoom = Math.max(room - charsWidth(badge) - 2, 0);
      left = fitChars(left, labelRoom).concat(fitChars([], room - labelRoom - charsWidth(badge))).concat(badge);
      // fitChars with no text is the blank the badge is set off by
    } else if (right.length) {
      left = fitChars(left, Math.max(room, 0));
    }
    if (right.length) left = left.concat([{ g: ' ', w: 1, st: style('plain') }], right);
    return left;
  }

  var PARTIALS = ['', '╸', '╸', '╸', '━', '━', '━', '━'];
  // EIGHTHS are the heads of the lane between whole cells.
  var EIGHTHS = ['', '▏', '▎', '▍', '▌', '▋', '▊', '▉'];

  // DOT sets the parts of the title bar and of a fact apart.
  var DOT = '·';

  var TYPES = {
    header: {
      label: 'Header',
      size: [80, 2],
      props: { variant: 'bar', brand: 'broom', title: 'Junk cleanup', badge: 'sandbox', status: 'scanned in 0.0s', facts: 'Home\t~ {muted:·} {warn:SANDBOX}\nVolume\t163 GB free of 494 GB\nLast run\tnone yet\nConfig\tnone', keys: '', rule: false,
        brandStyle: 'band', titleStyle: 'grad', badgeStyle: 'warn', statusStyle: 'muted', labelStyle: 'hot', factStyle: 'text', keyStyle: 'chip', descStyle: 'muted', ruleStyle: 'grad' },
      fields: [['variant', 'select', ['bar', 'masthead']], ['brand', 'string', null, ['variant', 'bar']], ['title', 'string', null, ['variant', 'bar']], ['badge', 'string', null, ['variant', 'bar']], ['status', 'string', null, ['variant', 'bar']], ['facts', 'textarea', null, ['variant', 'masthead']], ['keys', 'textarea', null, ['variant', 'masthead']], ['rule', 'bool'],
        ['brandStyle', 'style', null, ['variant', 'bar']], ['titleStyle', 'style', null, ['variant', 'bar']], ['badgeStyle', 'style', null, ['variant', 'bar']], ['statusStyle', 'style', null, ['variant', 'bar']],
        ['labelStyle', 'style', null, ['variant', 'masthead']], ['factStyle', 'style', null, ['variant', 'masthead']], ['keyStyle', 'style', null, ['variant', 'masthead']], ['descStyle', 'style', null, ['variant', 'masthead']], ['ruleStyle', 'style']],
      draw: function (p, el) {
        var w = el.w, P = el.props;
        // The masthead: a line of air, then four lines.
        var bottom = P.variant === 'masthead' ? 5 : 1;
        if (P.variant === 'masthead') {
          var facts = (P.facts || '').split('\n').filter(Boolean).map(function (l) { return splitRight(l); });
          var widest = 0, fw = 0;
          facts.forEach(function (f) { widest = Math.max(widest, textWidth(upper(f[0]))); });
          facts.slice(0, 4).forEach(function (f, y) {
            paint(p, 1, 1 + y, upper(f[0]), P.labelStyle || 'hot');
            fw = Math.max(fw, p.text(1 + widest + 1, 1 + y, f[1], style(P.factStyle || 'text')) - 1);
          });
          // The keys, in columns of four set against the right edge
          // (shell.mastheadLines).
          var keys = keyItems(P.keys);
          var widths = [];
          for (var c = 0; c * 4 < keys.length; c++) {
            var cw = 0;
            for (var r = 0; r < 4 && c * 4 + r < keys.length; r++) {
              var it = keys[c * 4 + r];
              cw = Math.max(cw, textWidth(' ' + it.key + ' ') + 1 + textWidth(it.desc));
            }
            widths.push(cw);
          }
          var kw = widths.reduce(function (a, b) { return a + b; }, 0) + 3 * Math.max(widths.length - 1, 0);
          var kx = Math.max(w - 1 - kw, 1 + fw + 3);
          widths.forEach(function (cw, c) {
            for (var r = 0; r < 4 && c * 4 + r < keys.length; r++) {
              var it = keys[c * 4 + r];
              var end = paint(p, kx, 1 + r, ' ' + it.key + ' ', P.keyStyle || 'chip');
              paint(p, end + 1, 1 + r, it.desc, P.descStyle || 'muted');
            }
            kx += cw + 3;
          });
        } else {
          // The title bar: all of it in capitals, its parts set apart by
          // a dot, or by blanks where the dots leave too little room
          // (App.titleBar).
          var run = function (t, st) { return parseMarkup(escapeMarkup(t), style(st)); };
          var brand = run(' ' + upper(P.brand || 'broom') + ' ', P.brandStyle || 'band');
          var lefts = P.title ? [run(upper(P.title), P.titleStyle || 'grad')] : [];
          var rights = [];
          if (P.badge) rights.push(run(upper(P.badge), P.badgeStyle || 'warn'));
          if (P.status) rights.push(run(upper(P.status), P.statusStyle || 'muted'));
          var join = function (sep) {
            var l = brand.slice(), r = [];
            lefts.forEach(function (x) { l = l.concat(sep(), x); });
            rights.forEach(function (x, i) { r = r.concat(i ? sep() : [], x); });
            if (rights.length) r = r.concat(run(' ', 'plain'));
            return [l, r];
          };
          var lr = join(function () { return run(' ' + DOT + ' ', 'muted'); });
          if (charsWidth(lr[0]) + charsWidth(lr[1]) >= w) lr = join(function () { return run('  ', 'plain'); });
          p.chars(0, 0, lr[0]);
          p.chars(w - charsWidth(lr[1]), 0, lr[1]);
        }
        if (P.rule) paint(p, 0, bottom, repeat('▀', w), P.ruleStyle || 'grad');
      },
    },
    text: {
      label: 'Text',
      size: [30, 1],
      props: { text: 'Text', style: 'text', bold: false, underline: false, align: 'left', wrap: false },
      fields: [['text', 'textarea'], ['style', 'style'], ['bold', 'bool'], ['underline', 'bool'], ['align', 'select', ['left', 'center', 'right']], ['wrap', 'bool']],
      draw: function (p, el) { drawLines(p, el, (el.props.text || '').split('\n'), mainStyle(el)); },
    },
    list: {
      label: 'List',
      size: [80, 5],
      props: { items: ' ◼ ▾ System junk\t\t14 items     42 MB\n ◼   ▸ Application caches\t\t 8 items     36 MB\n ◻   ▸ Trash\tcaution\t 2 items    5.3 MB\n ◻   ▸ Chrome history\t{bad:no access}\t 2 items    934 kB\n ◻   ▸ com.acme.backup\t{muted:broken}\t', cursor: 0, cursorStyle: 'band', style: 'text', rightStyle: 'muted' },
      fields: [['items', 'textarea'], ['cursor', 'number'], ['cursorStyle', 'select', ['band', 'pill', 'none']], ['style', 'style'], ['rightStyle', 'style']],
      draw: function (p, el) {
        var ib = inner(el);
        var items = (el.props.items || '').split('\n');
        var st = mainStyle(el);
        var cursor = el.props.cursorStyle === 'none' ? -1 : (el.props.cursor | 0);
        items.forEach(function (item, i) {
          var y = ib.y + i;
          if (y >= ib.y + ib.h) return;
          var plain = function (s) { return parseMarkup(s, st).map(function (c) { return c.g; }).join(''); };
          if (i === cursor && el.props.cursorStyle === 'pill') {
            var text = fitChars(parseMarkup(escapeMarkup('  ' + plain(splitRight(item)[0]) + '  '), style('plain')), ib.w);
            p.grad(ib.x, y, text.map(function (c) { return c.g; }).join(''), 0, true);
            return;
          }
          // An indented line under the cursor's item is its description:
          // the band goes on over it, in lighter type.
          if (i === cursor + 1 && el.props.cursorStyle === 'pill' && /^ {4}/.test(item)) {
            var under = fitChars(parseMarkup(escapeMarkup('  ' + plain(item)), style('plain')), ib.w);
            p.grad(ib.x, y, under.map(function (c) { return c.g; }).join(''), 0, true, true);
            return;
          }
          if (i === cursor) {
            var row = listRow(el, item, st).map(function (c) { return c.g; }).join('');
            var line = fitChars(parseMarkup(escapeMarkup(row), style('plain')), ib.w).map(function (c) { return c.g; }).join('');
            p.grad(ib.x, y, line, 0, true);
            return;
          }
          var indent = el.props.cursorStyle === 'pill' ? 2 : 0;
          var chars = listRow({ w: el.w - indent, props: el.props, h: el.h }, item, st);
          p.chars(ib.x + indent, y, fitChars(chars, ib.w - indent));
        });
      },
    },
    progress: {
      label: 'Progress bar',
      size: [72, 1],
      props: { variant: 'lane', fraction: 0.4, fillStyle: 'grad', trackStyle: 'faint' },
      fields: [['variant', 'select', ['lane', 'bar']], ['fraction', 'number'], ['fillStyle', 'style'], ['trackStyle', 'style']],
      draw: function (p, el) {
        var ib = inner(el), f = Math.min(Math.max(+el.props.fraction || 0, 0), 1);
        var width = ib.w;
        var cells = f * width, whole = Math.floor(cells), part = Math.floor((cells - whole) * 8);
        if (el.props.variant === 'lane') {
          // A solid bar that grows by eighths over a track of grey
          // blocks (ui.Theme.Lane).
          var solid = repeat('█', whole), filled = whole;
          if (part > 0 && whole < width) { solid += EIGHTHS[part]; filled++; }
          paint(p, ib.x, ib.y, solid, el.props.fillStyle || 'grad');
          paint(p, ib.x + filled, ib.y, repeat('█', width - filled), el.props.trackStyle || 'faint');
          return;
        }
        var full = repeat('━', whole), used = whole;
        if (part > 0 && whole < width) { full += PARTIALS[part]; used++; }
        paint(p, ib.x, ib.y, full, el.props.fillStyle || 'grad');
        paint(p, ib.x + used, ib.y, repeat('─', width - used), el.props.trackStyle || 'faint');
      },
    },
    buttons: {
      label: 'Big buttons',
      size: [35, 3],
      props: { yesKey: 'y', yes: 'Clean now', noKey: 'n', no: 'Go back', phase: 0, yesStyle: 'grad', yesLabelStyle: 'title', noStyle: 'text', frameStyle: 'muted' },
      fields: [['yesKey', 'string'], ['yes', 'string'], ['noKey', 'string'], ['no', 'string'], ['phase', 'number'], ['yesStyle', 'style'], ['yesLabelStyle', 'style'], ['noStyle', 'style'], ['frameStyle', 'style']],
      draw: function (p, el) {
        var P = el.props, ph = +P.phase || 0;
        var yes = ' ' + P.yesKey + '  ' + upper(P.yes) + ' ';
        var no = ' ' + P.noKey + '  ' + upper(P.no) + ' ';
        var yw = textWidth(yes), nw = textWidth(no);
        // Both buttons are framed alike: the one that acts in the
        // gradient (or its style), its label in bold; the other in a
        // quiet line.
        var ys = P.yesStyle || 'grad', fs = P.frameStyle || 'muted';
        var Y = function (x, y, s, phase) {
          if (ys === 'grad') return p.grad(x, y, s, phase);
          return p.text(x, y, escapeMarkup(s), style(ys));
        };
        Y(0, 0, '┌' + repeat('─', yw) + '┐', ph);
        Y(0, 1, '│', ph);
        paint(p, 1, 1, yes, P.yesLabelStyle || 'title');
        Y(1 + yw, 1, '│', ph + 0.5);
        Y(0, 2, '└' + repeat('─', yw) + '┘', ph);
        var nx = yw + 2 + 3;
        paint(p, nx, 0, '┌' + repeat('─', nw) + '┐', fs);
        paint(p, nx, 1, '│', fs);
        paint(p, nx + 1, 1, no, P.noStyle || 'text');
        paint(p, nx + 1 + nw, 1, '│', fs);
        paint(p, nx, 2, '└' + repeat('─', nw) + '┘', fs);
      },
    },
    bignum: {
      label: 'Big number',
      size: [16, 3],
      props: { value: '≈ 83 MB', digitStyle: 'grad', unitStyle: 'title', signStyle: 'muted' },
      fields: [['value', 'string'], ['digitStyle', 'style'], ['unitStyle', 'style'], ['signStyle', 'style']],
      draw: function (p, el) {
        var size = el.props.value || '';
        var sign = '';
        var sp = size.indexOf(' ');
        if (sp > 0 && !/[0-9]/.test(size.slice(0, sp))) { sign = size.slice(0, sp); size = size.slice(sp + 1); }
        var num = size.split(' ')[0], unit = size.slice(num.length + 1);
        var rows = ['', '', ''];
        for (var k = 0; k < num.length; k++) {
          var g = bigGlyph(num.charAt(k));
          if (!g) { paint(p, 0, 2, (sign + ' ' + size).trim(), el.props.unitStyle || 'title'); return; }
          for (var r = 0; r < 3; r++) rows[r] += g[r] + ' ';
        }
        var x0 = 0;
        if (sign) { paint(p, 0, 1, sign, el.props.signStyle || 'muted'); x0 = textWidth(sign) + 1; }
        for (var y = 0; y < 3; y++) paint(p, x0, y, rows[y], el.props.digitStyle || 'grad');
        paint(p, x0 + textWidth(rows[2]), 2, unit, el.props.unitStyle || 'title');
      },
    },
    box: {
      label: 'Box',
      size: [30, 5],
      props: { border: 'rounded', borderStyle: 'muted', title: '', titleStyle: 'grad', text: 'Inside the box', style: 'text', bold: false, underline: false, align: 'left', wrap: true, padding: [0, 1, 0, 1] },
      fields: [['border', 'select', Object.keys(BORDERS)], ['borderStyle', 'style'], ['title', 'string'], ['titleStyle', 'style'], ['text', 'textarea'], ['style', 'style'], ['bold', 'bool'], ['underline', 'bool'], ['align', 'select', ['left', 'center', 'right']], ['wrap', 'bool']],
      draw: function (p, el) {
        var b = BORDERS[el.props.border] || BORDERS.normal;
        var bs = style(el.props.borderStyle || 'muted');
        var w = el.w, h = el.h;
        if (w < 2 || h < 2) return;
        var line = function (x, y, ch) { if (b[0] !== ' ' || el.props.border === 'hidden') p.cell(x, y, ch, bs); };
        line(0, 0, b[0]); line(w - 1, 0, b[2]); line(w - 1, h - 1, b[4]); line(0, h - 1, b[6]);
        for (var x = 1; x < w - 1; x++) { line(x, 0, b[1]); line(x, h - 1, b[5]); }
        for (var y = 1; y < h - 1; y++) { line(0, y, b[7]); line(w - 1, y, b[3]); }
        if (el.props.title) {
          // The title sits in the top border, a blank on each side.
          var t = el.props.title;
          var tw = textWidth(t);
          p.cell(2, 0, ' ', style('plain'));
          p.cell(3 + tw, 0, ' ', style('plain'));
          if (el.props.titleStyle === 'grad') p.grad(3, 0, upper(t), 0, false);
          else p.text(3, 0, escapeMarkup(t), style(el.props.titleStyle || 'title'));
        }
        var lines = (el.props.text || '').split('\n');
        var shrunk = { w: w - 2, h: h - 2, props: el.props };
        var sub = painter.sub(p, 1, 1, w - 2, h - 2);
        drawLines(sub, shrunk, lines, mainStyle(el));
      },
    },
    separator: {
      label: 'Separator',
      size: [80, 1],
      props: { char: '─', style: 'rule', orientation: 'horizontal' },
      fields: [['char', 'select', ['─', '━', '▔', '▀', '═', '┄', '│', '┃']], ['style', 'style'], ['orientation', 'select', ['horizontal', 'vertical']]],
      draw: function (p, el) {
        var ib = inner(el), st = mainStyle(el, 'rule');
        var ch = el.props.char || '─';
        if (el.props.orientation === 'vertical') {
          for (var y = 0; y < ib.h; y++) {
            if (st.fg === 'gradient') p.grad(ib.x, ib.y + y, ch, y / Math.max(ib.h, 1) * 0.8, st.reverse);
            else p.text(ib.x, ib.y + y, ch, st);
          }
          return;
        }
        if (st.fg === 'gradient') p.grad(ib.x, ib.y, repeat(ch, ib.w), 0, st.reverse);
        else p.text(ib.x, ib.y, repeat(ch, ib.w), st);
      },
    },
    keyhints: {
      label: 'Key hints',
      size: [80, 1],
      props: { keys: '↑/k up\n↓/j down\nenter open\n? help\nq quit', variant: 'chips', padding: [0, 0, 0, 1], keyStyle: 'chip', descStyle: 'muted' },
      fields: [['keys', 'textarea'], ['variant', 'select', ['chips', 'column']], ['keyStyle', 'style'], ['descStyle', 'style']],
      draw: function (p, el) {
        var ib = inner(el);
        var items = keyItems(el.props.keys);
        if (el.props.variant === 'column') {
          var kw = 0;
          items.forEach(function (it) { kw = Math.max(kw, textWidth(it.key) + 2); });
          items.forEach(function (it, i) {
            paint(p, ib.x, ib.y + i, ' ' + it.key + ' ', el.props.keyStyle || 'chip');
            paint(p, ib.x + kw + 1, ib.y + i, it.desc, 'text');
          });
          return;
        }
        var chars = [];
        items.forEach(function (it, i) {
          if (i) chars = chars.concat(parseMarkup('  ', style('plain')));
          chars = chars.concat(parseMarkup(escapeMarkup(' ' + it.key + ' '), style(el.props.keyStyle || 'chip')), parseMarkup(' ', style('plain')), parseMarkup(escapeMarkup(it.desc), style(el.props.descStyle || 'muted')));
        });
        if (charsWidth(chars) > ib.w) chars = fitChars(chars, ib.w);
        p.chars(ib.x, ib.y, chars);
      },
    },
    checkbox: {
      label: 'Checkbox / toggle row',
      size: [60, 1],
      props: { variant: 'checkbox', state: 'on', label: 'Application caches', value: 'Automatic (English)', labelWidth: 38, focused: false, style: 'text' },
      fields: [['variant', 'select', ['checkbox', 'toggle']], ['state', 'select', ['on', 'off', 'some']], ['label', 'string'], ['value', 'string'], ['labelWidth', 'number'], ['focused', 'bool'], ['style', 'style']],
      draw: function (p, el) {
        var ib = inner(el), P = el.props, st = mainStyle(el);
        var text;
        if (P.variant === 'toggle') {
          var lw = Math.max(P.labelWidth | 0, 0);
          var label = '    ' + P.label;
          label += repeat(' ', Math.max(lw - textWidth(label), 1));
          var value = P.focused ? '‹ ' + P.value + ' ›' : P.value;
          text = escapeMarkup(label) + (P.focused ? escapeMarkup(value) : '{muted:' + escapeMarkup(value) + '}');
        } else {
          var box = P.state === 'on' ? '◼' : P.state === 'some' ? '◧' : '◻';
          text = ' ' + box + ' ' + escapeMarkup(P.label);
        }
        if (P.focused) {
          var line = fitChars(parseMarkup(text, st), ib.w).map(function (c) { return c.g; }).join('');
          p.grad(ib.x, ib.y, line, 0, true);
          return;
        }
        p.chars(ib.x, ib.y, fitChars(parseMarkup(text, st), ib.w));
      },
    },
    tree: {
      label: 'Tree',
      size: [80, 6],
      props: { items: '◧ ▾ System junk\t\t14 items\t42 MB\n◧   ▸ Application caches\t\t8 items\t36 MB\n◼   ▸ Application logs\t\t3 items\t680 kB\n◻   ▸ Trash\tcaution\t2 items\t5.3 MB\n◧ ▾ Browsers\t\t9 items\t14 MB\n◻   ▸ Chrome history\tcaution\t2 items\t934 kB', cursor: 0, countWidth: 11, sizeWidth: 8 },
      fields: [['items', 'textarea'], ['cursor', 'number'], ['countWidth', 'number'], ['sizeWidth', 'number']],
      // Each row is drawn in the tokens of its parent in the library:
      // the cursor's row by Cursor band, a row at the top by Group row,
      // the others by List row; a badge by the Badge of its word.
      draw: function (p, el, ctx) {
        var ib = inner(el);
        var lib = ctx.lib;
        var row = roleProps(lib, 'row'), group = roleProps(lib, 'group'), band = roleProps(lib, 'cursor');
        var cursor = el.props.cursor === undefined ? 0 : +el.props.cursor;
        (el.props.items || '').split('\n').forEach(function (line, i) {
          if (i >= ib.h) return;
          var it = treeItem(line);
          var tok = Object.assign({}, it.depth === 0 ? group : row, { countWidth: el.props.countWidth, sizeWidth: el.props.sizeWidth });
          if (i === cursor) tok = Object.assign(tok, { focused: true, bandStyle: band.bandStyle, pointer: band.pointer });
          drawTreeRow(p, ib.x, ib.y + i, ib.w, it, tok, lib);
        });
      },
    },
    row: {
      label: 'Tree row',
      size: [80, 1],
      props: { item: '◻   ▸ Trash\tcaution\t2 items\t5.3 MB', focused: false, labelStyle: 'text', disabledStyle: 'muted', markerStyle: 'muted', boxAll: 'good', boxNone: 'muted', boxSome: 'accent', boxBlocked: 'muted', countStyle: 'muted', sizeStyle: 'text', bandStyle: 'band', pointer: '', countWidth: 11, sizeWidth: 8, gap: 2 },
      fields: [['item', 'string'], ['focused', 'bool'], ['labelStyle', 'style'], ['disabledStyle', 'style'], ['markerStyle', 'style'], ['boxAll', 'style'], ['boxNone', 'style'], ['boxSome', 'style'], ['boxBlocked', 'style'], ['countStyle', 'style'], ['sizeStyle', 'style'], ['bandStyle', 'style'], ['pointer', 'string'], ['countWidth', 'number'], ['sizeWidth', 'number'], ['gap', 'number']],
      draw: function (p, el, ctx) {
        var ib = inner(el);
        drawTreeRow(p, ib.x, ib.y, ib.w, treeItem(el.props.item || ''), el.props, ctx.lib);
      },
    },
    badge: {
      label: 'Badge',
      size: [12, 1],
      props: { text: 'caution', style: 'warn' },
      fields: [['text', 'string'], ['style', 'style']],
      draw: function (p, el) {
        var ib = inner(el);
        p.chars(ib.x, ib.y, fitChars(upperChars(parseMarkup(escapeMarkup(el.props.text || ''), style(el.props.style || 'warn'))), ib.w));
      },
    },
    instance: {
      label: 'Instance',
      size: [20, 1],
      props: { component: '', overrides: {} },
      fields: [],
      // An instance draws its parent's parts: render expands it first.
      draw: function () {},
    },
    capture: {
      label: 'Captured screen',
      size: [80, 24],
      props: { asset: '', source: '', dim: true },
      fields: [['source', 'readonly'], ['dim', 'bool']],
      draw: function (p, el, ctx) {
        var a = ctx.assets && ctx.assets[el.props.asset];
        if (!a) return;
        var styles = a.styles;
        a.lines.forEach(function (line, y) {
          var gs = graphemes(line);
          var x = 0, k = 0;
          var runs = (a.runs[y] || []);
          var runAt = function (col) {
            for (var r = 0; r < runs.length; r++) if (col >= runs[r][0] && col < runs[r][0] + runs[r][1]) return styles[runs[r][2]];
            return null;
          };
          for (k = 0; k < gs.length; k++) {
            var s = runAt(x) || {};
            var w = charWidth(gs[k]) || 1;
            if (gs[k] !== ' ' || s.reverse || s.bg) p.cell(x, y, gs[k], { fg: s.fg || null, bg: s.bg || null, bold: s.bold, reverse: s.reverse, underline: s.underline }, 0);
            x += w;
          }
        });
      },
    },
  };

  // PRESETS are what the palette offers: broom's parts, as they stand
  // in its screens. Several are one type in another form (a title bar
  // and a masthead are both a header). A preset's props are put over
  // the defaults of its type.
  var PRESETS = [
    { id: 'titlebar', label: 'Title bar', type: 'header', size: [80, 2], props: { variant: 'bar' } },
    { id: 'masthead', label: 'Masthead', type: 'header', size: [80, 5], props: { variant: 'masthead', rule: false, keys: '' } },
    { id: 'text', label: 'Text', type: 'text' },
    { id: 'tree', label: 'Tree list', type: 'tree' },
    { id: 'list', label: 'List with badges', type: 'list' },
    { id: 'menu', label: 'Menu, two-row band', type: 'list', size: [80, 6], props: { cursorStyle: 'pill', items: '01  Junk cleanup\n    {muted:Caches, logs, Trash, browser data and developer leftovers}\n{faint:02}  Uninstall applications\n{faint:03}  Large and old files\n{faint:04}  Duplicate files' } },
    { id: 'lane', label: 'Progress lane', type: 'progress', props: { variant: 'lane' } },
    { id: 'share', label: 'Share bar', type: 'progress', props: { variant: 'bar', fraction: 0.6 } },
    { id: 'buttons', label: 'Big buttons', type: 'buttons' },
    { id: 'bignum', label: 'Big number', type: 'bignum' },
    { id: 'box', label: 'Box', type: 'box' },
    { id: 'separator', label: 'Separator', type: 'separator' },
    { id: 'keyhints', label: 'Key hints (footer)', type: 'keyhints' },
    { id: 'checkbox', label: 'Checkbox / toggle row', type: 'checkbox' },
  ];

  // sub is a painter for a box inside another's.
  painter.sub = function (p, x, y, w, h) {
    var outer = p;
    var o = {
      mode: p.mode,
      chars: function (cx, cy, chars) {
        var keep = [], col = 0;
        chars.forEach(function (c) { if (cx + col + c.w <= w && cx + col >= 0) keep.push(c); col += c.w; });
        if (cy < 0 || cy >= h) return cx;
        return outer.chars(x + cx, y + cy, keep) - x;
      },
      text: function (cx, cy, text, st) { return this.chars(cx, cy, parseMarkup(text, st)); },
      grad: function (cx, cy, text, phase, rev, light) { return cy >= 0 && cy < h ? outer.grad(x + cx, y + cy, text, phase, rev, light) - x : cx; },
      cell: function (cx, cy, g, st, gx) { if (cx >= 0 && cx < w && cy >= 0 && cy < h) outer.cell(x + cx, y + cy, g, st, gx); },
    };
    return o;
  };

  function bigGlyph(ch) {
    if (THEME.bigMarks[ch]) return THEME.bigMarks[ch];
    if (ch < '0' || ch > '9') return null;
    var at = (ch.charCodeAt(0) - 48) * 4;
    return THEME.big.map(function (row) { return Array.from(row).slice(at, at + 3).join(''); });
  }

  // ---------------------------------------------------------------
  // The rows of a tree, as Tree.renderRow draws them.

  // BOXES name the token of each checkbox (tree_view.go).
  var BOXES = { '◼': 'boxAll', '◻': 'boxNone', '◧': 'boxSome', '·': 'boxBlocked' };

  // treeItem reads a row of a tree as the designer writes it: the
  // checkbox, a blank, two cells a level, the marker of a group (▾ open,
  // ▸ closed) or two blanks, the label; then after tabs the badge, the
  // count of a group and the size.
  function treeItem(line) {
    var f = (line || '').split('\t');
    var gs = graphemes(f[0]);
    var box = gs[0] || ' ';
    var rest = gs.slice(2).join('');
    var n = /^ */.exec(rest)[0].length;
    var mark = rest.charAt(n);
    var it = { box: box, badge: f[1] || '', count: f[2] || '', size: f[3] || '' };
    if ((mark === '▾' || mark === '▸') && rest.charAt(n + 1) === ' ') {
      it.group = true;
      it.depth = Math.floor(n / 2);
      it.marker = mark + ' ';
      it.label = rest.slice(n + 2);
    } else {
      it.group = false;
      it.depth = Math.max(Math.floor((n - 2) / 2), 0);
      it.marker = '  ';
      it.label = rest.slice(Math.min(2 * it.depth + 2, n));
    }
    return it;
  }

  function padLeftText(s, w) { return repeat(' ', w - textWidth(s)) + s; }

  // badgeLook is how a badge of a row draws: a word marked with a style
  // ({bad:no access}) draws in it; otherwise the Badge of the library
  // whose word it is gives its text and style; a word without one is
  // muted, as Tree.tone has it.
  function badgeLook(word, lib) {
    var m = /^\{([a-z]+):(.*)\}$/.exec(word);
    if (m && styleNames().indexOf(m[1]) >= 0) return { text: m[2], style: m[1] };
    var c = badgeComponent(lib, word);
    if (c) return { text: c.parts[0].props.text || word, style: c.parts[0].props.style || 'muted' };
    return { text: word, style: 'muted' };
  }

  // treeRowChars lays out a row as Tree.renderRow does, in the tokens of
  // its parent, as styled characters exactly width wide.
  function treeRowChars(it, width, T, lib) {
    var lead = ' ' + it.box + ' ' + repeat('  ', it.depth) + it.marker;
    var count = it.count ? padLeftText(it.count, T.countWidth | 0) : '';
    var size = it.size ? padLeftText(it.size, T.sizeWidth | 0) : '';
    var right = count + (count && size ? '  ' : '') + size;
    var sep = right ? 1 : 0;
    var room = width - textWidth(lead) - textWidth(right) - sep;
    var gap = T.gap === undefined ? 2 : T.gap | 0;
    var labelRoom = room;
    var badge = [];
    if (it.badge) {
      var b = badgeLook(it.badge, lib);
      badge = upperChars(parseMarkup(escapeMarkup(b.text), style(b.style)));
      var most = Math.max(room - gap, 0);
      if (charsWidth(badge) > most) badge = most > 0 ? fitChars(badge, most) : [];
      labelRoom = Math.max(room - charsWidth(badge) - gap, 0);
    }
    var plain = style('plain');
    var labelStyle = it.depth > 0 && !it.group && it.box === '·' ? T.disabledStyle : T.labelStyle;
    var out = parseMarkup(' ', plain)
      .concat(parseMarkup(escapeMarkup(it.box), style(T[BOXES[it.box]] || 'muted')))
      .concat(parseMarkup(' ' + repeat('  ', it.depth), plain))
      .concat(parseMarkup(escapeMarkup(it.marker), style(T.markerStyle || 'muted')))
      .concat(labelRoom > 0 ? fitChars(parseMarkup(escapeMarkup(it.label), style(labelStyle || 'text')), labelRoom) : []);
    if (badge.length) out = out.concat(fitChars([], room - labelRoom - charsWidth(badge)), badge);
    if (sep) out = out.concat(parseMarkup(' ', plain));
    if (count) out = out.concat(parseMarkup(escapeMarkup(count), style(T.countStyle || 'muted')));
    if (count && size) out = out.concat(parseMarkup('  ', plain));
    if (size) out = out.concat(parseMarkup(escapeMarkup(size), style(T.sizeStyle || 'text')));
    return out;
  }

  // drawTreeRow draws a row; the cursor's is one band over the width,
  // its own colors gone (Theme.Selected), with the pointer in its first
  // cell.
  function drawTreeRow(p, x, y, width, it, T, lib) {
    var chars = treeRowChars(it, width, T, lib);
    if (!T.focused) { p.chars(x, y, fitChars(chars, width)); return; }
    var line = fitChars(parseMarkup(escapeMarkup(chars.map(function (c) { return c.g; }).join('')), style('plain')), width).map(function (c) { return c.g; }).join('');
    if (T.pointer && line.charAt(0) === ' ') line = T.pointer + line.slice(1);
    paint(p, x, y, line, T.bandStyle || 'band');
  }

  // ---------------------------------------------------------------
  // Components: the parts of broom that every screen shares, each as it
  // is drawn by one place in the Go code. A component (a parent) is a
  // small screen of its own: its parts are elements, placed in its box.
  // A screen holds instances of it; an instance keeps what it changes
  // (overrides, by part and property) and takes the rest from the
  // parent, so that a change to the parent shows on every screen.

  function part(id, type, w, h, props, over) {
    var t = TYPES[type];
    var el = { id: id, type: type, name: t.label, x: 0, y: 0, w: w, h: h, locked: false, hidden: false, group: null, props: Object.assign(clone(t.props), props || {}) };
    return Object.assign(el, over || {});
  }

  function component(id, name, code, w, h, parts, extra) {
    // The part of a parent of one part is named after it.
    if (parts.length === 1 && parts[0].name === TYPES[parts[0].type].label) parts[0].name = name;
    return Object.assign({ id: id, name: name, code: code, w: w, h: h, parts: parts, comments: [] }, extra || {});
  }

  // BADGES are the words broom puts on rows that its screens show, with
  // their tones (ToneWarn, ToneBad, ToneMuted of internal/ui/tree.go), as
  // the modules set them: internal/ui/flow.go (junk cleanup), dupes,
  // large, startup.
  var BADGES = [
    ['caution', 'warn'], ['in use', 'warn'], ['check first', 'warn'], ['partly readable', 'warn'], ['no access', 'bad'],
    ['stays', 'muted'], ['tags differ', 'warn'],
    ['running', 'muted'], ['loaded', 'muted'], ['not loaded', 'muted'], ['disabled', 'warn'], ['broken', 'bad'], ['label clash', 'bad'], ['unreadable', 'bad'],
  ];

  // library makes the components the designer ships with, a fresh copy.
  function library() {
    var tree = 'internal/ui/tree_view.go';
    var lib = [
      component('k-titlebar', 'Title bar', 'internal/shell/frame.go: App.titleBar', 80, 2,
        [part('p1', 'header', 80, 2, { variant: 'bar', brand: 'broom', title: 'Junk cleanup', badge: 'Sandbox', status: 'Scanned in 0.0s', rule: false })]),
      component('k-masthead', 'Masthead', 'internal/shell/frame.go: App.masthead, mastheadLines', 80, 5,
        [part('p1', 'header', 80, 5, { variant: 'masthead', rule: false, keys: '' })]),
      component('k-keyhints', 'Key hints', 'internal/shell/frame.go: App.footer (Theme.Chip)', 80, 1,
        [part('p1', 'keyhints', 80, 1, { keys: 'space select\nenter expand\n/ filter\nc clean selected\n? help' })]),
      component('k-tree', 'Tree list', tree + ': Tree.View', 80, 6, [part('p1', 'tree', 80, 6, {})]),
      component('k-row', 'List row', tree + ': Tree.renderRow', 80, 1,
        [part('p1', 'row', 80, 1, { item: '◻   ▸ Trash\tcaution\t2 items\t5.3 MB' })], { role: 'row' }),
      component('k-group', 'Group row', tree + ': Tree.renderRow (a row at the top: Theme.Title)', 80, 1,
        [part('p1', 'row', 80, 1, { item: '◧ ▾ System junk\t\t14 items\t42 MB', labelStyle: 'title' })], { role: 'group' }),
      component('k-cursor', 'Cursor band', 'internal/ui/theme.go: Theme.Selected (Theme.Band)', 80, 1,
        [part('p1', 'row', 80, 1, { item: '◼   ▸ Application logs\t\t3 items\t680 kB', focused: true })], { role: 'cursor' }),
    ];
    BADGES.forEach(function (b) {
      lib.push(component('k-badge-' + b[0].replace(/ /g, '-'), 'Badge: ' + upper(b[0]), tree + ': Tree.tone (Theme.Upper)', Math.max(textWidth(b[0]), 4), 1,
        [part('p1', 'badge', Math.max(textWidth(b[0]), 4), 1, { text: b[0], style: b[1] })], { role: 'badge', match: b[0] }));
    });
    lib.push(
      component('k-menu', 'Module menu', 'internal/shell/home.go: App.moduleLines, App.band, App.bandUnder', 80, 8,
        [part('p1', 'list', 80, 8, clone(presetProps('menu')))]),
      component('k-settings', 'Settings rows', 'internal/settings/view.go: Screen.viewMain', 80, 8,
        [part('p1', 'list', 80, 8, { cursorStyle: 'band', style: 'plain', cursor: 0, items: '    Language                               ‹ Automatic (English) ›\n    Motion                                 Automatic\n    Large files: at least                  100 MB' })]),
      component('k-rule', 'Rule', 'internal/ui/theme.go: Theme.Line', 80, 1, [part('p1', 'separator', 80, 1, { char: '─', style: 'faint' })]),
      component('k-totals', 'Totals', 'internal/ui/flow_view.go: Flow.totalsLines', 80, 2, [
        part('p1', 'separator', 80, 1, { char: '▔', style: 'faint' }, { name: 'Rule' }),
        part('p2', 'text', 79, 1, { text: '{band: ≈ 83 MB }  SELECTED 21 OF 39', style: 'title', opaque: false }, { name: 'Selection', x: 1, y: 1 }),
      ]),
      component('k-lane', 'Progress lane', 'internal/ui/lane.go: Theme.Lane', 72, 1, [part('p1', 'progress', 72, 1, { variant: 'lane' })]),
      component('k-bar', 'Share bar', 'internal/ui/theme.go: Theme.Bar', 16, 1, [part('p1', 'progress', 16, 1, { variant: 'bar', fraction: 0.6 })]),
      component('k-bignum', 'Big number', 'internal/ui/big.go: Theme.Big', 16, 3, [part('p1', 'bignum', 16, 3, {})]),
      component('k-buttons', 'Big buttons', 'internal/ui/theme.go: Theme.Buttons', 35, 3, [part('p1', 'buttons', 35, 3, {})]),
      component('k-headline', 'Headline with a big number', 'internal/ui/flow_view.go: Flow.viewConfirm, Flow.viewSummary, Flow.bigUnder', 76, 5, [
        part('p1', 'text', 76, 1, { text: 'CLEAN 21 ITEMS {muted:·} {title:≈ 83 MB}', style: 'grad', opaque: false }, { name: 'Headline' }),
        part('p2', 'instance', 76, 3, { component: 'k-bignum', overrides: {} }, { name: 'Big number', y: 2 }),
      ])
    );
    ANSWERED.forEach(function (a) {
      var c = lib.filter(function (k) { return k.id === a[0]; })[0];
      c.comments.push({ id: 'c-' + a[0], anchor: { element: a[1] }, resolved: true, thread: [
        { id: 'm-' + a[0] + '-1', author: REVIEWER, text: a[3], at: a[2] },
        { id: 'm-' + a[0] + '-2', author: 'broom', text: a[4], at: ANSWERED_AT },
      ] });
    });
    return lib;
  }

  // ANSWERED are the comments of a review of the components that a
  // change to broom has answered: they ship resolved, each with its
  // answer, so that a design that holds them (Update to current broom)
  // shows them resolved. A comment of a design is the shipped one when
  // it is on the same parent and of the same minute.
  // [parent, part, when, the comment, the answer]
  var REVIEWER = 'Designer check';
  var ANSWERED_AT = '2026-12-14T12:00:00.000Z';
  var POINTER_GONE = 'Done since #27: in color the band alone shows the cursor, there is no arrow in the first cell. ' +
    'The arrow was in an old design the page kept (Update to current broom brings today’s screens). ' +
    'Only without colors (NO_COLOR) does the row of the cursor keep the arrow, as no band shows there.';
  var ANSWERED = [
    ['k-titlebar', 'p1', '2026-12-14T02:04:00.000Z', 'Remove the gradient stripe.',
      'Done: the brand rule under the title bar is gone; a line of air stands in its place, so the screens keep their rows.'],
    ['k-tree', 'p1', '2026-12-14T02:04:00.000Z', 'Remove the arrow as the first character.', POINTER_GONE],
    ['k-cursor', 'p1', '2026-12-14T02:03:00.000Z', 'No arrow as the first character here. We agreed last time to remove it.', POINTER_GONE],
    ['k-menu', 'p1', '2026-12-14T02:06:00.000Z', 'When an item is selected its text must not move one cell to the right (move the items that are not selected one cell to the right). Remove the arrow at the start.',
      'Done since #27: the chosen module stands in the same column as the others (its number at the third cell, as theirs), and there is no arrow. ' +
      'The shift and the arrow were in an old design the page kept.'],
    ['k-settings', 'p1', '2026-12-14T02:06:00.000Z', 'Remove the arrow as the first character.', POINTER_GONE],
    ['k-lane', 'p1', '2026-12-14T02:07:00.000Z', 'Not underscores: grey blocks for the part not loaded yet.',
      'Done: the part still to come is a track of grey blocks. Without colors it is shaded (░), so the bar and the track still differ.'],
    ['k-buttons', 'p1', '2026-12-14T02:08:00.000Z', 'Draw both buttons alike. No fill on CLEAN NOW. CLEAN NOW is primary (only its frame in the gradient), GO BACK secondary (as now). The same thickness of frame.',
      'Done: both buttons have the same thin frame. The one that acts has no fill: its frame is in the gradient, which breathes, and its label is bold; GO BACK is as it was. ' +
      'Every confirmation draws them so: junk cleanup, uninstall, duplicates, startup, undo, the settings and the wide screens.'],
    ['k-headline', 'p2', '2026-12-14T02:09:00.000Z', 'Leave space between the digits and CLEAN 21 ITEMS...',
      'Done: a line of air between the headline and the big digits, on the confirmation and on the summary.'],
  ];

  function presetProps(id) {
    var pr = PRESETS.filter(function (x) { return x.id === id; })[0];
    return pr ? pr.props || {} : {};
  }

  var shippedLib = null;
  // defaultLib is the shipped library, for drawing without a design.
  function defaultLib() { return shippedLib || (shippedLib = library()); }

  function findComponent(lib, id) {
    lib = lib || defaultLib();
    for (var i = 0; i < lib.length; i++) if (lib[i].id === id) return lib[i];
    return null;
  }

  // roleComponent is the parent a tree draws its rows with; a design
  // that has lost it draws with the shipped one.
  function roleComponent(lib, role) {
    var libs = [lib || defaultLib(), defaultLib()];
    for (var k = 0; k < libs.length; k++) {
      for (var i = 0; i < libs[k].length; i++) if (libs[k][i].role === role && libs[k][i].parts.length) return libs[k][i];
    }
    return null;
  }

  function badgeComponent(lib, word) {
    lib = lib || defaultLib();
    var w = (word || '').toLowerCase();
    for (var i = 0; i < lib.length; i++) if (lib[i].role === 'badge' && lib[i].match === w && lib[i].parts.length) return lib[i];
    return null;
  }

  // roleProps are the tokens a tree takes from a parent of the library.
  function roleProps(lib, role) {
    var c = roleComponent(lib, role);
    return Object.assign(clone(TYPES.row.props), c ? c.parts[0].props : {});
  }

  // expand replaces the instances among elements with the parts of their
  // parents, placed in the instance's box: a part that reaches the right
  // or the bottom edge of its parent stretches with the instance. Each
  // part takes the parent's props with the instance's overrides on top.
  // A part may itself be an instance (a parent inside a parent): the
  // overrides of the outer instance for it go to its first part.
  function expand(els, lib, depth, via) {
    var out = [];
    depth = depth || 0;
    els.forEach(function (el) {
      if (el.type !== 'instance') { out.push(via ? Object.assign({}, el, { via: via }) : el); return; }
      var comp = findComponent(lib, el.props.component);
      if (!comp || depth > 4) return;
      var ov = el.props.overrides || {};
      var dw = el.w - comp.w, dh = el.h - comp.h;
      var path = (via || []).concat([comp.id]);
      var parts = comp.parts.map(function (p) {
        var r = {
          id: el.id + '/' + p.id, type: p.type, name: p.name, part: p.id, instance: el.id,
          x: el.x + p.x, y: el.y + p.y,
          w: Math.max(p.w + (p.x + p.w >= comp.w ? dw : 0), 1), h: Math.max(p.h + (p.y + p.h >= comp.h ? dh : 0), 1),
          locked: el.locked, hidden: el.hidden || p.hidden, group: null,
          props: Object.assign({}, p.props, p.type === 'instance' ? {} : ov[p.id] || {}),
        };
        if (p.type === 'instance') {
          var inner = findComponent(lib, p.props.component);
          var innerOv = clone(p.props.overrides || {});
          if (inner && inner.parts[0] && ov[p.id]) innerOv[inner.parts[0].id] = Object.assign(innerOv[inner.parts[0].id] || {}, ov[p.id]);
          r.props = { component: p.props.component, overrides: innerOv };
        }
        return r;
      });
      expand(parts, lib, depth + 1, path).forEach(function (r) { out.push(r); });
    });
    return out;
  }

  // partProps are the props a part of an instance draws with: the
  // parent's, the overrides over them. For a part that is an instance
  // itself, they are those of the first part of its parent.
  function partProps(lib, comp, p, ov) {
    if (p.type !== 'instance') return Object.assign(clone(TYPES[p.type].props), p.props, ov || {});
    var inner = findComponent(lib, p.props.component);
    if (!inner || !inner.parts[0]) return {};
    var ip = inner.parts[0];
    return Object.assign(clone(TYPES[ip.type].props), ip.props, (p.props.overrides || {})[ip.id] || {}, ov || {});
  }

  // partType is the type a part of an instance draws as.
  function partType(lib, p) {
    if (p.type !== 'instance') return p.type;
    var inner = findComponent(lib, p.props.component);
    return inner && inner.parts[0] ? inner.parts[0].type : 'text';
  }

  // uses counts where each parent shows on a screen: its instances, the
  // parents it is a part of, and for the parents a tree draws with (List
  // row, Group row, Cursor band, the Badges), every tree that does.
  function uses(screen, lib) {
    var n = {};
    var add = function (id) { n[id] = (n[id] || 0) + 1; };
    expand(screen.elements, lib).forEach(function (el) {
      (el.via || []).forEach(add);
      if (el.type !== 'tree') return;
      ['row', 'group', 'cursor'].forEach(function (r) { var c = roleComponent(lib, r); if (c) add(c.id); });
      var seen = {};
      (el.props.items || '').split('\n').forEach(function (l) {
        var b = treeItem(l).badge;
        var c = b && badgeComponent(lib, b);
        if (c && !seen[c.id]) { seen[c.id] = true; add(c.id); }
      });
    });
    return n;
  }

  // usage lists the screens a parent shows on.
  function usage(doc, id) {
    return doc.screens.filter(function (s) { return uses(s, doc.components)[id]; });
  }

  // ---------------------------------------------------------------
  // Rendering a screen.

  // render draws the elements of a screen into a grid, bottom first.
  // opts: mode ('dark' or 'light'), assets, skip (ids to leave out),
  // dimCaptures.
  function render(screen, opts) {
    opts = opts || {};
    var mode = opts.mode || 'dark';
    var grid = makeGrid(screen.cols, screen.rows);
    var lib = opts.lib || defaultLib();
    expand(screen.elements, lib).forEach(function (el) {
      if (el.hidden || (opts.skip && (opts.skip[el.id] || opts.skip[el.instance]))) return;
      var t = TYPES[el.type];
      if (!t) return;
      var p = painter(grid, { x: el.x, y: el.y, w: el.w, h: el.h }, mode, el.type === 'capture' && el.props.dim && opts.dimCaptures !== false, el.props.opaque === false);
      if (el.props.opaque !== false && el.type !== 'capture') p.clear();
      t.draw(p, el, { assets: opts.assets || {}, lib: lib });
    });
    return grid;
  }

  // ---------------------------------------------------------------
  // Captured screens: ANSI text as tmux writes it.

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

  // parseAnsi reads captured text into a grid of cols by rows.
  function parseAnsi(text, cols, rows) {
    var lines = text.replace(/\r/g, '').split('\n');
    if (!rows) rows = lines.length;
    if (!cols) {
      cols = 0;
      lines.forEach(function (l) { cols = Math.max(cols, textWidth(l.replace(/\x1b\[[0-9;:?]*[A-Za-z]/g, '').replace(/\t/g, '        '))); });
    }
    var grid = makeGrid(cols, rows);
    var st = { fg: null, bg: null, bold: false, underline: false, reverse: false };
    lines.slice(0, rows).forEach(function (line, y) {
      var x = 0;
      var i = 0;
      while (i < line.length) {
        var c = line.charAt(i);
        if (c === '\x1b') {
          var m = /^\x1b\[([0-9;:?]*)([A-Za-z])/.exec(line.slice(i));
          if (m) {
            if (m[2] === 'm') sgr(st, m[1]);
            i += m[0].length;
            continue;
          }
          var osc = /^\x1b\][^\x07\x1b]*(\x07|\x1b\\)/.exec(line.slice(i));
          i += osc ? osc[0].length : 1;
          continue;
        }
        if (c === '\t') {
          var to = Math.min((Math.floor(x / 8) + 1) * 8, cols);
          while (x < to) { setCell(grid, x, y, ' ', st); x++; }
          i++;
          continue;
        }
        // One grapheme: the character and its combining marks.
        var rest = line.slice(i);
        var g = graphemes(rest.slice(0, 8))[0];
        var esc = g.indexOf('\x1b');
        if (esc > 0) g = g.slice(0, esc);
        var w = charWidth(g);
        if (w > 0) {
          setCell(grid, x, y, g, st);
          if (w === 2) setCell(grid, x + 1, y, '', st);
          x += w;
        }
        i += g.length;
      }
    });
    return grid;
  }

  function setCell(grid, x, y, ch, st) {
    if (x >= grid.cols || y >= grid.rows) return;
    var c = grid.cells[y * grid.cols + x];
    c.ch = ch; c.fg = st.fg; c.bg = st.bg; c.bold = st.bold; c.underline = st.underline; c.reverse = st.reverse;
  }

  function sgr(st, params) {
    var p = params === '' ? [0] : params.split(/[;:]/).map(function (n) { return n === '' ? 0 : +n; });
    for (var i = 0; i < p.length; i++) {
      var n = p[i];
      if (n === 0) { st.fg = null; st.bg = null; st.bold = false; st.underline = false; st.reverse = false; }
      else if (n === 1) st.bold = true;
      else if (n === 22) st.bold = false;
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

  // ---------------------------------------------------------------
  // Import: a captured grid as elements. What the import recognizes
  // becomes the element broom draws it with; the rest is text.

  function dist(a, b) {
    var d = 0;
    for (var i = 0; i < 3; i++) { var x = parseInt(a.slice(1 + 2 * i, 3 + 2 * i), 16) - parseInt(b.slice(1 + 2 * i, 3 + 2 * i), 16); d += x * x; }
    return d;
  }

  // guessMode tells whether a capture is of the dark or the light theme.
  function guessMode(grid) {
    var score = { dark: 0, light: 0 };
    grid.cells.forEach(function (c) {
      if (!c.fg) return;
      ['dark', 'light'].forEach(function (m) {
        var pal = palette(m);
        if (pal.ramp.indexOf(c.fg) >= 0 || Object.keys(pal.colors).some(function (k) { return pal.colors[k] === c.fg; })) score[m]++;
      });
    });
    return score.light > score.dark ? 'light' : 'dark';
  }

  // cellStyle names the style a captured cell is drawn in.
  function cellStyle(c, mode) {
    if (!c.fg && !c.reverse) return c.bold ? 'title' : 'plain';
    var pal = palette(mode);
    var token = null;
    if (c.fg) {
      ['text', 'muted', 'faint', 'ember', 'saffron', 'lime', 'warn', 'bad'].some(function (k) {
        if (pal.colors[k] === c.fg) { token = k; return true; }
        return false;
      });
      if (!token && pal.ramp.indexOf(c.fg) >= 0) token = 'gradient';
      if (!token) {
        var best = null, bd = Infinity;
        Object.keys(pal.colors).forEach(function (k) { var d = dist(pal.colors[k], c.fg); if (d < bd) { bd = d; best = k; } });
        token = best;
      }
    }
    if (c.reverse) return token === 'gradient' || token === 'ember' || token === 'saffron' || token === 'lime' ? 'band' : 'chip';
    if (token === 'gradient') return 'grad';
    // Warn is the saffron of the ramp in the dark theme; bold tells.
    var bold = !!c.bold;
    var table = {
      text: bold ? 'title' : 'text', muted: 'muted', faint: 'faint', ember: bold ? 'hot' : 'grad',
      saffron: bold ? 'warn' : 'accent', lime: 'good', warn: 'warn', bad: 'bad',
    };
    return table[token] || 'text';
  }

  // styled is a captured grid as rows of [{ch, st}] with style names.
  function styled(grid, mode) {
    var rows = [];
    for (var y = 0; y < grid.rows; y++) {
      var row = [];
      for (var x = 0; x < grid.cols; x++) {
        var c = grid.cells[y * grid.cols + x];
        row.push({ ch: c.ch, st: c.ch === ' ' && !c.reverse ? null : cellStyle(c, mode), raw: c });
      }
      // The ends and the middle of the ramp are colors of the theme
      // too: a cell in one of them next to the gradient is in it.
      var ramp = palette(mode).ramp;
      for (var pass = 0; pass < 2; pass++) {
        for (var i = 0; i < row.length; i++) {
          var cell = row[i];
          if (!cell.st || cell.st === 'grad' || !cell.raw.fg || ramp.indexOf(cell.raw.fg) < 0 || cell.raw.reverse) continue;
          var near = function (d) {
            for (var k = i + d, gap = 0; k >= 0 && k < row.length && gap < 2; k += d) {
              if (row[k].ch === ' ' || row[k].ch === '') { if (row[k].st) return null; gap++; continue; }
              return row[k].st;
            }
            return null;
          };
          if (near(-1) === 'grad' || near(1) === 'grad') cell.st = 'grad';
        }
      }
      rows.push(row);
    }
    return rows;
  }

  function rowText(row, from, to) {
    var s = '';
    for (var x = from || 0; x < (to === undefined ? row.length : to); x++) s += row[x].ch;
    return s;
  }

  // markup writes captured cells as markup in the style base: runs of
  // another style become {style:...}; blanks between two runs of one
  // style belong to it, as a gradient skips the blanks of its text.
  function markup(row, from, to, base) {
    var runs = [];
    for (var x = from; x < to; x++) {
      var c = row[x];
      if (c.ch === '') continue;
      var st = c.st;
      if (st === null) {
        var prev = runs.length ? runs[runs.length - 1].st : null;
        var next = null;
        for (var k = x + 1; k < to; k++) { if (row[k].st !== null) { next = row[k].st; break; } if (row[k].ch !== ' ') break; }
        st = prev !== null && prev === next ? prev : base;
      }
      if (runs.length && runs[runs.length - 1].st === st) runs[runs.length - 1].text += c.ch;
      else runs.push({ st: st, text: c.ch });
    }
    return runs.map(function (r) {
      var t = escapeMarkup(r.text);
      if (r.st === base || r.text.trim() === '') return t;
      return '{' + r.st + ':' + t + '}';
    }).join('').replace(/\s+$/, '');
  }

  // commonStyle is the style most characters of a part of a row have.
  function commonStyle(rows, x0, x1, y0, y1) {
    var count = {};
    for (var y = y0; y < y1; y++) for (var x = x0; x < x1; x++) {
      var c = rows[y][x];
      if (c.st && c.ch.trim()) count[c.st] = (count[c.st] || 0) + 1;
    }
    var best = 'text', n = 0;
    Object.keys(count).forEach(function (k) { if (count[k] > n && k !== 'band' && k !== 'chip') { n = count[k]; best = k; } });
    return best;
  }

  var GLYPHS = '█▀▄▜';

  function isGlyphRow(row, x0, x1) {
    var n = 0;
    for (var x = x0; x < x1; x++) {
      if (GLYPHS.indexOf(row[x].ch) >= 0) n++;
      else if (row[x].ch !== ' ') return false;
    }
    return n > 0;
  }

  // readBig reads big digits from three rows at x; it returns the
  // value and the width it takes, or null.
  function readBig(rows, y, x) {
    var num = '';
    var at = x;
    for (;;) {
      var found = null;
      for (var d = 0; d <= 9 && !found; d++) {
        var g = bigGlyph(String(d));
        if ([0, 1, 2].every(function (r) { return rowText(rows[y + r], at, at + 3) === g[r]; })) found = { ch: String(d), w: 3 };
      }
      if (!found) {
        ['.', ','].forEach(function (m) {
          var g = THEME.bigMarks[m];
          if (!found && [0, 1, 2].every(function (r) { return rowText(rows[y + r], at, at + 1) === g[r]; }) && rowText(rows[y + 2], at, at + 1) !== ' ') found = { ch: m, w: 1 };
        });
      }
      if (!found) break;
      num += found.ch;
      at += found.w + 1;
    }
    return num ? { num: num, end: at } : null;
  }

  function lastCol(row) {
    for (var x = row.length - 1; x >= 0; x--) if (row[x].ch !== ' ' && row[x].ch !== '' || row[x].st === 'band' || row[x].st === 'chip') return x;
    return -1;
  }

  function firstCol(row, from) {
    for (var x = from || 0; x < row.length; x++) if (row[x].ch !== ' ' || row[x].st === 'band' || row[x].st === 'chip') return x;
    return -1;
  }

  // importGrid turns a captured grid into elements. It recognizes the
  // frame of broom (title bar or masthead, the brand rule, key hints),
  // the cursor's band and its list, separators, big digits, buttons and
  // the progress lane; the rest becomes text, row block by row block.
  function importGrid(grid, opts) {
    opts = opts || {};
    var mode = opts.mode || guessMode(grid);
    var rows = styled(grid, mode);
    var W = grid.cols, H = grid.rows;
    var claimed = [];
    for (var y = 0; y < H; y++) claimed.push(new Array(W).fill(false));
    var els = [];
    var n = 0;
    function add(type, x, y, w, h, props, name) {
      var t = TYPES[type];
      var el = { id: opts.ids ? opts.ids() : 'e' + (++n), type: type, name: name || t.label, x: x, y: y, w: w, h: h, locked: false, hidden: false, group: null, props: Object.assign({}, clone(t.props), props) };
      // What the import takes for a component must draw as it was
      // captured; if it does not, it stays text.
      if (type !== 'text') {
        var alone = render({ cols: W, rows: H, elements: [el] }, { mode: mode });
        for (var vy = y; vy < Math.min(y + h, H); vy++) {
          for (var vx = x; vx < Math.min(x + w, W); vx++) {
            var drawn = alone.cells[vy * W + vx].ch, seen = grid.cells[vy * W + vx].ch;
            // The pointer of a capture drawn for NO_COLOR is the
            // band's: the designer draws the band alone.
            if (drawn !== seen && !(seen === THEME.pointer && drawn === ' ' && (type === 'list' || type === 'tree'))) return null;
          }
        }
      }
      els.push(el);
      for (var yy = y; yy < Math.min(y + h, H); yy++) for (var xx = x; xx < Math.min(x + w, W); xx++) claimed[yy][xx] = true;
      return el;
    }
    var text = function (y) { return rowText(rows[y]); };
    var blank = function (y) { return firstCol(rows[y]) < 0; };
    var full = function (y, ch) { var t = text(y).replace(/\s+$/, ''); return t.length >= W * 0.9 && t.split('').every(function (c) { return c === ch; }); };

    // The frame at the top.
    var top = 0;
    // The title bar: the name in a band, then the title, over a line
    // of air (a capture of an older broom has the brand rule there).
    var barAt = text(0).search(/^ \S+ /);
    var ruled = H > 1 && full(1, '▀');
    if (H > 1 && barAt === 0 && (ruled || blank(1)) && (rows[0][1].st === 'band' || grid.cells[1].reverse || !grid.cells.some(function (c) { return c.fg; }))) {
      var r0 = rows[0];
      var line = text(0);
      var bandEnd = 0;
      while (bandEnd < W && (r0[bandEnd].st === 'band' || (grid.cells[bandEnd].reverse))) bandEnd++;
      if (!bandEnd) bandEnd = line.indexOf(' ', 1) + 1;
      var brand = line.slice(0, bandEnd).trim();
      var restL = line.slice(bandEnd);
      var parts = restL.trim().split(/\s{3,}/);
      var title = '', badge = '', status = '';
      // Read the runs after the brand: gradient is the title, warn the
      // badge, muted the status.
      var x = bandEnd;
      while (x < W) {
        var c = r0[x];
        // Blanks and the dots between the parts set nothing apart.
        if (!c.st || c.ch === DOT || c.ch === ' ' && c.st !== 'grad') { x++; continue; }
        var s0 = c.st, start = x;
        while (x < W && (r0[x].st === s0 || (r0[x].ch === ' ' && r0[x].st === null && x + 1 < W && r0[x + 1].st === s0))) x++;
        var word = rowText(r0, start, x).trim();
        if (s0 === 'grad' && !title) title = word;
        else if (s0 === 'warn' && !badge) badge = word;
        else if (s0 === 'muted' && !status) status = word;
        else if (!title && !s0) title = word;
      }
      if (!title && !badge && !status && parts.length) {
        // Without colors: the title, then the badge and the status, set
        // apart by dots (or by two blanks, as an older broom did).
        title = (parts[0] || '').replace(new RegExp('^' + DOT + '\\s*'), '');
        var rp = parts.slice(1).join(' ').split(new RegExp(' ' + DOT + ' | {2}'));
        if (rp.length > 1) { badge = rp[0]; status = rp.slice(1).join(' '); } else status = rp[0] || '';
      }
      add('header', 0, 0, W, 2, { variant: 'bar', brand: (brand || 'broom').toLowerCase(), title: cap(title), badge: cap(badge), status: cap(status), rule: ruled }, 'Title bar');
      top = 2;
    } else if (H > 5 && blank(0) && /^ \S/.test(text(1))) {
      // A masthead: a line of air, then the facts and the keys.
      for (var ry = 5; ry === 5; ry++) {
        var facts = [];
        var factEnd = 0;
        for (var fy = 1; fy < ry; fy++) {
          var row = rows[fy];
          var stop = W;
          var t = rowText(row, 0, stop);
          var m = /^ (\S+(?: \S+)*?)( +)(\S.*?)(\s{3,}|$)/.exec(t);
          if (!m) continue;
          // The label is in the hot style; its value runs to a gap.
          var lx = 1, lend = lx;
          while (lend < stop && row[lend].st === 'hot' || (row[lend] && row[lend].ch === ' ' && row[lend + 1] && row[lend + 1].st === 'hot')) lend++;
          var label = rowText(row, lx, lend).trim();
          var vx = firstCol(row, lend);
          var vend = vx;
          var gap = 0;
          for (var k = vx; k < stop; k++) { if (row[k].ch === ' ') { gap++; if (gap >= 3) break; } else { gap = 0; vend = k + 1; } }
          if (!label || vx < 0) continue;
          facts.push(cap(label) + '\t' + markup(row, vx, vend, 'text'));
          factEnd = Math.max(factEnd, vend);
        }
        // The keys in columns at the right edge.
        var keyRows = [];
        for (var my = 1; my < ry; my++) {
          var mrow = rows[my], entries = [];
          var mx = factEnd, mx1 = W;
          while (mx < mx1) {
            if (mrow[mx].st !== 'chip') { mx++; continue; }
            var ks = mx;
            while (mx < mx1 && mrow[mx].st === 'chip') mx++;
            var ke = mx;
            while (mx < mx1 && mrow[mx].st !== 'chip' && !(mrow[mx].ch === ' ' && mrow[mx + 1] && mrow[mx + 1].ch === ' ' && mrow[mx + 2] && mrow[mx + 2].ch === ' ')) mx++;
            entries.push(rowText(mrow, ks, ke).trim() + ' ' + rowText(mrow, ke, mx).trim());
          }
          keyRows.push(entries);
        }
        var mkeys = [];
        for (var kc = 0; kc < 8; kc++) for (var kr = 0; kr < keyRows.length; kr++) if (keyRows[kr][kc]) mkeys.push(keyRows[kr][kc]);
        if (!facts.length) break;
        if (add('header', 0, 0, W, ry, { variant: 'masthead', facts: facts.join('\n'), keys: mkeys.join('\n'), rule: false }, 'Masthead')) top = ry;
        break;
      }
    }

    // The key hints at the bottom.
    var bottom = H;
    for (var by = H - 1; by >= top; by--) {
      if (blank(by)) continue;
      var brow = rows[by];
      var chips = [];
      var bx = 0;
      while (bx < W) {
        if (brow[bx].st === 'chip') {
          var cs = bx;
          while (bx < W && brow[bx].st === 'chip') bx++;
          chips.push({ key: rowText(brow, cs, bx).trim(), at: cs, end: bx });
        } else bx++;
      }
      var keys = [];
      if (chips.length) {
        chips.forEach(function (c, i) {
          var next = i + 1 < chips.length ? chips[i + 1].at : W;
          keys.push(c.key + ' ' + rowText(brow, c.end, next).trim());
        });
      } else {
        // A capture without colors: keys and their words, three blanks
        // between pairs, two inside one.
        var tline = rowText(brow).replace(/\s+$/, '');
        var pairs = tline.trim().split(/ {3,}/);
        if (/^ {1,2}\S/.test(tline) && pairs.length >= 2 && pairs.every(function (pp) { return /^\S+ {2}\S/.test(pp); })) {
          keys = pairs.map(function (pp) { return pp.replace(/ {2}/, ' '); });
        }
      }
      if (keys.length) {
        if (add('keyhints', 0, by, W, 1, { keys: keys.join('\n'), variant: 'chips', padding: [0, 0, 0, Math.max(firstCol(brow) - (chips.length ? 0 : 1), 0)] }, 'Key hints')) bottom = by;
      }
      break;
    }

    // Separators across the screen.
    for (var sy = top; sy < bottom; sy++) {
      var st = text(sy).replace(/\s+$/, '');
      var sx = firstCol(rows[sy]);
      if (sx < 0) continue;
      var body = st.slice(sx);
      var ch = body.charAt(0);
      if ('─━▔▀═'.indexOf(ch) >= 0 && body.length >= 10 && body.split('').every(function (c) { return c === ch; })) {
        add('separator', sx, sy, body.length, 1, { char: ch, style: rows[sy][sx].st || 'rule' }, 'Separator');
      }
    }

    // Buttons, framed alike (in a heavy line, the one that acts, in an
    // older broom).
    for (var uy = top; uy + 2 < bottom; uy++) {
      var ux = text(uy).search(/[┌┏]/);
      if (ux < 0 || '│┃'.indexOf(text(uy + 1).charAt(ux)) < 0 || '└┗'.indexOf(text(uy + 2).charAt(ux)) < 0) continue;
      var mid = text(uy + 1);
      var m2 = /^[│┃] (\S+) {2}(.*?) [│┃] {3}│ (\S+) {2}(.*?) │/.exec(mid.slice(ux));
      if (!m2) continue;
      var bend = text(uy).replace(/\s+$/, '').length;
      add('buttons', ux, uy, bend - ux, 3, { yesKey: m2[1], yes: cap(m2[2]), noKey: m2[3], no: cap(m2[4]) }, 'Buttons');
    }

    // Big digits: in the gradient, or in a capture without colors.
    var hasColor = grid.cells.some(function (c) { return c.fg || c.reverse; });
    for (var gy = top; gy + 2 < bottom; gy++) {
      if (claimed[gy].some(Boolean)) continue;
      for (var gx = 0; gx < W; gx++) {
        var c0 = rows[gy][gx];
        if (GLYPHS.indexOf(c0.ch) < 0 || (c0.st !== 'grad' && hasColor)) continue;
        var big = readBig(rows, gy, gx);
        if (!big) break;
        var sign = '';
        var bx0 = gx;
        var before = rowText(rows[gy + 1], 0, gx).trim();
        if (before && rowText(rows[gy], 0, gx).trim() === '' && rowText(rows[gy + 2], 0, gx).trim() === '') {
          sign = before;
          bx0 = rowText(rows[gy + 1], 0, gx).indexOf(before);
        }
        var unitEnd = lastCol(rows[gy + 2]) + 1;
        var unit = rowText(rows[gy + 2], big.end, unitEnd).trim();
        var value = (sign ? sign + ' ' : '') + big.num + (unit ? ' ' + unit : '');
        add('bignum', bx0, gy, Math.max(unitEnd, big.end) - bx0, 3, { value: value }, 'Big number');
        gy += 2;
        break;
      }
    }

    // The progress lane, or a bar.
    for (var py = top; py < bottom; py++) {
      if (claimed[py].some(Boolean)) continue;
      var pt = text(py);
      var px = firstCol(rows[py]);
      // The lane: a solid bar over a track of faint blocks (of
      // shaded ones without colors, of low ones in an older broom).
      var lane = px >= 0 ? /^(█*)([▏▎▍▌▋▊▉]?)(█*|░*|▁*)$/.exec(pt.slice(px).replace(/\s+$/, '')) : null;
      if (lane && lane[0].length >= 10) {
        var width = lane[0].length;
        // Where the track is blocks too, the bar is what is not faint.
        var whole = 0;
        while (whole < width && rows[py][px + whole].ch === '█' && (rows[py][px + whole].st !== 'faint' || !hasColor)) whole++;
        if (lane[2] || lane[3]) whole = lane[1].length;
        var head = EIGHTHS.indexOf(lane[2]);
        add('progress', px, py, width, 1, { variant: 'lane', fraction: (whole + (Math.max(head, 0) + 0.5) / 8) / width }, 'Progress lane');
        continue;
      }
      if (px >= 0 && pt.charAt(px) === '━' && /^━+[╸━]?─+\s*$/.test(pt.slice(px))) {
        var bar = pt.slice(px).replace(/\s+$/, '');
        var filled = bar.replace(/─+$/, '').length;
        add('progress', px, py, bar.length, 1, { variant: 'bar', fraction: filled / bar.length }, 'Progress bar');
      }
    }

    // The cursor's band and its list.
    for (var ly = top; ly < bottom; ly++) {
      if (claimed[ly].some(Boolean)) continue;
      var lrow = rows[ly];
      var bands = lrow.filter(function (c) { return c.st === 'band'; }).length;
      var pointerAt = rowText(lrow).indexOf(THEME.pointer);
      var colored = grid.cells.some(function (c) { return c.fg || c.reverse; });
      var isBand = bands >= W * 0.3 || (!colored && pointerAt >= 0 && pointerAt <= 1);
      if (!isBand) continue;
      // The cursor of the main menu is a band of two rows: the item and
      // its description under it, both in the band.
      var next = ly + 1 < bottom ? rows[ly + 1] : [];
      var pill = next.filter(function (c) { return c.st === 'band'; }).length >= W * 0.3;
      var y0 = ly, y1 = ly + 1;
      while (y0 - 1 >= top && !blank(y0 - 1) && !claimed[y0 - 1].some(Boolean)) y0--;
      while (y1 < bottom && !blank(y1) && !claimed[y1].some(Boolean)) y1++;
      // A tree of broom, row by row; if it is not one, a list.
      var tree = pill ? null : treeOf(grid, rows, y0, y1, ly, mode, opts.lib);
      if (tree && add('tree', 0, y0, W, y1 - y0, tree, 'Tree')) { ly = y1 - 1; continue; }
      // Columns set against the right edge become the part after a
      // tab, so that they stay there when the list is resized; other
      // rows are kept as they are.
      var ends = {};
      for (var ey = y0; ey < y1; ey++) { var e0 = lastCol(rows[ey]); if (ey !== ly) ends[e0] = (ends[e0] || 0) + 1; }
      var common = Object.keys(ends).sort(function (a, b) { return ends[b] - ends[a]; })[0];
      var others = y1 - y0 - 1;
      var aligned = others > 0 && +common >= W - 3 && ends[common] >= others * 0.8;
      var lbase = commonStyle(rows, 0, W, y0, y1);
      var items = [];
      // The tones of the badges the rows show, for the cursor's row,
      // which has lost its colors to the band.
      var tones = {};
      for (var by0 = y0; by0 < y1; by0++) {
        if (by0 === ly || pill) continue;
        var found = badgeOf(rows[by0], 0, W, false, tones);
        if (found) tones[found.text] = found.st;
      }
      for (var iy = y0; iy < y1; iy++) {
        var irow = rows[iy];
        if (!pill && aligned) {
          var withBadge = badgeItem(irow, iy === ly, W, lbase, tones);
          if (withBadge) { items.push(withBadge); continue; }
        }
        if (iy === ly) {
          var plain = rowText(irow).replace(/\s+$/, '');
          if (pill) items.push(escapeMarkup(plain.slice(2)));
          else items.push(aligned ? splitItem(escapeMarkup(' ' + plain.slice(1)), W) : escapeMarkup(' ' + plain.slice(1)));
          continue;
        }
        // The band of a pill goes on over the description under it.
        if (pill && iy === ly + 1 && irow[2] && irow[2].st === 'band') {
          items.push(escapeMarkup(rowText(irow).replace(/\s+$/, '').slice(2)));
          continue;
        }
        var from = pill ? 2 : 0;
        items.push(aligned ? splitMarkup(irow, from, W, lbase) : markup(irow, from, W, lbase));
      }
      add('list', 0, y0, W, y1 - y0, { items: items.join('\n'), cursor: ly - y0, cursorStyle: pill ? 'pill' : 'band', style: lbase, rightStyle: 'muted' }, 'List');
      ly = y1 - 1;
    }

    // What is left is text, by blocks of rows.
    var yb = top;
    while (yb < bottom) {
      var rowFree = function (yy) {
        var row = rows[yy];
        for (var xx = 0; xx < W; xx++) if (!claimed[yy][xx] && (row[xx].ch !== ' ' && row[xx].ch !== '' || row[xx].st === 'band' || row[xx].st === 'chip')) return true;
        return false;
      };
      if (!rowFree(yb)) { yb++; continue; }
      var ye = yb;
      while (ye < bottom && rowFree(ye)) ye++;
      var x0 = W, x1 = 0;
      for (var ty = yb; ty < ye; ty++) {
        for (var tx = 0; tx < W; tx++) {
          if (claimed[ty][tx]) continue;
          var tc = rows[ty][tx];
          if (tc.ch !== ' ' && tc.ch !== '' || tc.st === 'band' || tc.st === 'chip') { x0 = Math.min(x0, tx); x1 = Math.max(x1, tx + 1); }
        }
      }
      var base = commonStyle(rows, x0, x1, yb, ye);
      var tlines = [];
      for (var ly2 = yb; ly2 < ye; ly2++) {
        var copy = rows[ly2].map(function (c, xx) { return claimed[ly2][xx] ? { ch: ' ', st: null } : c; });
        tlines.push(markup(copy, x0, x1, base));
      }
      var wTxt = Math.max(x1 - x0, 1);
      add('text', x0, yb, Math.min(wTxt, W - x0), ye - yb, { text: tlines.join('\n'), style: base, align: 'left', wrap: false }, 'Text');
      yb = ye;
    }

    // Draw order: text first, the components over it.
    var rank = { capture: 0, text: 1 };
    els.sort(function (a, b) { return (rank[a.type] === undefined ? 2 : rank[a.type]) - (rank[b.type] === undefined ? 2 : rank[b.type]); });
    return { elements: els, mode: mode };
  }

  // treeOf reads the rows y0..y1 of a captured screen as a tree of
  // broom (Tree.renderRow), with the cursor's band on row ly. It returns
  // the props of a tree that draws those rows again, cell for cell and
  // in their colors, or null.
  // Loose, the rows need only hold the same characters in the same
  // order and colors: a file of an older designer may have set a badge
  // apart from where broom sets it.
  function treeOf(grid, rows, y0, y1, ly, mode, lib, loose) {
    var W = grid.cols;
    var parsed = [], tones = {};
    for (var y = y0; y < y1; y++) {
      var row = rows[y];
      var line = rowText(row, 0, W).replace(/\s+$/, '');
      var cursor = y === ly;
      if (!(line.charAt(0) === ' ' || (cursor && line.charAt(0) === (THEME.pointer || ' '))) || !BOXES[line.charAt(1)] || line.charAt(2) !== ' ') return null;
      var rest = line.slice(3);
      var n = /^ */.exec(rest)[0].length;
      var group = (rest.charAt(n) === '▾' || rest.charAt(n) === '▸') && rest.charAt(n + 1) === ' ';
      var leadEnd = 3 + (group ? n + 2 : Math.min(2 * Math.max(Math.floor((n - 2) / 2), 0) + 2, n));
      var body = line.slice(leadEnd);
      var size = '', count = '', badge = '', tone = null;
      var m = / +(\d[\d.,]* ?(?:B|kB|KB|MB|GB|TB|PB))$/.exec(body);
      if (m && m.index > 0) { size = m[1]; body = body.slice(0, m.index); }
      if (group) {
        m = / +(\d[\d.,]* \S+)$/.exec(body);
        if (m && m.index > 0) { count = m[1]; body = body.slice(0, m.index); }
      }
      // A badge: words in capitals at the end of the label's room, two
      // blanks or more from it, in a tone (the cursor's row has none).
      m = /^(.*?\S) {2,}((?:[^\s\da-z]+ )*[^\s\da-z]+)$/.exec(body);
      if (m && m[2] !== m[2].toLowerCase()) {
        var bx = leadEnd + textWidth(m[1]) + (body.length - m[1].length - m[2].length);
        tone = cursor ? null : row[bx].st;
        if (cursor || tone === 'warn' || tone === 'bad' || tone === 'muted' || tone === 'accent') {
          badge = m[2].toLowerCase();
          body = m[1];
          if (tone) tones[badge] = tone;
        }
      }
      parsed.push({ lead: line.slice(1, leadEnd) + body.replace(/\s+$/, ''), badge: badge, tone: tone, count: count, size: size });
    }
    var items = parsed.map(function (r) {
      var b = r.badge;
      if (b) {
        var tone = r.tone || tones[b];
        var c = badgeComponent(lib, b);
        var plain = c ? c.parts[0].props.style : 'muted';
        if (tone && !sameStyle(tone, plain)) b = '{' + tone + ':' + b + '}';
      }
      var f = [r.lead, b, r.count, r.size];
      while (f.length > 1 && f[f.length - 1] === '') f.pop();
      return f.join('\t');
    }).join('\n');
    // The column of counts is as wide as the widest count of the
    // language: the one that draws the rows again.
    var widths = [11, 10, 12, 9, 13, 8, 14, 7, 15, 16];
    for (var k = 0; k < widths.length; k++) {
      var props = { items: items, cursor: ly - y0, countWidth: widths[k], sizeWidth: 8 };
      if (drawsRows(grid, { type: 'tree', x: 0, y: y0, w: W, h: y1 - y0, props: props }, y0, y1, ly, mode, lib, loose)) return props;
    }
    return null;
  }

  // drawsRows tells whether an element alone draws rows y0..y1 of a
  // captured grid again: every character, and the color of every one
  // that is not blank, but in the cursor's band (whose gradient a
  // terminal may blend differently), which must only be a band.
  function drawsRows(grid, el, y0, y1, ly, mode, lib, loose) {
    var W = grid.cols;
    var got = render({ cols: W, rows: grid.rows, elements: [el] }, { mode: mode, lib: lib });
    var seq = function (g, y) {
      var out = [];
      for (var x = 0; x < W; x++) { var c = g.cells[y * W + x]; if (c.ch.trim()) out.push(c.ch + (y === ly ? '' : c.fg)); }
      return out.join('|');
    };
    for (var y = y0; y < y1 && loose; y++) if (seq(grid, y) !== seq(got, y)) return false;
    for (y = y0; y < y1 && !loose; y++) {
      for (var x = 0; x < W; x++) {
        var a = grid.cells[y * W + x], b = got.cells[y * W + x];
        if (a.ch !== b.ch) return false;
        if (y === ly) { if (!!a.reverse !== !!b.reverse) return false; continue; }
        if (a.ch.trim() && (a.fg || null) !== (b.fg || null)) return false;
      }
    }
    return true;
  }

  // sameStyle tells whether two styles draw alike in both themes.
  function sameStyle(a, b) {
    if (a === b) return true;
    var da = styleDef(a), db = styleDef(b);
    return da.fg === db.fg && !!da.bold === !!db.bold && !!da.reverse === !!db.reverse;
  }

  // A badge is what a row says about itself, in capitals, at the right
  // edge of the room the measures leave (Tree.renderRow). badgeOf finds
  // one in a captured row: a run of words in capitals in the colors of
  // a badge, not the unit of a number. It returns where the badge is,
  // its words and its tone, or null. In the cursor's row, which the
  // band has drawn over, only the capitals count.
  function badgeOf(row, from, W, cursor, tones) {
    var words = [], start = -1;
    for (var x = from; x <= W; x++) {
      var blank = x === W || row[x].ch === ' ' || row[x].ch === '';
      if (!blank && start < 0) start = x;
      if (blank && start >= 0) { words.push({ s: start, e: x, text: rowText(row, start, x) }); start = -1; }
    }
    var caps = function (w) { return w.text !== w.text.toLowerCase() && w.text === w.text.toUpperCase() && !/\d/.test(w.text); };
    var number = function (w) { return /^[\d.,]+$/.test(w.text); };
    for (var i = 1; i < words.length; i++) {
      var w = words[i];
      var tone = row[w.s].st;
      if (!caps(w) || w.s < W * 0.4 || number(words[i - 1])) continue;
      if (!cursor && tone !== 'warn' && tone !== 'bad' && tone !== 'muted') continue;
      var j = i;
      while (j + 1 < words.length && caps(words[j + 1]) && words[j + 1].s === words[j].e + 1 && (cursor || row[words[j + 1].s].st === tone)) j++;
      var text = rowText(row, w.s, words[j].e);
      if (cursor) tone = tones && tones[text.toLowerCase()] || 'warn';
      return { s: w.s, e: words[j].e, text: text.toLowerCase(), st: tone, after: words.slice(j + 1), before: words[i - 1].e };
    }
    return null;
  }

  // badgeItem writes a row of a list that has a badge as an item: the
  // label, a tab, the badge, a tab, the measures. It returns null for
  // a row without one, or one that the item would not draw again.
  function badgeItem(row, cursor, W, base, tones) {
    var b = badgeOf(row, 0, W, cursor, tones);
    if (!b) return null;
    var label, measures = '';
    if (cursor) label = escapeMarkup(' ' + rowText(row, 1, b.before));
    else label = markup(row, 0, b.before, base);
    if (b.after.length) {
      if (b.after[0].s < b.e + 1) return null;
      measures = cursor ? escapeMarkup(rowText(row, b.e + 1, W).replace(/\s+$/, '')) : markup(row, b.e + 1, W, 'muted');
    } else if (b.e !== W) return null;
    var badge = b.st === 'warn' ? escapeMarkup(b.text) : '{' + b.st + ':' + escapeMarkup(b.text) + '}';
    var item = label + '\t' + badge + '\t' + measures;
    // It must draw as the row was captured.
    var drawn = listRow({ w: W, h: 1, props: { padding: [0, 0, 0, 0], rightStyle: 'muted' } }, item, style(base)).map(function (c) { return c.g; }).join('');
    var want = rowText(row, 0, W).replace(/\s+$/, '');
    if (cursor) want = ' ' + want.slice(1);
    return drawn.replace(/\s+$/, '') === want ? item : null;
  }

  // splitItem puts a tab before the columns on the right of a row.
  // rightGap finds where the columns set against the right edge of a
  // row begin: after the first gap of three blanks or more that ends
  // in the right part of the row. It returns [end of the left part,
  // start of the right part] or null.
  function rightGap(plain, W) {
    var re = / {3,}/g, m;
    while ((m = re.exec(plain))) {
      if (m.index === 0) continue;
      var end = m.index + m[0].length;
      if (end >= W * 0.45 && end < plain.length) return [m.index, end];
    }
    return null;
  }

  function splitItem(line, W) {
    var g = rightGap(line, W);
    return g ? line.slice(0, g[0]) + '\t' + line.slice(g[1]) : line;
  }

  function splitMarkup(row, from, W, base) {
    base = base || 'text';
    var plain = rowText(row, from).replace(/\s+$/, '');
    var g = rightGap(plain, W - from);
    if (!g) return markup(row, from, W, base);
    return markup(row, from, from + g[0], base) + '\t' + markup(row, from + g[1], W, 'muted');
  }

  // cap writes a heading as a sentence: broom puts headings in
  // capitals itself.
  function cap(s) {
    if (!s) return '';
    if (s !== s.toUpperCase()) return s;
    var low = s.toLowerCase();
    return low.charAt(0).toUpperCase() + low.slice(1);
  }

  // assetOf keeps a captured grid as text and runs of styles, for the
  // capture element.
  function assetOf(grid, source) {
    var styles = [], keys = {}, lines = [], runs = [];
    for (var y = 0; y < grid.rows; y++) {
      var line = '', rowRuns = [], col = 0, last = null;
      for (var x = 0; x < grid.cols; x++) {
        var c = grid.cells[y * grid.cols + x];
        if (c.ch === '') continue;
        line += c.ch;
        var w = charWidth(c.ch) || 1;
        var styledCell = c.fg || c.bg || c.bold || c.reverse || c.underline;
        if (styledCell) {
          var s = { fg: c.fg, bg: c.bg, bold: c.bold, reverse: c.reverse, underline: c.underline };
          var k = JSON.stringify(s);
          if (keys[k] === undefined) { keys[k] = styles.length; styles.push(s); }
          if (last && last[2] === keys[k] && last[0] + last[1] === x) last[1] += w;
          else { last = [x, w, keys[k]]; rowRuns.push(last); }
        } else last = null;
        col += w;
      }
      lines.push(line.replace(/\s+$/, function (sp) {
        // Keep blanks that carry a style (a band runs to the edge).
        var keep = 0;
        rowRuns.forEach(function (r) { keep = Math.max(keep, r[0] + r[1]); });
        return sp.slice(0, Math.max(keep - (line.length - sp.length), 0));
      }));
      runs.push(rowRuns);
    }
    while (lines.length && lines[lines.length - 1] === '' && runs[lines.length - 1].length === 0) { lines.pop(); runs.pop(); }
    return { cols: grid.cols, rows: grid.rows, source: source || '', lines: lines, runs: runs, styles: styles };
  }

  // ---------------------------------------------------------------
  // The design file.

  var uidCounter = 0;
  function uid(prefix) {
    uidCounter++;
    return (prefix || 'x') + Date.now().toString(36).slice(-5) + Math.random().toString(36).slice(2, 6) + uidCounter.toString(36);
  }

  function clone(o) { return o === undefined ? undefined : JSON.parse(JSON.stringify(o)); }

  function newDoc() {
    var now = new Date().toISOString();
    return { format: FORMAT, version: VERSION, title: 'broom screens', theme: 'dark', created: now, modified: now, base: shippedBase(), components: library(), screens: [], assets: {} };
  }

  // shippedDoc is a design of broom's own screens, as File → New makes it.
  function shippedDoc() {
    var d = newDoc();
    (root.BROOM_CAPTURES || []).forEach(function (cap) { d.screens.push(importCapture(d, cap)); });
    SCREEN_ANSWERED.forEach(function (a, i) {
      var s = d.screens.filter(function (x) { return x.name === a[0]; })[0];
      var on = s && s.elements.filter(function (e) { return e.type === 'instance' && e.props.component === a[1]; })[0];
      if (!on) return;
      s.comments.push({ id: 'c-' + a[0].replace(/[^A-Za-z0-9]+/g, '-') + '-' + i, anchor: { element: on.id }, resolved: true, thread: [
        { id: 'm-s' + i + '-1', author: a[2], text: a[4], at: a[3] },
        { id: 'm-s' + i + '-2', author: 'broom', text: a[5], at: SCREEN_ANSWERED_AT },
      ] });
    });
    return d;
  }

  // SCREEN_ANSWERED are comments of a review of the screens that a
  // change to broom has answered, as ANSWERED are of the components:
  // they ship resolved on the screens, on the instance they were on.
  // [screen, parent of the instance, author, when, the comment, the answer]
  var SCREEN_ANSWERED_AT = '2026-12-14T14:00:00.000Z';
  var KEYS_DOWN = 'Done: the keys are at the foot of every screen, in the line of key hints; the masthead keeps the facts alone (home, volume, last run, the configuration or what is open).';
  var ONE_LINE = 'Done: one line of air between the title bar and what follows, on every screen with a title bar.';
  var DOTS = 'Done: the parts of the title bar are set apart by a dot (BROOM · JUNK CLEANUP, SANDBOX · SCANNING), and so are those of the location in the masthead (~ · SANDBOX). Where a long title would lose room to the dots, the blanks of before stay.';
  var SCREEN_ANSWERED = [
    ['01-home', 'k-masthead', 'Aleksei', '2026-12-14T10:35:00.000Z', 'Move the hot keys down; this goes for every screen.', KEYS_DOWN],
    ['18-scanning', 'k-titlebar', 'Aleksei', '2026-12-14T10:36:00.000Z', 'An extra blank line between the title bar and the form.', ONE_LINE],
    ['18-scanning', 'k-titlebar', 'Aleksei', '2026-12-14T10:37:00.000Z', 'In the title bar, let us use a dot as the delimiter instead of two blanks; this goes for every screen.', DOTS],
    ['05-help', 'k-titlebar', 'Aleksei', '2026-12-14T10:46:00.000Z', 'Here again an extra blank line between the title bar and KEYS.', ONE_LINE],
  ];

  function newScreen(name, cols, rows) {
    return { id: uid('s'), name: name || 'Screen', cols: cols || 80, rows: rows || 24, elements: [], comments: [] };
  }

  function newElement(type, x, y, over) {
    var t = TYPES[type];
    var el = { id: uid('e'), type: type, name: t.label, x: x || 0, y: y || 0, w: t.size[0], h: t.size[1], locked: false, hidden: false, group: null, props: clone(t.props) };
    if (over) Object.assign(el, over);
    return el;
  }

  // newFromPreset makes the element a palette entry stands for.
  function newFromPreset(id, x, y) {
    var pr = PRESETS.filter(function (p) { return p.id === id; })[0];
    var el = newElement(pr.type, x, y);
    Object.assign(el.props, clone(pr.props || {}));
    if (pr.size) { el.w = pr.size[0]; el.h = pr.size[1]; }
    el.name = pr.label;
    return el;
  }

  // importCapture makes a screen of a captured screen: its elements,
  // and the capture itself as a locked layer under them, hidden, to
  // compare with.
  function importCapture(doc, cap0) {
    var grid = parseAnsi(cap0.ansi || cap0.text || '', cap0.cols, cap0.rows);
    var screen = newScreen(cap0.name, grid.cols, grid.rows);
    // The ids of a capture's elements are its name and a number, the
    // same every time, so that a brief can tell what a design changed.
    var used = {};
    doc.screens.forEach(function (s) { s.elements.forEach(function (e) { used[e.id] = true; }); });
    var base = String(cap0.name || 'screen').replace(/[^A-Za-z0-9]+/g, '-'), k = 0;
    var ids = function () { var id; do { id = base + '-' + (++k); } while (used[id]); used[id] = true; return id; };
    var lib = doc.components || defaultLib();
    var got = importGrid(grid, { ids: ids, lib: lib });
    var asset = uid('a');
    doc.assets[asset] = assetOf(grid, cap0.source || cap0.name);
    var layer = newElement('capture', 0, 0, { w: grid.cols, h: grid.rows, locked: true, hidden: true, name: 'Capture: ' + (cap0.source || cap0.name) });
    layer.props = { asset: asset, source: cap0.source || cap0.name, dim: true };
    screen.elements = [layer].concat(got.elements);
    screen.source = cap0.source || cap0.name;
    return instantiate(screen, lib);
  }

  // ---------------------------------------------------------------
  // Instances: what a screen shares with others becomes an instance of
  // its parent, with what is its own kept as overrides.

  // matchOf says which parent of the library an element is drawn by,
  // or null for one that is the screen's own.
  function matchOf(el) {
    var P = el.props;
    switch (el.type) {
      case 'header': return P.variant === 'masthead' ? 'k-masthead' : 'k-titlebar';
      case 'keyhints': return P.variant !== 'column' ? 'k-keyhints' : null;
      case 'tree': return 'k-tree';
      case 'list':
        if (P.cursorStyle === 'pill') return 'k-menu';
        return P.cursorStyle === 'band' && settingsRows(P.items) ? 'k-settings' : null;
      case 'separator': return P.orientation !== 'vertical' && P.char === '─' ? 'k-rule' : null;
      case 'progress': return P.variant === 'bar' ? 'k-bar' : 'k-lane';
      case 'buttons': return 'k-buttons';
      case 'bignum': return 'k-bignum';
    }
    return null;
  }

  // settingsRows tells the rows of the settings: a label, then its
  // value in a column (Screen.viewMain).
  function settingsRows(items) {
    var lines = (items || '').split('\n');
    return lines.length >= 3 && lines.every(function (l) { return /^ {4}\S.*?\S {3,}\S/.test(plainOf(l)); });
  }

  // diffProps are the props of an element that are not its parent's:
  // the overrides of an instance. Two styles that draw alike are alike.
  function diffProps(props, base) {
    var ov = {};
    Object.keys(props).forEach(function (k) {
      var a = props[k], b = base[k];
      if (JSON.stringify(a) === JSON.stringify(b)) return;
      if (/^style$|Style$|^box[A-Z]/.test(k) && typeof a === 'string' && typeof b === 'string' && sameStyle(a, b)) return;
      ov[k] = clone(a);
    });
    return ov;
  }

  function newInstance(comp, x, y, w, h, over) {
    var el = { id: uid('e'), type: 'instance', name: comp.name, x: x || 0, y: y || 0, w: w || comp.w, h: h || comp.h, locked: false, hidden: false, group: null, props: { component: comp.id, overrides: {} } };
    return Object.assign(el, over || {});
  }

  // instanceOf makes an instance of comp that draws the elements given
  // for its parts (by part id), or null.
  function instanceOf(comp, lib, at, w, h, byPart, keep) {
    var ov = {};
    comp.parts.forEach(function (p) {
      var el = byPart[p.id];
      if (!el) return;
      var d = diffProps(el.props, partProps(lib, comp, p, {}));
      if (Object.keys(d).length) ov[p.id] = d;
    });
    return { id: keep.id, type: 'instance', name: comp.name, x: at.x, y: at.y, w: w, h: h, locked: keep.locked, hidden: keep.hidden, group: keep.group, props: { component: comp.id, overrides: ov } };
  }

  // sameGrid tells whether two grids look the same: a blank that shows
  // no color is a blank, whatever color it would have.
  function sameGrid(a, b) {
    if (a.cells.length !== b.cells.length) return false;
    var bare = function (c) { return c.ch === ' ' && !c.reverse && !c.bg && !c.underline; };
    for (var i = 0; i < a.cells.length; i++) {
      var x = a.cells[i], y = b.cells[i];
      if (bare(x) && bare(y)) continue;
      if (x.ch !== y.ch || x.fg !== y.fg || x.bg !== y.bg || x.reverse !== y.reverse || x.bold !== y.bold || x.underline !== y.underline) return false;
    }
    return true;
  }

  // instantiate turns the elements of a screen that its parents draw
  // into instances of them, each one only where the screen then draws
  // exactly as before, in both themes. Composite parents go first: a
  // headline over its big number, the rule of the totals over their
  // line. An instance keeps the id of the element it stands for (the
  // first one), so that comments on it stay; comments on the others
  // move to it.
  function instantiate(screen, lib) {
    var draw = function (els, mode) { return render({ cols: screen.cols, rows: screen.rows, elements: els.filter(function (e) { return e.type !== 'capture'; }) }, { mode: mode, lib: lib }); };
    var want = { dark: draw(screen.elements, 'dark'), light: draw(screen.elements, 'light') };
    var els = screen.elements.slice();
    var moved = {};
    var tryOne = function (olds, inst) {
      var next = [];
      var placed = false;
      els.forEach(function (e) {
        if (olds.indexOf(e) < 0) { next.push(e); return; }
        if (!placed) { next.push(inst); placed = true; }
      });
      if (!sameGrid(draw(next, 'dark'), want.dark) || !sameGrid(draw(next, 'light'), want.light)) return false;
      els = next;
      olds.forEach(function (o) { if (o.id !== inst.id) moved[o.id] = inst.id; });
      return true;
    };
    var comp = function (id) { return findComponent(lib, id); };
    var plain = function (e) { return e.type !== 'instance' && e.type !== 'capture'; };
    // The headline over its big number, a line of air between them.
    var head = comp('k-headline');
    if (head) {
      var gap = head.parts.filter(function (p) { return p.id === 'p2'; }).map(function (p) { return p.y; })[0] || 1;
      screen.elements.filter(function (e) { return e.type === 'bignum' && els.indexOf(e) >= 0; }).forEach(function (num) {
        var text = els.filter(function (e) { return plain(e) && e.type === 'text' && e.h === 1 && e.x === num.x && e.y === num.y - gap; })[0];
        if (!text) return;
        var w = Math.min(head.w, screen.cols - text.x);
        tryOne([text, num], instanceOf(head, lib, text, w, head.h, { p1: text, p2: num }, text));
      });
    }
    // The totals: their rule over the line of the selection.
    var totals = comp('k-totals');
    if (totals) {
      screen.elements.filter(function (e) { return e.type === 'separator' && e.props.char === '▔' && e.x === 0 && els.indexOf(e) >= 0; }).forEach(function (rule) {
        var text = els.filter(function (e) { return plain(e) && e.type === 'text' && e.h === 1 && e.x === 1 && e.y === rule.y + 1; })[0];
        if (!text) return;
        tryOne([rule, text], instanceOf(totals, lib, rule, rule.w, totals.h, { p1: rule, p2: text }, rule));
      });
    }
    screen.elements.forEach(function (e) {
      if (!plain(e) || els.indexOf(e) < 0) return;
      var c = comp(matchOf(e));
      if (!c || c.parts.length !== 1) return;
      var byPart = {};
      byPart[c.parts[0].id] = e;
      tryOne([e], instanceOf(c, lib, e, e.w, e.h, byPart, e));
    });
    screen.elements = els;
    Object.keys(moved).forEach(function (from) { reanchor(screen, from, moved[from]); });
    return screen;
  }

  // listToTree reads a list of an older file as a tree of broom, where
  // it draws as one: it returns the tree, or null.
  function listToTree(el, screen, lib) {
    var P = el.props;
    var n = (P.items || '').split('\n').length;
    var cur = P.cursor | 0;
    if (el.x !== 0 || el.w !== screen.cols || (P.padding || []).some(Boolean) || cur < 0 || cur >= Math.min(n, el.h)) return null;
    var grid = render({ cols: screen.cols, rows: screen.rows, elements: [el] }, { mode: 'dark', lib: lib });
    var y1 = el.y + Math.min(n, el.h);
    if (y1 > screen.rows) return null;
    var props = treeOf(grid, styled(grid, 'dark'), el.y, y1, el.y + cur, 'dark', lib, true);
    if (!props) return null;
    return Object.assign({}, el, { type: 'tree', props: Object.assign(clone(TYPES.tree.props), props) });
  }

  // makeComponent makes a parent of elements of a screen: its parts are
  // copies of them, placed in the box around them, and they give way to
  // one instance of it. Instances among them stay instances inside it.
  function makeComponent(doc, screen, ids, name) {
    var els = screen.elements.filter(function (e) { return ids.indexOf(e.id) >= 0 && e.type !== 'capture'; });
    if (!els.length) return null;
    var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    els.forEach(function (e) { x0 = Math.min(x0, e.x); y0 = Math.min(y0, e.y); x1 = Math.max(x1, e.x + e.w); y1 = Math.max(y1, e.y + e.h); });
    var comp = component(uid('k'), name || 'Component', '', x1 - x0, y1 - y0, els.map(function (e, i) {
      var p = clone(e);
      p.id = 'p' + (i + 1);
      p.x -= x0; p.y -= y0;
      p.locked = false; p.group = null;
      delete p.via;
      return p;
    }));
    doc.components.push(comp);
    var inst = newInstance(comp, x0, y0);
    var first = screen.elements.indexOf(els[0]);
    screen.elements = screen.elements.filter(function (e) { return els.indexOf(e) < 0; });
    screen.elements.splice(Math.min(first, screen.elements.length), 0, inst);
    els.forEach(function (e) { reanchor(screen, e.id, inst.id); });
    return { component: comp, instance: inst };
  }

  // detach turns an instance into the elements it draws, with its
  // overrides in them; a part that is an instance stays one. Several
  // parts are grouped. Comments on it move to the first.
  function detach(doc, screen, id) {
    var inst = screen.elements.filter(function (e) { return e.id === id && e.type === 'instance'; })[0];
    if (!inst) return [];
    var comp = findComponent(doc.components, inst.props.component);
    if (!comp) return [];
    var ov = inst.props.overrides || {};
    var dw = inst.w - comp.w, dh = inst.h - comp.h;
    var g = comp.parts.length > 1 ? uid('g') : inst.group;
    var made = comp.parts.map(function (p) {
      var e = clone(p);
      e.id = uid('e');
      e.x = inst.x + p.x; e.y = inst.y + p.y;
      e.w = Math.max(p.w + (p.x + p.w >= comp.w ? dw : 0), 1);
      e.h = Math.max(p.h + (p.y + p.h >= comp.h ? dh : 0), 1);
      e.locked = inst.locked; e.hidden = inst.hidden || p.hidden; e.group = g;
      if (p.type === 'instance') {
        var inner = findComponent(doc.components, p.props.component);
        if (inner && inner.parts[0] && ov[p.id]) {
          var k = inner.parts[0].id;
          e.props.overrides = e.props.overrides || {};
          e.props.overrides[k] = Object.assign(e.props.overrides[k] || {}, clone(ov[p.id]));
        }
      } else Object.assign(e.props, clone(ov[p.id] || {}));
      if (comp.parts.length === 1 && inst.name) e.name = inst.name;
      return e;
    });
    var at = screen.elements.indexOf(inst);
    screen.elements.splice.apply(screen.elements, [at, 1].concat(made));
    if (made.length) reanchor(screen, inst.id, made[0].id);
    return made;
  }

  // ---------------------------------------------------------------
  // Validation and loading.

  var COMMON = ['id', 'type', 'name', 'x', 'y', 'w', 'h', 'locked', 'hidden', 'group', 'props'];

  function validate(doc) {
    var errs = [];
    function err(path, msg) { errs.push(path + ': ' + msg); }
    if (!doc || typeof doc !== 'object') return ['the file is not a JSON object'];
    if (doc.format !== FORMAT) err('format', 'is not "' + FORMAT + '"');
    if (typeof doc.version !== 'number') err('version', 'is not a number');
    else if (doc.version > VERSION) err('version', doc.version + ' is newer than this designer (' + VERSION + ')');
    if (!Array.isArray(doc.screens)) err('screens', 'is not a list');
    if (doc.assets && typeof doc.assets !== 'object') err('assets', 'is not an object');
    var comps = {};
    if (doc.components !== undefined && !Array.isArray(doc.components)) err('components', 'is not a list');
    (Array.isArray(doc.components) ? doc.components : []).forEach(function (c, i) {
      var p = 'components[' + i + ']';
      if (!c || !c.id) { err(p + '.id', 'is missing'); return; }
      if (comps[c.id]) err(p + '.id', 'is used twice: ' + c.id);
      comps[c.id] = true;
      if (!(c.w >= 1 && c.h >= 1)) err(p + '.w', 'is not a size in cells');
      if (!Array.isArray(c.parts)) { err(p + '.parts', 'is not a list'); return; }
      var pids = {};
      c.parts.forEach(function (e, j) {
        var q = p + '.parts[' + j + ']';
        if (!e.id) err(q + '.id', 'is missing');
        if (pids[e.id]) err(q + '.id', 'is used twice: ' + e.id);
        pids[e.id] = true;
        if (!TYPES[e.type] || e.type === 'capture') err(q + '.type', 'is not a type a component can have: ' + e.type);
        ['x', 'y', 'w', 'h'].forEach(function (k) { if (typeof e[k] !== 'number' || Math.floor(e[k]) !== e[k]) err(q + '.' + k, 'is not a whole number of cells'); });
      });
    });
    var ids = {};
    (doc.screens || []).forEach(function (s, i) {
      var p = 'screens[' + i + ']';
      if (!s.id) err(p + '.id', 'is missing');
      if (!(s.cols >= 10 && s.cols <= 400)) err(p + '.cols', 'is not between 10 and 400');
      if (!(s.rows >= 5 && s.rows <= 200)) err(p + '.rows', 'is not between 5 and 200');
      if (!Array.isArray(s.elements)) { err(p + '.elements', 'is not a list'); return; }
      s.elements.forEach(function (e, j) {
        var q = p + '.elements[' + j + ']';
        if (!e.id) err(q + '.id', 'is missing');
        if (ids[e.id]) err(q + '.id', 'is used twice: ' + e.id);
        ids[e.id] = true;
        if (!TYPES[e.type] && !(e.type === 'logo' && doc.version < 2)) err(q + '.type', 'is not a known type: ' + e.type);
        ['x', 'y', 'w', 'h'].forEach(function (k) { if (typeof e[k] !== 'number' || Math.floor(e[k]) !== e[k]) err(q + '.' + k, 'is not a whole number of cells'); });
        if (e.props && typeof e.props !== 'object') err(q + '.props', 'is not an object');
        if (e.type === 'capture' && doc.assets && !doc.assets[e.props.asset]) err(q + '.props.asset', 'names no asset');
        if (e.type === 'instance' && !comps[(e.props || {}).component]) err(q + '.props.component', 'names no component: ' + (e.props || {}).component);
      });
      (s.comments || []).forEach(function (c, k) {
        var q = p + '.comments[' + k + ']';
        if (!c.id) err(q + '.id', 'is missing');
        if (!c.anchor || (c.anchor.element === undefined && c.anchor.x === undefined)) err(q + '.anchor', 'is neither an element nor a cell');
        if (!Array.isArray(c.thread) || !c.thread.length) err(q + '.thread', 'has no messages');
      });
    });
    return errs;
  }

  // reanchor moves the comments of an element to another one, or to a
  // cell when it is gone.
  function reanchor(screen, from, to) {
    (screen.comments || []).forEach(function (c) {
      if (c.anchor && c.anchor.element === from) c.anchor = typeof to === 'string' ? { element: to } : to;
    });
  }

  // A badge written inline, as a file of an older version has it ("Trash
  // {warn:CAUTION}" and the measures after a tab), moves to the right
  // edge, where broom draws it: the label, a tab, the badge, a tab, the
  // measures.
  function badgeToEdge(item) {
    var m = /^(.*?)\s+\{(warn|bad|muted):([^{}]+)\}\t(.*)$/.exec(item);
    if (!m || m[3] !== m[3].toUpperCase() || m[3] === m[3].toLowerCase() || /\{/.test(m[1].replace(/\{[a-z]+:[^{}]*\}/g, ''))) return item;
    var badge = m[2] === 'warn' ? m[3].toLowerCase() : '{' + m[2] + ':' + m[3].toLowerCase() + '}';
    return m[1] + '\t' + badge + '\t' + m[4];
  }

  // refreshAssets draws again the captured screens a design keeps for
  // comparison, where they are one of the screens that come with the
  // designer: they show what broom draws now. Others are left as they were.
  function refreshAssets(doc) {
    var shipped = root.BROOM_CAPTURES || [];
    Object.keys(doc.assets || {}).forEach(function (id) {
      var a = doc.assets[id];
      var cap0 = shipped.filter(function (c) { return (c.source || c.name) === a.source && c.cols === a.cols && c.rows === a.rows; })[0];
      if (!cap0) return;
      doc.assets[id] = assetOf(parseAnsi(cap0.ansi, cap0.cols, cap0.rows), a.source);
    });
  }

  // migrate brings an older file up to this version. Version 1 is the
  // first; later versions add their steps here, one after the other.
  function migrate(doc) {
    // 2: broom has no logo any more.
    if (doc.version < 2) {
      doc.screens.forEach(function (s) {
        var gone = {};
        s.elements = s.elements.filter(function (e) { if (e.type === 'logo') gone[e.id] = { x: e.x, y: e.y }; return e.type !== 'logo'; });
        s.elements.forEach(function (e) { if (e.type === 'header' && e.props) delete e.props.logo; });
        // A comment on the logo stays where the logo was.
        (s.comments || []).forEach(function (c) {
          if (c.anchor && gone[c.anchor.element]) c.anchor = gone[c.anchor.element];
        });
      });
    }
    // 3: the masthead has no line under it and holds the keys, where
    // the screen has no line of key hints at its foot; a badge stands
    // at the right edge of its row; the progress lane is a solid bar;
    // the captures kept for comparison are the screens of today.
    if (doc.version < 3) {
      doc.screens.forEach(function (s) {
        var masthead = s.elements.filter(function (e) { return e.type === 'header' && e.props && e.props.variant === 'masthead'; })[0];
        if (masthead) {
          masthead.props.rule = false;
          var foot = s.elements.filter(function (e) {
            return e.type === 'keyhints' && e.y >= s.rows - 2 && e.w >= s.cols / 2 && (!e.props || e.props.variant !== 'column');
          })[0];
          if (foot && !(masthead.props.keys || '').trim() && foot.props && (foot.props.keys || '').trim()) {
            masthead.props.keys = foot.props.keys;
            s.elements = s.elements.filter(function (e) { return e !== foot; });
            reanchor(s, foot.id, masthead.id);
          }
        }
        s.elements.forEach(function (e) {
          if (e.type === 'list' && e.props && typeof e.props.items === 'string') e.props.items = e.props.items.split('\n').map(badgeToEdge).join('\n');
        });
      });
      refreshAssets(doc);
    }
    // 4: broom's parts are components. The design gets the library, and
    // what its screens share becomes instances of it: a list that is a
    // tree of broom becomes a tree first. Each only where the screen
    // still draws exactly as before; the rest stays as it was.
    if (doc.version < 4) {
      fillDefaults(doc);
      doc.components = library();
      doc.screens.forEach(function (s) {
        s.elements = s.elements.map(function (e) { return e.type === 'list' && e.props.cursorStyle === 'band' ? listToTree(e, s, doc.components) || e : e; });
        instantiate(s, doc.components);
      });
    }
    doc.version = VERSION;
    return doc;
  }

  function fillElement(e) {
    var t = TYPES[e.type];
    e.props = Object.assign(clone(t.props), e.props || {});
    if (e.type === 'instance') e.props.overrides = e.props.overrides || {};
    e.name = e.name || t.label;
    e.locked = !!e.locked;
    e.hidden = !!e.hidden;
    e.group = e.group || null;
  }

  function fillDefaults(doc) {
    doc.screens.forEach(function (s) { s.elements.forEach(fillElement); });
  }

  // normalize fills what a file may leave out with its defaults.
  function normalize(doc) {
    doc.assets = doc.assets || {};
    doc.theme = doc.theme === 'light' ? 'light' : 'dark';
    doc.components = doc.components || library();
    doc.components.forEach(function (c) {
      c.name = c.name || c.id;
      c.code = c.code || '';
      c.comments = c.comments || [];
      c.parts.forEach(fillElement);
      c.comments.forEach(function (m) { m.resolved = !!m.resolved; });
    });
    doc.screens.forEach(function (s) {
      s.comments = s.comments || [];
      s.elements.forEach(fillElement);
      s.comments.forEach(function (c) { c.resolved = !!c.resolved; });
    });
    return doc;
  }

  function load(json) {
    var doc;
    try { doc = typeof json === 'string' ? JSON.parse(json) : json; } catch (e) { throw new Error('not JSON: ' + e.message); }
    var errs = validate(doc);
    if (errs.length) throw new Error(errs.slice(0, 5).join('; '));
    return normalize(migrate(doc));
  }

  // save writes a design as JSON: the screens, then the assets, which
  // are large and never change, a line each.
  function save(doc) {
    var head = {
      format: FORMAT, version: VERSION, title: doc.title, theme: doc.theme,
      created: doc.created, modified: doc.modified, base: doc.base, components: doc.components, screens: doc.screens,
    };
    // The captures are long and never edited: one line each.
    var assets = Object.keys(doc.assets || {}).map(function (k) {
      return '  ' + JSON.stringify(k) + ': ' + JSON.stringify(doc.assets[k]);
    });
    var text = JSON.stringify(head, null, 1);
    return text.slice(0, -2) + ',\n "assets": {' + (assets.length ? '\n' + assets.join(',\n') + '\n ' : '') + '}\n}\n';
  }

  // ---------------------------------------------------------------
  // Updating a design to the broom of today. A design keeps in `base`
  // what the designer shipped when it was made: the screens and the
  // components. When they have changed since, the design can take the
  // ones of today and keep what is its own.

  var baseStamp = null;
  // shippedBase is a short stamp of what the designer ships now: its
  // captures and its components.
  function shippedBase() {
    if (baseStamp) return baseStamp;
    var text = JSON.stringify(library()) + JSON.stringify(SCREEN_ANSWERED) + (root.BROOM_CAPTURES || []).map(function (c) { return c.name + '\n' + c.ansi; }).join('\n');
    // FNV-1a, twice over, with two offsets: 16 hex digits.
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

  function shippedSource(s) {
    return !!s.source && (root.BROOM_CAPTURES || []).some(function (c) { return (c.source || c.name) === s.source; });
  }

  // outdated tells a design made from what the designer shipped before:
  // its screens or its components are not today's.
  function outdated(doc) {
    if (doc.base === shippedBase()) return false;
    return doc.screens.some(shippedSource) || (doc.components || []).some(function (c) { return !!findComponent(defaultLib(), c.id); });
  }

  // fromCapture tells an element of an imported screen that the import
  // made: the captured screen itself, one with an id of the import, or
  // one that draws just what the capture shows. The rest is the
  // design's own.
  function fromCapture(doc, screen, el) {
    if (el.type === 'capture') return true;
    var prefix = String(screen.name || 'screen').replace(/[^A-Za-z0-9]+/g, '-') + '-';
    if (el.id.indexOf(prefix) === 0 && /^\d+$/.test(el.id.slice(prefix.length))) return true;
    var layer = screen.elements.filter(function (e) { return e.type === 'capture' && doc.assets && doc.assets[e.props.asset]; })[0];
    if (!layer) return false;
    var dims = { cols: screen.cols, rows: screen.rows };
    var shot = render(Object.assign({}, dims, { elements: [Object.assign({}, layer, { hidden: false })] }), { assets: doc.assets, dimCaptures: false });
    var alone = render(Object.assign({}, dims, { elements: [Object.assign({}, el, { hidden: false })] }), { lib: doc.components });
    var drawn = 0;
    for (var i = 0; i < alone.cells.length; i++) {
      var c = alone.cells[i].ch;
      if (c === ' ' || c === '') continue;
      if (c !== shot.cells[i].ch) return false;
      drawn++;
    }
    return drawn > 0;
  }

  // kindOf is what an element is, to find it again among today's.
  function kindOf(e) { return e.type === 'instance' ? 'i:' + e.props.component : 't:' + e.type; }

  function overlap(a, b) {
    var w = Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x), h = Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y);
    return w > 0 && h > 0 ? w * h : 0;
  }

  // successor is the element of today's screen that stands for one of
  // an older design: the one with its id, else the most overlapping one
  // of the same kind, else the one that covers most of it; or null.
  function successor(el, els) {
    els = els.filter(function (e) { return e.type !== 'capture'; });
    var same = els.filter(function (e) { return e.id === el.id && kindOf(e) === kindOf(el); })[0];
    if (same) return same;
    var best = null, most = 0;
    els.forEach(function (e) { var o = overlap(e, el); if (kindOf(e) === kindOf(el) && o > most) { best = e; most = o; } });
    if (best) return best;
    els.forEach(function (e) { var o = overlap(e, el); if (o > most) { best = e; most = o; } });
    return most * 2 >= el.w * el.h ? best : null;
  }

  // standsFor tells an element of an older design that today's screen
  // has in its place: one of the same kind over most of it, or, for a
  // part of broom (not text, a box, a checkbox or an instance of a
  // parent of the design's own, which a design adds),
  // anything over most of it. An older import drew it otherwise (the
  // screens of broom change), so it is not the design's own.
  function standsFor(el, els) {
    var own = { text: true, box: true, checkbox: true };
    var part = !own[el.type] && !(el.type === 'instance' && !findComponent(defaultLib(), el.props.component));
    return els.some(function (e) {
      if (e.type === 'capture' || overlap(e, el) * 2 < el.w * el.h) return false;
      return part || kindOf(e) === kindOf(el);
    });
  }

  function clamp(v, lo, hi) { return Math.max(lo, Math.min(hi, v)); }

  // moveComment pins a comment of an older design on today's screen
  // (or parent): on the element that stands for the one it was on, or
  // where that one was.
  function moveComment(c, oldEls, newEls, cols, rows) {
    c = clone(c);
    if (c.anchor && c.anchor.element !== undefined) {
      var was = oldEls.filter(function (e) { return e.id === c.anchor.element; })[0];
      if (!was) return c;
      var now = successor(was, newEls);
      c.anchor = now ? { element: now.id } : { x: clamp(was.x, 0, cols - 1), y: clamp(was.y, 0, rows - 1) };
    } else if (c.anchor) {
      c.anchor = { x: clamp(c.anchor.x | 0, 0, cols - 1), y: clamp(c.anchor.y | 0, 0, rows - 1) };
    }
    return c;
  }

  var squeeze = function (t) { return String(t || '').replace(/\s+/g, ' ').trim(); };

  // sameComment tells a comment of a design that is a shipped one: the
  // same id, or the same minute.
  function sameComment(a, b) {
    if (a.id === b.id) return true;
    var x = a.thread[0], y = b.thread[0];
    return !!x && !!y && !!x.at && x.at.slice(0, 16) === (y.at || '').slice(0, 16);
  }

  // mergeComments puts the comments of a design on a shipped parent
  // together with those it ships: a design's comment that is a shipped
  // one takes its answers and whether it is resolved.
  function mergeComments(mine, shipped, report) {
    var out = [];
    var left = shipped.slice();
    mine.forEach(function (c) {
      var k = -1;
      left.forEach(function (sc, i) { if (k < 0 && sameComment(c, sc)) k = i; });
      if (k < 0) { out.push(c); return; }
      var sc = left.splice(k, 1)[0];
      if (sc.resolved && !c.resolved) report.resolved++;
      var have = c.thread.map(function (m) { return m.author + '\n' + squeeze(m.text); });
      sc.thread.slice(1).forEach(function (m) {
        if (have.indexOf(m.author + '\n' + squeeze(m.text)) < 0) c.thread.push(clone(m));
      });
      c.resolved = c.resolved || sc.resolved;
      out.push(c);
    });
    return out.concat(left);
  }

  // update brings a design to the broom of today: the screens and the
  // components the designer ships now take the place of those it
  // shipped before. What is the design's own stays: its screens, its
  // elements on the shipped screens, its components, its comments
  // (on the element that stands for the one they were on, or where it
  // was). It returns a new design, and what it did.
  function update(doc) {
    var fresh = shippedDoc();
    var out = clone(doc);
    var report = { screens: 0, kept: 0, added: 0, comments: 0, resolved: 0 };
    out.base = fresh.base;
    out.version = VERSION;

    // The components: today's, with the comments the design has on
    // them; the design's own after them.
    var oldLib = doc.components || [];
    var lib = fresh.components.map(function (c) {
      var mine = oldLib.filter(function (k) { return k.id === c.id; })[0];
      if (!mine) return c;
      var moved = (mine.comments || []).map(function (m) { report.comments++; return moveComment(m, mine.parts, c.parts, c.w, c.h); });
      c.comments = mergeComments(moved, c.comments || [], report);
      return c;
    });
    oldLib.forEach(function (c) { if (!findComponent(lib, c.id)) lib.push(clone(c)); });
    out.components = lib;

    // The screens: a shipped one is today's, with the design's own
    // elements over it; the design's own screens stay as they are.
    var hasShipped = doc.screens.some(shippedSource);
    var assets = {};
    var keepAsset = function (from, id) { if (from[id]) assets[id] = from[id]; };
    var used = [];
    var screens = [];
    doc.screens.forEach(function (s) {
      var now = hasShipped && shippedSource(s) ? fresh.screens.filter(function (f) { return f.source === s.source && used.indexOf(f) < 0; })[0] : null;
      if (!now) {
        var own = clone(s);
        own.elements.forEach(function (e) { if (e.type === 'capture') keepAsset(doc.assets || {}, e.props.asset); });
        screens.push(own);
        return;
      }
      used.push(now);
      report.screens++;
      // The design's own elements go over today's screen, as they were
      // (a group of them stays a group).
      var mine = s.elements.filter(function (e) { return !fromCapture(doc, s, e) && !standsFor(e, now.elements); });
      var taken = {}, kept = {};
      now.elements.forEach(function (e) { taken[e.id] = true; });
      mine.forEach(function (e) {
        var c = clone(e);
        if (taken[c.id]) c.id = uid('e');
        taken[c.id] = true;
        kept[e.id] = c.id;
        now.elements.push(c);
        report.kept++;
      });
      now.elements.forEach(function (e) { if (e.type === 'capture') keepAsset(fresh.assets, e.props.asset); });
      var moved = (s.comments || []).map(function (c) {
        report.comments++;
        if (c.anchor && kept[c.anchor.element]) { var k = clone(c); k.anchor = { element: kept[c.anchor.element] }; return k; }
        return moveComment(c, s.elements, now.elements, now.cols, now.rows);
      });
      now.comments = mergeComments(moved, now.comments || [], report);
      now.id = s.id;
      now.name = s.name;
      screens.push(now);
    });
    if (hasShipped) {
      fresh.screens.forEach(function (f) {
        if (used.indexOf(f) >= 0) return;
        f.elements.forEach(function (e) { if (e.type === 'capture') keepAsset(fresh.assets, e.props.asset); });
        screens.push(f);
        report.added++;
      });
    }
    out.screens = screens;
    out.assets = assets;
    out.modified = new Date().toISOString();
    return { doc: normalize(out), report: report };
  }

  // ---------------------------------------------------------------
  // The brief: what a developer needs to build the screens.

  function propSummary(el) {
    var t = TYPES[el.type];
    var out = [];
    t.fields.forEach(function (f) {
      var k = f[0], v = el.props[k];
      if (f[3] && el.props[f[3][0]] !== f[3][1]) return;
      if (v === undefined || v === '' || v === false) return;
      if (k === 'asset') return;
      out.push(k + ': ' + fmtValue(k, v, f[1] === 'style'));
    });
    var p = el.props.padding;
    if (p && p.some(Boolean)) out.push('padding: ' + p.join(' '));
    return out.join('; ');
  }

  // fmtValue writes a value for the brief: styles in code, text in
  // quotes on one line (a tab is →, a new line ⏎).
  function fmtValue(k, v, isStyle) {
    if (v === undefined || v === null) return '(none)';
    if (isStyle || /^style$|Style$|^box[A-Z]/.test(k)) return '`' + v + '`';
    if (typeof v === 'string') return '"' + v.split('\n').join(' ⏎ ').replace(/\t/g, ' → ') + '"';
    return JSON.stringify(v);
  }

  // instanceSummary is what an instance changes of its parent.
  function instanceSummary(el, lib) {
    var comp = findComponent(lib, el.props.component);
    var ov = el.props.overrides || {};
    var out = [];
    Object.keys(ov).forEach(function (pid) {
      var p = comp && comp.parts.filter(function (x) { return x.id === pid; })[0];
      var pre = comp && comp.parts.length > 1 ? (p ? p.name : pid) + ' ' : '';
      Object.keys(ov[pid]).forEach(function (k) { out.push(pre + k + ': ' + fmtValue(k, ov[pid][k])); });
    });
    return out.length ? out.join('; ') : 'as the component';
  }

  function elementTitle(el, lib) {
    if (el.type !== 'instance') return el.name + ' (' + el.type + ')';
    var c = findComponent(lib, el.props.component);
    return el.name + ' (instance of ' + (c ? c.name : el.props.component) + ')';
  }

  function anchorText(screen, c, lib) {
    if (c.anchor.element) {
      var el = screen.elements.filter(function (e) { return e.id === c.anchor.element; })[0];
      return el ? 'on ' + elementTitle(el, lib) + ' at ' + el.x + ',' + el.y : 'on a removed element';
    }
    return 'at cell ' + c.anchor.x + ',' + c.anchor.y;
  }

  // codeFile is the Go file a parent names.
  function codeFile(c) { return (c.code || '').split(':')[0].trim(); }

  // componentChanges lists what a design changed in a parent, against
  // the one that ships (none for a parent made in the designer).
  function componentChanges(c, base) {
    var out = [];
    var geom = function (p) { return p.type + ' at ' + p.x + ',' + p.y + ', ' + p.w + '×' + p.h; };
    if (!base) {
      out.push('A new component, made in the designer: ' + c.w + '×' + c.h + ', ' + c.parts.length + (c.parts.length === 1 ? ' part.' : ' parts.'));
      c.parts.forEach(function (p) { out.push('part ' + p.name + ' (' + geom(p) + '): ' + (p.type === 'instance' ? 'an instance of ' + p.props.component : propSummary(p))); });
      return out;
    }
    if (c.name !== base.name) out.push('name: "' + base.name + '" → "' + c.name + '"');
    if (c.w !== base.w || c.h !== base.h) out.push('size: ' + base.w + '×' + base.h + ' → ' + c.w + '×' + c.h);
    var many = c.parts.length > 1 || base.parts.length > 1;
    c.parts.forEach(function (p) {
      var b = base.parts.filter(function (x) { return x.id === p.id; })[0];
      if (!b) { out.push('new part ' + p.name + ' (' + geom(p) + '): ' + (p.type === 'instance' ? 'an instance of ' + p.props.component : propSummary(p))); return; }
      var pre = many ? p.name + ': ' : '';
      if (p.type !== b.type) out.push(pre + 'type: ' + b.type + ' → ' + p.type);
      if (p.x !== b.x || p.y !== b.y) out.push(pre + 'place: ' + b.x + ',' + b.y + ' → ' + p.x + ',' + p.y);
      if (p.w !== b.w || p.h !== b.h) out.push(pre + 'size: ' + b.w + '×' + b.h + ' → ' + p.w + '×' + p.h);
      if (!!p.hidden !== !!b.hidden) out.push(pre + (p.hidden ? 'hidden' : 'shown again'));
      var keys = Object.keys(Object.assign({}, b.props, p.props));
      keys.forEach(function (k) {
        if (JSON.stringify(p.props[k]) === JSON.stringify(b.props[k])) return;
        out.push(pre + '`' + k + '`: ' + fmtValue(k, b.props[k]) + ' → ' + fmtValue(k, p.props[k]));
      });
    });
    base.parts.forEach(function (b) { if (!c.parts.some(function (p) { return p.id === b.id; })) out.push('part removed: ' + b.name + ' (' + geom(b) + ')'); });
    return out;
  }

  // shippedScreen is the screen a design started from, as the designer
  // imports it today, or null for a screen of the design's own.
  function shippedScreen(s) {
    var cap0 = (root.BROOM_CAPTURES || []).filter(function (c) { return (c.source || c.name) === s.source; })[0];
    if (!cap0) return null;
    var tmp = newDoc();
    return importCapture(tmp, cap0);
  }

  // screenChanges lists what a design changed on a screen it imported:
  // elements paired with the import's by what they are (an instance of
  // the same parent, or the same type) in order.
  function screenChanges(s, base, lib) {
    var out = [];
    if (s.cols !== base.cols || s.rows !== base.rows) out.push('size: ' + base.cols + '×' + base.rows + ' → ' + s.cols + '×' + s.rows);
    var key = function (e) { return e.type === 'instance' ? 'i:' + e.props.component : 't:' + e.type; };
    var pool = {};
    base.elements.forEach(function (e) { if (e.type !== 'capture') (pool[key(e)] = pool[key(e)] || []).push(e); });
    s.elements.forEach(function (e) {
      if (e.type === 'capture') return;
      var b = (pool[key(e)] || []).shift();
      var name = elementTitle(e, lib);
      if (!b) { out.push('added ' + name + ' at ' + e.x + ',' + e.y + ', ' + e.w + '×' + e.h + ': ' + (e.type === 'instance' ? instanceSummary(e, lib) : propSummary(e))); return; }
      if (e.x !== b.x || e.y !== b.y) out.push(name + ': moved from ' + b.x + ',' + b.y + ' to ' + e.x + ',' + e.y);
      if (e.w !== b.w || e.h !== b.h) out.push(name + ': resized from ' + b.w + '×' + b.h + ' to ' + e.w + '×' + e.h);
      if (e.hidden !== b.hidden) out.push(name + ': ' + (e.hidden ? 'hidden' : 'shown'));
      if (e.type === 'instance') {
        var ov = e.props.overrides || {}, bov = b.props.overrides || {};
        Object.keys(Object.assign({}, bov, ov)).forEach(function (pid) {
          var a1 = ov[pid] || {}, b1 = bov[pid] || {};
          Object.keys(Object.assign({}, b1, a1)).forEach(function (k) {
            if (JSON.stringify(a1[k]) === JSON.stringify(b1[k])) return;
            out.push(name + ': `' + k + '` ' + (k in b1 ? fmtValue(k, b1[k]) : '(the component’s)') + ' → ' + (k in a1 ? fmtValue(k, a1[k]) : '(the component’s)'));
          });
        });
      } else {
        Object.keys(Object.assign({}, b.props, e.props)).forEach(function (k) {
          if (JSON.stringify(e.props[k]) === JSON.stringify(b.props[k])) return;
          out.push(name + ': `' + k + '` ' + fmtValue(k, b.props[k]) + ' → ' + fmtValue(k, e.props[k]));
        });
      }
    });
    Object.keys(pool).forEach(function (k) { pool[k].forEach(function (b) { out.push('removed ' + elementTitle(b, defaultLib()) + ' at ' + b.x + ',' + b.y); }); });
    return out;
  }

  function commentLines(md, comments, where) {
    var open = comments.filter(function (c) { return !c.resolved; });
    if (open.length) {
      md.push('Open comments:');
      md.push('');
      open.forEach(function (c, k) {
        md.push((k + 1) + '. ' + where(c) + ':');
        c.thread.forEach(function (m) {
          md.push('   - **' + (m.author || 'someone') + '** (' + (m.at || '').slice(0, 16).replace('T', ' ') + '): ' + m.text.replace(/\n/g, ' '));
        });
      });
      md.push('');
    }
    var done = comments.length - open.length;
    if (done) { md.push('Resolved comments: ' + done + '.'); md.push(''); }
  }

  // brief writes what a developer needs to build the design: the
  // changes to the shared components first (each is one change to the
  // Go code, which every screen that uses it follows), then screen by
  // screen what is left.
  function brief(doc, opts) {
    opts = opts || {};
    var lib = doc.components || defaultLib();
    var shipped = library();
    var md = [];
    md.push('# ' + (doc.title || 'broom screens') + ': design brief');
    md.push('');
    md.push('Made with the broom screen designer (tools/designer) on ' + new Date().toISOString().slice(0, 10) + '. ' +
      'Positions and sizes are in terminal cells, x from the left and y from the top, both from 0. ' +
      'Styles are the names of the Bristle theme (internal/ui/theme.go); `grad` is Theme.Grad, `band` Theme.Band ' +
      'and `chip` Theme.Chip. In text, `{style:words}` marks words drawn in another style.');
    md.push('');
    md.push('Theme: ' + doc.theme + '. Screens: ' + doc.screens.length + '. Components: ' + lib.length + '.');
    md.push('');

    md.push('## Shared components');
    md.push('');
    md.push('A change here is made once, in the Go code the component names, and shows on every screen that uses it.');
    md.push('');
    var shown = 0;
    lib.forEach(function (c) {
      var base = shipped.filter(function (b) { return b.id === c.id; })[0];
      var changes = componentChanges(c, base);
      var notes = (c.comments || []).length;
      if (!changes.length && !notes) return;
      shown++;
      var used = usage(doc, c.id);
      var file = codeFile(c);
      var affects = 'affects ' + used.length + (used.length === 1 ? ' screen' : ' screens');
      md.push('### ' + (changes.length ? 'Change ' + c.name + (file ? ' in `' + file + '`' : ' (new: no code yet)') : c.name) + ': ' + affects);
      md.push('');
      if (c.code) { md.push('Drawn by `' + c.code + '`.'); md.push(''); }
      if (used.length) { md.push('Screens: ' + used.map(function (s) { return s.name; }).join(', ') + '.'); md.push(''); }
      changes.forEach(function (l) { md.push('- ' + l); });
      if (changes.length) md.push('');
      commentLines(md, c.comments || [], function (cm) {
        if (cm.anchor.element) {
          var p = c.parts.filter(function (x) { return x.id === cm.anchor.element; })[0];
          return p ? 'on its part ' + p.name : 'on a removed part';
        }
        return 'at cell ' + cm.anchor.x + ',' + cm.anchor.y + ' of it';
      });
    });
    if (!shown) { md.push('No shared component is changed.'); md.push(''); }

    md.push('## Screens');
    md.push('');
    doc.screens.forEach(function (s, i) {
      md.push('### ' + (i + 1) + '. ' + s.name + ' (' + s.cols + '×' + s.rows + ')');
      md.push('');
      var base = s.source ? shippedScreen(s) : null;
      if (s.source) { md.push('Started from the capture `' + s.source + '`.'); md.push(''); }
      var grid = render(s, { mode: doc.theme, assets: doc.assets, dimCaptures: false, lib: lib });
      md.push('```text');
      var lines = gridText(grid).split('\n');
      while (lines.length < s.rows) lines.push('');
      md.push(lines.join('\n'));
      md.push('```');
      md.push('');
      if (base) {
        var ch = screenChanges(s, base, lib);
        md.push(ch.length ? 'Changes on this screen, besides those of its components:' : 'Nothing is changed on this screen but what its components change.');
        md.push('');
        ch.forEach(function (l) { md.push('- ' + l); });
        if (ch.length) md.push('');
      }
      var els = s.elements.filter(function (e) { return !e.hidden && e.type !== 'capture'; });
      if (els.length) {
        md.push('| # | Element | Component or type | x,y | w×h | Properties (of an instance: what it changes) |');
        md.push('|---|---|---|---|---|---|');
        els.slice().sort(function (a, b) { return a.y - b.y || a.x - b.x; }).forEach(function (e, k) {
          var notes = [];
          if (e.locked) notes.push('locked');
          if (e.group) notes.push('group ' + e.group.slice(-4));
          var c = e.type === 'instance' ? findComponent(lib, e.props.component) : null;
          var kind = c ? '◇ ' + c.name : e.type;
          md.push('| ' + (k + 1) + ' | ' + mdCell(e.name) + (notes.length ? ' (' + notes.join(', ') + ')' : '') + ' | ' + mdCell(kind) + ' | ' + e.x + ',' + e.y + ' | ' + e.w + '×' + e.h + ' | ' + mdCell(c ? instanceSummary(e, lib) : propSummary(e)) + ' |');
        });
        md.push('');
      }
      commentLines(md, s.comments, function (c) { return anchorText(s, c, lib); });
    });
    return md.join('\n');
  }

  function mdCell(s) { return String(s).replace(/\|/g, '\\|').replace(/\n/g, ' '); }

  var api = {
    FORMAT: FORMAT, VERSION: VERSION, GROUND: GROUND, TYPES: TYPES, PRESETS: PRESETS, BORDERS: BORDERS,
    graphemes: graphemes, textWidth: textWidth, charWidth: charWidth,
    styleNames: styleNames, styleDef: styleDef, palette: palette, resolveColor: resolveColor, rampAt: rampAt,
    parseMarkup: parseMarkup, plainOf: plainOf, escapeMarkup: escapeMarkup,
    makeGrid: makeGrid, gridText: gridText, render: render,
    parseAnsi: parseAnsi, importGrid: importGrid, guessMode: guessMode, assetOf: assetOf,
    newDoc: newDoc, shippedDoc: shippedDoc, shippedBase: shippedBase, outdated: outdated, update: update, fromCapture: fromCapture, newScreen: newScreen, newElement: newElement, newFromPreset: newFromPreset, importCapture: importCapture, uid: uid, clone: clone,
    validate: validate, load: load, save: save, brief: brief, keyItems: keyItems,
    library: library, defaultLib: defaultLib, findComponent: findComponent, expand: expand, instantiate: instantiate,
    makeComponent: makeComponent, detach: detach, usage: usage, uses: uses, newInstance: newInstance,
    partProps: partProps, partType: partType, treeItem: treeItem, diffProps: diffProps, sameStyle: sameStyle,
  };
  root.BroomLegacy = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
