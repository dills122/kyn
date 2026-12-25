# End-to-End Tests

Black-box tests that build the real `kyn` binary and run it as a
subprocess, the way a CI pipeline would. Most of them run the conformance
suite of [`docs/design/v3/07-conformance.md`](../docs/design/v3/07-conformance.md)
against that binary; the rest run example projects and documented
workflows. They complement (not replace) the unit tests under
`internal/*`.

## Layout

```
e2e/
  e2e_test.go          # builds the binary once, runs the project scenarios
  harness_test.go      # trees, repositories, JSON decoding; checks the project fixtures
  layer1_test.go       # the related-path rows of internal/conformance
  fixtures_test.go     # 07 "Fixtures outside the matrix": git cases and exit codes
  layer2_test.go       # the shape of every report across the nine renderings
  supplied_test.go     # the supplied-path steps of 02 section 6
  windows_test.go      # supplied paths a Windows build treats differently
  recipe_test.go       # the CI recipe of 02 section 6, and that its copies match
  determinism_test.go  # the same input gives byte-identical output
  corpus_test.go       # invalid configs, source sets, preset first runs
  workflows_test.go    # preset init, empty input, paths outside --cwd
  onboarding_guidance_test.go  # the commands `kyn init` suggests
  release_config_test.go       # GoReleaser and release workflow contracts
  projects/
    <project-name>/
      kyn.config.yaml
      scenarios.json   # CLI invocations + expected exit code / output
      testdata/*.golden
      ...real fixture source files...
```

Each `projects/<name>` directory is a small, realistic repo: a `version: 3`
Kyn config plus source files that a `kyn check` run would actually see.
`scenarios.json` lists the CLI invocations to run against it:

```json
{
  "name": "story-not-updated-fails",
  "args": ["check", "-c", "kyn.config.yaml", "--files", "...", "--format", "text"],
  "wantExitCode": 1,
  "golden": "story-not-updated-fails.golden"
}
```

`golden` compares full stdout against a checked-in fixture. Use
`contains` / `notContains` instead when exact output isn't worth
pinning.

## Running

```bash
make e2e
# or
go test ./e2e/... -v
```

## Goldens

Goldens, here and in `internal/conformance/data`, are written by hand from
the report contract in
[`03-instances-and-reports.md`](../docs/design/v3/03-instances-and-reports.md)
section 8. Never record one from the binary's output, and there is no
`-update` flag. If the binary disagrees with a golden, decide from the spec
which of the two is wrong. A golden changes only after a reviewed contract
change.

## Adding a project

1. Create `e2e/projects/<name>/` with a `kyn.config.yaml` and enough real
   source files to exercise it (related paths are checked on disk, so
   fixture files must actually exist).
2. Add `scenarios.json` describing the CLI runs to assert.
3. Write any golden by hand. Every file under `testdata/` must be named by
   a scenario.
