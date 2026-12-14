// The components that ship: broom's shared parts, each a tree of
// blocks as the Go code draws it (the function of each block is in its
// `code`, and how its container maps onto lipgloss in `lipgloss`). The
// words, colors and sizes of each come from a capture of broom (the
// reference screen named in `from`): nothing here imitates what broom
// draws, the trees only say how it is put together. A recognizer finds
// each in a capture and reads what the screen puts in it.
(function (root) {
  'use strict';

  var C = root.BroomCore;
  var R = root.BroomRecognizers = root.BroomRecognizers || [];

  // ---------------------------------------------------------------
  // Building trees.

  function text(id, name, fields, code) {
    return C.node('text', Object.assign({ id: id, name: name, code: code || '' }, fields || {}));
  }

  function box(id, name, fields, children, code, lipgloss) {
    return C.node('container', Object.assign({ id: id, name: name, code: code || '', lipgloss: lipgloss || '', children: children || [] }, fields || {}));
  }

  function byId(rootNode, id) {
    var found = null;
    C.walk(rootNode, function (n) { if (!found && n.id === id) { found = n; return false; } return true; });
    return found;
  }

  // bake puts what a screen showed into a tree: its master's own words.
  function bake(rootNode, hit) {
    Object.keys(hit.values || {}).forEach(function (id) {
      var slash = id.indexOf('/');
      var n = byId(rootNode, slash < 0 ? id : id.slice(0, slash));
      if (!n) return;
      // What is in a component placed inside this one is its content.
      if (slash >= 0) { n.content = n.content || {}; n.content[id.slice(slash + 1)] = C.clone(hit.values[id]); }
      else Object.assign(n, C.clone(hit.values[id]));
    });
    Object.keys(hit.items || {}).forEach(function (id) {
      var n = byId(rootNode, id);
      if (n) n.items = hit.items[id].map(function (it) { return { kind: it.kind, content: diffValues(n, it.kind, it.content) }; });
    });
    return rootNode;
  }

  // diffValues keeps of content what differs from the blocks it is for.
  function diffValues(rootNode, kindId, content) {
    var base = kindId ? byId(rootNode, kindId) : rootNode;
    var out = {};
    Object.keys(content || {}).forEach(function (id) {
      var slash = id.indexOf('/');
      var n = base ? byId(base, slash < 0 ? id : id.slice(0, slash)) : null;
      if (slash >= 0) n = n && n.content ? n.content[id.slice(slash + 1)] || null : null;
      var d = {};
      Object.keys(content[id]).forEach(function (k) {
        if (!n || JSON.stringify(n[k]) !== JSON.stringify(content[id][k])) d[k] = C.clone(content[id][k]);
      });
      if (Object.keys(d).length) out[id] = d;
    });
    return out;
  }

  // instanceFrom makes an instance of a component for what a recognizer
  // found: the screen's words where they are not the component's own.
  function instanceFrom(comp, hit, id) {
    var content = diffValues(comp.root, null, hit.values);
    var items = {};
    Object.keys(hit.items || {}).forEach(function (rid) {
      var rep = byId(comp.root, rid);
      var list = hit.items[rid].map(function (it) { return { kind: it.kind, content: diffValues(rep, it.kind, it.content) }; });
      if (JSON.stringify(list) !== JSON.stringify(rep.items)) items[rid] = list;
    });
    return C.node('instance', {
      id: id, name: comp.name, component: comp.id, x: hit.x, y: hit.y, w: hit.w, h: hit.h, sizeW: 'fixed', sizeH: 'fixed',
      content: content, items: items, overrides: {}, extra: {},
    });
  }

  // runText is the text of a run; runAt finds the run that covers x.
  function runText(S, y, r) { return S.text(y, r.x0, r.x1) + C.repeat(' ', r.pad || 0); }

  // ---------------------------------------------------------------
  // Masthead: internal/shell/frame.go, App.masthead. The top of every
  // screen, in two blocks. The top row (App.topRow): the brand chip and
  // the screen's title at the left, its status and the sandbox chip at
  // the right, set apart by dots (or by two blanks where a long title
  // needs the room), inside a margin of two cells; `spread` puts the two
  // groups at the ends of the row. Under it, on the main screen, a line
  // of air and the facts (App.facts): a label in capitals (Theme.Hot) in
  // a column as wide as the widest, and its value. A line of air stands
  // over the top row where the terminal has 24 rows or more.

  var FRAME = 'internal/shell/frame.go';

  R.push({
    id: 'k-masthead', name: 'Masthead', from: '01-home',
    code: FRAME + ': App.masthead',
    template: function () {
      return box('mast', 'Masthead', { layout: 'column', sizeW: 'fixed', w: 80, sizeH: 'fixed', h: 6 }, [
        box('top', 'Top row', { layout: 'absolute', padding: [0, 2, 0, 2], sizeW: 'fill', sizeH: 'fixed', h: 1 }, [
          box('left', 'Left group', { layout: 'row', anchor: 'left' }, [
            text('brand', 'Brand chip', { text: ' BROOM ', style: 'band' }, FRAME + ': topRow — th.Band(" "+th.Upper(Name)+" ", 0)'),
            text('sep1', 'Separator', { text: ' · ', style: 'muted' }, FRAME + ': topRow — th.Muted.Render(" "+dot+" ") (two blanks where the dots leave too little room)'),
            text('title', 'Module name', { text: 'JUNK CLEANUP', style: 'grad', slot: 'Title' }, FRAME + ': App.topRow — th.Heading(screen.Title())'),
          ], FRAME + ': topRow — left := brand + sep + title', 'lipgloss.JoinHorizontal(lipgloss.Top, brand, sep, title)'),
          box('right', 'Right group', { layout: 'row', anchor: 'right' }, [
            text('status', 'Status', { text: 'SCANNED IN 0.0S', style: 'muted', slot: 'Status' }, FRAME + ': App.topRow — th.Muted.Render(th.Upper(screen.Status()))'),
            text('sep2', 'Separator', { text: ' · ', style: 'muted' }, FRAME + ': topRow — strings.Join(rights, sep)'),
            text('sandbox', 'Sandbox chip', { text: ' SANDBOX ', style: 'band' }, FRAME + ': topRow — th.Band(" "+th.Upper(i18n.T("shell.sandbox"))+" ", 0)'),
          ], FRAME + ': topRow — right := strings.Join(rights, sep)', 'lipgloss.JoinHorizontal(lipgloss.Top, status, sep, sandbox)'),
        ], FRAME + ': topRow — margin + spread(left, right, width-2*margin) + margin; where the title does not fit, rowFits narrows the dots, the margins and the padding of the chip', 'lipgloss.NewStyle().Padding(0, 2).Render(spread(left, right, width-4)): left placed at the left edge, right at the right edge'),
        box('facts', 'Facts', { layout: 'column', padding: [1, 0, 0, 2], repeat: true }, [
          box('fact', 'Fact', { layout: 'row' }, [
            text('label', 'Label', { text: 'HOME', style: 'hot', sizeW: 'fixed', w: 9 }, FRAME + ': App.facts — ui.PadRight(th.Label(label, th.Hot), widest+1)'),
            text('value', 'Value', { text: '~', style: 'text' }, FRAME + ': App.facts — the value (th.Text, th.Muted)'),
          ], FRAME + ': App.facts — PadRight(label, widest+1) + value', 'lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(widest+1).Render(label), value)'),
        ], FRAME + ': App.masthead — "" then App.facts, a line each after the margin (factsOn: the main screen from 80x24)', 'lipgloss.JoinVertical(lipgloss.Left, "", facts…) with PaddingLeft(2)'),
      ], FRAME + ': App.masthead — the top row, then "" and the facts where factsOn', 'lipgloss.JoinVertical(lipgloss.Left, topRow, "", facts…)');
    },
    find: function (S) {
      if (S.height < 3) return [];
      // The line of air over the top row, from 24 rows on.
      var y = S.blank(0) ? 1 : 0;
      var runs = S.runs(y, 0, S.cols, true);
      if (!runs.length || runs[0].x0 > 2 || runs[0].style !== 'band') return [];
      var dot = function (r) { return r && r.style === 'muted' && S.text(y, r.x0, r.x1) === '·'; };
      var v = { brand: { text: runText(S, y, runs[0]) }, sep1: { text: '' }, title: { text: '' }, status: { text: '' }, sep2: { text: '' }, sandbox: { text: '' } };
      var left = runs[0].x0, right = 2;
      var i = 1;
      var at = runs[0].x1;
      var dotted = false;
      if (dot(runs[i])) { if (runs[i].x0 !== at + 1) return []; dotted = true; i++; }
      if (runs[i] && runs[i].style === 'grad') {
        v.sep1 = { text: dotted ? ' · ' : C.repeat(' ', runs[i].x0 - at) };
        if (dotted && runs[i].x0 !== at + 3) return [];
        v.title = { text: S.text(y, runs[i].x0, runs[i].x1) };
        i++;
      } else if (dotted) return [];
      // The right group: the status, then the sandbox chip, set apart
      // as the left one is, and the margin before the edge.
      var rest = runs.slice(i);
      if (rest.length) {
        var end = rest[rest.length - 1].x1;
        right = S.cols - end;
        if (right > 2) return [];
        var k = rest.length;
        var chip = rest[k - 1];
        if (chip.style === 'band') {
          v.sandbox = { text: runText(S, y, chip) };
          k--;
          if (k && dot(rest[k - 1])) {
            if (rest[k - 1].x1 !== chip.x0 - 1) return [];
            v.sep2 = { text: ' · ' };
            k--;
            if (!k || rest[k - 1].x1 !== chip.x0 - 3) return [];
          } else if (k) v.sep2 = { text: C.repeat(' ', chip.x0 - rest[k - 1].x1) };
        }
        if (k) {
          if (rest.slice(0, k).some(function (r) { return r.style !== 'muted'; })) return [];
          v.status = { text: S.text(y, rest[0].x0, rest[k - 1].x1) };
        }
      }
      if (left !== 2 || right !== 2) v.top = { padding: [0, right, 0, left] };
      // The facts, under a line of air.
      var items = [];
      if (y + 2 < S.height && S.blank(y + 1)) {
        for (var fy = y + 2; fy < S.height && items.length < 4; fy++) {
          var fr = S.runs(fy, 0, S.cols, true);
          if (!fr.length || fr[0].x0 !== 2 || fr[0].style !== 'hot') break;
          var f = 0;
          while (fr[f + 1] && fr[f + 1].style === 'hot' && fr[f + 1].x0 === fr[f].x1 + 1) f++;
          var lend = fr[f].x1;
          var val = fr[f + 1];
          if (!val) break;
          var last = fr[fr.length - 1].x1;
          items.push({ kind: 'fact', content: { label: { text: S.text(fy, 2, lend), w: val.x0 - 2 }, value: { text: S.markup(fy, val.x0, last, 'text') } } });
        }
      }
      if (items.length < 2) items = [];
      if (!items.length) v.facts = { hidden: true };
      var hit = { x: 0, y: y, w: S.cols, h: items.length ? items.length + 2 : 1, values: v };
      if (items.length) hit.items = { facts: items };
      return [hit];
    },
  });

  // ---------------------------------------------------------------
  // Key hints: internal/shell/frame.go, App.footer. Each key as a chip
  // (Theme.Chip) and what it does, muted; two blanks between pairs,
  // after the margin of two cells. A line of air under them from 24
  // rows on.

  R.push({
    id: 'k-keyhints', name: 'Key hints', from: '02-review',
    code: FRAME + ': App.footer',
    template: function () {
      return box('hints', 'Key hints', { layout: 'row', gap: 2, padding: [0, 0, 0, 2], sizeW: 'fixed', w: 80, sizeH: 'fixed', h: 1, repeat: true }, [
        box('pair', 'Key and words', { layout: 'row', gap: 1 }, [
          text('key', 'Key chip', { text: ' space ', style: 'chip' }, FRAME + ': App.footer — th.Chip(b.Help().Key)'),
          text('words', 'Words', { text: 'select', style: 'muted' }, FRAME + ': App.footer — th.Muted.Render(b.Help().Desc)'),
        ], FRAME + ': App.footer — th.Chip(key) + " " + th.Muted.Render(desc)', 'lipgloss.JoinHorizontal(lipgloss.Top, chip, " ", words)'),
      ], FRAME + ': App.footer — ui.Fit(margin+strings.Join(parts, "  "), width)', 'lipgloss.NewStyle().PaddingLeft(2).Render(strings.Join(parts, "  "))');
    },
    find: function (S) {
      for (var y = S.height - 1; y > 0; y--) {
        if (S.blank(y)) continue;
        var runs = S.runs(y);
        var items = [];
        var at = 2;
        for (var i = 0; i < runs.length; i++) {
          var r = runs[i];
          if (r.style !== 'chip') return [];
          var words = runs[i + 1] && runs[i + 1].style === 'muted' ? runs[++i] : null;
          if (r.x0 !== at) return [];
          if (words && words.x0 !== r.x1 + 1) return [];
          items.push({ kind: 'pair', content: { key: { text: S.text(y, r.x0, r.x1) }, words: { text: words ? S.text(y, words.x0, words.x1) : '' } } });
          at = (words ? words.x1 : r.x1) + 2;
        }
        if (!items.length) return [];
        return [{ x: 0, y: y, w: S.cols, h: 1, values: {}, items: { hints: items } }];
      }
      return [];
    },
  });

  // ---------------------------------------------------------------
  // Headline: internal/ui/flow_view.go, Flow.headline and the heads of
  // Flow.viewConfirm and Flow.viewSummary: the heading in the gradient
  // (Theme.Heading), what follows it, and under a line of air the size
  // in big digits (Flow.bigUnder).

  var FLOW = 'internal/ui/flow_view.go';
  var BIG = 'internal/ui/big.go';

  // bigAt reads big digits (Theme.Big) whose glyphs start at x on rows
  // y..y+2: the values of a Big number, or null.
  function bigAt(S, y, x) {
    if (y + 2 >= S.height) return null;
    var T = root.BROOM_THEME;
    var glyph = function (d) { return T.big.map(function (row) { return Array.from(row).slice(d * 4, d * 4 + 3).join(''); }); };
    var at = x, num = '';
    for (;;) {
      var found = null;
      for (var d = 0; d <= 9 && !found; d++) {
        var g = glyph(d);
        if ([0, 1, 2].every(function (r) { return S.text(y + r, at, at + 3) === g[r]; })) found = { ch: String(d), w: 3 };
      }
      if (!found) {
        ['.', ','].forEach(function (m) {
          var g = T.bigMarks[m];
          if (!found && [0, 1, 2].every(function (r) { return S.text(y + r, at, at + 1) === g[r]; }) && S.text(y + 2, at, at + 1) !== ' ') found = { ch: m, w: 1 };
        });
      }
      if (!found) break;
      num += found.ch;
      at += found.w + 1;
    }
    if (!num) return null;
    var digits = [0, 1, 2].map(function (r) { return S.text(y + r, x, at); }).join('\n');
    var units = S.runs(y + 2, at, S.cols, false);
    var unit = units.length && units[0].x0 === at ? units[0] : null;
    var signRuns = S.runs(y + 1, 0, x, false);
    var sign = signRuns.length ? signRuns[signRuns.length - 1] : null;
    if (sign && sign.x1 !== x - 1) sign = null;
    if ([0, 2].some(function (r) { return S.first(y + r) >= 0 && S.first(y + r) < x; })) return null;
    var x0 = sign ? sign.x0 : x;
    var end = unit ? unit.x1 : at - 1;
    return {
      x: x0, y: y, w: end - x0, h: 3,
      values: {
        sign: { text: sign ? '\n' + S.text(y + 1, sign.x0, sign.x1) + ' \n' : '' },
        digits: { text: digits },
        unit: { text: unit ? '\n\n' + S.text(y + 2, unit.x0, unit.x1) : '' },
      },
    };
  }

  function bigTemplate() {
    return box('bignum', 'Big number', { layout: 'row' }, [
      text('sign', 'Sign', { text: '\n≈ \n', style: 'muted' }, BIG + ': Theme.Big — th.Muted.Render(sign) + " " on the middle row'),
      text('digits', 'Digits', { text: '█▀█ ▀▀█ \n█▀█  ▀█ \n▀▀▀ ▀▀▀ ', style: 'grad' }, BIG + ': Theme.Big — th.Grad(digits[i], 0), a row of bigFont glyphs each'),
      text('unit', 'Unit', { text: '\n\nMB', style: 'title' }, BIG + ': Theme.Big — rows[2] += th.Title.Render(unit)'),
    ], BIG + ': Theme.Big', 'lipgloss.JoinHorizontal(lipgloss.Top, sign, digits, unit): three rows');
  }

  R.push({
    id: 'k-headline', name: 'Headline', from: '08-confirm',
    code: FLOW + ': Flow.viewConfirm, Flow.viewSummary, Flow.headline, Flow.bigUnder',
    template: function () {
      return box('head', 'Headline', { layout: 'column' }, [
        box('line', 'Headline line', { layout: 'row' }, [
          text('heading', 'Heading', { text: 'CLEAN 21 ITEMS', style: 'grad', slot: 'Heading' }, FLOW + ': Flow.viewConfirm — th.Heading(i18n.N("flow.clean_heading", total))'),
          text('sep', 'Separator', { text: ' · ', style: 'muted' }, FLOW + ': Flow.viewConfirm — th.Muted.Render(" · ") (Flow.headline: three blanks)'),
          text('after', 'Size or remark', { text: '≈ 83 MB', style: 'title', slot: 'After' }, FLOW + ': Flow.viewConfirm — th.Title.Render("≈ "+size) (Flow.headline: th.Muted.Render(remark))'),
        ], FLOW + ': Flow.viewConfirm — margin + th.Heading(…) + th.Muted.Render(" · ") + th.Title.Render(…)', 'lipgloss.JoinHorizontal(lipgloss.Top, heading, sep, after)'),
        text('air', 'Line of air', { text: '' }, FLOW + ': Flow.bigUnder — append([]string{""}, f.big(size)...)'),
        C.node('instance', { id: 'big', name: 'Big number', component: 'k-bignum', sizeW: 'fit', sizeH: 'fit', code: FLOW + ': Flow.bigUnder → Flow.big → Theme.Big' }),
      ], FLOW + ': Flow.viewConfirm — head', 'lipgloss.JoinVertical(lipgloss.Left, line, "", big)');
    },
    find: function (S) {
      var out = [];
      for (var y = 1; y < S.height; y++) {
        var runs = S.runs(y, 0, S.cols, true);
        if (!runs.length || runs[0].style !== 'grad' || runs[0].x0 !== 2) continue;
        if (C.plainOf(S.text(y, runs[0].x0, runs[0].x1)).replace(/[^A-ZА-Я]/g, '').length < 2) continue;
        var head = runs[0];
        var rest = runs.slice(1);
        var v = { heading: { text: S.text(y, head.x0, head.x1) }, sep: { text: '' }, after: { text: '' } };
        if (rest.length) {
          var j = 0;
          if (rest[0].style === 'muted' && S.text(y, rest[0].x0, rest[0].x1) === '·' && rest[0].x0 === head.x1 + 1) { v.sep = { text: ' · ' }; j = 1; }
          else v.sep = { text: C.repeat(' ', rest[0].x0 - head.x1), style: 'plain' };
          var a = rest[j];
          if (!a) continue;
          var end = rest[rest.length - 1].x1;
          var base = a.style;
          v.after = { text: S.markup(y, a.x0, end, base), style: base };
        }
        var big = bigAt(S, y + 2, 4) || bigAt(S, y + 2, 2);
        var h = 1;
        if (big && S.blank(y + 1)) {
          h = 5;
          Object.keys(big.values).forEach(function (k) { v['big/' + k] = big.values[k]; });
          v.big = { x: big.x - 2 };
        } else { v.air = { hidden: true }; v.big = { hidden: true }; }
        var w = 0;
        [y, y + 2, y + 3, y + 4].slice(0, h === 1 ? 1 : 4).forEach(function (yy) { w = Math.max(w, S.last(yy) + 1 - 2); });
        out.push({ x: 2, y: y, w: w, h: h, values: v });
      }
      return out;
    },
  });

  R.push({
    id: 'k-bignum', name: 'Big number', from: '08-confirm',
    code: BIG + ': Theme.Big',
    template: bigTemplate,
    find: function (S) {
      var out = [];
      for (var y = 1; y + 2 < S.height; y++) {
        for (var x = 0; x < S.cols; x++) {
          var c = S.rows[y][x];
          if ('█▀▄▜'.indexOf(c.ch) < 0) continue;
          var hit = bigAt(S, y, x);
          if (hit) { out.push(hit); y += 2; }
          break;
        }
      }
      return out;
    },
  });

  // ---------------------------------------------------------------
  // Progress lane: internal/ui/lane.go, Theme.Lane.

  R.push({
    id: 'k-lane', name: 'Progress lane', from: '18-scanning',
    code: 'internal/ui/lane.go: Theme.Lane',
    template: function () {
      return box('lane', 'Progress lane', { layout: 'row', sizeW: 'fixed', w: 72 }, [
        text('bar', 'Bar', { text: '████████████████████████████▊', style: 'grad' }, 'internal/ui/lane.go: Theme.Lane — t.Grad(full, 0): whole cells and an eighth for the head'),
        text('track', 'Track', { text: '█', style: 'faint', repeat: true, sizeW: 'fill' }, 'internal/ui/lane.go: Theme.Lane — t.Faint.Render(strings.Repeat("█", width-used))'),
      ], 'internal/ui/lane.go: Theme.Lane', 'bar + track: lipgloss.JoinHorizontal(lipgloss.Top, bar, track)');
    },
    find: function (S) {
      var out = [];
      for (var y = 1; y < S.height; y++) {
        var runs = S.runs(y, 0, S.cols, true);
        if (runs.length < 1 || runs.length > 2) continue;
        var bar = runs[0].style === 'grad' ? runs[0] : null;
        var track = runs[runs.length - 1].style === 'faint' ? runs[runs.length - 1] : null;
        var t = S.text(y, runs[0].x0, runs[runs.length - 1].x1);
        if (!/^█*[▏▎▍▌▋▊▉]?█*$/.test(t) || t.length < 10) continue;
        if (runs.length === 2 && (!bar || !track || track.x0 !== bar.x1)) continue;
        out.push({ x: runs[0].x0, y: y, w: t.length, h: 1, values: { bar: { text: bar ? S.text(y, bar.x0, bar.x1) : '' } } });
      }
      return out;
    },
  });

  // ---------------------------------------------------------------
  // Big buttons: internal/ui/theme.go, Theme.Buttons. Two buttons framed
  // alike: the one that acts in the gradient (its right side half a
  // turn of it on), its label bold; the other muted.

  var THEME_GO = 'internal/ui/theme.go';

  R.push({
    id: 'k-buttons', name: 'Big buttons', from: '08-confirm',
    code: THEME_GO + ': Theme.Buttons',
    template: function () {
      return box('buttons', 'Big buttons', { layout: 'row', gap: 3 }, [
        box('yes', 'Button that acts', { layout: 'row', border: 'normal', borderStyle: 'grad' }, [
          text('yesLabel', 'Its label', { text: ' y  CLEAN NOW ', style: 'title', slot: 'Yes' }, THEME_GO + ': Theme.Buttons — t.Title.Render(" "+yesKey+"  "+t.Upper(yes)+" ")'),
        ], THEME_GO + ': Theme.Buttons — t.Grad("┌"+…+"┐", phase), t.Grad("│", phase), t.Grad("│", phase+half)', 'lipgloss.NewStyle().Border(lipgloss.NormalBorder()) with the gradient on its sides'),
        box('no', 'Button that goes back', { layout: 'row', border: 'normal', borderStyle: 'muted' }, [
          text('noLabel', 'Its label', { text: ' n  GO BACK ', style: 'text', slot: 'No' }, THEME_GO + ': Theme.Buttons — t.Text.Render(" "+noKey+"  "+t.Upper(no)+" ")'),
        ], THEME_GO + ': Theme.Buttons — t.Muted.Render("┌"+…+"┐")', 'lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(muted)'),
      ], THEME_GO + ': Theme.Buttons — yes + "   " + no, row by row', 'lipgloss.JoinHorizontal(lipgloss.Top, yes, "   ", no)');
    },
    find: function (S) {
      var out = [];
      for (var y = 1; y + 2 < S.height; y++) {
        var t0 = S.text(y), t1 = S.text(y + 1), t2 = S.text(y + 2);
        var x = t0.indexOf('┌');
        if (x < 0 || t1.charAt(x) !== '│' || t2.charAt(x) !== '└') continue;
        var m = /^┌(─+)┐   ┌(─+)┐/.exec(t0.slice(x));
        if (!m) continue;
        var yw = m[1].length, nw = m[2].length;
        var nx = x + yw + 2 + 3;
        out.push({ x: x, y: y, w: yw + nw + 7, h: 3, values: {
          yesLabel: { text: t1.slice(x + 1, x + 1 + yw) },
          noLabel: { text: t1.slice(nx + 1, nx + 1 + nw) },
        } });
        y += 2;
      }
      return out;
    },
  });

  // ---------------------------------------------------------------
  // Totals: internal/ui/flow_view.go, Flow.totalsLines. A faint rule of
  // upper eighths, then, after the margin of two cells, the size chosen
  // as a band and the count.

  R.push({
    id: 'k-totals', name: 'Totals', from: '02-review',
    code: FLOW + ': Flow.totalsLines',
    template: function () {
      return box('totals', 'Totals', { layout: 'column', sizeW: 'fixed', w: 80 }, [
        text('rule', 'Rule', { text: '▔', style: 'faint', repeat: true, sizeW: 'fill' }, FLOW + ': Flow.totalsLines — th.Faint.Render(strings.Repeat("▔", width))'),
        box('line', 'Selection', { layout: 'row', padding: [0, 0, 0, 2] }, [
          text('chip', 'Size chip', { text: ' ≈ 83 MB ', style: 'band' }, FLOW + ': Flow.totalsLines — th.Band(" ≈ "+i18n.Bytes(size)+" ", bump*bumpShift)'),
          text('gap', 'Gap', { text: '  ' }, FLOW + ': Flow.totalsLines — "  "'),
          text('count', 'Count', { text: 'SELECTED 21 OF 39', style: 'title', slot: 'Count' }, FLOW + ': Flow.totalsLines — th.Label(i18n.T("flow.selected_of", …), th.Title)'),
          text('filter', 'Filter', { text: '' }, FLOW + ': Flow.totalsLines — th.Muted.Render("   filter ") + filter + th.Muted.Render(" esc clears")'),
        ], FLOW + ': Flow.totalsLines — margin + Fit(chip + "  " + count, textWidth)', 'lipgloss.NewStyle().PaddingLeft(2).Render(lipgloss.JoinHorizontal(lipgloss.Top, chip, "  ", count))'),
      ], FLOW + ': Flow.totalsLines — []string{rule, line}', 'lipgloss.JoinVertical(lipgloss.Left, rule, line)');
    },
    find: function (S) {
      var out = [];
      for (var y = 1; y + 1 < S.height; y++) {
        var t = S.text(y);
        if (!/^▔+$/.test(t)) continue;
        var runs = S.runs(y + 1, 0, S.cols, true);
        if (!runs.length || runs[0].style !== 'band' || runs[0].x0 !== 2) continue;
        var chip = runs[0];
        var cnt = runs[1];
        if (!cnt || cnt.style !== 'title' || cnt.x0 !== chip.x1 + 2) continue;
        var k = 1;
        while (runs[k + 1] && runs[k + 1].style === 'title') k++;
        var v = { chip: { text: S.text(y + 1, chip.x0, chip.x1) }, count: { text: S.text(y + 1, cnt.x0, runs[k].x1) }, filter: { text: '' } };
        if (runs[k + 1]) v.filter = { text: S.markup(y + 1, runs[k].x1, runs[runs.length - 1].x1, 'text') };
        out.push({ x: 0, y: y, w: S.cols, h: 2, values: v });
        y++;
      }
      return out;
    },
  });

  // ---------------------------------------------------------------
  // Rule: internal/ui/theme.go, Theme.Line: a line across.

  R.push({
    id: 'k-rule', name: 'Rule', from: 'uninstall-02-applications',
    code: THEME_GO + ': Theme.Line',
    template: function () {
      return text('rule', 'Rule', { text: '─', style: 'rule', repeat: true, sizeW: 'fixed', w: 80 }, THEME_GO + ': Theme.Line — t.Rule.Render(strings.Repeat("─", width))');
    },
    find: function (S) {
      var out = [];
      for (var y = 1; y < S.height; y++) {
        var runs = S.runs(y, 0, S.cols, true);
        if (runs.length !== 1) continue;
        var t = S.text(y, runs[0].x0, runs[0].x1);
        var ch = t.charAt(0);
        if ('─━═'.indexOf(ch) < 0 || t.length < 10 || t !== C.repeat(ch, t.length)) continue;
        var st = runs[0].style === 'faint' ? 'rule' : runs[0].style;
        out.push({ x: runs[0].x0, y: y, w: t.length, h: 1, values: { rule: { text: ch, style: st } } });
      }
      return out;
    },
  });

  // ---------------------------------------------------------------
  // Tree list: internal/ui/tree_view.go, Tree.View and Tree.renderRow.
  // Each row: the margin of two cells, the checkbox, two cells a level,
  // the marker of a group, the label; at the right margin the badge,
  // the count of a group and the size, in columns. The row under the
  // cursor is one band over all of it, the margins too (Theme.Selected).

  var TREE = 'internal/ui/tree_view.go';
  var BOXES = { '◼': 1, '◻': 1, '◧': 1, '·': 1 };

  function rowKind(kind, label, labelStyle, marker, band) {
    var p = kind.charAt(0) + '-';
    return box(kind, label, { layout: 'absolute', sizeW: 'fill', sizeH: 'fixed', h: 1, fill: band ? 'band' : '' }, [
      box(p + 'lead', 'Lead', { layout: 'row', anchor: 'left' }, [
        text(p + 'margin', 'Margin', { text: '  ' }, TREE + ': Tree.renderRow — margin'),
        text(p + 'box', 'Checkbox', { text: '◧', style: 'accent' }, TREE + ': Tree.renderRow — boxStyle.Render(box) (Tree.flashedBox)'),
        text(p + 'space', 'Space', { text: ' ' }, TREE + ': Tree.renderRow — " "'),
        text(p + 'indent', 'Indent', { text: '' }, TREE + ': Tree.renderRow — strings.Repeat("  ", r.depth)'),
        text(p + 'marker', 'Marker', { text: marker, style: 'muted' }, TREE + ': Tree.renderRow — th.Muted.Render(Tree.marker(n))'),
        text(p + 'label', 'Label', { text: 'System junk', style: labelStyle, slot: 'Label' }, TREE + ': Tree.renderRow — labelStyle.Render(Fit(label, labelRoom))'),
      ], TREE + ': Tree.renderRow — lead + label', 'lipgloss.JoinHorizontal(lipgloss.Top, "  ", box, " ", indent, marker, label)'),
      box(p + 'right', 'Measures', { layout: 'row', anchor: 'right' }, [
        text(p + 'badge', 'Badge', { text: '', style: 'warn' }, TREE + ': Tree.renderRow — t.tone(n.Tone).Render(PadLeft(th.Upper(badge), room-labelRoom))'),
        text(p + 'sep', 'Space', { text: ' ' }, TREE + ': Tree.renderRow — sep'),
        text(p + 'count', 'Count', { text: '14 items', style: 'muted', sizeW: 'fixed', w: 10, align: 'right' }, TREE + ': Tree.renderRow — th.Muted.Render(PadLeft(count, countWidth))'),
        text(p + 'gap', 'Gap', { text: '  ' }, TREE + ': Tree.renderRow — "  "'),
        text(p + 'size', 'Size', { text: '42 MB', style: 'text', sizeW: 'fixed', w: 8, align: 'right' }, TREE + ': Tree.renderRow — th.Text.Render(PadLeft(size, sizeColumn))'),
        text(p + 'edge', 'Margin', { text: '  ' }, TREE + ': Tree.renderRow — the margin at the right: room is t.width less len(margin)'),
      ], TREE + ': Tree.renderRow — badge + sep + right', 'lipgloss.JoinHorizontal(lipgloss.Top, badge, " ", count, "  ", size, "  "), placed at the right edge'),
    ], TREE + ': Tree.renderRow' + (band ? ' — th.Selected(lead+…, t.width)' : ''), band ? 'Theme.Selected: the row in a band of the gradient, its own colors gone' : 'lipgloss.PlaceHorizontal: lead at the left, measures at the right');
  }

  // MARGIN is the margin of a row at each side, in cells; BOX_AT is
  // where its checkbox stands, after the one at the left.
  var MARGIN = 2;
  var BOX_AT = MARGIN;

  // treeRow reads a row of a tree, or null. E is where its measures
  // end: the right margin starts there.
  function treeRow(S, y, W, band) {
    var t = S.text(y, 0, W);
    var E = W - MARGIN;
    if (t.slice(0, MARGIN) !== C.repeat(' ', MARGIN) || !BOXES[t.charAt(BOX_AT)] || t.charAt(BOX_AT + 1) !== ' ') return null;
    if (t.slice(E).replace(/\s+$/, '') !== '') return null;
    var from = BOX_AT + 2;
    var n = 0;
    while (t.charAt(from + n) === ' ') n++;
    var mk = t.charAt(from + n);
    var depth, marker, at;
    if ((mk === '▾' || mk === '▸') && t.charAt(from + 1 + n) === ' ') { if (n % 2) return null; depth = n / 2; marker = mk + ' '; at = from + 2 + n; }
    else { if (n < 2 || n % 2) return null; depth = (n - 2) / 2; marker = '  '; at = from + n; }
    var trimmed = t.replace(/\s+$/, '');
    var r = { depth: depth, marker: marker, box: t.charAt(BOX_AT), size: '', count: '', badge: '', at: at };
    var tail = trimmed;
    var sizeRe = /\s(\d[\d.,]*\s?(?:B|kB|KB|MB|GB|TB))$/;
    var m = trimmed.length === E ? sizeRe.exec(tail) : null;
    var rightW = 0;
    if (m && E - m[1].length >= E - 8 - 8) { r.size = m[1]; tail = tail.slice(0, tail.length - m[1].length); rightW = Math.max(8, m[1].length); }
    var cm = /\s(\d+ \S+)$/.exec(tail.replace(/\s+$/, ''));
    var countEnd = r.size ? E - rightW - 2 : E;
    if (marker !== '  ' && cm && tail.replace(/\s+$/, '').length === countEnd) { r.count = cm[1]; tail = tail.replace(/\s+$/, ''); tail = tail.slice(0, tail.length - cm[1].length); }
    var body = tail.replace(/\s+$/, '');
    var bm = /^(.*?\S)( {2,})((?:[^\sa-zа-я\d]+ )*[^\sa-zа-я\d]*[A-ZА-Я][^\sa-zа-я\d]*)$/.exec(body.slice(at));
    if (bm) { r.badge = bm[3]; r.badgeAt = at + bm[1].length + bm[2].length; body = body.slice(0, at + bm[1].length); }
    r.label = body.slice(at);
    r.band = band;
    return r;
  }

  R.push({
    id: 'k-tree', name: 'Tree list', from: '02-review',
    code: TREE + ': Tree.View',
    template: function () {
      return box('tree', 'Tree list', { layout: 'column', sizeW: 'fixed', w: 80, repeat: true }, [
        rowKind('group', 'Group row', 'title', '▾ ', false),
        rowKind('row', 'List row', 'text', '▸ ', false),
        rowKind('cursor', 'Cursor row', 'text', '▾ ', true),
      ], TREE + ': Tree.View — a row each, from t.top', 'lipgloss.JoinVertical(lipgloss.Left, rows…)');
    },
    find: function (S) {
      var out = [];
      var W = S.cols;
      for (var y = 1; y < S.height; y++) {
        var bandRow = S.runs(y, 0, W, true);
        if (bandRow.length !== 1 || bandRow[0].style !== 'band' || bandRow[0].x0 !== 0 || bandRow[0].x1 !== W) continue;
        if (!treeRow(S, y, W, true)) continue;
        var y0 = y, y1 = y + 1;
        while (y0 - 1 > 0 && S.free(y0 - 1) && treeRow(S, y0 - 1, W, false)) y0--;
        while (y1 < S.height && S.free(y1) && treeRow(S, y1, W, false)) y1++;
        var rows = [];
        for (var yy = y0; yy < y1; yy++) rows.push(treeRow(S, yy, W, yy === y));
        // The column of counts: as wide as a row with a badge and a
        // count says.
        var countW = null;
        rows.forEach(function (r) { if (r.badge && r.count) countW = W - MARGIN - (r.size ? Math.max(8, r.size.length) + 2 : 0) - (r.badgeAt + r.badge.length + 1); });
        var items = rows.map(function (r, i) {
          var yy = y0 + i;
          var kind = r.band ? 'cursor' : r.depth === 0 ? 'group' : 'row';
          var p = kind.charAt(0) + '-';
          var c = {};
          var cellStyle = function (x) { return r.band ? undefined : C.styleOf(S.rows[yy][x], S.mode); };
          c[p + 'box'] = { text: r.box, style: cellStyle(BOX_AT) };
          c[p + 'indent'] = { text: C.repeat('  ', r.depth) };
          c[p + 'marker'] = { text: r.marker };
          c[p + 'label'] = { text: r.label, style: r.label ? cellStyle(r.at) : undefined };
          c[p + 'badge'] = { text: r.badge, style: r.badge ? cellStyle(r.badgeAt) : undefined };
          c[p + 'sep'] = { text: r.size || r.count ? ' ' : '' };
          c[p + 'count'] = { text: r.count };
          if (r.count && countW) c[p + 'count'].w = countW;
          c[p + 'gap'] = { text: r.count && r.size ? '  ' : '' };
          c[p + 'size'] = { text: r.size };
          if (r.size.length > 8) c[p + 'size'].w = r.size.length;
          Object.keys(c).forEach(function (k) { Object.keys(c[k]).forEach(function (q) { if (c[k][q] === undefined) delete c[k][q]; }); });
          return { kind: kind, content: c };
        });
        out.push({ x: 0, y: y0, w: W, h: y1 - y0, values: {}, items: { tree: items } });
        y = y1 - 1;
      }
      return out;
    },
  });

  // ---------------------------------------------------------------
  // Module menu: internal/shell/home.go, App.moduleLines. Each module a
  // row: its number (faint) and title; the chosen one a band of two
  // rows: the number and title (App.band), the description in lighter
  // type (App.bandUnder).

  var HOME = 'internal/shell/home.go';

  R.push({
    id: 'k-menu', name: 'Module menu', from: '01-home',
    code: HOME + ': App.moduleLines',
    template: function () {
      return box('menu', 'Module menu', { layout: 'column', sizeW: 'fixed', w: 80, repeat: true }, [
        box('module', 'Module', { layout: 'row' }, [
          text('m-indent', 'Margin', { text: '  ' }, HOME + ': App.moduleLines — indent'),
          text('m-num', 'Number', { text: '02', style: 'faint' }, HOME + ': App.moduleLines — th.Faint.Render(num)'),
          text('m-gap', 'Gap', { text: '  ' }, HOME + ': App.moduleLines — "  "'),
          text('m-title', 'Title', { text: 'Uninstall applications', style: 'text', slot: 'Title' }, HOME + ': App.moduleLines — th.Text.Render(info.Title)'),
        ], HOME + ': App.moduleLines — indent + num + "  " + title', 'lipgloss.JoinHorizontal(lipgloss.Top, "  ", num, "  ", title)'),
        box('chosen', 'Chosen module', { layout: 'column', sizeW: 'fill' }, [
          box('c-band', 'Band', { layout: 'row', fill: 'band', sizeW: 'fill' }, [
            text('c-indent', 'Margin', { text: '  ' }, HOME + ': App.band — indent'),
            text('c-num', 'Number', { text: '01' }, HOME + ': App.band — num'),
            text('c-gap', 'Gap', { text: '  ' }, HOME + ': App.band — "  "'),
            text('c-title', 'Title', { text: 'Junk cleanup', slot: 'Title' }, HOME + ': App.band — title'),
          ], HOME + ': App.band — th.Band(Fit(indent+num+"  "+title+"  ", bandWidth), drift)', 'Theme.Band over the row, as wide as the screen'),
          box('c-under', 'Description band', { layout: 'row', fill: 'bandLight', sizeW: 'fill' }, [
            text('c-desc', 'Description', { text: '      Caches, logs, Trash, browser data and developer leftovers', slot: 'Description' }, HOME + ': App.bandUnder — bandTitleAt + description'),
          ], HOME + ': App.bandUnder — th.BandLight(Fit(bandTitleAt+description, bandWidth), drift)', 'Theme.BandLight over the row'),
        ], HOME + ': App.moduleLines — the chosen module: band and bandUnder', 'lipgloss.JoinVertical(lipgloss.Left, band, under)'),
      ], HOME + ': App.moduleLines', 'lipgloss.JoinVertical(lipgloss.Left, lines…)');
    },
    find: function (S) {
      var W = S.cols;
      for (var y = 1; y + 1 < S.height; y++) {
        var a = S.runs(y, 0, W, true), b = S.runs(y + 1, 0, W, true);
        if (a.length !== 1 || a[0].style !== 'band' || b.length !== 1 || b[0].style !== 'bandLight' || a[0].x1 !== W) continue;
        var m = /^ {2}(\S+) {2}(.*?)\s*$/.exec(S.text(y));
        if (!m) continue;
        var items = [];
        var y0 = y;
        while (y0 - 1 > 0 && /^ {2}\S+ {2}\S/.test(S.text(y0 - 1)) && S.runs(y0 - 1, 0, W, true)[0].style === 'faint') y0--;
        for (var yy = y0; yy < y; yy++) items.push(menuItem(S, yy));
        items.push({ kind: 'chosen', content: { 'c-num': { text: m[1] }, 'c-title': { text: m[2] }, 'c-desc': { text: S.text(y + 1).replace(/\s+$/, '') } } });
        var y1 = y + 2;
        while (y1 < S.height && /^ {2}\S+ {2}\S/.test(S.text(y1)) && S.runs(y1, 0, W, true)[0].style === 'faint') { items.push(menuItem(S, y1)); y1++; }
        return [{ x: 0, y: y0, w: W, h: y1 - y0, values: {}, items: { menu: items } }];
      }
      return [];
    },
  });

  function menuItem(S, y) {
    var m = /^ {2}(\S+) {2}(.*?)\s*$/.exec(S.text(y));
    return { kind: 'module', content: { 'm-num': { text: m[1] }, 'm-title': { text: m[2] } } };
  }

  // ---------------------------------------------------------------
  // Settings rows: internal/settings/view.go, Screen.viewMain. A label
  // in a column as wide as the widest, its value; the row under the
  // cursor in a band.

  var SETTINGS = 'internal/settings/view.go';

  R.push({
    id: 'k-settings', name: 'Settings rows', from: 'settings-01-main',
    code: SETTINGS + ': Screen.viewMain',
    template: function () {
      var kind = function (id, name, band) {
        var p = id.charAt(0) + '-';
        return box(id, name, { layout: 'row', sizeW: 'fill', fill: band ? 'band' : '' }, [
          text(p + 'indent', 'Margin', { text: '    ' }, SETTINGS + ': Screen.viewMain — margin + "  "'),
          text(p + 'label', 'Label', { text: 'Language', style: 'plain', sizeW: 'fixed', w: 39, slot: 'Label' }, SETTINGS + ': Screen.viewMain — ui.Fit(s.label(r), labelWidth)'),
          text(p + 'value', 'Value', { text: 'Automatic', style: 'plain', slot: 'Value' }, SETTINGS + ': Screen.viewMain — value ("‹ "+value+" ›" on the cursor for a choice)'),
        ], SETTINGS + ': Screen.viewMain — margin + "  " + Fit(label, labelWidth) + value' + (band ? ', th.Selected(line, width)' : ''), band ? 'Theme.Selected over the row' : 'lipgloss.JoinHorizontal(lipgloss.Top, "    ", label, value)');
      };
      return box('settings', 'Settings rows', { layout: 'column', sizeW: 'fixed', w: 80, repeat: true }, [
        kind('row', 'Setting', false),
        kind('chosen', 'Chosen setting', true),
      ], SETTINGS + ': Screen.viewMain — the rows', 'lipgloss.JoinVertical(lipgloss.Left, rows…)');
    },
    find: function (S) {
      var W = S.cols;
      var line = /^ {4}(\S.*?\S)( {3,}| {1,2}(?=‹))(\S.*?)\s*$/;
      for (var y = 1; y < S.height; y++) {
        var a = S.runs(y, 0, W, true);
        if (a.length !== 1 || a[0].style !== 'band' || a[0].x1 !== W) continue;
        if (!line.test(S.text(y))) continue;
        var plain = function (yy) { return S.runs(yy, 0, W, true).every(function (r) { return r.style === 'plain'; }) && line.test(S.text(yy)); };
        var y0 = y, y1 = y + 1;
        while (y0 - 1 > 0 && plain(y0 - 1)) y0--;
        while (y1 < S.height && plain(y1)) y1++;
        if (y1 - y0 < 3) continue;
        var starts = {};
        for (var yy = y0; yy < y1; yy++) { var mm = line.exec(S.text(yy)); var vx = 4 + mm[1].length + mm[2].length; starts[vx] = (starts[vx] || 0) + 1; }
        var vat = +Object.keys(starts).sort(function (p, q) { return starts[q] - starts[p]; })[0];
        var items = [];
        for (yy = y0; yy < y1; yy++) {
          var t = S.text(yy).replace(/\s+$/, '');
          var k = yy === y ? 'c-' : 'r-';
          var c = {};
          c[k + 'label'] = { text: t.slice(4, vat).replace(/\s+$/, ''), w: vat - 4 };
          c[k + 'value'] = { text: t.slice(vat) };
          items.push({ kind: yy === y ? 'chosen' : 'row', content: c });
        }
        return [{ x: 0, y: y0, w: W, h: y1 - y0, values: {}, items: { settings: items } }];
      }
      return [];
    },
  });

  // ---------------------------------------------------------------
  // Cursor band: internal/ui/theme.go, Theme.Selected: the row under the
  // cursor of a list that is not a tree (a table of applications, of
  // runs), one band of the gradient as wide as the list.

  R.push({
    id: 'k-cursor', name: 'Cursor band', from: 'uninstall-02-applications',
    code: THEME_GO + ': Theme.Selected',
    template: function () {
      return box('band', 'Cursor band', { layout: 'row', fill: 'band', sizeW: 'fixed', w: 80, sizeH: 'fixed', h: 1 }, [
        text('line', 'Row', { text: '  Example               —                20 kB  —', slot: 'Row' }, THEME_GO + ': Theme.Selected — the row\'s text, its own colors gone'),
      ], THEME_GO + ': Theme.Selected — t.Band(Fit(ansi.Strip(line), width), 0)', 'Theme.Band over the row');
    },
    find: function (S) {
      var out = [];
      for (var y = 1; y < S.height; y++) {
        if (!S.free(y)) continue;
        var a = S.runs(y, 0, S.cols, true);
        if (a.length !== 1 || a[0].style !== 'band' || a[0].x1 - a[0].x0 < 20) continue;
        out.push({ x: a[0].x0, y: y, w: a[0].x1 - a[0].x0, h: 1, values: { line: { text: S.text(y, a[0].x0, a[0].x1).replace(/\s+$/, '') } } });
      }
      return out;
    },
  });

  // ---------------------------------------------------------------
  // The library, made from the reference captures.

  function captureOf(name) {
    return (root.BROOM_CAPTURES || []).filter(function (c) { return c.name === name; })[0];
  }

  function library() {
    var lib = [];
    R.forEach(function (rec) {
      var tree = rec.template();
      var rect = null;
      var cap = captureOf(rec.from);
      if (cap) {
        var S = C.reader(C.parseAnsi(cap.ansi, cap.cols, cap.rows), 'dark');
        var hit = rec.find(S)[0];
        if (hit) {
          bake(tree, hit);
          tree.w = hit.w; tree.h = hit.h;
          rect = { x: hit.x, y: hit.y, w: hit.w, h: hit.h };
        }
      }
      lib.push({ id: rec.id, name: rec.name, code: rec.code, builtin: true, from: rec.from, fromRect: rect, root: tree, comments: [] });
    });
    return lib;
  }

  Object.assign(C, { library: library, instanceFrom: instanceFrom, bake: bake, byId: byId, recognizers: R, templateText: text, templateBox: box });
})(typeof window !== 'undefined' ? window : globalThis);
