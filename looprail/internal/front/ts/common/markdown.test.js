// Tests of markdown.ts: how agent text and briefs render through the
// vendored markdown-it.
'use strict';
const test = require('node:test');
const assert = require('node:assert/strict');
const { load } = require('../load.js');

const LIB = '../../render/assets/vendor/markdown-it.min.js';

// loaded is the wrapper as the page has it: after markdown-it, unless bare.
// Each load runs the script again, so it reads the global anew.
function loaded(bare) {
  if (bare) delete globalThis.markdownit;
  else globalThis.markdownit = require(LIB);
  return load('common/escape', 'common/markdown').markdown;
}

const md = loaded(false);

test('Markdown renders as its elements', () => {
  const cases = [
    { name: 'a table', src: '| a | b |\n|---|---|\n| 1 | 2 |', want: '<table>\n<thead>\n<tr>\n<th>a</th>\n<th>b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>1</td>\n<td>2</td>\n</tr>\n</tbody>\n</table>' },
    { name: 'a nested list', src: '- a\n  - b\n- c', want: '<ul>\n<li>a\n<ul>\n<li>b</li>\n</ul>\n</li>\n<li>c</li>\n</ul>' },
    { name: 'a hard break', src: 'one\ntwo', want: '<p>one<br>\ntwo</p>' },
    { name: 'strikethrough', src: '~~gone~~', want: '<p><s>gone</s></p>' },
    { name: 'fenced code, unhighlighted', src: '```go\nx := 1 < 2\n```', want: '<pre><code>x := 1 &lt; 2\n</code></pre>' },
    { name: 'emphasis of both kinds', src: '__b__ _e_', want: '<p><strong>b</strong> <em>e</em></p>' },
    { name: 'a heading two down', src: '# Title', want: '<h3>Title</h3>' },
  ];
  for (const c of cases) assert.equal(md.html(c.src), c.want, c.name);
  assert.equal(md.html('# Title', { shift: 3 }), '<h4>Title</h4>', 'a brief\'s heading moves three');
  assert.equal(md.html('###### Deep', { shift: 3 }), '<h6>Deep</h6>', 'a heading stops at h6');
});

test('nothing in the text runs or loads', () => {
  const cases = [
    { name: 'raw HTML', src: '<script>alert(1)</script> <b>x</b>', want: '<p>&lt;script&gt;alert(1)&lt;/script&gt; &lt;b&gt;x&lt;/b&gt;</p>' },
    { name: 'a javascript: link', src: '[go](javascript:alert(1))', want: '<p>[go](javascript:alert(1))</p>' },
    { name: 'a data: link', src: '[go](data:text/html,x)', want: '<p>[go](data:text/html,x)</p>' },
    { name: 'a mailto: link', src: '<mailto:a@b.c>', want: '<p>&lt;mailto:a@b.c&gt;</p>' },
    { name: 'a link to another host with no scheme', src: '[go](//evil.example/x)', want: '<p>[go](//evil.example/x)</p>' },
    { name: 'an image', src: '![the *alt*](https://e.com/x.png)', want: '<p>the alt</p>' },
  ];
  for (const c of cases) assert.equal(md.html(c.src), c.want, c.name);
});

test('a link to the web, a section or a path opens in a new tab', () => {
  const tab = ' target="_blank" rel="noopener noreferrer"';
  const cases = [
    { name: 'https', src: '[a](https://e.com/x)', want: '<p><a href="https://e.com/x"' + tab + '>a</a></p>' },
    { name: 'a bare link', src: 'see https://e.com', want: '<p>see <a href="https://e.com"' + tab + '>https://e.com</a></p>' },
    { name: 'a section', src: '[a](#top)', want: '<p><a href="#top"' + tab + '>a</a></p>' },
    { name: 'a relative path', src: '[a](docs/x.md)', want: '<p><a href="docs/x.md"' + tab + '>a</a></p>' },
  ];
  for (const c of cases) assert.equal(md.html(c.src), c.want, c.name);
  assert.equal(md.html('see README.md, main.py, a@b.co and www.e.com'), '<p>see README.md, main.py, a@b.co and www.e.com</p>', 'a bare name with no scheme is a link');
});

test('a link that names another host is not relative', () => {
  for (const u of ['//e.com/x', '\\\\e.com', '/\\e.com', '\\/e.com', '/\t/e.com', ' //e.com']) assert.equal(md.allowed(u), false, JSON.stringify(u));
  for (const u of ['/docs/x', 'x/y', '../x', '#a', 'HTTPS://e.com']) assert.equal(md.allowed(u), true, u);
});

test('a reference is a placeholder only where refs says so', () => {
  const src = 'Fix {{ steps.review.outputs.notes }} for {{ inputs.ticket }}.';
  assert.equal(md.html(src), '<p>Fix {{ steps.review.outputs.notes }} for {{ inputs.ticket }}.</p>', 'agent text keeps {{ }} as text');
  assert.equal(md.html(src, { refs: true }),
    '<p>Fix <span class="ph">{{ steps.review.outputs.notes }}</span> for <span class="ph">{{ inputs.ticket }}</span>.</p>', 'a brief with no run marks each');
  const refs = (ref) => ({ 'steps.review.outputs.notes': '**two** <i>bugs</i>' })[ref];
  assert.equal(md.html(src, { refs }),
    '<p>Fix <strong>two</strong> &lt;i&gt;bugs&lt;/i&gt; for <span class="ph">{{ inputs.ticket }}</span>.</p>', 'a known value takes its place before rendering, escaped');
  assert.equal(md.html('[a]({{inputs.u}})', { refs: true }), '<p><a href="%7B%7Binputs.u%7D%7D" target="_blank" rel="noopener noreferrer">a</a></p>', 'in a link');
  assert.equal(md.hasPlaceholder(src), true);
  assert.equal(md.hasPlaceholder('none'), false);
  globalThis.looprail.live = { refs: () => refs };
  try {
    assert.equal(md.hasPlaceholder(src, 'code'), true, 'a reference the run has no value for yet');
    assert.equal(md.hasPlaceholder('Fix {{ steps.review.outputs.notes }}.', 'code'), false, 'every reference has its value');
  } finally {
    delete globalThis.looprail.live;
  }
});

// A reference's mark is invisible, so only these show it is gone: with no
// mark around it, the mark's pattern is every number in the text.
test('a reference holds its place in code, beside digits and in a link', () => {
  const tab = ' target="_blank" rel="noopener noreferrer"';
  const refs = (ref) => ({ 'inputs.v': '**two** <i>bugs</i>' })[ref];
  const cases = [
    { name: 'with no value in inline code', src: '`{{ inputs.x }}`', want: '<p><code><span class="ph">{{ inputs.x }}</span></code></p>' },
    { name: 'with no value in a fence', src: '```\n{{ inputs.x }}\n```', want: '<pre><code><span class="ph">{{ inputs.x }}</span>\n</code></pre>' },
    { name: 'its value in inline code, literal and escaped', src: '`{{ inputs.v }}`', want: '<p><code>**two** &lt;i&gt;bugs&lt;/i&gt;</code></p>' },
    { name: 'its value in a fence, literal and escaped', src: '```\n{{ inputs.v }}\n```', want: '<pre><code>**two** &lt;i&gt;bugs&lt;/i&gt;\n</code></pre>' },
    { name: 'digits beside it', src: 'a1{{ inputs.x }}2 3 and 10', want: '<p>a1<span class="ph">{{ inputs.x }}</span>2 3 and 10</p>' },
    { name: 'in a link and its title, as its text', src: '[a]({{ inputs.x }} "{{ inputs.y }}")', want: '<p><a href="%7B%7B%20inputs.x%20%7D%7D" title="{{ inputs.y }}"' + tab + '>a</a></p>' },
  ];
  for (const c of cases) assert.equal(md.html(c.src, { refs }), c.want, c.name);
  assert.equal(md.html('1 22 333', { refs }), '<p>1 22 333</p>', 'digits with no reference');
});

test('prose is text to render, not data', () => {
  const cases = [
    { v: 'Two **bugs** found.', want: true },
    { v: '{"a": 1}', want: false },
    { v: '[1, 2]', want: false },
    { v: 'abc123', want: false },
    { v: 'feature/866/branch', want: false },
    { v: 42, want: false },
  ];
  for (const c of cases) assert.equal(md.prose(c.v), c.want, String(c.v));
});

test('with no markdown-it, the text shows as it is', () => {
  loaded(true);
  try {
    assert.equal(md.html('**a** <b>'), '<pre>**a** &lt;b&gt;</pre>');
    assert.equal(md.html(null), '<pre></pre>', 'null is nothing');
    assert.equal(md.html(undefined), '<pre></pre>', 'undefined is nothing');
  } finally {
    loaded(false);
  }
});

test('a source of null or undefined renders as nothing, and any other value as its text', () => {
  assert.equal(md.html(null), '');
  assert.equal(md.html(undefined), '');
  assert.equal(md.html(0), '<p>0</p>');
  assert.equal(md.html(false), '<p>false</p>');
});

test('a mark the text spells as entities stands for no reference', () => {
  const mark = '&#xE000;0&#xE001;';
  assert.equal(md.html('a ' + mark + ' b'), '<p>a  b</p>', 'in text, with no refs');
  assert.equal(md.html('a ' + mark + ' b', { refs: true }), '<p>a  b</p>', 'in text, with refs');
  assert.equal(md.html('[a](' + mark + ')', { refs: true }), '<p><a href="" target="_blank" rel="noopener noreferrer">a</a></p>', 'in a link');
  assert.equal(md.html('[a](x "' + mark + '")', { refs: true }), '<p><a href="x" title="" target="_blank" rel="noopener noreferrer">a</a></p>', 'in a title');
});
