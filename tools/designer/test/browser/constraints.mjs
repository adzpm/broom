// Constraints in the page, driven in headless Chrome: a live resize by
// the corner of the screen, the pinned edges, the widget (pin, stretch,
// centre in both axes, undo), a multi-selection, an override and its
// reset, keeping a preview size, a quick size. Not run by go test (it
// needs Chrome and puppeteer-core, which the repository does not carry):
//
//   npm i --prefix /tmp/pp puppeteer-core
//   NODE_PATH=/tmp/pp/node_modules node tools/designer/test/browser/constraints.mjs /tmp/shots
//
// CHROME names the browser (by default Google Chrome on macOS).
import { createRequire } from 'module';
import path from 'path';
import fs from 'fs';
import { fileURLToPath, pathToFileURL } from 'url';
const require = createRequire(import.meta.url);
const puppeteer = require('puppeteer-core');
const out = process.argv[2];
fs.mkdirSync(out, { recursive: true });
const browser = await puppeteer.launch({ executablePath: process.env.CHROME || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', headless: 'new', args: ['--allow-file-access-from-files'] });
const page = await browser.newPage();
await page.setViewport({ width: 1600, height: 1000, deviceScaleFactor: 2 });
const errors = [];
page.on('pageerror', e => { errors.push(e.message); console.log('pageerror', e.message); });
const URL = pathToFileURL(path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..', 'index.html')).href;
const sleep = ms => new Promise(r => setTimeout(r, ms));
await page.goto(URL); await page.evaluate(() => { localStorage.clear(); localStorage.setItem('broom-designer.lang', 'en'); }); await page.reload(); await sleep(700);
const D = (fn, ...a) => page.evaluate(fn, ...a);
const check = (n, ok) => { console.log((ok ? 'PASS ' : 'FAIL ') + n); if (!ok) process.exitCode = 1; };
const go = async n => { await D(n => { const B = window.BroomDesigner; B.switchScreen(B.state.doc.screens.find(x => x.name === n).id); }, n); await sleep(300); };
const select = async pred => { await D(p => { const B = window.BroomDesigner; const L = B.layout(); const f = new Function('r', 'return ' + p); const rs = L.flat.filter(f); B.state.sel = rs.map(r => r.path); B.state.scope = rs[0].parent ? rs[0].parent.path : ''; B.refresh(); }, pred); await sleep(200); };
const sel0 = () => D(() => { const B = window.BroomDesigner; const r = B.layout().byPath[B.state.sel[0]]; return { h: r.anchor, v: r.anchorV, rect: r.rect }; });

await go('08-confirm');
await D(() => { const B = window.BroomDesigner; B.state.zoom = 1.1; B.refresh(); }); await sleep(200);
await page.screenshot({ path: out + '/confirm-80x24.png' });
// Live resize: drag the corner of the frame by 40 columns and 12 rows.
const corner = await page.$('.frame-handle.fh-se');
const cb = await corner.boundingBox();
const cell = await D(() => { const B = window.BroomDesigner; const c = B.cell(); return { w: c.w * B.state.zoom, h: c.h * B.state.zoom }; });
await page.mouse.move(cb.x + cb.width / 2, cb.y + cb.height / 2); await page.mouse.down();
await page.mouse.move(cb.x + cb.width / 2 + 20 * cell.w, cb.y + cb.height / 2 + 6 * cell.h, { steps: 6 });
const mid = await D(() => document.querySelector('.frame-size') && document.querySelector('.frame-size').textContent);
check('the size shows while dragging (' + mid + ')', /100 × 30/.test(mid || ''));
await page.mouse.move(cb.x + cb.width / 2 + 40 * cell.w, cb.y + cb.height / 2 + 12 * cell.h, { steps: 6 });
await page.mouse.up(); await sleep(300);
const sizes = await D(() => { const B = window.BroomDesigner; const p = B.place(); const s = B.state.doc.screens.find(x => x.id === B.state.screenId); return [p.cols, p.rows, s.cols, s.rows]; });
check('preview at 120×36, the screen stays 80×24 (' + sizes + ')', sizes.join() === '120,36,80,24');
const where = await D(() => { const B = window.BroomDesigner; const L = B.layout(); const f = c => L.tops.find(r => r.comp === c).rect; return { bar: f('k-masthead'), keys: f('k-keyhints'), buttons: f('k-buttons') }; });
check('the masthead stretches, keys and buttons stay at the bottom (' + JSON.stringify(where) + ')', where.bar.w === 120 && where.keys.y === 34 && where.buttons.y === 30);
await page.screenshot({ path: out + '/confirm-120x36-live-resize.png' });

// Pin lines of the buttons.
await select("r.instance && r.comp === 'k-buttons'");
check('dashed pin lines show', await D(() => document.querySelectorAll('.pin-line').length === 2));
await page.screenshot({ path: out + '/pin-lines.png' });

// The widget: click the right side (stretch), then the left (pin right), then the centre line.
await page.click('.cw-right'); await sleep(200);
let c = await sel0(); check('right side + left = left and right (' + c.h + ')', c.h === 'leftRight');
await page.click('.cw-left'); await sleep(200);
c = await sel0(); check('left side off = right (' + c.h + ')', c.h === 'right');
await page.click('.cw-mid-v'); await sleep(200);
c = await sel0(); check('centre line = vertical center (' + c.v + ')', c.v === 'center');
await page.click('.cw-top'); await sleep(200);
c = await sel0(); check('top side = top (' + c.v + ')', c.v === 'top');
await page.click('.cw-bottom'); await sleep(200);
c = await sel0(); check('top + bottom = stretch (' + c.v + ')', c.v === 'topBottom');
await page.keyboard.down('Meta'); for (let i = 0; i < 5; i++) await page.keyboard.press('KeyZ'); await page.keyboard.up('Meta'); await sleep(200);
c = await sel0(); check('undo takes them back (' + c.h + ',' + c.v + ')', c.h === 'left' && c.v === 'bottom');
await page.screenshot({ path: out + '/widget.png' });

// A multi-selection shows mixed values and sets all.
await select("r.instance && (r.comp === 'k-buttons' || r.comp === 'k-headline')");
check('mixed vertical shows', await D(() => [...document.querySelectorAll('.cw-lists select')][1].value === 'mixed'));
await page.screenshot({ path: out + '/widget-mixed.png' });
await page.click('.cw-right'); await sleep(200);
check('both get the new constraint', await D(() => { const B = window.BroomDesigner; const L = B.layout(); return B.state.sel.every(p => L.byPath[p].anchor === 'leftRight'); }));
await page.keyboard.down('Meta'); await page.keyboard.press('KeyZ'); await page.keyboard.up('Meta'); await sleep(200);

// An override on one instance, then reset.
await D(() => window.BroomDesigner.setMode('instance'));
await select("r.def && r.def.id === 'left' && r.chain.length");
await D(() => { const s = [...document.querySelectorAll('.cw-lists select')][0]; s.value = 'center'; s.dispatchEvent(new Event('change')); }); await sleep(300);
c = await sel0();
check('override marked (' + c.h + ')', c.h === 'center' && await D(() => !!document.querySelector('.cw-lists .ovdot')));
await page.screenshot({ path: out + '/widget-override.png' });
const other = await D(() => { const B = window.BroomDesigner, C = window.BroomCore; const d = B.state.doc; const s = d.screens.find(x => x.name === '02-review'); return C.flatten(C.layoutScreen(s, d.components)).find(r => r.def && r.def.id === 'left').anchor; });
check('other screens keep the component (' + other + ')', other === 'left');
await page.click('.overrides button'); await sleep(300);
c = await sel0(); check('reset to component (' + c.h + ')', c.h === 'left');
await D(() => window.BroomDesigner.setMode('master'));

// Keep the preview size: the screen's own size changes, undo brings it back.
await D(() => [...document.querySelectorAll('#preview-bar button')][0].click()); await sleep(300);
let own = await D(() => { const B = window.BroomDesigner; const s = B.state.doc.screens.find(x => x.id === B.state.screenId); return [s.cols, s.rows, !!B.state.previewSize]; });
check('keep makes it the screen size (' + own + ')', own.join() === '120,36,false');
await page.keyboard.down('Meta'); await page.keyboard.press('KeyZ'); await page.keyboard.up('Meta'); await sleep(200);
own = await D(() => { const B = window.BroomDesigner; const s = B.state.doc.screens.find(x => x.id === B.state.screenId); return [s.cols, s.rows]; });
check('undo restores 80×24 (' + own + ')', own.join() === '80,24');
// Quick size: the smallest.
await D(() => [...document.querySelectorAll('#quick-sizes button')].find(b => b.textContent === '50×12').click()); await sleep(300);
const small = await D(() => { const B = window.BroomDesigner; const p = B.place(); return [p.cols, p.rows]; });
check('quick size 50×12 previews (' + small + ')', small.join() === '50,12');
await page.screenshot({ path: out + '/confirm-50x12.png' });
console.log('errors', errors.length);
await browser.close();
