// Prints, as JSON, the cells the designer draws: every screen it opens
// with and every component it ships, rendered by the code the canvas
// draws with (BroomCore.render). designer_test.go compares them with
// the captures of broom, cell by cell.
'use strict';
const load = require('./load.js');

const C = load();

// cells writes a grid a row a string of cells: [char, fg, bg, flags],
// flags 1 bold, 2 faint, 4 reverse, 8 underline.
function cells(grid) {
  const rows = [];
  for (let y = 0; y < grid.rows; y++) {
    const row = [];
    for (let x = 0; x < grid.cols; x++) {
      const c = grid.cells[y * grid.cols + x];
      row.push([c.ch, c.fg || '', c.bg || '', (c.bold ? 1 : 0) | (c.dim ? 2 : 0) | (c.reverse ? 4 : 0) | (c.underline ? 8 : 0)]);
    }
    rows.push(row);
  }
  return rows;
}

const doc = C.shippedDoc();
const out = { screens: [], components: [] };
for (const s of doc.screens) {
  const r = C.render(s, { mode: 'dark', lib: doc.components, assets: doc.assets });
  const comps = s.nodes.filter((n) => n.type === 'instance').map((n) => n.component);
  out.screens.push({ name: s.name, cols: s.cols, rows: s.rows, components: comps, cells: cells(r.grid) });
}
for (const c of doc.components) {
  const place = C.compPlace(c);
  place.cols = c.fromRect ? c.fromRect.w : c.root.w;
  place.rows = c.fromRect ? c.fromRect.h : c.root.h;
  const r = C.render(place, { mode: 'dark', lib: doc.components });
  out.components.push({ id: c.id, name: c.name, from: c.from, rect: c.fromRect, cells: cells(r.grid) });
}
process.stdout.write(JSON.stringify(out));
