// Run by node from TestHomeDrawsKindsAsRendersKit, with the paths of
// render's compiled escape.js and kit.js and of Home's landing.js. It loads
// render's kit, cuts Home's copy of it, K, out of landing.js, and exits 1,
// naming each difference, when the two draw a kind or escape a text apart.
'use strict';
const fs = require('fs');
const vm = require('vm');

const [escapePath, kitPath, landingPath] = process.argv.slice(2);
const render = vm.createContext({});
vm.runInContext(fs.readFileSync(escapePath, 'utf8'), render, { filename: escapePath });
const kitSource = fs.readFileSync(kitPath, 'utf8');
vm.runInContext(kitSource + '\nthis.kit = looprail.kit;', render, { filename: kitPath });

const landing = fs.readFileSync(landingPath, 'utf8');
const cut = /\n( *)var K = (\(function \(\) \{[\s\S]*?\n\1\}\)\(\));/.exec(landing);
if (!cut) {
  console.log('landing.js holds no var K = (function () { ... })();');
  process.exit(1);
}
const home = vm.createContext({});
vm.runInContext('this.K = ' + cut[2] + ';', home, { filename: landingPath });

// Every kind either kit names, so a branch one has and the other lacks
// shows, a kind neither names, and one that must be escaped.
const kinds = new Set(['shell', 'human', 'a"<&>b']);
for (const source of [kitSource, cut[2]]) {
  for (const m of source.matchAll(/kind === '([^']+)'/g)) kinds.add(m[1]);
}
const failures = [];
for (const kind of kinds) {
  for (const px of [undefined, 30, 40]) {
    const want = render.kit.mini(kind, px), got = home.K.mini(kind, px);
    if (got !== want) failures.push('mini(' + JSON.stringify(kind) + ', ' + px + ') is\n  ' + got + '\nrender draws\n  ' + want);
  }
}
for (const s of ['a"<&>\'b', null, undefined, 0, 'plain']) {
  const want = render.looprail.escape.esc(s), got = home.K.esc(s);
  if (got !== want) failures.push('esc(' + JSON.stringify(s) + ') is ' + JSON.stringify(got) + ', render\'s ' + JSON.stringify(want));
}
if (failures.length) {
  console.log(failures.join('\n'));
  process.exit(1);
}
