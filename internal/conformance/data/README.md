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
