// load runs the compiled scripts of the named TypeScript files, each named
// by its path under ts/ without .ts, as a page carries them: one after
// another in one global scope. It returns the looprail namespace they fill.
// The unit tests, *.test.js beside the files they test, use it under
// node --test, which TestPageModulesInNode runs.
'use strict';
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// built is where go generate writes a page's compiled TypeScript, as the
// page's tsconfig.json says: its outDir, with each script at its path under
// the tsconfig's rootDir. A name under simple/ is the Simple page's, and
// every other the Expert page's, which compiles the shared common/ too.
function built(name) {
  const page = path.join(__dirname, name.startsWith('simple/') ? 'simple' : 'expert');
  const { compilerOptions: o } = JSON.parse(fs.readFileSync(path.join(page, 'tsconfig.json'), 'utf8'));
  const rel = path.relative(path.join(page, o.rootDir), path.join(__dirname, name));
  return path.join(page, o.outDir, rel + '.js');
}

function load(...names) {
  for (const name of names) {
    const file = built(name);
    vm.runInThisContext(fs.readFileSync(file, 'utf8'), { filename: file });
  }
  return globalThis.looprail;
}

module.exports = { load };
