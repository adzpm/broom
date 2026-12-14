// Editing the blocks: where a change goes (the block itself, its
// component, or an override of one instance), moving, resizing,
// anchoring, adding, deleting, wrapping, components of the owner's own.
(function (root) {
  'use strict';

  var C = root.BroomCore;
  var clone = C.clone;

  // A place is a screen, or a component as a screen of its own.
  function compPlace(comp) {
    return { id: 'comp:' + comp.id, isComponent: true, component: comp, owner: comp.id, cols: comp.root.w || 80, rows: comp.root.h || 1, nodes: [comp.root], comments: comp.comments };
  }

  // find is the resolved block at path in a laid-out place.
  function find(rs, path) {
    for (var i = 0; i < rs.length; i++) if (rs[i].path === path) return rs[i];
    return null;
  }

  // parentList is the list a block of the file is in, and its parent.
  function parentOf(lists, n) {
    var found = null;
    lists.forEach(function (list) {
      if (found) return;
      list.forEach(function (top) {
        if (found) return;
        if (top === n) { found = { list: list, parent: null }; return; }
        C.walk(top, function (m) {
          if (found) return false;
          if (m.type === 'container' && m.children.indexOf(n) >= 0) { found = { list: m.children, parent: m }; return false; }
          if (m.type === 'instance') Object.keys(m.extra || {}).forEach(function (k) { if (!found && m.extra[k].indexOf(n) >= 0) found = { list: m.extra[k], parent: m }; });
          return true;
        });
      });
    });
    return found;
  }

  // listsOf are the lists of blocks of a design: every screen's and every
  // component's root.
  function listsOf(doc) {
    return doc.screens.map(function (s) { return s.nodes; }).concat(doc.components.map(function (c) { return [c.root]; }));
  }

  // overrideKey is the key of an override of r on the outermost instance
  // it is in: the path of r inside it.
  function overrideKey(r) {
    var chain = r.chain || [];
    var rels = chain.slice(1).map(function (c) { return c.rel; });
    return rels.concat([r.rel]).join('/');
  }

  // target says where a change to a block goes:
  //   own      a block of the place itself: it changes.
  //   master   a block of a component: every instance follows.
  //   override one instance only: inst.overrides[key].
  // mode is 'master' or 'instance', the owner's choice for what is in an
  // instance. The place of an instance's root is the instance's own.
  function target(r, mode, place) {
    var chain = (r.chain || []).filter(function (c) { return c.inst; });
    var placeOwner = place && place.owner ? place.owner : 'screen';
    // Not inside an instance of the place: the block itself.
    if (!chain.length || r.added) return { kind: r.owner === placeOwner || r.added ? 'own' : 'master', node: r.def };
    if (mode === 'instance') return { kind: 'override', inst: chain[0].inst, key: overrideKey(r), node: r.def };
    return { kind: 'master', node: r.def, comp: r.owner, inst: chain[0].inst, key: overrideKey(r) };
  }

  var GEOM = { x: 1, y: 1, w: 1, h: 1, sizeW: 1, sizeH: 1, anchor: 1, hidden: 1, locked: 1, name: 1, deleted: 1 };

  function isRootPlace(props) { return Object.keys(props).every(function (k) { return GEOM[k]; }); }

  // rootTarget is where the place of an instance's root goes: the
  // instance itself, or an override of the instance it is inside.
  function rootTarget(r, mode) {
    var outer = (r.outerChain || []).filter(function (c) { return c.inst; });
    if (!outer.length || mode === 'master') return { kind: outer.length ? 'master' : 'own', node: r.instance };
    return { kind: 'override', inst: outer[0].inst, key: outer.slice(1).map(function (c) { return c.rel; }).concat([r.instRel]).join('/'), node: r.instance };
  }

  function writeOverride(inst, key, props, content) {
    inst.overrides = inst.overrides || {};
    var o = inst.overrides[key] = Object.assign(inst.overrides[key] || {}, clone(props));
    Object.keys(o).forEach(function (k) { if (content && k in content && JSON.stringify(o[k]) === JSON.stringify(content[k]) && k !== 'deleted') delete o[k]; });
    if (!Object.keys(o).length) delete inst.overrides[key];
  }

  // setProps changes props of a resolved block where target says. Props
  // that are the screen's own words for an instance (its content) are
  // the instance's: a change to them is an override even in master mode.
  // It returns what it changed: 'own', 'master' or 'override'.
  function setProps(r, props, mode, place) {
    if (r.instance && isRootPlace(props)) {
      var rt = rootTarget(r, mode);
      if (rt.kind === 'override') { writeOverride(rt.inst, rt.key, props, r.instContent); return 'override'; }
      Object.assign(rt.node, clone(props));
      return rt.kind;
    }
    var t = target(r, mode, place);
    var content = r.content || {};
    var ov = {}, direct = {};
    Object.keys(props).forEach(function (k) {
      if (t.kind === 'override' || (t.kind === 'master' && k in content)) ov[k] = props[k]; else direct[k] = props[k];
    });
    if (Object.keys(direct).length) Object.assign(t.node, clone(direct));
    if (Object.keys(ov).length && t.inst) writeOverride(t.inst, t.key, ov, content);
    return Object.keys(direct).length ? t.kind : 'override';
  }

  // overridden lists the props of r that an instance overrides, with
  // the instance and key, for the marks and for Reset.
  function overridden(r) {
    var out = [];
    var chain = (r.chain || []).filter(function (c) { return c.inst; });
    if (chain.length) {
      var key = overrideKey(r);
      var o = (chain[0].inst.overrides || {})[key];
      if (o && Object.keys(o).length) out.push({ inst: chain[0].inst, key: key, props: Object.keys(o) });
    }
    if (r.instance) {
      var rt = rootTarget(r, 'instance');
      if (rt.kind === 'override') {
        var o2 = (rt.inst.overrides || {})[rt.key];
        if (o2 && Object.keys(o2).length) out.push({ inst: rt.inst, key: rt.key, props: Object.keys(o2) });
      }
    }
    return out.length ? out : null;
  }

  function resetOverride(inst, key, prop) {
    if (!inst.overrides || !inst.overrides[key]) return;
    if (prop) delete inst.overrides[key][prop]; else delete inst.overrides[key];
    if (inst.overrides[key] && !Object.keys(inst.overrides[key]).length) delete inst.overrides[key];
  }

  function resetInstance(inst) { inst.overrides = {}; inst.extra = {}; }

  // ---------------------------------------------------------------
  // Moving: by cells, as the block's parent places it. In an absolute
  // container the offset from the edge it is anchored to changes; in a
  // stack, its nudge from where the stack puts it.

  function parentLayout(r) { return r.parent && r.parent.type === 'container' ? r.parent.layout : 'absolute'; }

  function moveBy(r, dx, dy, mode, place) {
    var x = r.x | 0, y = r.y | 0;
    var nx = x + (parentLayout(r) === 'absolute' && r.anchor === 'right' ? -dx : dx);
    var props = {};
    if (dx) props.x = nx;
    if (dy) props.y = y + dy;
    return Object.keys(props).length ? setProps(r, props, mode, place) : null;
  }

  // anchorAt changes the edge a block is anchored to, keeping it where
  // it is now.
  function anchorAt(r, anchor, mode, place) {
    var p = r.parent;
    var inner = p && p.rect ? innerRect(p) : { x: 0, y: 0, w: place ? place.cols : 80, h: 0 };
    var w = r.rect.w;
    var x = anchor === 'right' ? inner.x + inner.w - (r.rect.x + w) : anchor === 'center' ? r.rect.x - (inner.x + Math.floor((inner.w - w) / 2)) : r.rect.x - inner.x;
    return setProps(r, { anchor: anchor, x: x }, mode, place);
  }

  function innerRect(p) {
    var pad = p.padding || [0, 0, 0, 0];
    var b = p.border && p.border !== 'none' ? 1 : 0;
    return { x: p.rect.x + (pad[3] | 0) + b, y: p.rect.y + (pad[0] | 0) + b, w: p.rect.w - (pad[1] | 0) - (pad[3] | 0) - 2 * b, h: p.rect.h - (pad[0] | 0) - (pad[2] | 0) - 2 * b };
  }

  function resizeTo(r, w, h, mode, place) {
    var props = {};
    if (w !== undefined && w !== r.rect.w) { props.w = Math.max(w, 1); props.sizeW = 'fixed'; }
    if (h !== undefined && h !== r.rect.h) { props.h = Math.max(h, 1); props.sizeH = 'fixed'; }
    if (!Object.keys(props).length) return null;
    return setProps(r, props, mode, place);
  }

  // ---------------------------------------------------------------
  // Adding and deleting.

  // addChild puts a block into a container (or next to a block that is
  // not one): into the container itself, or into the instance's extra
  // blocks in instance mode.
  function addChild(doc, place, r, n, mode) {
    var cont = r;
    while (cont && cont.type !== 'container') cont = cont.parent;
    if (!cont) {
      place.nodes.push(n);
      return 'own';
    }
    var t = target(cont, mode, place);
    if (t.kind === 'override') {
      t.inst.extra = t.inst.extra || {};
      (t.inst.extra[t.key] = t.inst.extra[t.key] || []).push(n);
      return 'override';
    }
    var c = cont.instance && cont.def === C.findComponent(doc.components, cont.comp).root ? cont.def : t.node;
    if (c.repeat) {
      // In a repeating container a block goes into every item: into the
      // kind of the item.
      var kind = c.children.filter(function (k) { return k.id === (cont.kids[0] && cont.kids[0].def && cont.kids[0].def.id); })[0] || c.children[0];
      if (kind && kind.type === 'container') { kind.children.push(n); return t.kind; }
    }
    c.children.push(n);
    return t.kind;
  }

  // remove deletes a block: from where it is, or, in an instance, as an
  // override (Reset brings it back).
  function remove(doc, place, r, mode) {
    if (r.instance && (!r.outerChain || !r.outerChain.length) && r.owner === (place.owner || 'screen')) {
      var pl = parentOf([place.nodes], r.instance);
      if (pl) pl.list.splice(pl.list.indexOf(r.instance), 1);
      return 'own';
    }
    var t = target(r, mode, place);
    if (t.kind === 'override') { setProps(r, { deleted: true }, 'instance', place); return 'override'; }
    var where = parentOf(listsOf(doc).concat([place.nodes]), t.node);
    if (!where) return null;
    where.list.splice(where.list.indexOf(t.node), 1);
    return t.kind;
  }

  // ---------------------------------------------------------------
  // Containers: wrapping blocks in one, and taking them out again.

  // editable is the block of the file a change to r makes in master or
  // own mode, or null where it is not the place's own nor a component's.
  function editable(r, place) {
    var t = target(r, 'master', place);
    return t.kind === 'override' ? null : t.node;
  }

  function wrap(doc, place, rs, layout) {
    var nodes = rs.map(function (r) { return editable(r, place); }).filter(Boolean);
    if (!nodes.length) return null;
    var lists = listsOf(doc).concat([place.nodes]);
    var where = parentOf(lists, nodes[0]);
    if (!where || nodes.some(function (n) { var w = parentOf(lists, n); return !w || w.list !== where.list; })) return null;
    var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    rs.forEach(function (r) { x0 = Math.min(x0, r.rect.x); y0 = Math.min(y0, r.rect.y); x1 = Math.max(x1, r.rect.x + r.rect.w); y1 = Math.max(y1, r.rect.y + r.rect.h); });
    var parentR = rs[0].parent;
    var inner = parentR && parentR.rect ? innerRect(parentR) : { x: 0, y: 0, w: place.cols, h: place.rows };
    var ordered = nodes.slice().sort(function (a, b) { return where.list.indexOf(a) - where.list.indexOf(b); });
    var c = C.node('container', { name: 'Container', layout: layout || 'absolute', x: x0 - inner.x, y: y0 - inner.y, w: x1 - x0, h: y1 - y0, sizeW: 'fixed', sizeH: 'fixed' });
    if (layout === 'row' || layout === 'column') { c.sizeW = 'fit'; c.sizeH = 'fit'; }
    ordered.forEach(function (n) {
      var r = rs[nodes.indexOf(n)];
      var kid = n;
      if (c.layout === 'absolute') { kid.x = r.rect.x - x0; kid.y = r.rect.y - y0; kid.anchor = 'left'; }
      else { kid.x = 0; kid.y = 0; }
      c.children.push(kid);
    });
    var at = where.list.indexOf(ordered[0]);
    ordered.forEach(function (n) { where.list.splice(where.list.indexOf(n), 1); });
    where.list.splice(at, 0, c);
    return c;
  }

  function unwrap(doc, place, r) {
    var n = editable(r, place);
    if (!n || n.type !== 'container' || n.repeat) return null;
    var lists = listsOf(doc).concat([place.nodes]);
    var where = parentOf(lists, n);
    if (!where) return null;
    var parentR = r.parent;
    var inner = parentR && parentR.rect ? innerRect(parentR) : { x: 0, y: 0, w: place.cols, h: place.rows };
    var abs = !where.parent || where.parent.layout === 'absolute';
    var kids = n.children.map(function (k, i) {
      var kr = r.kids[i];
      if (abs && kr && kr.rect) { k.x = kr.rect.x - inner.x; k.y = kr.rect.y - inner.y; k.anchor = 'left'; }
      return k;
    });
    var at = where.list.indexOf(n);
    where.list.splice.apply(where.list, [at, 1].concat(kids));
    return kids;
  }

  // moveInList moves a block of the file to another list (reparenting)
  // at an index, keeping it where it is drawn when the new parent is
  // absolute.
  function moveTo(doc, place, n, toList, index) {
    var lists = listsOf(doc).concat([place.nodes]);
    var from = parentOf(lists, n);
    if (!from) return false;
    var contains = false;
    C.walk(n, function (m) { if (m.type === 'container' && m.children === toList) contains = true; });
    if (contains) return false;
    var i = from.list.indexOf(n);
    from.list.splice(i, 1);
    if (from.list === toList && index > i) index--;
    toList.splice(Math.max(0, Math.min(index, toList.length)), 0, n);
    return true;
  }

  // ---------------------------------------------------------------
  // Components of the owner's own.

  // makeComponent makes a component of blocks of a place (one, or
  // several wrapped in a container first): they give way to an
  // instance of it.
  function makeComponent(doc, place, rs, name) {
    var nodes = rs.map(function (r) { return editable(r, place); }).filter(Boolean);
    if (!nodes.length) return null;
    var c0 = nodes.length === 1 && nodes[0].type === 'container' ? nodes[0] : wrap(doc, place, rs, 'absolute');
    if (!c0) return null;
    var lists = listsOf(doc).concat([place.nodes]);
    var where = parentOf(lists, c0);
    var r0 = rs.length === 1 ? rs[0] : null;
    var rootN = clone(c0);
    var inst = C.node('instance', { name: name || 'Component', x: c0.x, y: c0.y, w: r0 ? r0.rect.w : c0.w, h: r0 ? r0.rect.h : c0.h, sizeW: 'fixed', sizeH: 'fixed', anchor: c0.anchor });
    rootN.x = 0; rootN.y = 0; rootN.anchor = 'left';
    if (r0) { rootN.w = r0.rect.w; rootN.h = r0.rect.h; }
    // A stack keeps fitting what it holds; an absolute box keeps its size.
    if (rootN.layout === 'absolute') { rootN.sizeW = 'fixed'; rootN.sizeH = 'fixed'; }
    if (rootN.sizeW !== 'fixed') inst.sizeW = rootN.sizeW;
    if (rootN.sizeH !== 'fixed') inst.sizeH = rootN.sizeH;
    // Ids in a component are its own.
    var k = 0;
    C.walk(rootN, function (m) { m.id = m === rootN ? 'root' : 'b' + (++k); });
    var comp = { id: C.uid('k'), name: name || 'Component', code: '', builtin: false, root: rootN, comments: [] };
    inst.component = comp.id;
    doc.components.push(comp);
    if (where) where.list.splice(where.list.indexOf(c0), 1, inst);
    return { component: comp, instance: inst };
  }

  // materialize turns a resolved block back into plain blocks: what an
  // instance draws, with its content and overrides in it, its repeating
  // containers as plain ones.
  function materialize(r) {
    var n = {};
    Object.keys(C.TYPE_DEFAULTS[r.type] || {}).concat(Object.keys({ name: 1, x: 1, y: 1, w: 1, h: 1, sizeW: 1, sizeH: 1, anchor: 1, hidden: 1, locked: 1 })).forEach(function (k) { if (r[k] !== undefined) n[k] = clone(r[k]); });
    n.id = C.uid('n');
    n.type = r.type;
    if (r.code) n.code = r.code;
    if (r.type === 'container') {
      n.repeat = false;
      n.items = [];
      n.children = (r.kids || []).map(materialize);
    }
    return C.fillNode(n);
  }

  // detach turns an instance on a place into the blocks it draws.
  function detach(doc, place, r) {
    if (!r.instance) return null;
    var lists = [place.nodes].concat(listsOf(doc));
    var where = parentOf(lists, r.instance);
    if (!where) return null;
    var n = materialize(r);
    n.x = r.instance.x; n.y = r.instance.y; n.anchor = r.instance.anchor; n.w = r.instance.w; n.h = r.instance.h; n.sizeW = r.instance.sizeW; n.sizeH = r.instance.sizeH;
    n.name = r.instance.name;
    n.id = r.instance.id;
    where.list.splice(where.list.indexOf(r.instance), 1, n);
    return n;
  }

  function duplicateComponent(doc, comp) {
    var c = clone(comp);
    c.id = C.uid('k');
    c.name = comp.name + ' copy';
    c.builtin = false;
    c.comments = [];
    doc.components.push(c);
    return c;
  }

  // usage lists the screens a component is drawn on, directly or inside
  // another component.
  function usage(doc, id) {
    var inComp = {};
    var uses = function (n, seen) {
      var hit = false;
      C.walk(n, function (m) {
        if (hit) return false;
        if (m.type === 'instance') {
          if (m.component === id) { hit = true; return false; }
          if (!seen[m.component]) {
            seen[m.component] = true;
            var c = C.findComponent(doc.components, m.component);
            if (c && uses(c.root, seen)) { hit = true; return false; }
          }
        }
        return true;
      });
      return hit;
    };
    void inComp;
    return doc.screens.filter(function (s) { return s.nodes.some(function (n) { return uses(n, {}); }); });
  }

  function newInstance(comp, x, y) {
    return C.node('instance', { name: comp.name, component: comp.id, x: x || 0, y: y || 0, w: comp.root.w || 10, h: comp.root.h || 1, sizeW: comp.root.sizeW === 'fixed' ? 'fixed' : comp.root.sizeW, sizeH: comp.root.sizeH === 'fixed' ? 'fixed' : comp.root.sizeH });
  }

  // slotsOf are the text blocks of a component its instances can fill:
  // the ones the component names a slot.
  function slotsOf(doc, comp) {
    var out = [];
    C.walk(comp.root, function (m) { if (m.type === 'text' && m.slot) out.push(m); });
    return out;
  }

  Object.assign(C, {
    compPlace: compPlace, findResolved: find, parentOf: parentOf, listsOf: listsOf, overrideKey: overrideKey, target: target,
    setProps: setProps, overridden: overridden, resetOverride: resetOverride, resetInstance: resetInstance,
    moveBy: moveBy, anchorAt: anchorAt, innerRect: innerRect, resizeTo: resizeTo, addChild: addChild, remove: remove,
    wrap: wrap, unwrap: unwrap, moveTo: moveTo, makeComponent: makeComponent, materialize: materialize, detach: detach,
    duplicateComponent: duplicateComponent, usage: usage, newInstance: newInstance, slotsOf: slotsOf, editable: editable,
  });
})(typeof window !== 'undefined' ? window : globalThis);
