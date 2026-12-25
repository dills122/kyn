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
  docs_test.go         # runs the documentation's configs and commands (below)
  onboarding_guidance_test.go  # the commands `kyn init` suggests
  release_config_test.go       # GoReleaser and release workflow contracts, release note groups,
                               # scripts/smoke-v2-config.sh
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

## Documentation tests

`docs_test.go` checks the live pages: `README.md`, `e2e/README.md`,
`docs/README.md`, `docs/release.md`, `docs/release-notes.md`, every `.md`
under `docs/site/` except `releases/v0.1.3.md`, the HTML under
`docs/overrides/`, `mkdocs.yml`, and the release header and footer in
`.goreleaser.yml`. A failure names the file and line.

```bash
go test ./e2e -run TestDocs -v
```

### Complete configs

A `yaml` block whose first line is `version: 3` is a complete config, and it
must load. A block that starts with anything else is a fragment and is not
loaded; that includes an example of a config that is wrong on purpose.

### Marked command blocks

An HTML comment on the line directly above a `bash` block makes the block a
test:

````markdown
<!-- kyn-run: project=go-api exit=1 -->
```bash
kyn check --files internal/order/order_handler.go
```

```text
(the whole stdout, exactly)
```
````

Exactly one attribute chooses the directory the block runs in:

| Attribute | Directory |
| --- | --- |
| `project=NAME` | a fresh copy of `e2e/projects/NAME` |
| `files="a b"` | a fresh directory with empty files at those paths, and the nearest complete config above the block as `kyn.config.yaml` |
| `session=NAME` | one directory shared by the blocks of that name on the page, in page order; it starts empty |

`exit=N` is the exit code the block must have; it is 0 when omitted.

- The block runs with `bash -e`, so it stops at its first failing command,
  and that command's exit code is the block's.
- Every block starts in its directory: a `cd` does not carry to the next
  block of a session. Variables and shell options do not either.
- `kyn` on the `PATH` is the binary built from this checkout. There is no
  user git config; a git identity is provided, and `KYN_BASE_REF` and
  `KYN_HEAD_REF` are unset. Name the branch with `git init -b main`.
- If the next code block after a marked one is a `text` or `json` block, it
  must equal the block's stdout, whole. Stderr is not compared: add `2>&1` to
  show an error message. Do not put an unrelated block of those languages next.
- The next block may not be `console`, `txt`, `sarif` or unlabelled, which
  would show output that is not compared.
- Every `text` block must be such output. Apart from that output, `yaml`
  blocks and marked blocks, no line of a code block may start, after blanks,
  with `PASS`, `FAIL` or `NON-BLOCKING`.
- A marker is one line. Any comment that starts with `kyn`, or has `kyn-run`
  in it, must be a well-formed marker.

### The landing page

`docs/overrides/home.html` is HTML, so no marker can make it run. Each of its
`<pre>` elements must be one of two things, with any tags stripped:

- a terminal: `$ kyn ...`, continued with `\`, then the whole stdout of that
  command in a copy of `e2e/projects/frontend-recipe`, followed outside the
  element by the `exit N` it has;
- a complete config, which must load.

The page must have both terminals and a config.

### Every page

- Code is only checked inside fences (or `<pre>` and `<code>` in HTML), not
  in indented blocks. Fences must be closed; inside a list, admonition or
  tab, keep every line indented at least as far as the opening fence.
- Every flag after `kyn check`, `kyn explain`, `kyn init` or a kyn image
  must be in that command's `--help`.
- No code may use the name-only form of `git diff`. Git piped into kyn, in
  any language, must start with the first two lines of the recipe in
  [`02-semantics.md`](../docs/design/v3/02-semantics.md) section 6, exactly.
  A pipe into `--dry-run-resolve` is exempt: it previews and gates nothing.
- A pinned kyn version (`kyn@v...`, an image tag, a release URL or archive
  name, `VERSION`, `KYN_VERSION` or `$Version`, `git tag`, `git push`,
  `gh release download`, `winget`) must equal `extra.release.version` in
  `mkdocs.yml`.
  `upgrade.md` and `releases/` are exempt.
- The words and field names of the v2 format are rejected outside URLs
  (`docsVocabulary` in `docs_test.go`). `upgrade.md` and
  `releases/v0.2.0.md` are exempt.

### Pages not yet rewritten

`docsPending` in `docs_test.go` lists the pages the tests skip. Remove a page
when you rewrite it: `TestDocsPending` fails for a listed page that passes
every check, and logs what each listed page still fails (`-v`).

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
