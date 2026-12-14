// Loads the designer's scripts into node as the page loads them, in
// the order of index.html, and returns BroomCore.
'use strict';
const path = require('path');
const fs = require('fs');

module.exports = function load() {
  globalThis.window = globalThis;
  const dir = path.join(__dirname, '..');
  const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
  const scripts = [...html.matchAll(/<script src="(js\/[^"]+)"><\/script>/g)].map((m) => m[1])
    .filter((s) => !/app\.js|i18n\.js/.test(s));
  for (const s of scripts) require(path.join(dir, s));
  return globalThis.BroomCore;
};
