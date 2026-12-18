# Conformance data

Hand-written expected outputs for the v3 contracts. Every file here is written
by hand from the spec (`docs/design/v3/`), never recorded from an
implementation's output. Only tests import `internal/conformance`.

- `layer1-git.json`: JSON array of `Cell`, 19 combinations x 5 rows (95).
- `layer1-plain.json`: JSON array of `Cell`, 19 combinations x 4 rows (76).
- `rule-table.json`: JSON array of `Combo`, all 36 (`skipIf`, `expect`) pairs.
- `invalid/<case>/kyn.config.yaml` and `case.json` (`args`, `files`, `disk`,
  `exit`, `stderr`): invalid-config corpus; the case name is the directory.
- `render/<name>.out` (stdout) and `render/<name>.json` (`args`, `exit`): the
  `03` section 8 renderings.
- `headline/<name>/kyn.config.yaml` and `case.json` (`args`, `files`, `disk`,
  `exit`, `ok`, `jsonHeadline`, `textHeadline`): the six headline variants.
- `empty/<name>.out` and `empty/<name>.json` (`args`, `exit`): empty-run
  machine outputs.
- `scenario.yaml`: the `03` section 8 scenario description.

`.gitkeep` and `README.md` are ignored by the loaders.

## Arguments

Every `args` list is the full argument list after the `kyn` binary name, so it
starts with the subcommand (`check`, `explain`). A headline case is run twice:
once with `--format json` appended, which `ok` and `jsonHeadline` describe, and
once as given, which `textHeadline` and `exit` describe.

## Layer 1 fixture

Every layer 1 cell uses one rule, ID `r`: `match: "{n}.go"`,
`related: "{n}.txt"`, `flags: [f]`, the cell's `skipIf` and `expect`, no
`message`, and the default severity (`error`, or `info` for `expect: none`).
The change always touches `a.go`, which is on disk, so the related path is
`a.txt` and a failure's generated message is `r: a.txt <text>`. Rows set up
`a.txt`:

| Row | Git mode | Plain input (`--files`) |
| --- | --- | --- |
| `present-touched` | `a.txt` exists on the base and is modified | `a.txt` is on disk and listed with `a.go` |
| `present-untouched` | `a.txt` exists and is unchanged | `a.txt` is on disk and not listed |
| `removed-delete` | `D a.txt` | (no row) |
| `removed-rename` | `R100 a.txt b.txt` | (no row) |
| `missing-touched` | (no row) | `a.txt` is listed but not on disk |
| `missing-untouched` | `a.txt` has never existed | `a.txt` is neither on disk nor listed |

## Empty runs

The `empty/*` cases use the policy in `scenario.yaml`'s `config` with
`--files README.md`, a path no rule matches, so no rule produces an instance.
