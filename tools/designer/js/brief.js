// What the design hands to whoever builds it: the Markdown brief
// (what changed, block by block, in cells, with the Go code that draws
// each block) and the tree of every screen and component as JSON, for
// porting the structure to lipgloss.
(function (root) {
  'use strict';

  var C = root.BroomCore;

  var PLACE_PROPS = ['x', 'y', 'anchor', 'sizeW', 'w', 'sizeH', 'h', 'hidden'];
  var LOOK_PROPS = ['text', 'style', 'phase', 'align', 'repeat', 'slot', 'layout', 'gap', 'padding', 'justify', 'align', 'border', 'borderStyle', 'fill', 'fillPhase', 'name'];

  function fmt(v) {
    if (v === undefined || v === null || v === '') return '(none)';
    if (typeof v === 'string') return '"' + v.split('\n').join(' ⏎ ').replace(/\t/g, ' → ') + '"';
    return JSON.stringify(v);
  }

  function signed(n) { return (n > 0 ? '+' : n < 0 ? '−' : '±') + Math.abs(n); }

  // describe says in words what changed between two states of a block:
  // offsets and anchors in cells, then the rest.
  function describe(a, b) {
    var out = [];
    var dx = (b.x | 0) - (a.x | 0), dy = (b.y | 0) - (a.y | 0);
    var ah = a.anchor || 'left', bh = b.anchor || 'left', av = a.anchorV || 'top', bv = b.anchorV || 'top';
    if (dx || dy || (b.xr | 0) !== (a.xr | 0) || (b.yb | 0) !== (a.yb | 0) || ah !== bh || av !== bv) {
      var s = 'offset ' + signed(dx) + ',' + signed(dy) + ' cells (x ' + (a.x | 0) + ' → ' + (b.x | 0) + ', y ' + (a.y | 0) + ' → ' + (b.y | 0);
      if ((b.xr | 0) !== (a.xr | 0)) s += ', right margin ' + (a.xr | 0) + ' → ' + (b.xr | 0);
      if ((b.yb | 0) !== (a.yb | 0)) s += ', bottom margin ' + (a.yb | 0) + ' → ' + (b.yb | 0);
      s += ah !== bh ? '; horizontal constraint ' + ah + ' → ' + bh : '; constrained ' + bh;
      s += av !== bv ? ', vertical ' + av + ' → ' + bv : ' and ' + bv;
      out.push(s + ')');
    }
    if (a.sizeW !== b.sizeW || (b.sizeW === 'fixed' && a.w !== b.w)) out.push('width ' + sizeText(a.sizeW, a.w) + ' → ' + sizeText(b.sizeW, b.w));
    if (a.sizeH !== b.sizeH || (b.sizeH === 'fixed' && a.h !== b.h)) out.push('height ' + sizeText(a.sizeH, a.h) + ' → ' + sizeText(b.sizeH, b.h));
    if (!!a.hidden !== !!b.hidden) out.push(b.hidden ? 'hidden' : 'shown again');
    if (b.deleted && !a.deleted) out.push('deleted');
    var seen = {};
    LOOK_PROPS.forEach(function (k) {
      if (seen[k]) return;
      seen[k] = true;
      if (JSON.stringify(a[k]) === JSON.stringify(b[k])) return;
      if (a[k] === undefined && b[k] === undefined) return;
      out.push('`' + k + '` ' + (/style|fill/i.test(k) ? '`' + (a[k] || 'none') + '` → `' + (b[k] || 'none') + '`' : fmt(a[k]) + ' → ' + fmt(b[k])));
    });
    return out;
  }

  function sizeText(mode, n) { return mode === 'fixed' ? n + ' cells' : mode === 'fill' ? 'fill' : 'fit'; }

  function byId(rootNode) {
    var map = {};
    C.walk(rootNode, function (n) { map[n.id] = n; });
    return map;
  }

  // componentChanges compares a component with the one that ships.
  function componentChanges(c, base) {
    var out = [];
    if (!base) return out;
    var now = byId(c.root), was = byId(base.root);
    Object.keys(now).forEach(function (id) {
      var n = now[id], b = was[id];
      if (!b) { out.push({ node: n, kind: 'added', lines: ['new block: ' + n.type + (n.type === 'text' ? ' ' + fmt(n.text) + ' in `' + n.style + '`' : '') + ', at ' + (n.x | 0) + ',' + (n.y | 0) + ' anchored ' + n.anchor] }); return; }
      var lines = describe(b, n);
      if (lines.length) out.push({ node: n, base: b, kind: 'changed', lines: lines });
    });
    Object.keys(was).forEach(function (id) { if (!now[id]) out.push({ node: was[id], kind: 'removed', lines: ['removed'] }); });
    return out;
  }

  function codeOf(n) { return n && n.code ? n.code : ''; }

  // overrideChanges describes what an instance changes of its component,
  // block by block.
  function overrideChanges(doc, inst) {
    var comp = C.findComponent(doc.components, inst.component);
    var out = [];
    if (!comp) return out;
    var nodes = byId(comp.root);
    Object.keys(inst.overrides || {}).forEach(function (key) {
      var last = key.split('/').pop().replace(/\[\d+\]$/, '');
      var item = /\[(\d+)\]/.exec(key);
      var n = nodes[last] || nodes[key.split('/')[0]] || null;
      var before = Object.assign({}, n || {});
      Object.keys((inst.content || {})[key] || {}).forEach(function (k) { before[k] = inst.content[key][k]; });
      var after = Object.assign({}, before, inst.overrides[key]);
      var lines = describe(before, after);
      if (!lines.length) return;
      out.push({ key: key, node: n, item: item ? +item[1] : null, lines: lines });
    });
    Object.keys(inst.extra || {}).forEach(function (key) {
      (inst.extra[key] || []).forEach(function (n) {
        out.push({ key: key, node: n, lines: ['added: ' + n.type + (n.type === 'text' ? ' ' + fmt(n.text) + ' in `' + n.style + '`' : '') + ' at ' + (n.x | 0) + ',' + (n.y | 0) + ' anchored ' + n.anchor + ' in ' + key] });
      });
    });
    return out;
  }

  function commentLines(md, comments, where) {
    var open = comments.filter(function (c) { return !c.resolved; });
    if (open.length) {
      md.push('Open comments:');
      md.push('');
      open.forEach(function (c, k) {
        md.push((k + 1) + '. ' + where(c) + ':');
        c.thread.forEach(function (m) { md.push('   - **' + (m.author || 'someone') + '** (' + (m.at || '').slice(0, 16).replace('T', ' ') + '): ' + m.text.replace(/\n/g, ' ')); });
      });
      md.push('');
    }
    var done = comments.length - open.length;
    if (done) { md.push('Resolved comments: ' + done + '.'); md.push(''); }
  }

  function shippedScreen(s) {
    var cap = (root.BROOM_CAPTURES || []).filter(function (c) { return (c.source || c.name) === s.source; })[0];
    if (!cap) return null;
    return C.importCapture(C.newDoc(), cap);
  }

  function nodeTitle(n) { return (n.name || n.type) + ' (`' + n.id + '`)'; }

  // brief writes the Markdown brief.
  function brief(doc) {
    var lib = doc.components;
    var shipped = C.library();
    var md = [];
    md.push('# ' + (doc.title || 'broom screens') + ': design brief');
    md.push('');
    md.push('Made with the broom screen designer (tools/designer) on ' + new Date().toISOString().slice(0, 10) + '. ' +
      'Every place and size is in terminal cells. A block in an absolute container stands at an offset from the edge it is anchored to ' +
      '(left: from the left edge; right: from the right edge to its own right edge; center: from where centering puts it) and from the top; ' +
      'a block in a stack (a row or a column, lipgloss.JoinHorizontal or JoinVertical) is nudged from where the stack puts it. ' +
      'Styles are the names of the Bristle theme (internal/ui/theme.go); `grad` is Theme.Grad, `band` Theme.Band, `bandLight` Theme.BandLight, `chip` Theme.Chip. ' +
      'In text, `{style:words}` marks words in another style. Each changed block names the Go code that draws it. ' +
      'The full tree of every screen and component is in the JSON export (Export → Tree).');
    md.push('');
    md.push('Theme: ' + doc.theme + '. Screens: ' + doc.screens.length + '. Components: ' + lib.length + '.');
    md.push('');
    md.push('## Shared components');
    md.push('');
    md.push('A change here is made once, in the Go code that draws the block, and shows on every screen that uses the component.');
    md.push('');
    var shown = 0;
    lib.forEach(function (c) {
      var base = C.findComponent(shipped, c.id);
      var changes = componentChanges(c, base);
      var notes = (c.comments || []).filter(function (m) { return !m.resolved; }).length;
      var isNew = !base;
      if (!changes.length && !notes && !isNew) return;
      shown++;
      var used = C.usage(doc, c.id);
      md.push('### ' + (isNew ? 'New component ' + c.name + ' (made in the designer)' : (changes.length ? 'Change ' : '') + c.name + ' (`' + c.code + '`)') + ': affects ' + used.length + (used.length === 1 ? ' screen' : ' screens'));
      md.push('');
      if (used.length) { md.push('Screens: ' + used.map(function (s) { return s.name; }).join(', ') + '.'); md.push(''); }
      if (isNew) {
        md.push('Its tree (to build with lipgloss):');
        md.push('');
        md.push('```text');
        treeText(c.root, 0, md);
        md.push('```');
        md.push('');
      }
      changes.forEach(function (ch) {
        md.push('- **' + nodeTitle(ch.node) + '**' + (codeOf(ch.node) ? ', drawn by `' + codeOf(ch.node) + '`' : '') + ': ' + ch.lines.join('; ') + '.');
      });
      if (changes.length) md.push('');
      commentLines(md, c.comments || [], function (cm) { return cm.anchor && cm.anchor.node ? 'on ' + cm.anchor.node : 'at cell ' + (cm.anchor || {}).x + ',' + (cm.anchor || {}).y; });
    });
    if (!shown) { md.push('No shared component is changed.'); md.push(''); }

    md.push('## Screens');
    md.push('');
    doc.screens.forEach(function (s, i) {
      md.push('### ' + (i + 1) + '. ' + s.name + ' (' + s.cols + '×' + s.rows + ')');
      md.push('');
      if (s.source) { md.push('Started from the capture `' + s.source + '`.'); md.push(''); }
      var out = C.render(s, { mode: doc.theme, assets: doc.assets, lib: lib, dimCaptures: false });
      md.push('```text');
      var lines = C.gridText(out.grid).split('\n');
      while (lines.length < s.rows) lines.push('');
      md.push(lines.join('\n'));
      md.push('```');
      md.push('');
      constraintTable(md, s, lib);
      var ch = screenChanges(doc, s);
      md.push(ch.length ? 'Changes on this screen only (besides its components):' : 'Nothing is changed on this screen but what its components change.');
      md.push('');
      ch.forEach(function (l) { md.push('- ' + l); });
      if (ch.length) md.push('');
      commentLines(md, s.comments || [], function (c) { return c.anchor && c.anchor.node !== undefined ? 'on ' + c.anchor.node : 'at cell ' + c.anchor.x + ',' + c.anchor.y; });
    });
    return md.join('\n');
  }

  // constraintTable lists how the blocks at the top of a screen behave
  // when the terminal is resized: their constraints in both axes, the Go
  // code that gives broom's parts theirs, and ★ where the design changed
  // broom's.
  function constraintTable(md, s, lib) {
    var base = s.source ? shippedScreen(s) : null;
    var tops = C.layoutScreen(s, lib).filter(function (r) { return r.type !== 'capture' && !r.hidden; });
    if (!tops.length) return;
    md.push('When the terminal is resized (constraints in the screen: horizontal, vertical; margins in cells):');
    md.push('');
    md.push('| Block | Horizontal | Vertical | In Go |');
    md.push('|---|---|---|---|');
    tops.forEach(function (r) {
      var n = r.instance || r.def;
      var b = base && base.nodes.filter(function (m) { return m.id === n.id; })[0];
      var h = r.anchor || 'left', v = r.anchorV || 'top';
      var hm = h === 'leftRight' ? h + ' (' + (r.x | 0) + ', ' + (r.xr | 0) + ')' : h + ' (' + (r.x | 0) + ')';
      var vm = v === 'topBottom' ? v + ' (' + (r.y | 0) + ', ' + (r.yb | 0) + ')' : v + ' (' + (r.y | 0) + ')';
      var changed = b && ((b.anchor || 'left') !== h || (b.anchorV || 'top') !== v);
      var go = C.constraintGo(r);
      md.push('| ' + mdCell(r.name) + (changed ? ' ★ changed from broom (' + (b.anchor || 'left') + ', ' + (b.anchorV || 'top') + ')' : '') + ' | ' + hm + ' | ' + vm + ' | ' + mdCell((n.why ? n.why + '. ' : '') + go.h + '; ' + go.v) + ' |');
    });
    md.push('');
  }

  function mdCell(t) { return String(t || '').replace(/\|/g, '\\|').replace(/\n/g, ' '); }

  // screenChanges lists what a screen changes against the screen it was
  // imported from: the overrides of its instances, block by block, and
  // its own blocks added, moved or removed.
  function screenChanges(doc, s) {
    var out = [];
    var base = s.source ? shippedScreen(s) : null;
    var baseIds = {};
    (base ? base.nodes : []).forEach(function (n) { baseIds[n.id] = n; });
    if (base && (base.cols !== s.cols || base.rows !== s.rows)) out.push('size: ' + base.cols + '×' + base.rows + ' → ' + s.cols + '×' + s.rows);
    s.nodes.forEach(function (n) {
      if (n.type === 'capture') return;
      var b = baseIds[n.id] || (base ? base.nodes.filter(function (m) { return m.type === 'instance' && n.type === 'instance' && m.component === n.component && m.y === n.y; })[0] : null);
      if (n.type === 'instance') {
        var comp = C.findComponent(doc.components, n.component);
        var name = (comp ? comp.name : n.component) + ' (instance `' + n.id + '`)';
        if (!b) out.push('added ' + name + ' at ' + n.x + ',' + n.y + ', ' + n.w + '×' + n.h);
        else {
          var moved = describe(b, n).filter(function (l) { return !/^`/.test(l); });
          if (moved.length) out.push(name + ': ' + moved.join('; '));
        }
        overrideChanges(doc, n).forEach(function (ch) {
          out.push(name + ', **' + (ch.node ? nodeTitle(ch.node) : ch.key) + '**' + (ch.item !== null && ch.item !== undefined ? ' of item ' + (ch.item + 1) : '') +
            (codeOf(ch.node) ? ', drawn by `' + codeOf(ch.node) + '`' : '') + ': ' + ch.lines.join('; ') + ' (this screen only)');
        });
        if (b && JSON.stringify(n.items || {}) !== JSON.stringify(b.items || {})) out.push(name + ': its rows are not the ones broom drew');
        return;
      }
      if (!b) { out.push('added ' + nodeTitle(n) + ', ' + n.type + ' at ' + n.x + ',' + n.y + (n.type === 'text' ? ': ' + fmt(C.plainOf(n.text)) : '')); return; }
      var lines = describe(b, n);
      if (lines.length) out.push(nodeTitle(n) + ': ' + lines.join('; '));
    });
    Object.keys(baseIds).forEach(function (id) {
      var b = baseIds[id];
      if (b.type === 'capture' || s.nodes.some(function (n) { return n.id === id; })) return;
      if (b.type === 'instance' && s.nodes.some(function (n) { return n.type === 'instance' && n.component === b.component && n.y === b.y; })) return;
      out.push('removed ' + nodeTitle(b) + ' at ' + b.x + ',' + b.y);
    });
    return out;
  }

  // ---------------------------------------------------------------
  // The tree, for the port to Go.

  function lipglossOf(n) {
    if (n.lipgloss) return n.lipgloss;
    if (n.type === 'text') {
      var st = C.styleDef(n.style);
      var s = n.style === 'grad' ? 'th.Grad(text, ' + (n.phase || 0) + ')' : n.style === 'band' ? 'th.Band(text, ' + (n.phase || 0) + ')' : n.style === 'bandLight' ? 'th.BandLight(text, ' + (n.phase || 0) + ')' : n.style === 'chip' ? 'th.Chip(key)' :
        'lipgloss.NewStyle()' + (st.fg && st.fg !== 'gradient' ? '.Foreground(' + st.fg + ')' : '') + (st.bold ? '.Bold(true)' : '') + (st.reverse ? '.Reverse(true)' : '') + (n.sizeW === 'fixed' ? '.Width(' + n.w + ')' : '') + (n.align && n.align !== 'left' ? '.Align(lipgloss.' + (n.align === 'right' ? 'Right' : 'Center') + ')' : '') + '.Render(text)';
      return (n.repeat ? 'strings.Repeat(' + fmt(n.text) + ', width) in ' : '') + s;
    }
    if (n.type === 'container') {
      var p = n.padding || [0, 0, 0, 0];
      var style = 'lipgloss.NewStyle()' + (p.some(Boolean) ? '.Padding(' + p.join(', ') + ')' : '') + (n.border && n.border !== 'none' ? '.Border(lipgloss.' + n.border.charAt(0).toUpperCase() + n.border.slice(1) + 'Border()).BorderForeground(' + n.borderStyle + ')' : '') +
        (n.sizeW === 'fixed' ? '.Width(' + n.w + ')' : '') + (n.sizeH === 'fixed' ? '.Height(' + n.h + ')' : '');
      var join = n.layout === 'row' ? 'lipgloss.JoinHorizontal(lipgloss.' + ({ start: 'Top', center: 'Center', end: 'Bottom' }[n.align] || 'Top') + ', children' + (n.gap ? ' with ' + n.gap + ' blank cells between' : '') + ')' :
        n.layout === 'column' ? 'lipgloss.JoinVertical(lipgloss.' + ({ start: 'Left', center: 'Center', end: 'Right' }[n.align] || 'Left') + ', children' + (n.gap ? ' with ' + n.gap + ' blank lines between' : '') + ')' :
          'each child placed at its offset from the edge it is anchored to (ui.Box over lines, lipgloss.PlaceHorizontal for an anchor)';
      return (n.fill ? 'th.' + (n.fill === 'band' ? 'Band' : n.fill === 'bandLight' ? 'BandLight' : 'Chip') + ' over ' : '') + style + '.Render(' + join + ')' + (n.repeat ? ', a child per item, of the kind the item names' : '');
    }
    if (n.type === 'instance') return 'the Go code of the component it is an instance of';
    return '';
  }

  function treeText(n, depth, md) {
    var pad = C.repeat('  ', depth);
    var what = n.type === 'text' ? fmt(n.text) + ' `' + n.style + '`' : n.type === 'container' ? n.layout + (n.repeat ? ', repeats' : '') : n.type === 'instance' ? 'instance of ' + n.component : n.type;
    md.push(pad + '- ' + (n.name || n.type) + ' [' + n.id + ']: ' + what + '; at ' + (n.x | 0) + ',' + (n.y | 0) + ' ' + (n.anchor || 'left') + '; ' + sizeText(n.sizeW, n.w) + ' × ' + sizeText(n.sizeH, n.h) + '; ' + lipglossOf(n));
    (n.children || []).forEach(function (c) { treeText(c, depth + 1, md); });
  }

  // constraintsOf are a block's constraints for the export: both axes,
  // their margins, what they are in Go, whether broom does the same.
  function constraintsOf(r) {
    var stack = r.parent && r.parent.type === 'container' && r.parent.layout !== 'absolute';
    var c = { h: r.anchor || 'left', v: r.anchorV || 'top', x: r.x | 0, y: r.y | 0 };
    if (c.h === 'leftRight') c.xr = r.xr | 0;
    if (c.v === 'topBottom') c.yb = r.yb | 0;
    if (c.h === 'scale') c.refW = r.refW | 0;
    if (c.v === 'scale') c.refH = r.refH | 0;
    if (stack) c.inStack = r.parent.layout + ': along it the stack places the block (fixed, fit or fill); across it the constraint aligns or stretches it';
    c.go = C.constraintGo(r);
    var base = r.shippedConstraints;
    if (base) c.asBroom = base.h === c.h && base.v === c.v;
    if (r.why || (r.def && r.def.why) || (r.instance && r.instance.why)) c.why = r.why || (r.def && r.def.why) || r.instance.why;
    return c;
  }

  function exportNode(r, status) {
    var o = {
      path: r.path, id: r.def ? r.def.id : r.id, name: r.name, type: r.type,
      rect: r.rect ? { x: r.rect.x, y: r.rect.y, w: r.rect.w, h: r.rect.h } : null,
      place: { x: r.x | 0, y: r.y | 0, anchor: r.anchor, sizeW: r.sizeW, w: r.w, sizeH: r.sizeH, h: r.h },
      constraints: constraintsOf(r),
    };
    if (r.hidden) o.hidden = true;
    if (r.type === 'text') { o.text = r.text; o.plain = C.plainOf(r.text); o.style = r.style; if (r.phase) o.phase = r.phase; o.align = r.align; if (r.repeat) o.repeat = true; if (r.slot) o.slot = r.slot; }
    if (r.type === 'container') {
      o.layout = { mode: r.layout, gap: r.gap, padding: r.padding, justify: r.justify, align: r.align, border: r.border, borderStyle: r.borderStyle, fill: r.fill || null, repeat: !!r.repeat };
    }
    if (r.instance) { o.component = r.comp; o.instance = r.instance.id; }
    if (r.type === 'legacy') o.legacy = r.el;
    o.code = (r.def && r.def.code) || '';
    o.lipgloss = lipglossOf(r.def && r.def.type === r.type ? Object.assign({}, r.def, { text: r.text, style: r.style, w: r.w, sizeW: r.sizeW }) : r);
    var ov = C.overridden(r);
    o.status = r.added ? 'added on this screen' : ov ? 'overridden on this screen' : status(r);
    if (ov) o.overrides = ov.map(function (x) { return { key: x.key, props: x.props.reduce(function (m, k) { m[k] = x.inst.overrides[x.key][k]; return m; }, {}) }; });
    if (r.kids && r.kids.length) o.children = r.kids.map(function (k) { return exportNode(k, status); });
    return o;
  }

  // exportTree is every screen and component as a tree: what each block
  // is, how it is laid out, its style, text and slot, the Go code that
  // draws it and how it maps onto lipgloss, and whether it is as broom
  // draws it today.
  function exportTree(doc) {
    var shipped = C.library();
    var lib = doc.components;
    var changedNodes = {};
    lib.forEach(function (c) {
      var base = C.findComponent(shipped, c.id);
      if (!base) { C.walk(c.root, function (n) { changedNodes[c.id + ':' + n.id] = 'new (made in the designer)'; }); return; }
      componentChanges(c, base).forEach(function (ch) { changedNodes[c.id + ':' + ch.node.id] = ch.kind === 'added' ? 'new in the component' : 'changed in the component: ' + ch.lines.join('; '); });
    });
    var status = function (r) {
      if (r.type === 'legacy') return 'element of an older design';
      var k = (r.owner || 'screen') + ':' + (r.def ? r.def.id : '');
      return changedNodes[k] || (r.owner === 'screen' ? 'screen' : 'as broom draws it');
    };
    return {
      format: 'broom-design-tree', version: 1, generated: new Date().toISOString(), theme: doc.theme,
      about: 'Every screen and component of a broom design as a tree of blocks. Places and sizes are in terminal cells. ' +
        'place.x/y: an offset from the edge the block is anchored to in an absolute container, a nudge in a stack. ' +
        'rect: where it is drawn on the screen. code: the Go function that draws it today. lipgloss: how to build it. ' +
        'status: as broom draws it, changed in the component, overridden on this screen, added, or new.',
      components: lib.map(function (c) {
        var place = C.compPlace(c);
        var tops = C.layoutScreen(place, lib);
        var sc = C.findComponent(shipped, c.id);
        if (sc) C.flatten(tops).forEach(function (r) {
          var b = null;
          C.walk(sc.root, function (m) { if (!b && r.def && m.id === r.def.id) b = m; return !b; });
          if (b) r.shippedConstraints = { h: b.anchor || 'left', v: b.anchorV || 'top' };
        });
        return { id: c.id, name: c.name, code: c.code, builtin: !!c.builtin, status: C.findComponent(shipped, c.id) ? (componentChanges(c, C.findComponent(shipped, c.id)).length ? 'changed' : 'as broom draws it') : 'new',
          usedOn: C.usage(doc, c.id).map(function (s) { return s.name; }), slots: C.slotsOf(doc, c).map(function (n) { return n.slot; }),
          tree: tops.map(function (r) { return exportNode(r, status); }) };
      }),
      screens: doc.screens.map(function (s) {
        var tops = C.layoutScreen(s, lib);
        var base = s.source ? shippedScreen(s) : null;
        tops.forEach(function (r) {
          var b = base && base.nodes.filter(function (n) { return n.id === (r.instance ? r.instance.id : r.def && r.def.id); })[0];
          if (b) r.shippedConstraints = { h: b.anchor || 'left', v: b.anchorV || 'top' };
        });
        return { id: s.id, name: s.name, cols: s.cols, rows: s.rows, source: s.source || null, changes: screenChanges(doc, s),
          tree: tops.filter(function (r) { return r.type !== 'capture'; }).map(function (r) { return exportNode(r, status); }) };
      }),
    };
  }

  Object.assign(C, { brief: brief, exportTree: exportTree, componentChanges: componentChanges, overrideChanges: overrideChanges, screenChanges: screenChanges, lipglossOf: lipglossOf, describe: describe });
})(typeof window !== 'undefined' ? window : globalThis);
