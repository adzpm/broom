// The clean-up of cdp.js, made to race on purpose. CI failed at random
// with ENOTEMPTY when the profile was removed while Chrome and its
// helpers still wrote into it, and a Chrome that does not exit, or a
// test that dies before close, must not leave Chrome running. Each case
// here reproduces one of these every time, not by chance.
// go test ./tools/designer runs it with use-*.test.js; by hand:
// node --test tools/designer/test/browser/cdp.test.js
'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const { spawn, execFileSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const { launch, chromePath, sleep } = require('./cdp.js');

const skip = (t) => { if (!chromePath()) { t.skip('no Chrome'); return true; } return false; };

const alive = (pid) => { try { process.kill(pid, 0); return true; } catch (e) { return e.code !== 'ESRCH'; } };

// gone waits for a process to be reaped: at once on a fast machine, some
// seconds on a loaded runner. No case is about how fast that is: the bound
// is only there so that a Chrome that never goes fails the case rather
// than hang it, and it is far above what the slowest runner takes.
async function gone(pid) {
  for (let i = 0; i < 1200 && alive(pid); i++) await sleep(50);
  return !alive(pid);
}

// writer stands for a helper of Chrome that outlives it: a process that
// writes a new file into the profile every millisecond, for ms
// milliseconds. It does not make a folder again once it is removed,
// unless it is told to (again): then it makes its own folder again as
// long as the one that holds it is there, and a removal of the profile
// done once while it writes finds a folder that is not empty.
function writer(dir, ms, again) {
  const code = `
    const fs = require('fs'), path = require('path');
    const sub = path.join(process.argv[1], 'Default', 'Cache');
    fs.mkdirSync(sub, { recursive: true });
    const end = Date.now() + Number(process.argv[2]);
    process.stdout.write('ready\\n');
    for (let n = 0; Date.now() < end; n++) {
      try { fs.writeFileSync(path.join(sub, 'f' + n), 'x'); } catch (e) {
        if (e.code !== 'ENOENT') continue;
        if (process.argv[3] !== 'again') break;
        // Its own folder, as long as the one it is in is there.
        try { fs.mkdirSync(sub); } catch (e2) { if (e2.code === 'ENOENT') break; }
      }
      Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 1);
    }`;
  const w = spawn(process.execPath, ['-e', code, dir, String(ms), again ? 'again' : ''], { stdio: ['ignore', 'pipe', 'inherit'] });
  const ready = new Promise((r) => w.stdout.once('data', r));
  const exited = new Promise((r) => w.once('exit', r));
  return { w, ready, exited };
}

// The lines of the log that a case is about: a slow Chrome killed after
// the bound, or the trace (BROOM_CDP_TRACE), is said in the log too, and
// is not what the removal of a profile is about.
const removal = (lines) => lines.filter((l) => /could not remove the Chrome profile/.test(l));
const kills = (lines) => lines.filter((l) => /had not exited .* was killed/.test(l));

// cleanUp leaves nothing behind whatever close did: Chrome, its helpers,
// the profile.
function cleanUp(b) {
  try { fs.chmodSync(path.join(b.dir, 'Default', 'Locked'), 0o755); } catch (e) { /* not locked */ }
  try { process.kill(-b.proc.pid, 'SIGKILL'); } catch (e) { /* not a group, or gone */ }
  try { process.kill(b.proc.pid, 'SIGKILL'); } catch (e) { /* gone */ }
  try { execFileSync('pkill', ['-9', '-f', b.dir]); } catch (e) { /* none */ }
  fs.rmSync(b.dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 50 });
}

test('close removes the profile that a helper writes into for a while after Chrome', async (t) => {
  if (skip(t)) return;
  const lines = [];
  const b = await launch({ log: (l) => lines.push(l) });
  // A second of writing into the profile, from just before close: the
  // removal is retried for longer (about 2.75 s) after Chrome has exited,
  // however long that takes, so it outlasts the writer with room to spare.
  const h = writer(b.dir, 1000);
  try {
    await h.ready;
    await b.close();
    assert.ok(await gone(b.proc.pid), 'Chrome still runs after close');
    assert.deepEqual(removal(lines), []);
    assert.ok(!fs.existsSync(b.dir), 'profile left: ' + b.dir);
  } finally {
    h.w.kill('SIGKILL');
    await h.exited;
    cleanUp(b);
  }
});

test('a profile that cannot be removed is logged, and does not fail the test', async (t) => {
  if (skip(t)) return;
  const lines = [];
  const b = await launch({ log: (l) => lines.push(l) });
  // A folder of the profile that cannot be emptied: the profile can never
  // be removed.
  const locked = path.join(b.dir, 'Default', 'Locked');
  fs.mkdirSync(locked, { recursive: true });
  fs.writeFileSync(path.join(locked, 'file'), 'x');
  fs.chmodSync(locked, 0o555);
  try {
    await b.close();
    assert.ok(await gone(b.proc.pid), 'Chrome still runs after close');
    assert.equal(removal(lines).length, 1, lines.join('\n'));
    assert.ok(removal(lines)[0].includes(b.dir), lines.join('\n'));
  } finally {
    cleanUp(b);
  }
});

test('close kills a Chrome that does not exit, with its helpers, and says so', async (t) => {
  if (skip(t)) return;
  const lines = [];
  const b = await launch({ log: (l) => lines.push(l) });
  const pg = await b.newPage();
  const helpers = execFileSync('pgrep', ['-f', b.dir]).toString().trim().split('\n').map(Number).filter((p) => p !== b.proc.pid);
  assert.ok(helpers.length > 0, 'no helper of Chrome found');
  try {
    // A stopped Chrome answers nothing and exits on nothing but SIGKILL.
    process.kill(b.proc.pid, 'SIGSTOP');
    await b.close();
    pg.close();
    assert.ok(await gone(b.proc.pid), 'Chrome still runs after close');
    for (const p of helpers) assert.ok(await gone(p), 'a helper of Chrome still runs: ' + p);
    assert.equal(kills(lines).length, 1, lines.join('\n'));
    assert.match(kills(lines)[0], new RegExp('Chrome \\(pid ' + b.proc.pid + '\\) .* was killed'));
    assert.ok(!fs.existsSync(b.dir), 'profile left: ' + b.dir);
  } finally {
    cleanUp(b);
  }
});

// dying starts a test process that launches Chrome, says where, and
// throws before close once it reads a line: with a helper of Chrome given
// in between, the moment it dies is set by the case, not by chance.
async function dying(during) {
  const code = `
    require(${JSON.stringify(path.join(__dirname, 'cdp.js'))}).launch().then((b) => {
      process.stdout.write(JSON.stringify({ pid: b.proc.pid, dir: b.dir }) + '\\n');
      process.stdin.once('data', () => { throw new Error('the test threw before close'); });
    });`;
  const child = spawn(process.execPath, ['-e', code], { stdio: ['pipe', 'pipe', 'pipe'] });
  const exited = new Promise((r) => child.once('exit', r));
  let out = '';
  child.stderr.resume();
  await new Promise((r) => child.stdout.on('data', (d) => { out += d; if (out.includes('\n')) r(); }));
  const b = JSON.parse(out);
  try {
    await during(b);
    child.stdin.write('now\n');
    assert.notEqual(await exited, 0);
    assert.ok(await gone(b.pid), 'Chrome still runs after its test died');
    assert.ok(!fs.existsSync(b.dir), 'profile left: ' + b.dir);
  } finally {
    child.kill('SIGKILL');
    cleanUp({ proc: { pid: b.pid }, dir: b.dir });
  }
}

test('a test process that dies before close leaves no Chrome and no profile', async (t) => {
  if (skip(t)) return;
  await dying(async () => {});
});

// What failed once on a loaded machine: the test process removed the
// profile once, at once after it killed Chrome, while Chrome's helpers
// still wrote into it, and the profile was left. A helper that writes for
// a second from just before the test dies, and makes its folder again,
// makes that happen every time; the removal is tried until it is done.
test('a test process that dies before close while a helper still writes leaves no profile', async (t) => {
  if (skip(t)) return;
  let h = null;
  try {
    await dying(async (b) => { h = writer(b.dir, 1000, true); await h.ready; });
  } finally {
    if (h) { h.w.kill('SIGKILL'); await h.exited; }
  }
});
