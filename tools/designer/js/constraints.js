// Constraints: how a block behaves when its parent (the screen, a
// container, a component) changes size, in both axes, as Figma has them.
// Horizontally left, right, leftRight (stretches), center or scale;
// vertically top, bottom, topBottom, center or scale. Here: the
// constraints broom's own layout gives its parts, keeping a block where
// it is when its constraint changes, the widget's toggles, and what each
// constraint is in Go.
(function (root) {
  'use strict';

  var C = root.BroomCore;

  var H = { start: 'left', end: 'right', both: 'leftRight' };
  var V = { start: 'top', end: 'bottom', both: 'topBottom' };

  // inner is the box a block is placed in: its parent's inside, or the
  // whole place for a block at the top.
  function innerOf(r, place) {
    if (r.parent && r.parent.rect) return C.innerRect(r.parent);
    return { x: 0, y: 0, w: place.cols, h: place.rows };
  }

  function inStack(r) { return !!(r.parent && r.parent.type === 'container' && r.parent.layout !== 'absolute'); }

  // placeProps are the props that put a block at rect (in cells of the
  // place) under constraints h and v, in its parent: the offsets from
  // the edges they keep, the far margins of a stretch, the parent's size
  // for scale, and a fixed size where the block does not stretch.
  function placeProps(r, rect, h, v, place) {
    var inn = innerOf(r, place);
    var out = { anchor: h, anchorV: v };
    var axis = function (mode, a0, len, s0, room, keys) {
      var o = {};
      if (mode === 'right' || mode === 'bottom') o[keys.off] = s0 + room - (a0 + len);
      else if (mode === 'center') o[keys.off] = a0 - (s0 + Math.floor((room - len) / 2));
      else o[keys.off] = a0 - s0;
      if (mode === 'leftRight' || mode === 'topBottom') o[keys.far] = s0 + room - (a0 + len);
      if (mode === 'scale') o[keys.ref] = room;
      return o;
    };
    Object.assign(out, axis(h, rect.x, rect.w, inn.x, inn.w, { off: 'x', far: 'xr', ref: 'refW' }));
    Object.assign(out, axis(v, rect.y, rect.h, inn.y, inn.h, { off: 'y', far: 'yb', ref: 'refH' }));
    return out;
  }

  // setConstraints changes a block's constraints and keeps it where it
  // is drawn now. In a stack only the cross axis is the block's own: it
  // aligns or stretches it there; along the stack, the stack places it.
  function setConstraints(r, h, v, mode, place) {
    h = h || r.anchor || 'left';
    v = v || r.anchorV || 'top';
    if (inStack(r)) {
      var row = r.parent.layout === 'row';
      return C.setProps(r, row ? { anchorV: v } : { anchor: h }, mode, place);
    }
    return C.setProps(r, placeProps(r, r.rect, h, v, place), mode, place);
  }

  // moveTo puts a block at a rect (moved, resized), keeping its
  // constraints: what changes is its offsets, and its size where it has
  // one of its own.
  function moveTo(r, rect, mode, place, sized) {
    if (inStack(r)) {
      var props = {};
      var dx = rect.x - r.rect.x, dy = rect.y - r.rect.y;
      if (dx) props.x = (r.x | 0) + dx;
      if (dy) props.y = (r.y | 0) + dy;
      if (sized && rect.w !== r.rect.w) { props.w = rect.w; props.sizeW = 'fixed'; }
      if (sized && rect.h !== r.rect.h) { props.h = rect.h; props.sizeH = 'fixed'; }
      return Object.keys(props).length ? C.setProps(r, props, mode, place) : null;
    }
    var p = placeProps(r, rect, r.anchor || 'left', r.anchorV || 'top', place);
    delete p.anchor; delete p.anchorV;
    if (sized && rect.w !== r.rect.w && r.anchor !== 'leftRight') { p.w = rect.w; p.sizeW = 'fixed'; }
    if (sized && rect.h !== r.rect.h && r.anchorV !== 'topBottom') { p.h = rect.h; p.sizeH = 'fixed'; }
    Object.keys(p).forEach(function (k) { if (JSON.stringify(p[k]) === JSON.stringify(r[k])) delete p[k]; });
    return Object.keys(p).length ? C.setProps(r, p, mode, place) : null;
  }

  // ---------------------------------------------------------------
  // The widget: a square with a toggle on each side and lines through
  // the middle. A side pins the block to that edge; both opposite sides
  // stretch it; neither, or a click on a middle line, centres it.

  function pins(mode, axis) {
    var m = axis === 'h' ? H : V;
    return { start: mode === m.start || mode === m.both, end: mode === m.end || mode === m.both };
  }

  // toggleSide is the constraint after a click on a side of the widget:
  // side is left, right, top or bottom.
  function toggleSide(mode, side) {
    var axis = side === 'left' || side === 'right' ? 'h' : 'v';
    var m = axis === 'h' ? H : V;
    var p = pins(mode, axis);
    var which = side === 'left' || side === 'top' ? 'start' : 'end';
    p[which] = !p[which];
    if (p.start && p.end) return m.both;
    if (p.start) return m.start;
    if (p.end) return m.end;
    return 'center';
  }

  // mixed is the common value of a list, or 'mixed'.
  function mixed(values) {
    var first = values[0];
    return values.every(function (v) { return v === first; }) ? first : 'mixed';
  }

  // ---------------------------------------------------------------
  // broom's own: the constraints its layout gives the parts of a screen
  // (internal/shell/frame.go: App.render puts the top, the body and the
  // keys; the views of the body lay themselves out in it).

  var GO = {
    top: 'internal/shell/frame.go: App.render — the masthead first (under a line of air from 24 rows on), as wide as the terminal',
    keys: 'internal/shell/frame.go: App.render — bottom := {"", a.footer()} and "" from 24 rows on: the keys on the last line, or over a line of air',
    tree: 'internal/ui/flow_view.go: Flow.viewReview — f.tree.SetSize(f.width, treeHeight): the tree takes the rows the bottom leaves',
    belowTree: 'internal/ui/flow_view.go: Flow.viewReview — the separator, the details (detailRows) and the totals keep their rows at the bottom',
    totals: 'internal/ui/flow_view.go: Flow.viewReview — Box(append(lines, bottom...)): the totals are the last lines of the body',
    buttons: 'internal/ui/flow_view.go: Flow.viewConfirm — confirmList(f.height - head - tail - frame): the list takes the rows, the answers stay last',
    width: 'the view draws it as wide as the terminal (Theme.Line(width), Theme.Selected(line, width), App.bandWidth)',
    flow: 'the view writes it from the top, line after line (ui.Box(lines, width, height))',
  };

  // STRETCH are the components broom draws as wide as the terminal
  // (k-titlebar for the files of before version 7, which get these
  // constraints before their Title bar becomes the Masthead).
  var STRETCH = { 'k-titlebar': 1, 'k-masthead': 1, 'k-keyhints': 1, 'k-tree': 1, 'k-rule': 1, 'k-totals': 1, 'k-menu': 1, 'k-settings': 1, 'k-cursor': 1 };

  // broomDefaults gives the blocks at the top of a screen of broom the
  // constraints broom's layout gives them, and names the Go code of each
  // in `why`.
  function broomDefaults(screen, lib) {
    var tops = C.layoutScreen(screen, lib);
    var byNode = function (n) { return tops.filter(function (r) { return r.def === n || r.instance === n; })[0]; };
    var cols = screen.cols, rows = screen.rows;
    var tree = screen.nodes.filter(function (n) { return n.type === 'instance' && n.component === 'k-tree'; })[0];
    var treeR = tree ? byNode(tree) : null;
    var buttons = screen.nodes.filter(function (n) { return n.type === 'instance' && n.component === 'k-buttons'; })[0];
    var buttonsR = buttons ? byNode(buttons) : null;
    screen.nodes.forEach(function (n) {
      if (n.type === 'capture') return;
      var r = byNode(n);
      if (!r || !r.rect) return;
      var rect = r.rect;
      var why = [];
      var comp = n.type === 'instance' ? n.component : null;
      // Across.
      if (comp && STRETCH[comp] && rect.x === 0 && rect.w === cols) {
        n.anchor = 'leftRight'; n.x = 0; n.xr = 0;
        why.push(comp === 'k-titlebar' || comp === 'k-masthead' ? GO.top : GO.width);
      } else { n.anchor = 'left'; n.x = rect.x; }
      // Down.
      var bottomOf = function () { n.anchorV = 'bottom'; n.y = rows - (rect.y + rect.h); };
      if (comp === 'k-keyhints' && rect.y + rect.h >= rows - 1) { bottomOf(); why.push(GO.keys); }
      else if (n === tree) { n.anchorV = 'topBottom'; n.y = rect.y; n.yb = rows - (rect.y + rect.h); why.push(GO.tree); }
      else if (treeR && rect.y >= treeR.rect.y + treeR.rect.h) { bottomOf(); why.push(comp === 'k-totals' ? GO.totals : GO.belowTree); }
      else if (buttonsR && (n === buttons || (rect.y >= buttonsR.rect.y - 2 && rect.y < buttonsR.rect.y))) { bottomOf(); why.push(GO.buttons); }
      else { n.anchorV = 'top'; n.y = rect.y; if (!why.length) why.push(GO.flow); }
      n.why = why.join('; ');
    });
    return screen;
  }

  // goOf says what a block's constraints are in Go: how a port draws it.
  function goOf(n) {
    var hgo = {
      left: 'at its offset from the left: strings.Repeat(" ", x) + block',
      right: 'at its offset from the right: lipgloss.PlaceHorizontal(width-xr, lipgloss.Right, block)',
      leftRight: 'as wide as the parent less both margins: lipgloss.NewStyle().Width(parentWidth - x - xr)',
      center: 'centred: lipgloss.PlaceHorizontal(parentWidth, lipgloss.Center, block), then x',
      scale: 'its share of the width: x and w times parentWidth / refW, rounded to cells',
    };
    var vgo = {
      top: 'on its row from the top: lines[y]',
      bottom: 'on its row from the bottom: lines[parentHeight - yb - h]',
      topBottom: 'as high as the parent less both margins: lipgloss.NewStyle().Height(parentHeight - y - yb), or JoinVertical with it as the filling part',
      center: 'centred: lipgloss.PlaceVertical(parentHeight, lipgloss.Center, block), then y',
      scale: 'its share of the height: y and h times parentHeight / refH, rounded to rows',
    };
    return { h: hgo[n.anchor || 'left'], v: vgo[n.anchorV || 'top'] };
  }

  Object.assign(C, {
    placeProps: placeProps, setConstraints: setConstraints, moveToRect: moveTo, toggleSide: toggleSide, pins: pins, mixedValue: mixed,
    broomDefaults: broomDefaults, constraintGo: goOf, constraintInner: innerOf, inStack: inStack,
  });
})(typeof window !== 'undefined' ? window : globalThis);
