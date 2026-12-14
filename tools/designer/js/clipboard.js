// Copy and paste of blocks: what is selected becomes a payload (JSON on
// the system clipboard, so that it goes from one tab or window of the
// designer to another), and a payload goes into a screen, a container or
// a component. A pasted instance stays an instance of its component; a
// pasted block gets fresh ids; comments are not copied.
(function (root) {
  'use strict';

  var C = root.BroomCore;
  var clone = C.clone;

  var MARKER = 'broom-designer';

  // ---------------------------------------------------------------
  // Copying.

  // snapshot is a resolved block as a block of the file: an instance
  // stays an instance (with what overrides it carries), anything else is
  // what it draws, its content and overrides put in.
  function snapshot(r) {
    if (r.instance) {
      var inst = clone(r.instance);
      ['x', 'y', 'w', 'h', 'sizeW', 'sizeH', 'anchor', 'hidden'].forEach(function (k) { if (r[k] !== undefined) inst[k] = clone(r[k]); });
      inst.locked = false;
      return inst;
    }
    var n = {};
    var keys = Object.keys(C.TYPE_DEFAULTS[r.type] || {}).concat(['name', 'x', 'y', 'w', 'h', 'sizeW', 'sizeH', 'anchor', 'hidden', 'code', 'lipgloss']);
    keys.forEach(function (k) { if (r[k] !== undefined && k !== 'children' && k !== 'items') n[k] = clone(r[k]); });
    n.type = r.type;
    n.id = r.def ? r.def.id : C.uid('n');
    n.locked = false;
    if (r.type === 'container') {
      n.repeat = false;
      n.items = [];
      n.children = (r.kids || []).map(snapshot);
    }
    if (r.type === 'legacy') n.el = clone(r.el);
    return C.fillNode(n);
  }

  // ownNode is the block of the file a resolved block is, when it is the
  // place's own or a component's and not inside an instance: copied as it
  // is, with its overrides and the instances in it as they are.
  function ownNode(r, place) {
    var inInst = (r.chain || []).some(function (c) { return c.inst; });
    if (r.instance) return null;
    if (inInst) return null;
    return r.def || null;
  }

  // usedComponents lists the components of the owner's own a block uses,
  // and those they use, for the payload to carry along.
  function usedComponents(doc, nodes) {
    var out = [];
    var seen = {};
    var visit = function (n) {
      C.walk(n, function (m) {
        if (m.type !== 'instance' || seen[m.component]) return true;
        seen[m.component] = true;
        var c = C.findComponent(doc.components, m.component);
        if (c && !c.builtin) { out.push(clone(c)); visit(c.root); }
        return true;
      });
    };
    nodes.forEach(visit);
    out.forEach(function (c) { c.comments = []; });
    return out;
  }

  // copy makes the payload of resolved blocks: each as a block of the
  // file, with where it was drawn.
  function copy(doc, place, rs) {
    var blocks = rs.filter(function (r) { return r && r.type !== 'capture'; }).map(function (r) {
      var own = ownNode(r, place);
      var n = own ? clone(own) : snapshot(r);
      return { node: n, rect: r.rect ? { x: r.rect.x, y: r.rect.y, w: r.rect.w, h: r.rect.h } : { x: n.x | 0, y: n.y | 0, w: n.w | 0, h: n.h | 0 } };
    });
    var payload = { marker: MARKER, format: C.FORMAT, version: C.VERSION, kind: 'blocks', from: place ? place.id : '', blocks: blocks, components: [] };
    payload.components = usedComponents(doc, blocks.map(function (b) { return b.node; }));
    return payload;
  }

  function serialize(payload) { return JSON.stringify(payload); }

  // parse reads text off the clipboard: a payload of the designer, or
  // plain text, which pastes as a text block.
  function parse(text) {
    if (typeof text !== 'string' || !text) return null;
    var t = text.trim();
    if (t.charAt(0) === '{') {
      try {
        var o = JSON.parse(t);
        if (o && o.marker === MARKER && o.kind === 'blocks' && Array.isArray(o.blocks)) {
          if (o.version > C.VERSION) throw new Error('newer');
          // Blocks copied in an older designer: its Title bar is the
          // Masthead's top row now (doc.js).
          if (o.version < 7 && C.titleBarToMasthead) C.titleBarToMasthead(o);
          return o;
        }
      } catch (e) {
        if (e.message === 'newer') return { error: 'newer', version: o.version };
      }
    }
    var lines = text.replace(/\r/g, '').replace(/\n+$/, '').split('\n');
    var w = 0;
    lines.forEach(function (l) { w = Math.max(w, C.textWidth(l)); });
    return { marker: MARKER, format: C.FORMAT, version: C.VERSION, kind: 'blocks', from: 'text', blocks: [
      { node: C.node('text', { name: 'Text', text: C.escapeMarkup(lines.join('\n')), style: 'text' }), rect: { x: 0, y: 0, w: w, h: lines.length } },
    ], components: [] };
  }

  // ---------------------------------------------------------------
  // Pasting.

  // fresh gives a block and everything in it new ids; an instance keeps
  // its component, its content and its overrides, whose keys name the
  // component's blocks, not these.
  function fresh(n) {
    C.walk(n, function (m) { m.id = C.uid('n'); delete m.locked; m.locked = false; return true; });
    return n;
  }

  // within tells whether a component holds (or is) another, so that a
  // component never holds itself.
  function holds(doc, compId, otherId, depth) {
    if (compId === otherId) return true;
    if ((depth || 0) > 8) return false;
    var c = C.findComponent(doc.components, compId);
    if (!c) return false;
    var found = false;
    C.walk(c.root, function (m) { if (!found && m.type === 'instance' && holds(doc, m.component, otherId, (depth || 0) + 1)) found = true; return !found; });
    return found;
  }

  // paste puts a payload into a place: into the container `into` (a
  // resolved block), or onto the place itself. Each block keeps its
  // place relative to the others; the whole stands where it was drawn
  // when that is inside the container (or on the place), else at the
  // container's corner; `shift` cells right and down more. mode is where
  // an edit inside an instance goes ('master' or 'instance'). It returns
  // the blocks it made, or { error }.
  function paste(doc, place, payload, into, mode, shift) {
    if (!payload || payload.error) return { error: payload ? payload.error : 'empty' };
    // Components of the owner's own come along where the design has none
    // of that id.
    (payload.components || []).forEach(function (c) {
      if (!C.findComponent(doc.components, c.id)) { var k = clone(c); k.builtin = false; k.comments = []; C.fillNode(k.root); doc.components.push(k); }
    });
    var ownerComp = place.isComponent ? place.component.id : null;
    if (into && into.type !== 'container') into = into.parent || null;
    if (!into && place.isComponent) {
      var rs = C.flatten(C.layoutScreen(place, doc.components));
      into = rs.filter(function (r) { return r.path === place.component.root.id; })[0] || null;
      if (into && into.type !== 'container') return { error: 'not a container' };
    }
    var x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    payload.blocks.forEach(function (b) { x0 = Math.min(x0, b.rect.x); y0 = Math.min(y0, b.rect.y); x1 = Math.max(x1, b.rect.x + b.rect.w); y1 = Math.max(y1, b.rect.y + b.rect.h); });
    var area = into && into.rect ? C.innerRect(into) : { x: 0, y: 0, w: place.cols, h: place.rows };
    var fits = x0 >= area.x && y0 >= area.y && x0 < area.x + area.w && y0 < area.y + area.h;
    var stack = into && into.layout && into.layout !== 'absolute';
    // Where something of the same size already stands at the place a
    // block would go (the original, or a copy pasted just before), the
    // paste goes a cell right and down, and again, until it is free.
    if (shift === 'auto' || shift === undefined) {
      shift = 0;
      if (!stack) {
        var siblings = C.flatten(C.layoutScreen(place, doc.components));
        var b0 = payload.blocks[0];
        var at = function (s) { return { x: (fits ? b0.rect.x : area.x + b0.rect.x - x0) + s, y: (fits ? b0.rect.y : area.y + b0.rect.y - y0) + s }; };
        var taken = function (s) { var p = at(s); return siblings.some(function (r) { return r.rect && r.type !== 'capture' && r.rect.x === p.x && r.rect.y === p.y && r.rect.w === b0.rect.w && r.rect.h === b0.rect.h; }); };
        while (shift < 50 && taken(shift)) shift++;
      }
    }
    var made = [];
    var refused = null;
    payload.blocks.forEach(function (b) {
      var n = fresh(clone(b.node));
      C.fillNode(n);
      // A component does not hold itself.
      var self = false;
      if (ownerComp) C.walk(n, function (m) { if (m.type === 'instance' && holds(doc, m.component, ownerComp)) self = true; return !self; });
      var inInst = into ? (into.chain || []).filter(function (c) { return c.inst; }) : [];
      inInst.forEach(function (c) { C.walk(n, function (m) { if (m.type === 'instance' && holds(doc, m.component, c.comp)) self = true; return !self; }); });
      if (self) { refused = 'self'; return; }
      if (stack) { n.x = 0; n.y = 0; }
      else {
        var ox = fits ? b.rect.x - area.x : b.rect.x - x0;
        var oy = fits ? b.rect.y - area.y : b.rect.y - y0;
        // Placed from the top left first; its own constraints come back
        // once it is in (below), counted from where it now stands.
        n.keep = [n.anchor || 'left', n.anchorV || 'top'];
        n.anchor = 'left';
        n.anchorV = 'top';
        n.x = ox + shift;
        n.y = oy + shift;
      }
      // Where it was drawn as wide as what held it, it stays as wide.
      if (n.sizeW === 'fill' && !stack) { n.sizeW = 'fixed'; n.w = b.rect.w; }
      if (n.sizeH === 'fill' && !stack) { n.sizeH = 'fixed'; n.h = b.rect.h; }
      if (into) C.addChild(doc, place, into, n, mode);
      else place.nodes.push(n);
      made.push(n);
    });
    if (!made.length && refused) return { error: refused };
    var keeps = made.filter(function (n) { return n.keep; });
    if (keeps.length) {
      var rs = C.flatten(C.layoutScreen(place, doc.components));
      keeps.forEach(function (n) {
        var keep = n.keep;
        delete n.keep;
        var r = rs.filter(function (q) { return q.def === n || q.instance === n; })[0];
        if (!r || !r.rect || (keep[0] === 'left' && keep[1] === 'top')) return;
        var p = C.placeProps(r, r.rect, keep[0], keep[1], place);
        Object.keys(p).forEach(function (k) { n[k] = p[k]; });
      });
    }
    return { made: made };
  }

  Object.assign(C, { CLIP_MARKER: MARKER, copyBlocks: copy, serializeClip: serialize, parseClip: parse, pasteBlocks: paste, snapshotBlock: snapshot });
})(typeof window !== 'undefined' ? window : globalThis);
