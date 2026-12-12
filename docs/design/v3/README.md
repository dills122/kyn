# v3 configuration design

Final design for the v3, rule-centric configuration format. Only the matcher is
built (`internal/glob`); nothing else is implemented, and nothing here changes
shipped behavior.

```yaml
version: 3

rules:
  handler-test:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
    skipIf: missing
```

> When a handler changes, its test is expected to be touched in the same change.
> `{name}` is whatever `match` captures and `{dir}` is the handler's directory;
> every capture must be used in `related`. Handlers with no test are skipped
> (`skipIf: missing`); a deleted test still fails. The handler's own test files
> are never treated as handlers.

Start with the grammar. Each document describes the current design only; how it
got here is in the notes.

| Document | Contents |
| --- | --- |
| [`04-grammar.md`](04-grammar.md) | The format: fields, captures, the related shape, validation, limits |
| [`02-semantics.md`](02-semantics.md) | What Kyn observes, the three related-path states, `skipIf`, `expect`, input modes |
| [`03-instances-and-reports.md`](03-instances-and-reports.md) | Instances, names, ordering, report fields, skipped results, headline |
| [`06-cutover.md`](06-cutover.md) | Removing v1/v2: measured inventory, presets, order of work |
| [`07-conformance.md`](07-conformance.md) | The suite that proves an implementation matches |
| [`notes.md`](notes.md) | Measured v2 behavior (OS1 to OS16), decisions that shaped the specs, review history |
