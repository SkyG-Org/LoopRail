# Vendored scripts

The page carries these scripts as they were released, unmodified. The page's CSP allows no external hosts, so the binary embeds them.

| File | Project | Version | Source | sha256 |
| ---- | ------- | ------- | ------ | ------ |
| `markdown-it.min.js` | [markdown-it](https://github.com/markdown-it/markdown-it), MIT, [LICENSE](LICENSE) | 14.3.3 | https://cdn.jsdelivr.net/npm/markdown-it@14.3.3/dist/markdown-it.min.js | `494ba53db1aac9f676317dda7062bd9545b5f0bbe3f12b0ab1ab4f813825cfb0` |

`TestVendoredScriptsMatchTheirRecordedSum` fails when a file's sha256 differs from the one in this table. To update a script, replace the file with the new release's, unmodified, and change its version, source and sha256 here.

[`ts/common/markdown.ts`](../../../ts/common/markdown.ts) is the one script that calls markdown-it, and declares the part of it it calls.
