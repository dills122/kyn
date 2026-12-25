# Configure Rules

A Kyn config is one YAML file with a format version and a set of rules. Read
[How Kyn works](concepts.md) first if the words *source*, *instance* and *state*
are new to you.

```yaml
version: 3

rules:
  # A changed component needs its existing story touched.
  story-sync:
    match: "src/**/{name}.component.{ts,html}"
    exclude: "src/**/generated/**"
    related: "{dir}/{name}.stories.ts"
    expect: touched
    skipIf: missing
    message: "Component changed but its story did not."
    why: "Reviewers look at the story, so it has to show the current component."

  # A component that has a Figma sidecar raises a flag.
  design-review:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/figma.{name}.json"
    expect: none
    skipIf: absent
    flags: [designReviewRequired]
```

`kyn init` writes a [starter config](presets.md) in this format.

## Where Kyn looks for the config

Without `-c`, Kyn uses the first of these that exists in the working directory
(`--cwd`, by default the current one):

1. `kyn.config.yaml`
2. `kyn.config.yml`
3. `.kyn.yaml`
4. `.kyn.yml`

It does not search parent directories. A `-c` path is relative to `--cwd`.

## The document

| Key | Value |
| --- | --- |
| `version` | Required. The integer `3`. It is the version of the config format, not of Kyn |
| `rules` | Required. A mapping from rule ID to rule, with at least one rule |

There are no other top-level keys. A rule ID starts with an ASCII letter or digit
and continues with letters, digits, `.`, `_` and `-`. Unknown fields and
duplicate IDs are errors, so a misspelled field never weakens a rule in silence.

## Rule fields

Fields that take a list also accept a single string.

| Field | Type and values | Default | Purpose |
| --- | --- | --- | --- |
| `match` | Glob or list of globs | Required | Selects the source files |
| `exclude` | Glob or list of globs, without captures | None | Removes paths from `match` |
| `related` | One path template | Required, unless `expect: none` | Names the related file |
| `excludeRelated` | `true` or `false` | `true` | `false` keeps [related-shaped paths](#related-shaped-paths) as sources. Needs `related` |
| `expect` | One of, or a list of, `touched`, `untouched`, `exists`, `absent`; or `none` | Required | What must be true of the related file |
| `skipIf` | `missing`, `exists` or `absent` | Never skip | Skips the rule because of the related file's state |
| `changeType` | One of, or a list of, `added`, `modified`, `renamed` | All | Applies the rule only when a source changed this way |
| `severity` | `error`, `warn` or `info` | `error`; `info` for `expect: none` | How serious a failure is |
| `message` | Text | Generated on failure | Shown on a failure, and on an informational result |
| `why` | Text | None | The reason for the rule. Shown by `kyn explain` and in SARIF |
| `flags` | Name or list of names | None | Added to the report whenever the rule applies |

## Globs

Paths are relative to `--cwd` and use `/` on every system. Matching is
case-sensitive, and `*` and `?` also match a leading dot.

| Syntax | Matches |
| --- | --- |
| `*` | Zero or more characters within one segment |
| `?` | Exactly one character within a segment |
| `**/` | Zero or more directories: `src/**/x.go` matches `src/x.go` and `src/a/b/x.go` |
| `**` at the end | Everything below the directory: `src/**` matches `src/a`, not `src` itself |
| `{ts,html}` | One of these literal texts. Not captured |
| `{name}` | [A capture](#captures) |

Anything else is rejected when the config loads:

| Rejected | Write instead |
| --- | --- |
| `[ab]`, `[!x]`, or any `[` or `]` | Kyn has no character classes. To match a directory such as `[slug]`, use `?slug?` or `**` |
| `\` | Use `/` between directories. There are no escapes |
| `a**b`, or `**` as part of a segment | `**` must be a whole segment |
| Nested braces, or `*`, `?`, `/` or an empty choice inside `{a,b}` | List literal texts, or write several globs |
| The same choice twice, as in `{ts,ts}` | Write it once |
| `{**pkg}/**` | `packages/{pkg}/**`, which names one level |
| A leading or trailing `/`, an empty segment, `.` or `..` | A path relative to `--cwd` |
| A blank at the edge of a segment or inside braces, as in `{ts, html}` | `{ts,html}` |
| A drive prefix, as in `c:/src/*.go` | A relative path |

### Captures

A name in braces, without a comma, captures the text it matches.

| Capture | Matches |
| --- | --- |
| `{name}` | One or more characters within a single segment |
| `{**name}` | Zero or more whole segments; one or more at the end of a glob. It must be a whole segment, and a glob can have only one |

- A name is made of ASCII letters, digits and `_`, and does not start with a
  digit. You choose it. `dir` is reserved.
- When a glob can match a path in more than one way, the first capture takes as
  much as it can, then the second, and so on. `src/{name}.{kind}.ts` on
  `src/user.profile.component.ts` captures `name=user.profile` and
  `kind=component`.
- `{name}` cannot sit directly next to another capture, `*`, `?` or a
  `{a,b}` choice. Put literal text or a `/` between them.
- A capture cannot have a `**` or a `{**name}` on both sides, as in
  `src/**/{name}/**`.
- Every capture must be used in `related`. Write `*` for a part you do not need.

### Several globs

When `match` is a list, every glob must capture the same names, each of the
same kind: `{x}` in all of them or `{**x}` in all of them. A path that two globs
match must give the same values in both, or
[the run stops](troubleshooting.md#overlapping-globs). Write globs that do not
overlap.

### Exclude

`exclude` uses the same syntax without captures. You do not need it to keep
related files out of `match`: Kyn
[does that already](#related-shaped-paths). An `exclude` glob that is identical to
a `match` glob is rejected; delete that `match` glob instead.

## Related

`related` is a template for exactly one path. It is literal text plus variables:

| Variable | Value |
| --- | --- |
| `{dir}` | The directory of the source; empty at the root of the repository |
| Any captured name | The text that `match` captured |

An empty value disappears together with its slash, so `{dir}/README.md` is
`README.md` at the root.

- The path is relative and has no `.`, `..`, `\`, `*` or `?`. `[` and `]` are
  ordinary characters here.
- `{dir}` and a `{**name}` variable fill a whole segment, and a template can use
  only one of the two. Either can be empty, so a template needs at least one other
  segment: `{dir}` alone is rejected.
- Two variables cannot touch, as in `{a}{b}`.
- A variable used more than once must be the only variable in every segment that
  contains it: `{dir}/{name}/{name}.test.ts` is fine, `{a}-{b}-{a}` is not.

`{**name}` pairs mirrored directory trees:

```yaml
version: 3

rules:
  python-test:
    match: "src/{**pkg}/{name}.py"
    exclude: "**/__init__.py"
    related: "tests/{pkg}/test_{name}.py"
    expect: touched
```

<!-- kyn-run: files="src/app.py src/acme/billing/invoice.py tests/acme/billing/test_invoice.py" -->
```bash
kyn check --files src/app.py,src/acme/billing/invoice.py --dry-run-resolve
```

```text
Input: paths (no removal information)
Changed: 2; removed: 0; dropped: 0
python-test: 2
  acme/billing/invoice: src/acme/billing/invoice.py -> tests/acme/billing/test_invoice.py (exists)
  app: src/app.py -> tests/test_app.py (missing)
```

`tests/{dir}/test_{name}.py` would not work here: `{dir}` includes `src`, so it
would look in `tests/src/acme/billing`.

A template without `{name}` gives one result for several sources. Here every
change in a package shares one changelog:

```yaml
version: 3

rules:
  package-changelog:
    match: "packages/{pkg}/**"
    related: "packages/{pkg}/CHANGELOG.md"
    expect: touched
```

<!-- kyn-run: files="packages/ui/a.ts packages/ui/src/b.ts packages/ui/CHANGELOG.md" exit=1 -->
```bash
kyn check --files packages/ui/a.ts,packages/ui/src/b.ts
```

```text
FAIL
Instance: package-changelog ui
  Status:   fail (severity: error)
  Source:   packages/ui/a.ts
            packages/ui/src/b.ts
  Related:  packages/ui/CHANGELOG.md (exists)
  Expected: touched
  Reason:   not touched
  Message:  package-changelog: packages/ui/CHANGELOG.md was not touched

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

### Related-shaped paths

The natural glob often selects the related file too: `**/{name}.go` also matches
`order_test.go`. So a path that has the **shape** of a rule's own `related`
template is set aside, and is never a source of that rule. No `exclude` is
needed:

```yaml
version: 3

rules:
  go-test:
    match: "**/{name}.go"
    related: "{dir}/{name}_test.go"
    expect: touched
    skipIf: missing
```

<!-- kyn-run: files="order/order.go order/order_test.go" -->
```bash
kyn check --files order/order.go,order/order_test.go
```

```text
PASS
Instances: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Set aside: go-test order/order_test.go
Input: paths (no removal information)
```

The shape is `related` read as a pattern: `{dir}` stands for any directory and
`{name}` for any text within a segment. It does not depend on which other files
changed or exist, so it can also catch a file that is not a related file. With
`related: "{dir}/{name}Test.kt"`, a production class `ABTest.kt` is set aside.
The report always lists these paths. If one is wrong, turn the default off and
exclude the real related files yourself with
[`excludeRelated: false`](troubleshooting.md#a-source-was-set-aside).

A rule that goes the other way, from the test to its source, needs that setting
too:

```yaml
version: 3

rules:
  test-has-source:
    match: "**/{name}_test.go"
    related: "{dir}/{name}.go"
    expect: exists
    excludeRelated: false
```

<!-- kyn-run: files="order/refund_test.go" exit=1 -->
```bash
kyn check --files order/refund_test.go
```

```text
FAIL
Instance: test-has-source order/refund
  Status:   fail (severity: error)
  Source:   order/refund_test.go
  Related:  order/refund.go (missing)
  Expected: exists
  Reason:   does not exist
  Message:  test-has-source: order/refund.go does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

Without `excludeRelated: false` that config does not load, because every path
the glob selects has the shape of `{dir}/{name}.go`.

## Expectations

[How Kyn works](concepts.md#expect) defines the values. How they combine:

- A list means all of them: `expect: [exists, untouched]`.
- `touched` with `untouched`, and `exists` with `absent`, contradict each other
  and are rejected.
- `none` stands alone.
- A rule that could never pass, or never fail, is rejected. For example,
  `expect: touched` with `skipIf: exists` could only fail. The check assumes git or
  `--name-status` input. With a plain path list, `expect: exists` with
  `skipIf: missing` loads but can never fail, and `expect: absent` with
  `skipIf: missing` can never pass.
- `expect: touched` is enough for git and `--name-status` input. A plain path list
  can name a file that is not on disk, and that file counts as touched: there, use
  `[exists, touched]`.
- `expect: untouched` with `skipIf: missing` fails when a change touches a source
  and also edits or deletes the related file. A change to the related file alone
  is not checked, because no source changed: Kyn
  [cannot forbid edits to a file](#what-kyn-cannot-express) by itself. Seeing the
  deletion needs git or `--name-status` input.

## Skipping

[How Kyn works](concepts.md#skipif) has the table of states.

- `skipIf` needs a `related` path.
- `skipIf: absent` is allowed only with `expect: none`. On any other rule it
  would let a change silence the rule by deleting the related file.
- `changeType` looks at the source, not at the related file. The rule applies if
  any source of the instance has a listed type. Plain path lists report every
  path as `modified`.

This rule asks for a test only when a handler is new:

```yaml
version: 3

rules:
  new-handler-has-test:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: exists
    changeType: added
```

<!-- kyn-run: files="internal/order/order_handler.go internal/order/refund_handler.go" exit=1 -->
```bash
printf 'M\tinternal/order/order_handler.go\nA\tinternal/order/refund_handler.go\n' |
  kyn check --stdin --name-status --show-passes
```

```text
FAIL
Instance: new-handler-has-test internal/order/order
  Status:   skipped (severity: error)
  Source:   internal/order/order_handler.go
  Related:  internal/order/order_handler_test.go (missing)
  Reason:   no source has a listed changeType

Instance: new-handler-has-test internal/order/refund
  Status:   fail (severity: error)
  Source:   internal/order/refund_handler.go
  Related:  internal/order/refund_handler_test.go (missing)
  Expected: exists
  Reason:   does not exist
  Message:  new-handler-has-test: internal/order/refund_handler_test.go does not exist

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 1
Input: name-status (removal information: yes)
```

## Informational rules

`expect: none` makes a rule that never fails. It reports `info` and adds its
`flags` for a later step to read. It needs a `message` or `flags`, its severity
is `info`, and `related` is optional:

```yaml
version: 3

rules:
  payments-review:
    match: "internal/payments/**"
    expect: none
    flags: [paymentsReviewRequired]
    message: "Payments code changed."
```

<!-- kyn-run: files="internal/payments/charge.go" -->
```bash
kyn check --files internal/payments/charge.go
```

```text
PASS
Instances: 1 evaluated, 0 passed, 0 failed, 1 info; Skipped: 0
Flags: paymentsReviewRequired
Input: paths (no removal information)
```

The message appears with `--show-passes`, and in JSON unless you
use `--summary-only`.

With a `related` path, `skipIf: absent` raises the flag only while the related
file is there, and `skipIf: exists` only while it is not.

## Share globs

Rules do not refer to each other. To reuse a long `match`, use a YAML anchor.
Merge keys (`<<: *name`) work too, and a field written in the rule wins over a
merged one.

```yaml
version: 3

rules:
  story-sync:
    match: &components
      - "src/**/{name}.component.ts"
      - "lib/**/{name}.component.ts"
    related: "{dir}/{name}.stories.ts"
    expect: touched
  spec-sync:
    match: *components
    related: "{dir}/{name}.spec.ts"
    expect: touched
```

An anchor has to sit inside a rule, because the file has no other place for it.

## Editor setup

A [JSON Schema](schema/v3.json) for version 3 configs gives an editor completion,
descriptions and error marks as you type. With the YAML language server, which
the YAML extension for VS Code and many other editors use, name the schema in a
comment at the top of the config, above `version: 3`:

```yaml
# yaml-language-server: $schema=https://dills122.github.io/kyn/schema/v3.json
```

Or leave the file as it is and map the names in the VS Code `settings.json`:

```json
{
  "yaml.schemas": {
    "https://dills122.github.io/kyn/schema/v3.json": [
      "kyn.config.yaml",
      "kyn.config.yml",
      ".kyn.yaml",
      ".kyn.yml"
    ]
  }
}
```

The schema covers key names and the shape and allowed values of each field. It
does not cover how fields combine, the syntax of globs and `related`, or your
files, so Kyn can still reject a config that the editor accepts:
[check it](#check-a-config) with Kyn too. In one case the editor is stricter:
Kyn reads an unquoted number or `true` as text, as in `message: 42`, and the
schema asks for `"42"`. An editor that does not expand
[merge keys](#share-globs) also marks `<<`, which Kyn accepts.

## Check a config

Kyn checks the whole file before it looks at any path, and stops at the first
problem with exit 2, the line and the rule:

<!-- kyn-run: session=invalid exit=2 -->
```bash
cat > kyn.config.yaml <<'YAML'
version: 3
rules:
  page-test:
    match: "app/[slug]/{name}.tsx"
    related: "{dir}/{name}.test.tsx"
    expect: touched
YAML
kyn check --files app/page.tsx 2>&1
```

```text
invalid config: kyn.config.yaml:4:5: rule "page-test": match: glob "app/[slug]/{name}.tsx": v3 globs have no character classes, and [ ] cannot be written literally; use ? in place of each bracket to match a directory such as [slug]
```

Three problems need a real path, so they appear only when a matching file
changes: overlapping globs, a rule that relates a file to itself, and a related
path that is not a usable file name. To find them early, resolve every tracked
file whenever the config changes:

```bash
git ls-files | kyn check --stdin --dry-run-resolve --fail-on-empty
```

It prints a count for each rule, so a misspelled glob shows up as `0`. Use
`git -c core.quotePath=false ls-files` if the repository has names with
characters outside ASCII.

## What Kyn cannot express

| Limit | Example |
| --- | --- |
| A related path that is a pattern | "A schema change needs *some* new migration"; "a source change needs a `.changeset/*.md`" |
| Following a source across a rename | `order_handler.go` becomes `orders_handler.go`, and `order_handler_test.go` stays. Kyn looks for `orders_handler_test.go`: with `skipIf: missing` the rule is skipped, without it the rule fails |
| Rules triggered by a deletion | "Delete the handler, delete its test". A removed file is never a source |
| One of several related paths | "The story or the spec changed". Two rules each check their own path |
| Testing one path to decide about another | "If a Figma sidecar exists, the story must change". `skipIf` reads the rule's own related file |
| Forbidding edits with no related file | "Files under `db/migrations/` never change". A file is never related to itself |
| A capture limited to some texts | `{suffix}` that is only `ts` or `tsx`. Write one rule per extension |
| Another variable beside a repeated one | `related: "docs/{a}-{b}-{a}.md"` |
| Guaranteeing one failure per related file | With `docs/{a}-{b}.md`, two different sources can lead to the same path. Kyn reports both |

Kyn also does not notice these, so check them yourself:

- An `exclude` that removes everything `match` selects. The rule appears under
  `Without instances:`.
- A `related` that names a directory. It exists, but only files are ever touched.
- A stale or generated file in the working tree. It counts as existing.
- Names that differ only in case, on a file system that ignores case.
  `docs/Readme.md` finds `README.md` there, but is never touched.

More complete rules are in [Patterns](recipes/patterns.md).
