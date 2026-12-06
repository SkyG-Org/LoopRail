# Migration guides

Each file here is the guide to one breaking spec version, `<version>.md`, which the binary embeds and the generator writes into `docs/LRPS/migrations/`. [LRP-0000](../proposals/0000-spec-proposals.md) sets out what a guide holds.

Every guide has a `## Steps` section, a numbered list. Each line of it holds, in this order:

1. its fix id in backticks, such as `` `schema-from-type` ``, which no other step of the guide has and which the version's migrator names its fix by;
2. its mark in brackets, `(automatic)` or `(by hand)`;
3. a colon, then what to change.

```markdown
1. `spec-version` (automatic): set `[metadata].spec_version` to `"1.0.0"`.
```

`lrp.Migration` holds the steps it reads, and the `lrp` check fails a guide with no `## Steps`, a step with no id, no mark or no colon after its mark, a mark that is neither, or an id used twice.
