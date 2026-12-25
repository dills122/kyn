# Set-aside measurement

By default a rule never uses a path with the shape of its own `related`
template as a source ([04-grammar.md](../../docs/design/v3/04-grammar.md),
"Related-shaped paths are not sources"). That sets aside real related files, and
also any production file that happens to have such a name (`ABTest.kt` under
`{name}Test.kt`). This tool replays kyn over the history of a repository to
count how often that happens
([07-conformance.md](../../docs/design/v3/07-conformance.md), "Before release: a
measurement").

## What it does

For each first-parent commit, `replay` checks it out and runs
`kyn check --base <parent> --head HEAD --format json` once per rule set. When kyn
sets a path aside, it also runs `kyn check --stdin --dry-run-resolve` on every
tracked path of that commit. If some source there resolves to the set-aside path,
the path is a real related file. The tool does no matching of its own.

`report -list` prints the set-aside paths that had no source in at least one
commit that changed them. Classify those by hand. `report` prints the tables.

The rule sets are the four presets (`internal/cli/presets/`) and the natural Go,
TypeScript, Python and Kotlin/Java rules (`rules/`).

## Usage

The clones are untrusted. The tool runs only git and kyn in them, with hooks
off and git-lfs smudging skipped. It overwrites the clone's working tree, so use
a throwaway clone.

```bash
work="$(mktemp -d)"
mkdir "$work/nohooks"
git clone --filter=blob:none --no-checkout -c core.hooksPath="$work/nohooks" \
  https://github.com/cli/cli.git "$work/cli"
go build -o "$work/kyn" ./cmd/kyn
go run ./scripts/setaside replay -repo "$work/cli" -kyn "$work/kyn" \
  -out "$work/cli.jsonl" -since 2025-12-25T00:00:00Z \
  internal/cli/presets/*.yaml scripts/setaside/rules/*.yaml
go run ./scripts/setaside report -list "$work/cli.jsonl"
go run ./scripts/setaside report -production "$work/production.tsv" "$work/cli.jsonl"
```

`replay` starts at the clone's `origin/HEAD` and can be stopped and run again:
commits already in the output file are skipped. `production.tsv` holds the lines
of `-list` that name production files; leave `-production` out when there are
none. A listed path that is not in that file counts as a test.

"Percent" is production files over the distinct paths the rule selected or set
aside.

## Runs

Run on 2026-12-25 with kyn built from `ff13ac0`, `-since 2025-12-25T00:00:00Z`.
Every first-parent commit since then was replayed; none was sampled or skipped.

| Repository | Commits | Oldest | Newest |
| --- | --- | --- | --- |
| [cli/cli](https://github.com/cli/cli) | 677 | `9d7510f87881` (2026-01-05) | `0c8853fe5d5b` (2026-12-23) |
| [angular/components](https://github.com/angular/components) | 986 | `8cff9c5b2266` (2025-12-26) | `142972f355c7` (2026-12-25) |
| [square/okhttp](https://github.com/square/okhttp) | 449 | `010c4f3c300f` (2026-01-10) | `90e3ec6ef3b2` (2026-12-24) |
| [vitejs/vite](https://github.com/vitejs/vite) | 1325 | `d5412ef4c472` (2025-12-25) | `744c1c3c6a98` (2026-12-25) |
| [vercel/next.js](https://github.com/vercel/next.js) | 5522 | `93cf074e3833` (2025-12-26) | `217d3f3687a4` (2026-12-25) |
| [psf/requests](https://github.com/psf/requests) | 111 | `f8bec2f7ca9d` (2026-01-30) | `76dfda3dbbe3` (2026-12-03) |

No set-aside path was a production file in any of them, and no run was stopped by
rules 9 to 11. The four presets had no instance in any of these repositories, so
this run says nothing about them beyond that.

## Limits

- The listed paths were classified by hand. For next.js that was partly by
  directory and a content search for test calls, not by opening every file. No
  `production.tsv` is committed.
- Test-support files (helpers and mocks in `_test.go` or `.spec.ts` files) were
  counted as not production.
- Python's `{name}_test.py` shape was not measured, only `test_{name}.py`.
