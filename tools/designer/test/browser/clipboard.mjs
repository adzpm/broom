// Copy and paste in the page, driven in headless Chrome: keys, the menu
// of a right click, two tabs. Not run by go test (it needs Chrome and
// puppeteer-core, which the repository does not carry):
//
//   npm i --prefix /tmp/pp puppeteer-core
//   NODE_PATH=/tmp/pp/node_modules node tools/designer/test/browser/clipboard.mjs /tmp/shots
//
// CHROME names the browser (by default Google Chrome on macOS).
import { createRequire } from 'module';
import path from 'path';
import { fileURLToPath, pathToFileURL } from 'url';
const require = createRequire(import.meta.url);
const puppeteer = require('puppeteer-core');
import fs from 'fs';
const out = process.argv[2];
fs.mkdirSync(out, { recursive: true });
const browser = await puppeteer.launch({ executablePath: process.env.CHROME || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', headless: 'new', args: ['--allow-file-access-from-files'] });
const URL = pathToFileURL(path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..', 'index.html')).href;
const sleep = ms => new Promise(r => setTimeout(r, ms));
const errors = [];
const open = async () => { const page = await browser.newPage(); await page.setViewport({ width: 1600, height: 960, deviceScaleFactor: 2 }); page.on('pageerror', e => { errors.push(e.message); console.log('pageerror', e.message); }); await page.goto(URL); await sleep(700); return page; };
let page = await open();
await page.evaluate(() => { localStorage.clear(); localStorage.setItem('broom-designer.lang', 'en'); });
await page.reload(); await sleep(700);
const D = (fn, ...a) => page.evaluate(fn, ...a);
const go = async (name, pg = page) => { await pg.evaluate(n => { const B = window.BroomDesigner; B.switchScreen(B.state.doc.screens.find(x => x.name === n).id); }, name); await sleep(250); };
const select = async (pred, pg = page) => { await pg.evaluate(p => { const B = window.BroomDesigner; const L = B.layout(); const f = new Function('r', 'return ' + p); const rs = L.flat.filter(f); B.state.sel = rs.map(r => r.path); B.state.scope = rs[0].parent ? rs[0].parent.path : ''; B.refresh(); document.activeElement && document.activeElement.blur && document.activeElement.blur(); }, pred); await sleep(150); };
const key = async (k, cmd, pg = page) => { await pg.keyboard.down('Meta'); await pg.keyboard.press(k, cmd ? { commands: [cmd] } : {}); await pg.keyboard.up('Meta'); await sleep(250); };
const info = async (pg = page) => pg.evaluate(() => { const B = window.BroomDesigner; const L = B.layout(); return { sel: B.state.sel.map(p => { const r = L.byPath[p]; return r.type + ':' + (r.text || r.name) + '@' + r.rect.x + ',' + r.rect.y; }), status: document.querySelector('#status-msg').textContent, undo: B.history.undo.length }; });
const check = (name, ok) => { console.log((ok ? 'PASS ' : 'FAIL ') + name); if (!ok) process.exitCode = 1; };

// 1. A block inside the masthead: copy on 02-review, paste on 05-help.
await go('02-review');
await select("r.def && r.def.id === 'status'");
await key('KeyC', 'copy');
let i = await info(); console.log(i.status);
await go('05-help');
await key('KeyV', 'paste');
i = await info(); console.log(JSON.stringify(i));
check('masthead block pasted on another screen and selected', i.sel.length === 1 && /SCANNED IN 0.0S@52,2/.test(i.sel[0]));

// 2. Undo and redo of the paste.
const u0 = i.undo;
await key('KeyZ', null); i = await info(); check('undo takes the paste back', i.undo === u0 - 1 && !(await D(() => window.BroomDesigner.place().nodes.some(n => n.text === 'SCANNED IN 0.0S'))));
await page.keyboard.down('Meta'); await page.keyboard.down('Shift'); await page.keyboard.press('KeyZ'); await page.keyboard.up('Shift'); await page.keyboard.up('Meta'); await sleep(250);
check('redo brings it back', await D(() => window.BroomDesigner.place().nodes.some(n => n.text === 'SCANNED IN 0.0S')));

// 3. A nested container: built on 02-review, cut there, pasted on 03-details.
await go('02-review');
await D(() => { const B = window.BroomDesigner, C = window.BroomCore; B.change(() => { B.place().nodes.push(C.node('container', { id: 'card', name: 'Card', layout: 'column', border: 'rounded', borderStyle: 'muted', padding: [0, 1, 0, 1], x: 50, y: 14, children: [C.node('container', { name: 'Figures', layout: 'row', gap: 1, children: [C.node('text', { name: 'Label', text: 'FREE', style: 'hot' }), C.node('text', { name: 'Value', text: '163 GB', style: 'title' })] }), C.node('text', { name: 'Note', text: 'of 494 GB', style: 'muted' })] })); }); });
await select("r.def && r.def.id === 'card'");
const beforeCut = (await info()).undo;
await key('KeyX', 'cut');
i = await info();
check('cut is one undo step and takes the card away', i.undo === beforeCut + 1 && !(await D(() => window.BroomDesigner.place().nodes.some(n => n.id === 'card'))));
await go('03-details');
await key('KeyV', 'paste');
i = await info(); console.log(JSON.stringify(i));
check('nested container pasted on another screen where it was', i.sel.length === 1 && /container:Card@50,14/.test(i.sel[0]));
check('it holds all it held', await D(() => { const B = window.BroomDesigner; const n = B.place().nodes.find(x => x.name === 'Card'); return n.children.length === 2 && n.children[0].children.length === 2 && n.id !== 'card'; }));
await page.screenshot({ path: out + '/pasted-container-on-another-screen.png' });

// 4. An instance stays linked.
await go('02-review');
await select("r.instance && r.comp === 'k-totals'");
await key('KeyC', 'copy');
await go('05-help');
await key('KeyV', 'paste');
const linked = await D(() => { const B = window.BroomDesigner; const n = B.place().nodes.filter(x => x.type === 'instance' && x.component === 'k-totals'); return n.length; });
check('pasted instance is an instance of the same component', linked === 1);

// 5. A multi-selection keeps its relative places.
await go('08-confirm');
await select("r.instance && (r.comp === 'k-buttons' || r.comp === 'k-headline')");
await key('KeyC', 'copy');
await go('20-nothing-to-clean');
await key('KeyV', 'paste');
i = await info(); console.log(JSON.stringify(i.sel));
const rel = await D(() => { const B = window.BroomDesigner; const L = B.layout(); const rs = B.state.sel.map(p => L.byPath[p].rect); return rs.length === 2 ? [rs[1].x - rs[0].x, rs[1].y - rs[0].y] : null; });
check('multi-selection pasted, relative positions kept (' + JSON.stringify(rel) + ')', rel && rel[1] === 15 || rel && rel[1] === -15);

// 6. Duplicate.
await select("r.instance && r.comp === 'k-buttons'");
await key('KeyD', null);
i = await info(); check('duplicate goes a cell right and down', /Big buttons@3,19/.test(i.sel[0]) || console.log(JSON.stringify(i.sel)));

// 7. While a text field has focus, the keys are the field's.
await go('02-review');
await select("r.def && r.def.id === 'status'");
const ta = await page.$('#panel-props textarea[data-main]');
await ta.click(); await page.keyboard.down('Meta'); await page.keyboard.press('KeyA', { commands: ['selectAll'] }); await page.keyboard.up('Meta');
const n0 = await D(() => window.BroomDesigner.place().nodes.length);
await key('KeyC', 'copy'); await key('KeyV', 'paste');
const n1 = await D(() => window.BroomDesigner.place().nodes.length);
check('in a text field ⌘C ⌘V edit the text, not the blocks', n0 === n1 && await D(() => document.querySelector('#panel-props textarea[data-main]').value === 'SCANNED IN 0.0S'));
await D(() => document.activeElement.blur());

// 8. Plain text from outside becomes a text block.
await go('05-help');
await D(() => { const dt = new DataTransfer(); dt.setData('text/plain', 'Hello from outside'); document.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true })); });
await sleep(250);
i = await info(); check('plain text pastes as a text block', /text:Hello from outside/.test(i.sel[0] || ''));

// 9. The right-click menu on the canvas, over the status in the masthead.
await go('02-review');
await select("r.def && r.def.id === 'right'");
const pt = await D(() => { const B = window.BroomDesigner; const c = B.cell(); const z = B.state.zoom; const r = document.querySelector('#screen').getBoundingClientRect(); return { x: r.left + 60.5 * c.w * z, y: r.top + 1.5 * c.h * z }; });
await page.mouse.click(pt.x, pt.y, { button: 'right' }); await sleep(300);
check('right-click menu opens with Copy, Cut, Paste, Duplicate', await D(() => { const m = document.querySelector('#ctx-menu'); return !!m && ['Copy', 'Cut', 'Paste', 'Duplicate'].every(w => m.textContent.includes(w)); }));
await page.screenshot({ path: out + '/context-menu-canvas.png' });
// Copy from the menu.
await D(() => [...document.querySelectorAll('#ctx-menu button')].find(b => b.textContent.startsWith('Copy')).click()); await sleep(200);
// The layers' menu.
const li = await page.$('#layers li.sel');
const box = await li.boundingBox();
await page.mouse.click(box.x + 40, box.y + box.height / 2, { button: 'right' }); await sleep(300);
check('right-click menu in the layers', await D(() => !!document.querySelector('#ctx-menu')));
await page.screenshot({ path: out + '/context-menu-layers.png' });
await page.keyboard.press('Escape'); await sleep(100);

// 10. On a screen, with a container of the masthead selected and edits
// going to the component, a paste goes onto the screen: never into the
// component for every screen by itself. In the component's own view it
// goes into it: the mastheads of all 35 screens.
await select("r.def && r.def.id === 'right'");
await D(() => window.BroomDesigner.setMode('master'));
await D(() => { const dt = new DataTransfer(); dt.setData('text/plain', 'NEW'); document.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true })); }); await sleep(250);
const screenCount = await D(() => { const B = window.BroomDesigner, C = window.BroomCore; const d = B.state.doc; return d.screens.filter(s => /NEW/.test(C.gridText(C.render(s, { lib: d.components }).grid))).length; });
check('on a screen: onto this screen only (' + screenCount + ')', screenCount === 1);
await key('KeyZ', null);
await D(() => window.BroomDesigner.editComponent('k-masthead')); await sleep(300);
await select("r.def && r.def.id === 'right'");
await D(() => { const dt = new DataTransfer(); dt.setData('text/plain', 'NEW'); document.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true })); }); await sleep(250);
const masterCount = await D(() => { const B = window.BroomDesigner, C = window.BroomCore; const d = B.state.doc; return d.screens.filter(s => /NEW/.test(C.gridText(C.render(s, { lib: d.components }).grid).split('\n')[1])).length; });
check('in the component: all 35 mastheads (' + masterCount + ')', masterCount === 35);
await D(() => window.BroomDesigner.leaveComponent()); await sleep(200);
await go('02-review');
await key('KeyZ', null);
await D(() => window.BroomDesigner.setMode('instance'));
// The left group: the right one is what the menu copied, and a copy
// still selected goes next to it.
await select("r.def && r.def.id === 'left'");
await D(() => { const dt = new DataTransfer(); dt.setData('text/plain', 'ONLY'); document.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true })); }); await sleep(250);
const instCount = await D(() => { const B = window.BroomDesigner, C = window.BroomCore; const d = B.state.doc; return d.screens.filter(s => /ONLY/.test(C.gridText(C.render(s, { lib: d.components }).grid).split('\n')[1])).length; });
check('pasted into one instance: one masthead (' + instCount + ')', instCount === 1);
i = await info(); check('the pasted block is selected and marked', i.sel.length === 1 && await D(() => !!document.querySelector('.box.sel')));
await D(() => window.BroomDesigner.setMode('master'));

// 11. Between two windows of the designer.
await go('02-review');
await select("r.def && r.def.id === 'brand'");
await key('KeyC', 'copy');
const page2 = await open();
await page2.bringToFront();
await go('large-08-limits', page2);
await page2.keyboard.down('Meta'); await page2.keyboard.press('KeyV', { commands: ['paste'] }); await page2.keyboard.up('Meta'); await sleep(300);
check('pasted in another tab of the designer', await page2.evaluate(() => window.BroomDesigner.place().nodes.some(n => n.type === 'text' && n.text === ' BROOM ')));
console.log('errors', errors.length);
await browser.close();
