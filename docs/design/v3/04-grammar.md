# v3 grammar

Status: final. This is the contract an implementation is built and tested
against; the history of how it got here is in [`notes.md`](notes.md). It is
implemented; the CLI reads this format.

The goal is a config a developer can read aloud: *when files like this change,
that file is expected to be touched too.*

## The common rule

```yaml
version: 3

rules:
  handler-test:
    match: "internal/**/{name}_handler.go"
    related: "{dir}/{name}_handler_test.go"
    expect: touched
    skipIf: missing
```

> When a handler changes, its test is expected to be touched in the same
> change. Handlers that have no test yet are skipped.

Drop `skipIf` and the rule is strict: in git mode and `--name-status` input,
every changed handler must have a test, and it must be touched. (A plain path
list cannot tell a deleted file from one that never existed; there, strict
presence needs `expect: [exists, touched]`, see
[`02-semantics.md`](02-semantics.md) §6.)

Checks follow the **source's current path**. If a change renames
`order_handler.go` to `orders_handler.go`, the rule looks for
`orders_handler_test.go`; with `skipIf: missing` a rename that leaves the old
test behind is skipped, not failed. That is a stated limit (below).

## The document

A config is a YAML mapping with exactly two top-level keys.

| Key | Rule |
| --- | --- |
| `version` | required; must be the integer `3`. It is read **before** anything else in the file is decoded, so a v2 file (whose `rules` is a list) gets the version message, not a shape error. Any other value, including the string `"3"`, a float or an absent key, is an error naming the version this binary reads (`this kyn reads config version 3; the file says 2`) and, for a lower one, saying to run a kyn release that reads it |
| `rules` | required; a non-empty mapping. Absent, `null`, `{}`, a list or a scalar is an error, so a file holding only `version: 3` is rejected instead of passing with nothing checked |

The version message shows the value as the YAML scalar is written in the file
(`the file says 3.0`, `the file says "3"`), and says `the file has no version`
when the key is absent.

Any other top-level key is an error. A rule ID, the key under `rules`, matches
`[A-Za-z0-9][A-Za-z0-9._-]*`: it is printed in reports, sorted byte-wise, and
used in SARIF, so it carries no spaces or control characters. Duplicate IDs are
rejected by the decoder (rule 1).

## Fields

| Field | Required | Default | Meaning |
| --- | --- | --- | --- |
| `match` | yes | | Glob, or list of globs, selecting source files. May bind variables |
| `exclude` | no | | Glob, or list, removed from `match`. No variables. The rule's own related files are removed without it (see Related-shaped paths) |
| `excludeRelated` | no | `true` | `false` stops the rule setting aside paths that have the shape of its own `related` (see Related-shaped paths). For reverse rules |
| `related` | yes, unless `expect: none` | | Path template for the related file |
| `expect` | yes | | What must be true of the related file |
| `skipIf` | no | never skip | Skip the rule based on the state of the related file: `missing`, `exists`, or (informational rules only) `absent` |
| `changeType` | no | all | Apply only when a matched **source** file was `added`, `modified` or `renamed`. It filters the source, not the related file |
| `severity` | no | `error`; `info` when `expect: none` | `info`, `warn` or `error` |
| `message` | no | generated on failure | Shown when the rule fails, and on an informational result |
| `why` | no | | Why the rule exists. Carried to SARIF `fullDescription` and `explain` |
| `flags` | no | | Names added to the report's `flags` list whenever the rule applies |

Rule IDs are the mapping keys under `rules`. Every list-valued field also
accepts a single string.

## Matching

Paths are slash-normalized and relative to `--cwd`. Matching is case-sensitive
and works on Unicode code points: `?` is one code point, "longest" counts code
points, and nothing is normalized, so a name in NFD form does not match an NFC
glob. `*` and `?` match a leading dot.

A **blank character** is a Unicode `White_Space` character or a control character
(category Cc). The byte order mark is rejected anywhere, separately. **One predicate** is used for globs, `related` templates, input
paths and resolved related paths, and everything else says "clean path" and
points here. A path is **clean** when it is non-empty valid UTF-8, relative, has
no empty, `.` or `..` segment, no `\`, no control character or byte order mark
anywhere, no segment that begins or ends with a blank character, and no first
segment that begins with an ASCII letter and a colon. Interior spaces are
fine, so `my file.go` is a legal name, and so are names with format characters
(zero-width joiners in an emoji sequence, a tag-sequence flag, a trailing
right-to-left mark): format characters (Unicode Cf) are **not** blank. Globs and templates additionally allow no blank character
inside `{}`, and a glob's first segment may not begin with an ASCII letter and a
colon, since no clean path can match it.

Only `White_Space` and Cc are detected, so a character that merely looks blank is
accepted: a zero-width space or joiner, U+2800 (Braille blank), U+3164, U+115F,
U+034F, a lone U+FE0F. They are ordinary characters: a glob with one pasted at
a segment edge matches only paths with that same character there, so it never
matches what was meant, and one pasted inside `{}` makes an invalid capture name
(rule 2). That is a known limit, chosen over rejecting real file names that end
in a format character (a tag-sequence flag, a right-to-left mark). `White_Space` is taken from the Unicode version of the Go release that
builds Kyn, which a conformance suite must pin. Paths read from `--files-from` and `--files`
additionally may not be in git's quoted form (a leading `"`); git mode reads paths
with quoting disabled, so there a leading `"` is part of a real name.

Paths the user supplies are first repaired in two ways and then checked before
any matching ([`02-semantics.md`](02-semantics.md) §6): a form that cannot name
a file under `--cwd` (empty, absolute, including a Windows drive or UNC path on a
Windows build, a `.`/`..` or empty segment) is rejected, and so is a path that is
not clean **and not on disk** (a typed `src\a.go` off Windows, a padded line),
because it cannot be a real file and would otherwise match nothing in silence.
After that, the predicate runs on a changed path that a rule's `match` selects as
a source and on every resolved related path (rule 11). A changed path that is on
disk, is not clean, and that no rule matches (a tracked `Q: and A.md`) is never
evaluated and is not checked. A path that is only **removed** (a `D` path or a
rename source) is a state key and is never matched, so it is exempt, and the
change that renames a bad name away passes.

A matched source that is not clean stops the run, naming the path: exit 3 when
git printed it (git mode), exit 2 when the user supplied it. A resolved related
path that is not clean is rule 11, exit 2 in every mode.

Every rule below is checked when the config loads, except the three marked
resolve-time.

### Globs

v3 has its own small glob dialect. It is not the matcher v2 uses (doublestar),
and it does not inherit that matcher's extra syntax: anything outside the table
is rejected at load, by name, instead of silently never matching.

| Syntax | Matches |
| --- | --- |
| `*` | zero or more characters within one path segment |
| `?` | exactly one character within a segment |
| `**` as a whole segment, not last | zero or more directories: `src/**/x.go` matches `src/x.go` and `src/a/b/x.go` |
| `**` as the last segment | one or more segments below the directory: `src/**` matches `src/a`, not `src` |
| `{a,b}` | alternation of literal text, not captured |

A glob is relative and made of non-empty segments. These are rejected:

| Rejected | Why it matters |
| --- | --- |
| `[ab]`, `[!x]`, and any other `[` or `]` | v2 treated them as character classes. v3 has none, and silently reading `[` as a literal would change what a ported glob matches. The error says how to match a bracketed directory (below) |
| `\` escapes | the same |
| nested braces, or `*`, `?`, `/` or an empty alternative inside `{a,b}` | alternatives are literal text so that alternation cannot decide a binding |
| a repeated alternative (`{a,a}`) | it adds nothing, and each copy doubles the work of an enumerating matcher |
| `**` that is not a whole segment (`a**b`) | doublestar reads it as `*` and does not cross a `/`. Requiring a whole segment leaves one meaning |
| `{**name}` directly followed by `**` (`packages/{**pkg}/**`) | the greedy capture always takes every directory and the `**` nothing, so `pkg` is the source's whole directory. The message suggests `packages/{pkg}/**` or `packages/{scope}/{pkg}/**` |
| a leading `/`, a trailing `/`, an empty segment, a `.` or `..` segment, or an alternative that can make one (`{..,a}`, `{.,a}`) | a glob names repository-relative paths |
| a blank character at the edge of a segment or inside `{}` (`{ts, html}` is the likely typo: the alternative would be `" html"`), or a control character or BOM anywhere | it can never match what was meant |
| a first segment that begins with an ASCII letter and a colon (`c:{n}.go`, `c:/{n}`, `c:*`) | a drive prefix; no clean path can match it |
| a `/` inside `{}`, or `*` in a `{**x,a}` | alternatives and capture names cannot hold a separator or a wildcard |
| an unmatched `{` or `}`, or invalid UTF-8 | |

There is no way to write a literal `{`, `}`, `[`, `]` or `\` in a glob in v3.0.
Paths that contain them still match through wildcards, and bracketed route
directories (Next.js `app/[slug]/`, SvelteKit `routes/[id]/`) are common enough
that the rejection message spells out the way: `**` covers them
(`app/**/{name}.tsx`), and `?` stands for one bracket when the directory must be
named (`app/?slug?/page.tsx`). The `?` form is approximate: it also matches
`app/xslugx/page.tsx`. `{dir}` and captures carry brackets through to
`related` unchanged, and `related` itself may contain them.

```text
rule "page-test": match: glob "app/[slug]/page.tsx": v3 globs have no character
classes, and [ ] cannot be written literally; use ? in place of each bracket to
match a directory such as [slug]
```

No
configuration in this repository uses any rejected form (the four presets, the
recipes, `docs/site/`, `testdata/`, `e2e/projects/`), and v2's matcher also let
`src/**` match a file named `src`, which v3 does not.

### Captures

A brace group **without a comma** is a capture.

| Syntax | Matches | Notes |
| --- | --- | --- |
| `{name}` | one or more characters within a single segment, including a leading dot | See binding below |
| `{**name}` | zero or more whole path segments | Must be the whole segment. Captured without the surrounding slashes; zero segments captures the empty string. A **trailing** `{**name}` matches one or more segments, since a path must end in a file |
| `{dir}` | built in, used in `related` only: the directory of the matched source | Empty at the repository root. Cannot be captured |

A capture name is ASCII letters, digits and underscore, not starting with a digit.

```yaml
story-sync:
  match: "src/**/{name}.component.{ts,html}"
  related: "{dir}/{name}.stories.ts"
```

`button.component.ts` and `button.component.html` both bind `name=button`, so
they are one instance demanding one story.

**Binding.** A glob can sometimes match one path in several ways. The binding is
the way whose captures are **longest**, comparing the first capture first, then
the second, and so on. Nothing else has a preference: `*`, `**` and the choice of
alternative do not influence which way is chosen, and the order of alternatives
and of globs never matters. In `src/{name}.{kind}.ts`, the path
`user.profile.component.ts` binds `name=user.profile` and `kind=component`,
because a longer `name` wins.

That is deterministic only if no two ways tie on every length while binding
different values, and a tie needs a capture that can slide: `src/**/{n}/**` on
`src/auth/user/a.ts` could bind `n=auth` or `n=user`, both four characters.
Sliding also makes the binding depend on directory-name length, so renaming an
unrelated directory could move a file to another instance. A capture, `{name}` or
`{**name}`, therefore **may not have `**` or `{**name}` on both sides of it** in
one glob; the glob is rejected, naming the capture. `src/**/{n}.go` and
`src/{**pkg}/{name}.py` are fine. The rule is deliberately a little wider than the
ties it prevents: `src/{**pkg}/{name}/**` and `src/**/{name}/{**rest}` do not tie
(the longer capture wins) but would still bind on name length, and are rejected
for that stability reason. With the rule the comparison is total. A throwaway
simulator checked that by generating random globs, keeping the accepted ones, and
looking for a path with two longest parses that bind different values: two million
globs tried, about one million accepted, none found, and thousands found with the
rule removed. It is in the history of PR #50, not in the tree. The checked-in
`TestBindingIsTotal` and an independent fuzz in the round-2 review (55,511
accepted globs with repeated and overlapping alternatives, three captures) found
none either.

A named capture is greedy and `*` is not a capture, so they behave differently
where they meet: `src/*-{n}.go` binds `n=b-c` on `a-b-c.go`, while
`src/{m}-{n}.go` binds `m=a-b`, `n=c`.

To keep the rule easy to predict, a `{name}` capture must be bordered by literal
text, a `/`, or an end of the glob. It may not touch another capture, `*`, `?` or
an alternation. `src/*{n}.go` is rejected; in a regular-expression matcher it
would bind `n=c` on `src/abc.go`, which no one means.

The longest-first rule is the **definition**, and a reference matcher implements it by
enumerating every parse. An implementation can use any algorithm that returns
the same bindings; the layer 0 conformance cases check that
([`07-conformance.md`](07-conformance.md)).

`{**name}` is what makes mirrored trees expressible, which v2 could not do. It
matches zero segments, so top-level files are covered:

```yaml
py-test:
  match: "src/{**pkg}/{name}.py"
  related: "tests/{pkg}/test_{name}.py"
```

`src/acme/billing/invoice.py` binds `pkg=acme/billing`; `src/app.py` binds
`pkg=` and resolves to `tests/test_app.py`, because empty segments are removed
when the path is built.

### Several globs in one rule

Every glob in a rule binds the **same set of capture names, each of the same
kind**: a name is `{x}` in every glob or `{**x}` in every glob, never one of each.
A source path that matches more than one glob must bind them to the same values. If it does not,
the config is rejected at resolve time, naming the path. Order never decides a
binding or a result, so reordering the list cannot change a policy; the only
place the authored order shows is the rule 9 message, which names the globs as
written.

```yaml
match: ["internal/**/{name}_{handler,service}.go", "internal/**/{name}.go"]
```

This is rejected the first time `order_handler.go` changes: the first glob binds
`name=order`, the second binds `name=order_handler`. Write globs that do not
overlap.

### Exclude

`exclude` globs contain no captures and use the same dialect. They remove paths
from `match`. An `exclude` identical to a `match` glob is rejected as pointless:
delete that match glob instead.

### Related-shaped paths are not sources

The natural way to write a rule has a `match` that also selects the related
file: `src/**/{name}.ts` selects `button.spec.ts`, `**/{name}.go` selects
`order_test.go`, `packages/{pkg}/**` selects the package's `CHANGELOG.md`. Read
literally, the spec would then demand `button.spec.spec.ts`.

So, by default, a path that has the **shape** of a rule's `related` template is
never a source of that rule. No `exclude` is needed:

```yaml
go-test:
  match: "**/{name}.go"
  related: "{dir}/{name}_test.go"
  expect: touched
  skipIf: missing
```

The shape is the template read as a pattern, and nothing else decides it:

| In `related` | Reads as |
| --- | --- |
| literal text | itself |
| `{dir}` or a `{**name}` variable (always a whole segment) | zero or more whole segments |
| a `{name}` variable | one or more characters within a segment |
| a variable used more than once | the same text at every use |

| Rule | Related-shaped, so not a source |
| --- | --- |
| `src/**/{name}.ts` with `{dir}/{name}.spec.ts` | any `<stem>.spec.ts` with a non-empty stem, at any depth (`a.b.spec.ts` too; `.spec.ts` alone is a source) |
| `**/{name}.go` with `{dir}/{name}_test.go` | any `<stem>_test.go` with a non-empty stem |
| `packages/{pkg}/**` with `packages/{pkg}/CHANGELOG.md` | `packages/ui/CHANGELOG.md`, not `packages/ui/docs/CHANGELOG.md` |
| `**` with `CHANGELOG.md` | `CHANGELOG.md` at the root only |
| `src/{**pkg}/{name}.py` with `tests/{pkg}/test_{name}.py` | nothing under `src/`; the two trees do not overlap |
| `src/{n}.ts` with `src/{n}-{n}.ts` | `src/a-a.ts`, not `src/a-b.ts` |

The shape ignores which other files changed and what exists on disk: `{dir}`
reads as "any directory", not "the directory of some changed source". That makes
the test a property of the path and the rule alone. Every path `related` can
resolve to has the shape, so **a rule's related file is never its own source**,
and with the default there is no resolve-time error for it.

The shape applies only to the rule that owns the template. A `*_test.go` file is
still a source of any other rule whose `match` selects it.

**The shape can remove more than the related files**, and the removal is always
reported. A production class `src/exp/ABTest.kt` has the shape of
`src/{pkg}/{name}Test.kt`, so under that rule it is set aside even when no
`AB.kt` exists. Every `check` report lists the paths each rule set aside
(`setAside` in JSON, a `Set aside:` line in text, see
[`03-instances-and-reports.md`](03-instances-and-reports.md) §8), and
`--dry-run-resolve` and `explain` name the rule and template. When that is not
what the author meant, `exclude` the related files explicitly and set
`excludeRelated: false`.

**A glob that can only select related-shaped paths is rejected at load**
(rule 3), naming the glob, because it could never contribute a source. That
catches the self-reference (`match: "db/{name}.sql"` with
`related: "{dir}/{name}.sql"` or the same text, whose message names the
forbid-edits limit) and the reverse rule written without the opt-out:

```text
rule "test-source": match glob "**/{name}_test.go": every path it selects has the
shape of related "{dir}/{name}.go", so it can never select a source; to relate
a file to a path of the same shape, set excludeRelated: false
```

#### Reverse rules: `excludeRelated: false`

```yaml
test-source:
  match: "**/{name}_test.go"
  related: "{dir}/{name}.go"
  expect: exists
  excludeRelated: false
```

With `excludeRelated: false` nothing is set aside, so `src/a_test.go` is a source
and requires `src/a.go`. The author handles any overlap with `exclude`. The rule
still may not relate a file to itself: a glob whose every path would resolve to
itself is rejected at load (rule 3, `match: "**/{name}.go"` with
`related: "{dir}/{name}.go"`), and an instance whose resolved related path is one
of its own sources stops the run (rule 10).

### `related`

A template for exactly one path:

- valid UTF-8, non-empty, relative, not ending in `/`, with no empty segment
  (`a//b`), no `.` or `..` segment, no `\` and
  no wildcard (`*` or `?`). `[` and `]` are ordinary characters here, so a
  template can name a file under a bracketed directory such as `app/[slug]/`;
- a clean path once its variables are resolved: the same blank-character and
  drive-prefix rules apply to the text (see Matching), and no `{}` holds a blank;
- `{dir}` and a `{**name}` capture fill a whole segment, because either can be
  empty: `{dir}.md` would become `.md` at the root and is rejected. A template
  made only of such variables is rejected too, since it could resolve to nothing;
- variables are `{dir}` and the names `match` captures, nothing else, and two
  variables may not touch (`{a}{b}`);
- at most one distinct variable that can contain `/`: `{dir}` or the `{**name}`
  capture;
- every capture must be used;
- a variable used more than once is the only variable in every segment that
  contains it: `{n}-{n}.ts` and `{dir}/{name}/{name}.test.ts` are accepted,
  `{a}-{b}-{a}` is rejected. The related shape has to find one value that every
  use repeats, and another variable beside a repeated one lets that search grow
  with the cube of the path length: `{dir}/{a}-{b}-{c}-{b}-{a}.ts` took seconds
  on one 1,000-character path.

Resolution substitutes every variable **in one pass**, so a captured value is
never scanned for variables, then drops empty segments, so an empty `{dir}` or
`{**name}` leaves no stray slash and the result is never absolute. Only an empty
*value* is dropped this way: a `//` written in the template is rejected at load,
not quietly collapsed. The resolved
path must be non-empty, have no `.` or `..` segment, contain no `\`, and not
start with a Windows drive, meaning a first segment that begins with an ASCII
letter and a colon. The resolved path must be a clean path (the definition under
Matching above), and input paths pass the same check
([`02-semantics.md`](02-semantics.md) §6). A captured value can be `..` (a file named
`..x.go` matched by `{n}x.go`), and without this check `{n}/{n}/x.txt` would
resolve outside `--cwd`. The check is run-level: one such file name stops the
whole run with exit 2 rather than one instance. Rules 9 and 10 also stop the
whole run.

A `related` with no variables is a fixed path. If `match` selects it, it is
related-shaped and is simply not a source: `match: "**"` with
`related: "CHANGELOG.md"` is a legal rule. (`match: "CHANGELOG.md"` with the
same `related` is rejected: that glob can select nothing else.)

## `expect`

| Value | True when the related path |
| --- | --- |
| `touched` | is part of this change (added, modified, or a rename destination) |
| `untouched` | is unaffected by this change: not touched, and not removed by it |
| `exists` | is in state `exists`: present in the working tree and not removed by this change |
| `absent` | is in state `removed` or `missing`: not there after this change |
| `none` | no assertion; the rule is informational |

A list is AND-combined. Kyn observes paths, never content: `touched` means the
path is in the change, not that its content is correct.

`absent` is deliberately not called `missing`. `missing` is one of the three
states and is what `skipIf: missing` tests: never there. `absent` covers two
states, `missing` and `removed`: not there now, however that came about. `exists`
is the only `expect` value that is also a state name; `absent` names the
negative existence assertion, which is wider than the `missing` state.

Plain `expect: touched` is the form to reach for. `[exists, touched]` differs
from it only in plain-path input, where a listed file need not be on disk, so it
is rarely needed.

## `skipIf`

The related file is in one of three states: `exists`, `missing`, or `removed`
(it was deleted or renamed away by this change; see
[`02-semantics.md`](02-semantics.md)).

| `skipIf` | The rule is skipped when the related file is |
| --- | --- |
| `missing` | `missing`: it was not there before and is not there now |
| `exists` | `exists` |
| `absent` | `missing` or `removed`. Allowed only with `expect: none` (rule 6) |

**A removal never causes a rule that asserts anything to be skipped.** A
`removed` file is neither "missing" nor "exists" for `skipIf`, so a rule with a
real `expect` applies under both values. That is what stops a rule being
silenced, in the same change, by deleting the file it protects. `skipIf: removed`
does not exist, and `skipIf: absent` on such a rule is rejected with a message
saying so.

`skipIf: exists` is for the inverse rule: act only when the related file is not
there. With `expect: untouched` it reads "do not delete or rename away the
related file", because the only remaining state where it can fail is
`removed`.

```yaml
needs-story:
  match: "src/**/{name}.component.ts"
  related: "{dir}/{name}.stories.ts"
  expect: none
  skipIf: exists
  flags: [needsStory]
```

`skipIf: absent` is for a flag that must mean "the file is there now": an
informational rule cannot silence anything by skipping, so it may also skip on a
removal.

```yaml
design-review-signal:
  match: "src/**/{name}.component.{ts,html}"
  related: "{dir}/figma.{name}.json"
  expect: none
  skipIf: absent
  flags: [designReviewRequired]
  message: "A component with a Figma sidecar changed."
```

Skipped results are reported; see
[`03-instances-and-reports.md`](03-instances-and-reports.md).

The protection is same-change only. If a test was deleted in an earlier change,
it is `missing` now and `skipIf: missing` skips; renaming the source away from its
test is skipped the same way (the check follows the new source path). A team
that wants every handler to have a test always should omit `skipIf`.

## Informational rules

`expect: none` makes a rule informational: it never fails, reports status
`info`, and adds its `flags`.

```yaml
payments-review:
  match: "internal/payments/**"
  expect: none
  flags: [paymentsReviewRequired]
  message: "Payments code changed."
```

`related` is optional here, because "this code was touched" needs no second
file. `expect` stays required so a rule cannot become informational by losing a
line. `none` reads as "no assertion", not "expect no such file".

## Validation

All of these fail with exit 2 and name the rule and the field. Rule 1 errors
come from the decoder and are reported before any other rule, so a misspelled
key (`relatd:`) is named as unknown rather than reported as a missing
`related`.

**Message format.** Every validation error is one line on stderr:
`invalid config: <config path relative to --cwd>:<line>:<column>: rule "<id>": <field>: <text>`.
`<line>:<column>` are those of the field's YAML key. An absent document-level
key (`version`, `rules`) reports `1:1`; an absent rule field reports the
position of the rule's ID key. The `<field>: ` prefix is omitted when the text
already begins with the field name followed by a space or a colon
(`rule "r": skipIf: absent is allowed only with ...`, not
`skipIf: skipIf: absent ...`). Document-level errors (`version`, `rules`,
top-level keys, bad and duplicate rule IDs) omit `rule "<id>": `, use the key's
position, and the version error has no `<field>: ` prefix at all. A bad or
duplicate rule ID uses field `rules` and the position of the offending rule-ID
key. Rule 3's coverage and self errors and rule 9 use field `match` at the
`match` key; rules 10 and 11 use field `related` at the `related` key; rule 7
errors use field `expect`. Rule 7 names its gate as `skipIf: <value>`, or
`no skipIf` when there is none, and writes `<expect>` as
the YAML flow list in canonical order (`[exists, touched]`), or the bare value
when there is one:

- never passes: `expect <expect> can never pass with <gate>, so the rule could only fail; change expect or skipIf`
- never fails: `expect <expect> can never fail with <gate>, so it checks nothing; use expect: none with flags to report without failing`
- rule 6, `skipIf: absent` on an asserting rule (field `skipIf`, so the prefix is omitted): `skipIf: absent is allowed only with expect: none; a removal never skips a rule that asserts something`
- rule 3, a repeated variable beside another (field `related`, so the prefix is omitted): `related "<template>": {<repeated>} is used more than once, so it must be the only variable in every segment that contains it, and segment "<segment>" also holds {<other>}`. When several segments offend, `<segment>` is the first of them from the left; `<repeated>` is the first variable in that segment, in order of appearance, that `related` uses more than once, and `<other>` is the first variable in it that is not `<repeated>`

The example messages elsewhere in this document show only the tail after
`invalid config: <path>:<line>:<column>: `, wrapped for reading; the real
message is that one line.

### At load

| # | Rule |
| --- | --- |
| 1 | Unknown fields are rejected, and so are duplicate rule IDs, by the YAML decoder with line numbers |
| 2 | `match` has at least one glob, and every `match` and `exclude` glob is in the dialect above: nothing from the rejected table, `**` only as a whole segment, alternatives literal, non-empty and unable to spell `.` or `..`, no alternative repeated. Captures: valid names, unique within a glob, not `dir`; `{**name}` fills a whole segment, at most one per glob; a `{name}` capture does not touch another capture, `*`, `?` or an alternation; no capture has `**` or `{**name}` on both sides; no `{**name}` directly followed by `**`; no captures in `exclude`; an `exclude` is not identical to a `match` glob |
| 3 | Every glob binds the same capture names, each of the same kind (`{x}` or `{**x}`). `related` is valid UTF-8, non-empty and relative, has no empty or `.`/`..` segment, `\`, trailing `/` or wildcard (`*`, `?`), uses only `{dir}` and captured names, has no two adjacent variables, and uses at most one distinct variable that can contain `/`, and gives `{dir}` and `{**name}` a whole segment each with at least one other segment present. A variable used more than once is the only variable in every segment that contains it. **No `match` glob may be unable to contribute a source:** with the default `excludeRelated: true`, a glob every path of which is related-shaped is rejected; with `excludeRelated: false`, a glob every path of which resolves to itself is rejected. Both messages name the glob and the template. The first names `excludeRelated: false`, unless every path of the glob would also resolve to itself (`db/{name}.sql` with `{dir}/{name}.sql`); then, like the second, it names the forbid-edits limit, since the opt-out cannot help. A list-valued `related` is an error saying `related` names exactly one path and that either-or rules are a stated limit |
| 4 | Every capture is used in `related`; a rule with no `related` therefore has no captures. This also catches `{ts}` written where `{ts,html}` was meant. A `related` that uses `{name}`, `{base}`, `{ext}` or `{file}` without `match` capturing it gets a message saying v3 variables come from `match` (`for example src/**/{name}.component.ts captures name`); a `{}` holding a blank is reported as whitespace inside `{}` |
| 5 | `expect` is required with valid values. `none` stands alone. `touched` with `untouched`, and `exists` with `absent`, contradict and are rejected. `expect: missing` is rejected with a message saying to write `absent` |
| 6 | `related` is required unless `expect: none`. `skipIf` requires `related`. `skipIf` and `changeType` take only their listed values. `skipIf: absent` requires `expect: none`; on any other rule the message says a removal never skips an assertion. `skipIf: removed` is rejected with the same message. `excludeRelated` requires `related` |
| 7 | The rule must be able to pass and able to fail in a state that can really occur, unless it is informational. Kyn enumerates the four reachable (state, touched) pairs of [`02-semantics.md`](02-semantics.md) §4, drops the pairs `skipIf` skips, and rejects a rule whose `expect` is false on every remaining pair (it can never pass) or true on every remaining pair (it can never fail). `expect: none` is exempt: it is true on every pair by design. Examples: `skipIf: exists` with `exists` or `touched` (never passes) or with `absent` (never fails; use `none` with `flags`); `skipIf: missing` with `[touched, absent]` or `[untouched, absent]` (never passes); an unconditional `[touched, absent]` (never passes). In plain modes nothing is `removed` and a listed related file need not be on disk, so two accepted combinations are vacuous there: `skipIf: missing` with `expect: absent` can never pass, and `skipIf: missing` with `expect: exists` can never fail. Git mode needs both, so they are not rejected |
| 8 | `expect: none` requires `severity: info` and at least one of `message` or `flags` |

### At resolve time

These need a concrete path, so they fire only when a matching file changes. They
run for **every instance, before `changeType` or `skipIf` can skip it**, so a
skipped instance cannot hide a broken rule.

| # | Rule |
| --- | --- |
| 9 | A path matching two `match` globs with different bindings is an error |
| 10 | With `excludeRelated: false`, an instance whose resolved `related` path is one of its own sources is an error. (With the default the shape makes it impossible.) |
| 11 | A resolved `related` path that is not a clean path (defined under Matching) is an error |

All three stop the whole run with exit 2. For each changed path and rule the
order is fixed, so the first error reported is stable: the related shape sets
the path aside and `exclude` removes it first (neither reaches any later step);
then every `match` glob is tried; a path some glob matches must be clean (exit 3
from git, 2 when supplied, see Matching); then rule 9 compares the bindings;
then the instance is grouped and resolved (rules 10 and 11); and only then do
`changeType`, `skipIf` and `expect` run.

The rule 9 message names the path, both globs and what each bound, in the order
the globs are written:

```text
rule "go-test": match: "internal/order_handler.go" matches two match globs with
different bindings: "internal/**/{name}_{handler,service}.go" binds name=order,
"internal/**/{name}.go" binds name=order_handler; make the globs not overlap
```

Because 9 to 11 depend on which files change, a config can load cleanly and fail
on someone's unrelated change. To exercise them against every existing tracked
path before that happens, resolve all of them (run it in CI on pull requests
that change the config):

```bash
git ls-files | kyn check --stdin --dry-run-resolve --fail-on-empty
```

This samples the **tracked paths that are on disk today**: plain input drops
listed sources that are not on disk, and no related path is ever listed as
removed. It cannot know a source file someone will add tomorrow, so it narrows
the risk rather than removing it. `--fail-on-empty` makes a run that resolved
nothing fail (exit 1), which is what happens when git runs in another directory
than `--cwd`. It is a global guard, so the preview also prints a count for every
rule, zeros included (`03` §9): a misspelled rule shows as `0` while another rule
matches. Git still quotes a non-ASCII name in `ls-files` output unless run with
`-c core.quotePath=false`, and quotes a name containing a tab, a newline, `"` or
`\` regardless; those lines are rejected by name, not skipped, so the run stops
and tells you. Use `git -c core.quotePath=false ls-files` in a repository with
non-ASCII names.

### Always

Rule IDs are processed in sorted order, and the set-valued fields (`exclude`,
`expect`, `changeType`, `flags`) are deduplicated and sorted, so the first error
reported is stable. Duplicates are not errors. `match` keeps its authored order
for messages only; no binding or result depends on it. OS7 measured the
current code reporting three different errors across thirty identical runs.

## Sharing globs

There is no `patterns` block and no rule-to-rule reference. Two rules over the
same sources repeat the `match` line, which with captures is one line.

If a long glob list must be shared, YAML anchors already work through Kyn's
strict loader (OS15):

```yaml
rules:
  story-sync:
    match: &components ["src/**/{name}.component.ts", "lib/**/{name}.component.ts"]
    related: "{dir}/{name}.stories.ts"
    expect: touched
  spec-sync:
    match: *components
    related: "{dir}/{name}.spec.ts"
    expect: touched
```

Merge keys (`<<: *defaults`) work too, and a key written in the rule overrides a
merged one.

## What v3 cannot express

Limits found so far, by the reviews recorded in [`notes.md`](notes.md) and the
author's scenarios. The list has been wrong before, so it is not claimed to be
complete. None is used by a
configuration in this repository (four presets, three recipes,
`docs/site/config.md`, `docs/site/concepts.md`, `testdata/`, `e2e/projects/`).
Glob constructs v3 rejects are listed under Globs, not here.

| Limit | Example | Why |
| --- | --- | --- |
| Atomic multi-path rules | v2 `if.kinExists: [story, spec]` with `assert.kinChanged: [story, spec]`, skipped as one unit | One `related` per rule; two rules evaluate independently |
| Gating on one path, asserting on another | v2 `if.kinExists: [figma]` with `assert.kinChanged: [story]` | `skipIf` reads the rule's own `related` |
| A related path that is a glob | "a schema change needs *some* new migration"; "a source change needs a `.changeset/*.md`" | `related` names exactly one path |
| Another variable beside a repeated one | `related: "docs/{a}-{b}-{a}.md"` | A variable used more than once must be the only variable in every segment that contains it (rule 3), which keeps the cost of the related shape bounded on long supplied paths. It can be relaxed later without breaking a config |
| A capture limited to alternatives | v2 `{ext}` over `*.test.{ts,tsx}`; v3 writes one rule per extension | Alternation inside braces is not captured |
| Guaranteeing one failure per related file | `related: "docs/{a}-{b}.md"` over `src/{a}_{b}.go`: `x-y_z.go` and `x_y-z.go` are different instances demanding the same `docs/x-y-z.md` | Instances are keyed on variable values, and distinct values can resolve to one path when literal text between variables can also occur inside them. Rare, and reported as two failures, not hidden. |
| Forbidding edits with no related path | "files under `db/migrations/` must never be modified" | `expect: untouched` needs a related path, and a path is never related to itself: a glob that can only select its own related path is rejected at load (rule 3) with a message naming this limit |
| Following a source across a rename | `order_handler.go` renamed to `orders_handler.go`, old test left in place | Checks resolve from the source's current path; the old name is a removal, never a source. Under `skipIf: missing` the rename is skipped; without it, it fails `does not exist` |
| Deletion-triggered rules | "delete the handler, delete its test" | A removed path never creates an instance |

Things Kyn does not detect, and says so rather than guess:

- An `exclude` that happens to cover everything `match` selects. The rule simply
  has no instances; `check` lists it in `rulesWithoutInstances`, the preview
  prints it with a count of zero, and `--fail-on-empty` reports a run where no
  rule had any. (A related shape that covers a whole glob is rejected, rule 3.)
- Whether a set-aside path was really a related file. A production file with the
  related shape (`ABTest.kt` under `{name}Test.kt`) is set aside; every report
  lists it, and `excludeRelated: false` with an explicit `exclude` is the way out.
- That `exists` is a working-tree fact: an untracked, ignored or generated file
  counts (a `gen/*.pb.go` built earlier in CI), and a sparse checkout hides files.
  Git mode requires `--head` to be the checked-out commit, which rules out a
  stale tree but not a dirty one ([`02-semantics.md`](02-semantics.md) §6).
- A `related` that resolves to a directory. It is `exists` and can never be
  `touched`, since only files appear in a change.
- Anything that depends on the operating system's file naming. Matching and the
  change set are case-sensitive and compare code points, but the working tree
  that decides `exists` is the machine's. On a case-insensitive filesystem, a
  related template `docs/Readme.md` finds an on-disk `README.md` (`exists`, never
  `touched`), a case-only rename looks like two files, and NFD and NFC names can
  be one file. Windows trailing dots and spaces are not handled either. Backslash
  and drive prefixes never reach a resolved path (rule 11).
- A file whose name makes a capture `.`, `..`, or a segment with a blank at its
  edge (`.x.go` under `{n}x.go`; `a ` under `{n}.go`), so the
  resolved path is not clean. Rule 11 stops the whole run, since the alternative
  is a per-instance error kind that no other rule needs. It is rare, and the
  message names the path.

`expect` is list-shaped and `related` could become list-shaped later, so the
first and third limits could be lifted additively.

What v3 gains: mirrored source and test trees (`{**name}`); per-package and
per-directory paths (`packages/{pkg}/CHANGELOG.md`); stripping a prefix or
suffix with literal text (`test_{name}.py`); and one failure, not one per
source file, for a constant related path.

## Naming

`version: 3` is the config schema version and is unrelated to the product
version. Prose calls this the rule-centric format. The number stays `3` even
though v1 and v2 are removed, because restarting at `1` would collide with the
original v1 in history and documentation.

## JSON Schema

A schema ships once this grammar freezes, generated from or CI-checked against
the loader. It covers shape and enums; the cross-field rules (2 to 8) and the
resolve-time rules (9 to 11) stay with the loader, which remains the
authority.
