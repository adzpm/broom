// A small client of the Chrome DevTools Protocol, with no dependency:
// it starts a headless Chrome, opens the designer from file:// as a person
// does, and drives it with real input events (the mouse, the keys, as
// Chrome gets them from the system), reading back only what the page shows
// (its DOM and what it keeps in localStorage). test/browser/use-*.test.js
// runs on it; go test ./tools/designer runs that when node and Chrome are
// there.
'use strict';

const { spawn } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// chromePath finds Chrome: $CHROME, else where macOS and Linux put it.
function chromePath() {
  const cands = [process.env.CHROME, '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/usr/bin/google-chrome', '/usr/bin/google-chrome-stable', '/usr/bin/chromium', '/usr/bin/chromium-browser'];
  return cands.find((p) => p && fs.existsSync(p)) || null;
}

// A WebSocket client of one connection: text frames, masked as a client
// must, and the frames of the server put back together.
function connect(url) {
  return new Promise((resolve, reject) => {
    const u = new URL(url);
    const key = crypto.randomBytes(16).toString('base64');
    const req = http.request({ host: u.hostname, port: u.port, path: u.pathname, headers: { Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Key': key, 'Sec-WebSocket-Version': '13' } });
    req.on('error', reject);
    req.on('upgrade', (res, socket) => {
      // Chrome that exits or is killed resets the connection: that is
      // not an error of the test.
      socket.on('error', () => {});
      let buf = Buffer.alloc(0);
      let parts = [];
      const listeners = [];
      socket.on('data', (d) => {
        buf = Buffer.concat([buf, d]);
        for (;;) {
          if (buf.length < 2) return;
          const fin = buf[0] & 0x80, op = buf[0] & 0x0f;
          let len = buf[1] & 0x7f, at = 2;
          if (len === 126) { if (buf.length < 4) return; len = buf.readUInt16BE(2); at = 4; }
          else if (len === 127) { if (buf.length < 10) return; len = Number(buf.readBigUInt64BE(2)); at = 10; }
          if (buf.length < at + len) return;
          const payload = buf.subarray(at, at + len);
          buf = buf.subarray(at + len);
          if (op === 0x8) { socket.end(); return; }
          if (op === 0x9) continue;
          parts.push(payload);
          if (fin) { const text = Buffer.concat(parts).toString('utf8'); parts = []; listeners.forEach((f) => f(text)); }
        }
      });
      resolve({
        send(text) {
          const data = Buffer.from(text, 'utf8');
          const mask = crypto.randomBytes(4);
          let head;
          if (data.length < 126) { head = Buffer.alloc(2); head[1] = 0x80 | data.length; }
          else if (data.length < 65536) { head = Buffer.alloc(4); head[1] = 0x80 | 126; head.writeUInt16BE(data.length, 2); }
          else { head = Buffer.alloc(10); head[1] = 0x80 | 127; head.writeBigUInt64BE(BigInt(data.length), 2); }
          head[0] = 0x81;
          const masked = Buffer.alloc(data.length);
          for (let i = 0; i < data.length; i++) masked[i] = data[i] ^ mask[i % 4];
          socket.write(Buffer.concat([head, mask, masked]));
        },
        onMessage(f) { listeners.push(f); },
        close() { socket.end(); },
      });
    });
    req.end();
  });
}

function getJSON(port, p, method) {
  return new Promise((resolve, reject) => {
    const req = http.request({ host: '127.0.0.1', port, path: p, method: method || 'GET' }, (res) => {
      let body = '';
      res.on('data', (d) => { body += d; });
      res.on('end', () => { try { resolve(JSON.parse(body)); } catch (e) { reject(e); } });
    });
    req.on('error', reject);
    req.end();
  });
}

// within waits for a promise at most ms: its value, or undefined when the
// time is up first.
function within(promise, ms) {
  let timer;
  return Promise.race([promise.catch(() => undefined), new Promise((r) => { timer = setTimeout(r, ms); })])
    .finally(() => clearTimeout(timer));
}

// How long Chrome has to exit when asked to, and how long the removal of
// its profile is retried (Node's rm waits retryDelay × the attempt between
// attempts: 50 + 100 + … + 500 ms, about 2.75 s).
//
// A healthy Chrome on a macos-26 runner, just booted (load average 70 to
// 150 on 3 cores) and running go test ./..., exited up to about 3 s after
// it was asked, and once more than 5 s: sampled then, it was flushing its
// profile (fsync) on the loaded disk, not stuck. 15 s leaves room for that,
// so that "was killed" in the log means a Chrome that is stuck.
const EXIT_WAIT = 15000;
const RM_RETRY = { maxRetries: 10, retryDelay: 50 };

// launch starts Chrome headless on a profile of its own, in a process
// group of its own, so that close and a test that dies before close can
// stop it with all its helpers. opts.log takes the lines of what the
// clean-up could not do (stderr by default).
async function launch(opts) {
  opts = opts || {};
  const log = opts.log || ((line) => process.stderr.write(line + '\n'));
  // BROOM_CDP_TRACE=1 writes every close to stderr: how Chrome was asked,
  // when it exited. Not opts.log: the trace is not what a test checks.
  const trace = process.env.BROOM_CDP_TRACE ? (line) => process.stderr.write(line + '\n') : () => {};
  const exe = chromePath();
  if (!exe) throw new Error('no Chrome: set CHROME');
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'broom-designer-cdp-'));
  const args = ['--headless=new', '--remote-debugging-port=0', '--user-data-dir=' + dir, '--no-first-run', '--no-default-browser-check', '--window-size=1600,1000', 'about:blank'];
  // A Linux runner has no sandbox for Chrome to use, and a small /dev/shm.
  if (process.platform === 'linux') args.unshift('--no-sandbox', '--disable-dev-shm-usage', '--disable-gpu');
  // Chrome's stderr goes to a file of the profile, not to a pipe of this
  // process: Chrome's crash handler, which leaves Chrome's group at once
  // (and so outlives close for half a minute or more), would hold a pipe
  // open, and node --test waits for that before it ends a file of tests.
  const errFile = path.join(dir, 'chrome-stderr.log');
  const errFd = fs.openSync(errFile, 'w');
  const proc = spawn(exe, args, { stdio: ['ignore', 'ignore', errFd], detached: true });
  fs.closeSync(errFd);
  const stderr = () => { try { return fs.readFileSync(errFile, 'utf8').slice(-4000); } catch (e) { return ''; } };
  let gone = false;
  const exit = new Promise((resolve) => proc.once('exit', (code, signal) => { gone = true; resolve({ code, signal }); }));
  // Chrome's helpers (GPU, network, renderers) are in its group, and can
  // outlive it: the whole group is killed.
  const killGroup = () => { try { process.kill(-proc.pid, 'SIGKILL'); } catch (e) { /* ESRCH: none left */ } };

  // A test that throws, or a process that ends, before close: no Chrome
  // left running, and its profile removed after it is dead. Nothing can
  // be waited for in an exit handler but by blocking: the removal is
  // tried again until the processes just killed have stopped writing into
  // the profile (a helper that is still writing makes a folder not empty
  // as it is removed), for at most EXIT_WAIT.
  const atExit = () => {
    killGroup();
    const until = Date.now() + EXIT_WAIT;
    for (;;) {
      try { fs.rmSync(dir, { recursive: true, force: true }); return; } catch (e) {
        if (Date.now() > until) { log('cdp: could not remove the Chrome profile ' + dir + ': ' + (e.code || e.message)); return; }
      }
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 50);
    }
  };
  const onSignal = (sig) => { atExit(); detach(); process.kill(process.pid, sig); };
  const SIGNALS = ['SIGINT', 'SIGTERM', 'SIGHUP'];
  SIGNALS.forEach((sig) => process.on(sig, onSignal));
  process.on('exit', atExit);
  const detach = () => { SIGNALS.forEach((sig) => process.removeListener(sig, onSignal)); process.removeListener('exit', atExit); };

  // removeProfile removes the profile once nothing runs in it; a folder
  // that still cannot be removed is logged, not a failed test.
  const removeProfile = async () => {
    try { await fs.promises.rm(dir, { recursive: true, force: true, ...RM_RETRY }); } catch (e) { log('cdp: could not remove the Chrome profile ' + dir + ': ' + (e.code || e.message)); }
  };

  // DevToolsActivePort: the port, then the path of the browser's own
  // WebSocket (what close asks to close through).
  let port = null, browserPath = null;
  for (let i = 0; i < 300 && !port && !gone; i++) {
    await sleep(100);
    try { [port, browserPath] = fs.readFileSync(path.join(dir, 'DevToolsActivePort'), 'utf8').split('\n'); port = +port; } catch (e) { /* not yet */ }
  }
  if (!port) {
    detach();
    killGroup();
    const done = await within(exit, EXIT_WAIT);
    const said = stderr();
    await removeProfile();
    throw new Error('Chrome did not start (' + exe + (done ? ', exit ' + (done.code === null ? done.signal : done.code) : '') + '): ' + said);
  }
  return {
    port, dir, proc,
    async newPage() {
      const t = await getJSON(port, '/json/new?about:blank', 'PUT');
      const pg = page(await connect(t.webSocketDebuggerUrl));
      await pg.send('Emulation.setDeviceMetricsOverride', { width: 1600, height: 1000, deviceScaleFactor: 1, mobile: false });
      return pg;
    },
    // close asks Chrome to close through CDP (or with SIGTERM when that
    // cannot be sent) and waits for it to exit; one that has not exited
    // in EXIT_WAIT is killed, and said so in the log, with how it was
    // asked and when. Then the helpers left are killed, and the profile
    // is removed with retries.
    async close() {
      detach();
      const t0 = Date.now();
      const at = () => ((Date.now() - t0) / 1000).toFixed(2) + ' s';
      let how = 'nothing (it had exited)';
      if (!gone) {
        // Browser.close is answered before Chrome starts to shut down.
        const answered = await within((async () => {
          const ws = await connect('ws://127.0.0.1:' + port + browserPath);
          const reply = new Promise((r) => ws.onMessage((text) => { if (JSON.parse(text).id === 1) r(true); }));
          ws.send(JSON.stringify({ id: 1, method: 'Browser.close' }));
          return reply;
        })(), 2000);
        if (answered) how = 'Browser.close, answered at ' + at();
        else if (!gone) { proc.kill('SIGTERM'); how = 'SIGTERM at ' + at() + ' (Browser.close not answered in 2 s)'; }
        const done = await within(exit, EXIT_WAIT);
        if (done) trace('cdp: Chrome (pid ' + proc.pid + ') asked by ' + how + ', exited at ' + at());
        else {
          killGroup();
          const killed = await within(exit, EXIT_WAIT);
          log('cdp: Chrome (pid ' + proc.pid + ') asked by ' + how + ' had not exited ' + EXIT_WAIT / 1000 + ' s later' +
            (killed ? ', and was killed at ' + at() : ', and is still running after SIGKILL at ' + at()));
        }
      }
      killGroup();
      await removeProfile();
    },
  };
}

const KEYS = {
  Enter: [13, 'Enter', '\r'], Escape: [27, 'Escape'], Backspace: [8, 'Backspace'], Delete: [46, 'Delete'], Tab: [9, 'Tab'],
  ArrowLeft: [37, 'ArrowLeft'], ArrowUp: [38, 'ArrowUp'], ArrowRight: [39, 'ArrowRight'], ArrowDown: [40, 'ArrowDown'],
};
const MODS = { Alt: 1, Control: 2, Meta: 4, Shift: 8 };
// The editing commands Chrome on a Mac runs for ⌘ and a key.
const MAC_COMMANDS = { c: 'copy', x: 'cut', v: 'paste', a: 'selectAll', z: 'undo' };

function page(ws) {
  let id = 0;
  const waiting = new Map();
  const events = [];
  ws.onMessage((text) => {
    const m = JSON.parse(text);
    if (m.id && waiting.has(m.id)) { const w = waiting.get(m.id); waiting.delete(m.id); if (m.error) w.reject(new Error(m.error.message)); else w.resolve(m.result); }
    else if (m.method === 'Runtime.exceptionThrown') p.errors.push(m.params.exceptionDetails.exception ? m.params.exceptionDetails.exception.description : m.params.exceptionDetails.text);
    else if (m.method === 'Page.javascriptDialogOpening') send('Page.handleJavaScriptDialog', { accept: true, promptText: 'Mine' });
    else if (m.method) events.push(m);
  });
  // A call Chrome does not answer in 30 seconds fails, rather than hang.
  const send = (method, params) => new Promise((resolve, reject) => {
    const n = ++id;
    const timer = setTimeout(() => { if (waiting.has(n)) { waiting.delete(n); reject(new Error('no answer from Chrome to ' + method)); } }, 30000);
    waiting.set(n, { resolve: (v) => { clearTimeout(timer); resolve(v); }, reject: (e) => { clearTimeout(timer); reject(e); } });
    ws.send(JSON.stringify({ id: n, method, params: params || {} }));
  });
  const p = {
    send, events,
    errors: [],
    async goto(url) {
      await send('Page.navigate', { url });
      for (let i = 0; i < 100; i++) { await sleep(100); if ((await p.eval('document.readyState')) === 'complete') break; }
      await sleep(600);
    },
    // eval reads the page: an expression, its value.
    async eval(expr) {
      const r = await send('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true });
      if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception ? r.exceptionDetails.exception.description : r.exceptionDetails.text);
      return r.result.value;
    },
    async mouse(type, x, y, opts) {
      opts = opts || {};
      await send('Input.dispatchMouseEvent', { type, x, y, button: opts.button || 'left', buttons: opts.buttons === undefined ? (type === 'mouseReleased' ? 0 : 1) : opts.buttons, clickCount: opts.count || 1, modifiers: opts.modifiers || 0 });
    },
    // click presses and releases a button where x, y is; count 2 is the
    // second click of a double click.
    async click(x, y, opts) {
      opts = opts || {};
      await p.mouse('mouseMoved', x, y, { buttons: 0, modifiers: opts.modifiers });
      await p.mouse('mousePressed', x, y, opts);
      await p.mouse('mouseReleased', x, y, opts);
      await sleep(opts.wait === undefined ? 150 : opts.wait);
    },
    async dblclick(x, y) { await p.click(x, y, { count: 1, wait: 30 }); await p.click(x, y, { count: 2, wait: 400 }); },
    async drag(x0, y0, x1, y1, steps) {
      await p.mouse('mouseMoved', x0, y0, { buttons: 0 });
      await p.mouse('mousePressed', x0, y0);
      for (let i = 1; i <= (steps || 6); i++) await p.mouse('mouseMoved', x0 + (x1 - x0) * i / (steps || 6), y0 + (y1 - y0) * i / (steps || 6), { buttons: 1 });
      await p.mouse('mouseReleased', x1, y1);
      await sleep(250);
    },
    // key presses a key with modifiers, as Chrome on a Mac gets it: with
    // ⌘ the editing command of the key runs too (copy, paste, …), with
    // Ctrl it does not.
    async key(k, mods) {
      mods = mods || [];
      const m = mods.reduce((a, x) => a | MODS[x], 0);
      const named = KEYS[k];
      const ch = named ? null : k.length === 1 ? k : null;
      const code = named ? named[1] : 'Key' + ch.toUpperCase();
      const vk = named ? named[0] : ch.toUpperCase().charCodeAt(0);
      const commands = mods.indexOf('Meta') >= 0 && ch && MAC_COMMANDS[ch.toLowerCase()] ? [MAC_COMMANDS[ch.toLowerCase()]] : [];
      const text = !m || m === MODS.Shift ? (named ? named[2] : ch) : undefined;
      await send('Input.dispatchKeyEvent', { type: text ? 'keyDown' : 'rawKeyDown', key: named ? named[1] : ch, code, windowsVirtualKeyCode: vk, modifiers: m, commands, text });
      await send('Input.dispatchKeyEvent', { type: 'keyUp', key: named ? named[1] : ch, code, windowsVirtualKeyCode: vk, modifiers: m });
      await sleep(300);
    },
    // dragDrop drags with the mouse what the page lets drag (HTML drag
    // and drop, as the layers), from one point to another.
    async dragDrop(x0, y0, x1, y1) {
      await send('Input.setInterceptDrags', { enabled: true });
      const seen = events.length;
      await p.mouse('mouseMoved', x0, y0, { buttons: 0 });
      await p.mouse('mousePressed', x0, y0);
      let data = null;
      for (let i = 1; i <= 10 && !data; i++) {
        await p.mouse('mouseMoved', x0, y0 + (y1 - y0) * i / 10, { buttons: 1 });
        await sleep(30);
        const e = events.slice(seen).find((x) => x.method === 'Input.dragIntercepted');
        if (e) data = e.params.data;
      }
      if (data) {
        for (const type of ['dragEnter', 'dragOver', 'drop']) await send('Input.dispatchDragEvent', { type, x: x1, y: y1, data });
      }
      await p.mouse('mouseReleased', x1, y1);
      await send('Input.setInterceptDrags', { enabled: false });
      await sleep(300);
      return !!data;
    },
    async type(text) { await send('Input.insertText', { text }); await sleep(200); },
    async screenshot(file) { const r = await send('Page.captureScreenshot', { format: 'png' }); fs.writeFileSync(file, Buffer.from(r.data, 'base64')); },
    close() { ws.close(); },
  };
  send('Runtime.enable');
  send('Page.enable');
  return p;
}

module.exports = { launch, chromePath, sleep };
