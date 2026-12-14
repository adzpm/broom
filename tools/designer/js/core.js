// The model of the screen designer, without a page: the design file,
// the elements and how each draws into a grid of terminal cells, the
// import of captured screens, and the Markdown brief. The page
// (app.js) and the tests (test/core.test.js, run with node) both use it.
(function (root) {
  'use strict';

  var THEME = root.BROOM_THEME;
  var FORMAT = 'broom-design';
  var VERSION = 3;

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

  var TYPES = {
    header: {
      label: 'Header',
      size: [80, 2],
      props: { variant: 'bar', brand: 'broom', title: 'Junk cleanup', badge: 'sandbox', status: 'scanned in 0.0s', facts: 'Home\t~  {warn:SANDBOX}\nVolume\t163 GB free of 494 GB\nLast run\tnone yet\nConfig\tnone', keys: '', rule: true },
      fields: [['variant', 'select', ['bar', 'masthead']], ['brand', 'string', null, ['variant', 'bar']], ['title', 'string', null, ['variant', 'bar']], ['badge', 'string', null, ['variant', 'bar']], ['status', 'string', null, ['variant', 'bar']], ['facts', 'textarea', null, ['variant', 'masthead']], ['keys', 'textarea', null, ['variant', 'masthead']], ['rule', 'bool']],
      draw: function (p, el) {
        var w = el.w, P = el.props;
        // The masthead: a line of air, then four lines.
        var bottom = P.variant === 'masthead' ? 5 : 1;
        if (P.variant === 'masthead') {
          var facts = (P.facts || '').split('\n').filter(Boolean).map(function (l) { return splitRight(l); });
          var widest = 0, fw = 0;
          facts.forEach(function (f) { widest = Math.max(widest, textWidth(upper(f[0]))); });
          facts.slice(0, 4).forEach(function (f, y) {
            p.text(1, 1 + y, escapeMarkup(upper(f[0])), style('hot'));
            fw = Math.max(fw, p.text(1 + widest + 1, 1 + y, f[1], style('text')) - 1);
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
              var end = p.text(kx, 1 + r, escapeMarkup(' ' + it.key + ' '), style('chip'));
              p.text(end + 1, 1 + r, escapeMarkup(it.desc), style('muted'));
            }
            kx += cw + 3;
          });
        } else {
          // The title bar: all of it in capitals.
          var x = p.grad(0, 0, ' ' + upper(P.brand || 'broom') + ' ', 0, true) + 1;
          if (P.title) x = p.grad(x + 1, 0, upper(P.title), 0, false);
          var right = [];
          if (P.badge) right = right.concat(parseMarkup(escapeMarkup(upper(P.badge)), style('warn')), parseMarkup('  ', style('plain')));
          right = right.concat(parseMarkup(escapeMarkup(upper(P.status || '')), style('muted')), parseMarkup(' ', style('plain')));
          p.chars(w - charsWidth(right), 0, right);
        }
        if (P.rule) p.grad(0, bottom, repeat('▀', w), 0, false);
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
      props: { variant: 'lane', fraction: 0.4 },
      fields: [['variant', 'select', ['lane', 'bar']], ['fraction', 'number']],
      draw: function (p, el) {
        var ib = inner(el), f = Math.min(Math.max(+el.props.fraction || 0, 0), 1);
        var width = ib.w;
        var cells = f * width, whole = Math.floor(cells), part = Math.floor((cells - whole) * 8);
        if (el.props.variant === 'lane') {
          // A solid bar that grows by eighths over a faint track
          // (ui.Theme.Lane).
          var solid = repeat('█', whole), filled = whole;
          if (part > 0 && whole < width) { solid += EIGHTHS[part]; filled++; }
          p.grad(ib.x, ib.y, solid, 0, false);
          p.text(ib.x + filled, ib.y, repeat('▁', width - filled), style('faint'));
          return;
        }
        var full = repeat('━', whole), used = whole;
        if (part > 0 && whole < width) { full += PARTIALS[part]; used++; }
        p.grad(ib.x, ib.y, full, 0, false);
        p.text(ib.x + used, ib.y, repeat('─', width - used), style('faint'));
      },
    },
    buttons: {
      label: 'Big buttons',
      size: [35, 3],
      props: { yesKey: 'y', yes: 'Clean now', noKey: 'n', no: 'Go back', phase: 0 },
      fields: [['yesKey', 'string'], ['yes', 'string'], ['noKey', 'string'], ['no', 'string'], ['phase', 'number']],
      draw: function (p, el) {
        var P = el.props, ph = +P.phase || 0;
        var yes = ' ' + P.yesKey + '  ' + upper(P.yes) + ' ';
        var no = ' ' + P.noKey + '  ' + upper(P.no) + ' ';
        var yw = textWidth(yes), nw = textWidth(no);
        var m = style('muted');
        p.grad(0, 0, '┏' + repeat('━', yw) + '┓', ph);
        p.grad(0, 1, '┃', ph);
        p.grad(1, 1, yes, ph, true);
        p.grad(1 + yw, 1, '┃', ph + 0.5);
        p.grad(0, 2, '┗' + repeat('━', yw) + '┛', ph);
        var nx = yw + 2 + 3;
        p.text(nx, 0, '┌' + repeat('─', nw) + '┐', m);
        p.text(nx, 1, '│', m);
        p.text(nx + 1, 1, escapeMarkup(no), style('text'));
        p.text(nx + 1 + nw, 1, '│', m);
        p.text(nx, 2, '└' + repeat('─', nw) + '┘', m);
      },
    },
    bignum: {
      label: 'Big number',
      size: [16, 3],
      props: { value: '≈ 83 MB' },
      fields: [['value', 'string']],
      draw: function (p, el) {
        var size = el.props.value || '';
        var sign = '';
        var sp = size.indexOf(' ');
        if (sp > 0 && !/[0-9]/.test(size.slice(0, sp))) { sign = size.slice(0, sp); size = size.slice(sp + 1); }
        var num = size.split(' ')[0], unit = size.slice(num.length + 1);
        var rows = ['', '', ''];
        for (var k = 0; k < num.length; k++) {
          var g = bigGlyph(num.charAt(k));
          if (!g) { p.text(0, 2, escapeMarkup((sign + ' ' + size).trim()), style('title')); return; }
          for (var r = 0; r < 3; r++) rows[r] += g[r] + ' ';
        }
        var x0 = 0;
        if (sign) { p.text(0, 1, escapeMarkup(sign), style('muted')); x0 = textWidth(sign) + 1; }
        for (var y = 0; y < 3; y++) p.grad(x0, y, rows[y], 0, false);
        p.text(x0 + textWidth(rows[2]), 2, escapeMarkup(unit), style('title'));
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
      props: { keys: '↑/k up\n↓/j down\nenter open\n? help\nq quit', variant: 'chips', padding: [0, 0, 0, 1] },
      fields: [['keys', 'textarea'], ['variant', 'select', ['chips', 'column']]],
      draw: function (p, el) {
        var ib = inner(el);
        var items = keyItems(el.props.keys);
        if (el.props.variant === 'column') {
          var kw = 0;
          items.forEach(function (it) { kw = Math.max(kw, textWidth(it.key) + 2); });
          items.forEach(function (it, i) {
            p.text(ib.x, ib.y + i, escapeMarkup(' ' + it.key + ' '), style('chip'));
            p.text(ib.x + kw + 1, ib.y + i, escapeMarkup(it.desc), style('text'));
          });
          return;
        }
        var chars = [];
        items.forEach(function (it, i) {
          if (i) chars = chars.concat(parseMarkup('  ', style('plain')));
          chars = chars.concat(parseMarkup(escapeMarkup(' ' + it.key + ' '), style('chip')), parseMarkup(' ', style('plain')), parseMarkup(escapeMarkup(it.desc), style('muted')));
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
    { id: 'masthead', label: 'Masthead with keys', type: 'header', size: [80, 5], props: { variant: 'masthead', rule: false, keys: '↑/k up\n↓/j down\nenter open\ns settings\n? help\nq quit' } },
    { id: 'text', label: 'Text', type: 'text' },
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
  // Rendering a screen.

  // render draws the elements of a screen into a grid, bottom first.
  // opts: mode ('dark' or 'light'), assets, skip (ids to leave out),
  // dimCaptures.
  function render(screen, opts) {
    opts = opts || {};
    var mode = opts.mode || 'dark';
    var grid = makeGrid(screen.cols, screen.rows);
    screen.elements.forEach(function (el) {
      if (el.hidden || (opts.skip && opts.skip[el.id])) return;
      var t = TYPES[el.type];
      if (!t) return;
      var p = painter(grid, { x: el.x, y: el.y, w: el.w, h: el.h }, mode, el.type === 'capture' && el.props.dim && opts.dimCaptures !== false, el.props.opaque === false);
      if (el.props.opaque !== false && el.type !== 'capture') p.clear();
      t.draw(p, el, { assets: opts.assets || {} });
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
            if (drawn !== seen && !(seen === THEME.pointer && drawn === ' ' && type === 'list')) return null;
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
    // The title bar: the name in a band, then the title, over the rule.
    var barAt = text(0).search(/^ \S+ /);
    if (H > 1 && barAt === 0 && full(1, '▀') && (rows[0][1].st === 'band' || grid.cells[1].reverse || !grid.cells.some(function (c) { return c.fg; }))) {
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
        if (!c.st || c.ch === ' ' && c.st !== 'grad') { x++; continue; }
        var s0 = c.st, start = x;
        while (x < W && (r0[x].st === s0 || (r0[x].ch === ' ' && r0[x].st === null && x + 1 < W && r0[x + 1].st === s0))) x++;
        var word = rowText(r0, start, x).trim();
        if (s0 === 'grad' && !title) title = word;
        else if (s0 === 'warn' && !badge) badge = word;
        else if (s0 === 'muted' && !status) status = word;
        else if (!title && !s0) title = word;
      }
      if (!title && !badge && !status && parts.length) { title = parts[0] || ''; status = parts.slice(1).join(' '); }
      add('header', 0, 0, W, 2, { variant: 'bar', brand: brand || 'broom', title: cap(title), badge: cap(badge), status: status, rule: true }, 'Title bar');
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

    // Buttons.
    for (var uy = top; uy + 2 < bottom; uy++) {
      var ux = text(uy).indexOf('┏');
      if (ux < 0 || text(uy + 1).charAt(ux) !== '┃' || text(uy + 2).charAt(ux) !== '┗') continue;
      var mid = text(uy + 1);
      var m2 = /┃ (\S+) {2}(.*?) ┃ {3}│ (\S+) {2}(.*?) │/.exec(mid.slice(ux));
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
      // The lane: a solid bar over a faint track.
      var lane = px >= 0 ? /^(█*)([▏▎▍▌▋▊▉]?)(▁*)$/.exec(pt.slice(px).replace(/\s+$/, '')) : null;
      if (lane && lane[0].length >= 10) {
        var width = lane[0].length;
        var head = EIGHTHS.indexOf(lane[2]);
        add('progress', px, py, width, 1, { variant: 'lane', fraction: (lane[1].length + (Math.max(head, 0) + 0.5) / 8) / width }, 'Progress lane');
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
    return { format: FORMAT, version: VERSION, title: 'broom screens', theme: 'dark', created: now, modified: now, screens: [], assets: {} };
  }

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
    var got = importGrid(grid, { ids: function () { return uid('e'); } });
    var asset = uid('a');
    doc.assets[asset] = assetOf(grid, cap0.source || cap0.name);
    var layer = newElement('capture', 0, 0, { w: grid.cols, h: grid.rows, locked: true, hidden: true, name: 'Capture: ' + (cap0.source || cap0.name) });
    layer.props = { asset: asset, source: cap0.source || cap0.name, dim: true };
    screen.elements = [layer].concat(got.elements);
    screen.source = cap0.source || cap0.name;
    return screen;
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
    doc.version = VERSION;
    return doc;
  }

  // normalize fills what a file may leave out with its defaults.
  function normalize(doc) {
    doc.assets = doc.assets || {};
    doc.theme = doc.theme === 'light' ? 'light' : 'dark';
    doc.screens.forEach(function (s) {
      s.comments = s.comments || [];
      s.elements.forEach(function (e) {
        var t = TYPES[e.type];
        e.props = Object.assign(clone(t.props), e.props || {});
        e.name = e.name || t.label;
        e.locked = !!e.locked;
        e.hidden = !!e.hidden;
        e.group = e.group || null;
      });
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
      created: doc.created, modified: doc.modified, screens: doc.screens,
    };
    // The captures are long and never edited: one line each.
    var assets = Object.keys(doc.assets || {}).map(function (k) {
      return '  ' + JSON.stringify(k) + ': ' + JSON.stringify(doc.assets[k]);
    });
    var text = JSON.stringify(head, null, 1);
    return text.slice(0, -2) + ',\n "assets": {' + (assets.length ? '\n' + assets.join(',\n') + '\n ' : '') + '}\n}\n';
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
      if (typeof v === 'string' && v.indexOf('\n') >= 0) v = v.split('\n').join(' ⏎ ');
      out.push(k + ': ' + (f[1] === 'style' ? '`' + v + '`' : (typeof v === 'string' ? '"' + v.replace(/\t/g, ' → ') + '"' : v)));
    });
    var p = el.props.padding;
    if (p && p.some(Boolean)) out.push('padding: ' + p.join(' '));
    return out.join('; ');
  }

  function anchorText(screen, c) {
    if (c.anchor.element) {
      var el = screen.elements.filter(function (e) { return e.id === c.anchor.element; })[0];
      return el ? 'on ' + el.name + ' (' + el.type + ' at ' + el.x + ',' + el.y + ')' : 'on a removed element';
    }
    return 'at cell ' + c.anchor.x + ',' + c.anchor.y;
  }

  function brief(doc, opts) {
    opts = opts || {};
    var md = [];
    md.push('# ' + (doc.title || 'broom screens') + ': design brief');
    md.push('');
    md.push('Made with the broom screen designer (tools/designer) on ' + new Date().toISOString().slice(0, 10) + '. ' +
      'Positions and sizes are in terminal cells, x from the left and y from the top, both from 0. ' +
      'Styles are the names of the Bristle theme (internal/ui/theme.go); `grad` is Theme.Grad, `band` Theme.Band ' +
      'and `chip` Theme.Chip. In text, `{style:words}` marks words drawn in another style.');
    md.push('');
    md.push('Theme: ' + doc.theme + '. Screens: ' + doc.screens.length + '.');
    md.push('');
    doc.screens.forEach(function (s, i) {
      md.push('## ' + (i + 1) + '. ' + s.name + ' (' + s.cols + '×' + s.rows + ')');
      md.push('');
      if (s.source) { md.push('Started from the capture `' + s.source + '`.'); md.push(''); }
      var grid = render(s, { mode: doc.theme, assets: doc.assets, dimCaptures: false });
      md.push('```text');
      var lines = gridText(grid).split('\n');
      while (lines.length < s.rows) lines.push('');
      md.push(lines.join('\n'));
      md.push('```');
      md.push('');
      var shown = s.elements.filter(function (e) { return !e.hidden && e.type !== 'capture'; });
      if (shown.length) {
        md.push('| # | Element | Type | x,y | w×h | Properties |');
        md.push('|---|---|---|---|---|---|');
        shown.slice().sort(function (a, b) { return a.y - b.y || a.x - b.x; }).forEach(function (e, k) {
          var notes = [];
          if (e.locked) notes.push('locked');
          if (e.group) notes.push('group ' + e.group.slice(-4));
          md.push('| ' + (k + 1) + ' | ' + mdCell(e.name) + (notes.length ? ' (' + notes.join(', ') + ')' : '') + ' | ' + e.type + ' | ' + e.x + ',' + e.y + ' | ' + e.w + '×' + e.h + ' | ' + mdCell(propSummary(e)) + ' |');
        });
        md.push('');
      }
      var open = s.comments.filter(function (c) { return !c.resolved; });
      if (open.length) {
        md.push('### Open comments');
        md.push('');
        open.forEach(function (c, k) {
          md.push((k + 1) + '. ' + anchorText(s, c) + ':');
          c.thread.forEach(function (m) {
            md.push('   - **' + (m.author || 'someone') + '** (' + (m.at || '').slice(0, 16).replace('T', ' ') + '): ' + m.text.replace(/\n/g, ' '));
          });
        });
        md.push('');
      }
      var done = s.comments.length - open.length;
      if (done) { md.push('Resolved comments: ' + done + '.'); md.push(''); }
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
    newDoc: newDoc, newScreen: newScreen, newElement: newElement, newFromPreset: newFromPreset, importCapture: importCapture, uid: uid, clone: clone,
    validate: validate, load: load, save: save, brief: brief, keyItems: keyItems,
  };
  root.BroomCore = api;
  if (typeof module !== 'undefined' && module.exports) module.exports = api;
})(typeof window !== 'undefined' ? window : globalThis);
