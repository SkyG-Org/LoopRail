// load runs the compiled scripts of the named TypeScript files, each named
// by its path under ts/ without .ts, as a page carries them: one after
// another in one global scope. It returns the looprail namespace they fill.
// The unit tests, *.test.js beside the files they test, use it under
// node --test, which TestPageModulesInNode runs.
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// built is where go generate writes each page's compiled TypeScript.
const built = { simple: '../web2/assets/gen', other: '../render/assets/gen' };

function load(...names) {
  for (const name of names) {
    const dir = name.startsWith('simple/') ? built.simple : built.other;
    const file = path.join(__dirname, dir, name + '.js');
    vm.runInThisContext(fs.readFileSync(file, 'utf8'), { filename: file });
  }
  return globalThis.looprail;
}

module.exports = { load };
