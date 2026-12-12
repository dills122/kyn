# v3 Plan 1: Matcher (`internal/glob`) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Turn the `internal/globv3` prototype into the production v3 matcher `internal/glob`. It binds in linear time per token. The enumerating matcher survives only as a bounded test oracle. Gate A of `07-conformance.md` passes, including a mutation check that fails for every planted bug.

**Architecture:** Rename the prototype package; most of it (dialect, templates, related shape, path predicates) is already production quality. Replace only `(*Glob).Bind`: today it enumerates every parse. The new version computes the longest-first binding with linear-sweep position sets. The old enumerator moves to `reference_test.go` with a step budget and is the differential oracle. Hand-written layer-0 rows live in `testdata/layer0.json`, so the contract is data, not code.

**Tech Stack:** Go 1.22, standard library only (`doublestar` stays a test-only comparison, as today).

**Spec:** `docs/design/v3/04-grammar.md` (Matching, Globs, Captures, Related-shaped paths, `related`), `docs/design/v3/07-conformance.md` (Oracles, Gate A), `docs/design/v3/06-cutover.md` (`internal/matcher` row). Roadmap: `docs/superpowers/plans/2026-12-12-v3-engine-roadmap.md`.

## Global Constraints

- `go 1.22` floor: no range-over-func, no `iter`/`slices.Collect`.
- Exported API of `internal/glob` stays exactly the prototype's: `Compile`, `Glob.Bind`, `Glob.Captures`, `Capture`, `NewSelector`, `Selector.{Bind,SetAside,RelatedShaped,Captures}`, `Bindings`, `Options`, `ParseTemplate`, `ParseTemplateWith`, `Template.{Resolve,Vars}`, `WhyNotStructural`, `WhyNotClean`, `RepairSupplied`, `LikelySpelling`. No new exported names.
- Binding semantics never change: the enumerator's answer is the definition (`04` Captures, "The longest-first rule is the definition").
- Production code must not enumerate parses (`06` `internal/matcher` row).
- The reference oracle runs only on bounded inputs: at most 8 wildcard tokens per glob, paths of at most 64 code points, under a step budget. Exhausting the budget fails the test as inconclusive and is never read as "no match" (`07` Oracles).
- Work bound: a 4,096-code-point path against the worst accepted globs binds within 100 ms, both matching and near-miss (`07` Gate A, Work).
- No CLI, config, report or golden change in this plan.

## Review Focus

1. **Multi-byte code points at capture and `?` edges.** A Unicode-unaware sweep cuts inside a rune. Expected: `?` takes one code point, and captures start and end on rune boundaries. Pinned by Task 2 rows and Task 3's generator, which includes `é` and `日`.
2. **Root-level files.** `{**p}` matching zero segments and `**/x` matching `x` are where off-by-one segment sweeps break. Expected: `src/{**p}/{n}.py` on `src/app.py` binds `p=""`, and `**/x` matches `x`. Task 2 rows.
3. **Overlapping alternatives before a literal.** `{ts,s.ts}` and `{s.ts,ts}` have different prefix lengths. Expected: the binding is identical in either order (`n=a.s` on `src/a.s.ts`). Task 2 rows and the Task 3 generator.
4. **Deep paths and many `**`.** Expected: no super-linear blowup. Task 4.
5. **A tie the theorem says cannot happen.** If the fast binder ever sees two maximal candidates with different values, it must be deterministic and loud in tests, not silently pick one. Task 3's differential test, plus the tie assertion in Task 3 Step 3.

---

### Task 1: Promote `internal/globv3` to `internal/glob`

**Files:**
- Move: `internal/globv3/*` → `internal/glob/*` (`git mv`)
- Modify: package clause in all five files; the package doc comment in `internal/glob/glob.go`
- Modify: `docs/design/v3/06-cutover.md`, `docs/design/v3/07-conformance.md`, `docs/design/v3/notes.md`: replace `internal/globv3` with `internal/glob`. In 07's Oracles bullet, `internal/globv3` today becomes "the enumerating reference in `internal/glob/reference_test.go`"

**Interfaces:**
- Produces: package `github.com/dills122/kyn/internal/glob` with the exported API listed under Global Constraints, unchanged.

- [ ] **Step 1: Move the package**

Run: `git mv internal/globv3 internal/glob && sed -i '' 's/^package globv3$/package glob/' internal/glob/*.go`
(On Linux, use `sed -i` without `''`.)

- [ ] **Step 2: Update the doc comment.** First line: `// Package glob is the v3 matcher specified in docs/design/v3/04-grammar.md`. Keep the rest of the comment, but replace "so this package is the definition, not a production matcher" with "Bind computes that binding without enumerating parses; reference_test.go keeps the enumerating definition as a bounded oracle." (Task 3 makes that true.)

- [ ] **Step 3: Run the moved tests**

Run: `go test ./internal/glob/ -count=1 && go vet ./internal/glob/`
Expected: `ok  github.com/dills122/kyn/internal/glob`, vet silent.

- [ ] **Step 4: Update the three design docs** (path references only, per Files).

Run: `grep -rn "globv3" docs/ internal/ cmd/`
Expected: no output.

- [ ] **Step 5: Commit**

```bash
git add -A internal/glob internal/globv3 docs/design/v3
git commit -m "refactor(glob): promote the v3 matcher prototype to internal/glob"
```

---

### Task 2: Layer-0 rows as data

**Files:**
- Create: `internal/glob/testdata/layer0.json`
- Create: `internal/glob/layer0_test.go`

**Interfaces:**
- Produces (test-only, same package): `type layer0Row struct { Name string; Match, Exclude []string; Related string; ExcludeRelated *bool; Path string; Want map[string]string; NoMatch, SetAside bool; Err string }`, `func loadLayer0(t *testing.T) []layer0Row`, and `func layer0Failures(rows []layer0Row) []string`. The last returns one message per failing row and is reused by Task 5. `ExcludeRelated` nil means `true`. `Want` excludes the built-in `dir`. `Err` is a substring the `Selector.Bind` error must contain (rule 9).

- [ ] **Step 1: Write `testdata/layer0.json`**: one JSON array, one object per row, with exactly these rows. They were computed from the enumerating definition at `4e58f2e`. Columns: match (exclude) [related, excludeRelated] → path → expectation.

| Name | Match / exclude / related | Path | Expect |
| --- | --- | --- | --- |
| longest-first | `src/{name}.{kind}.ts` | `src/user.profile.component.ts` | `name=user.profile, kind=component` |
| longest-first-under-** | `src/**/{name}.{kind}.ts` | `src/a/b/user.profile.component.ts` | same |
| leading-dot | `src/{n}.go` | `src/.env.go` | `n=.env` |
| value-dot | `src/{n}.go` | `src/..go` | `n=.` |
| lazy-star-greedy-capture | `src/*-{n}.go` | `src/a-b-c.go` | `n=b-c` |
| two-captures | `src/{m}-{n}.go` | `src/a-b-c.go` | `m=a-b, n=c` |
| q-multibyte | `src/?.go` | `src/é.go` | match, no captures |
| q-two-chars | `src/?.go` | `src/ab.go` | no match |
| non-ascii-literal | `src/日本/{n}.go` | `src/日本/語.go` | `n=語` |
| nfd-capture | `src/{n}.go` | `src/é.go` | `n=é` |
| nfd-vs-nfc-literal | `src/é.go` | `src/é.go` | no match |
| star-leading-dot | `*.go` | `.hidden.go` | match |
| zero-width-literal | `src/{n}.go` | `src/a​.go` | `n=a​` |
| mcap-zero | `src/{**p}/{n}.py` | `src/app.py` | `p=, n=app` |
| mcap-one | `src/{**p}/{n}.py` | `src/a/app.py` | `p=a, n=app` |
| mcap-many | `src/{**p}/{n}.py` | `src/a/b/c/app.py` | `p=a/b/c, n=app` |
| mcap-tail-needs-one | `src/{**rest}` | `src` | no match |
| mcap-tail | `src/{**rest}` | `src/a/b` | `rest=a/b` |
| mcap-root | `{**p}/{n}.py` | `app.py` | `p=, n=app` |
| alt-not-captured | `src/{n}.{ts,html}` | `src/a.html` | `n=a` |
| alt-overlap | `src/{n}.{ts,s.ts}` | `src/a.s.ts` | `n=a.s` |
| alt-overlap-reordered | `src/{n}.{s.ts,ts}` | `src/a.s.ts` | `n=a.s` |
| brace-is-capture | `src/{ts}.go` | `src/x.go` | `ts=x` |
| tail-star-not-dir | `src/**` | `src` | no match |
| tail-star | `src/**` | `src/a` | match |
| star-zero-dirs | `**/x` | `x` | match |
| bare-star | `**` | `a/b/c` | match |
| several-agree | `src/**/{name}.component.ts`, `lib/**/{name}.component.ts` | `lib/ui/button.component.ts` | `name=button` |
| several-disagree | `src/{n}-1.go`, `src/{n}.go` | `src/a-1.go` | err `"src/{n}-1.go" binds n=a, "src/{n}.go" binds n=a-1` |
| several-disagree-reordered | `src/{n}.go`, `src/{n}-1.go` | `src/a-1.go` | err `"src/{n}.go" binds n=a-1, "src/{n}-1.go" binds n=a` |
| exclude-control | `src/**/{name}.ts` | `src/gen/a.ts` | `name=a` |
| exclude | `src/**/{name}.ts` excl `src/gen/**` | `src/gen/a.ts` | no match |
| shape-spec | `src/**/{name}.ts` [`{dir}/{name}.spec.ts`] | `src/a.spec.ts` | set aside |
| shape-empty-stem | same | `src/.spec.ts` | `name=.spec` |
| shape-go-empty-stem | `**/{name}.go` [`{dir}/{name}_test.go`] | `_test.go` | `name=_test` |
| shape-changelog | `packages/{pkg}/**` [`packages/{pkg}/CHANGELOG.md`] | `packages/ui/CHANGELOG.md` | set aside |
| shape-changelog-nested | same | `packages/ui/docs/CHANGELOG.md` | `pkg=ui` |
| shape-constant | `**` [`CHANGELOG.md`] | `CHANGELOG.md` | set aside |
| shape-constant-nested | same | `docs/CHANGELOG.md` | match |
| shape-repeat-equal | `src/{n}.ts` [`src/{n}-{n}.ts`] | `src/a-a.ts` | set aside |
| shape-repeat-differ | same | `src/a-b.ts` | `n=a-b` |
| shape-bracket | `app/**/{name}.tsx` [`{dir}/[tests]/{name}.test.tsx`] | `app/[tests]/page.test.tsx` | set aside |
| shape-production-name | `src/{**p}/{n}.kt` [`src/{p}/{n}Test.kt`] | `src/exp/ABTest.kt` | set aside |
| reverse-opt-out | `**/{n}_test.go` [`{dir}/{n}.go`, excludeRelated false] | `src/a_test.go` | `n=a` |
| api-preset-underscore | `internal/**/{name}handler.go` [`{dir}/{name}handler_test.go`] | `internal/orders/order_handler.go` | `name=order_` |
| api-preset-bare | same | `internal/orders/handler.go` | no match |

- [ ] **Step 2: Write `TestLayer0Rows`**: load the rows, call `layer0Failures`, and `t.Errorf` each message. `layer0Failures` builds `NewSelector(row.Match, row.Exclude)`. If `Related != ""` it then calls `ParseTemplateWith(row.Related, s, Options{ExcludeRelated: deref(row.ExcludeRelated, true)})`. Then it checks `SetAside(path)` against `row.SetAside`, `Bind(path)` against `NoMatch`/`Want`/`Err`, and `Want` with `dir` deleted. Errors from building the selector or template are row failures.

- [ ] **Step 3: Run it against the current (enumerating) matcher**

Run: `go test ./internal/glob/ -run TestLayer0Rows -count=1 -v`
Expected: PASS. A failing row means the table disagrees with the definition. Stop and report it; never edit a row to match the code.

- [ ] **Step 4: Commit**

```bash
git add internal/glob/testdata/layer0.json internal/glob/layer0_test.go
git commit -m "test(glob): hand-written layer 0 rows as data"
```

---

### Task 3: Linear-sweep binder; the enumerator becomes the oracle

**Files:**
- Create: `internal/glob/bind.go` (the new `(*Glob).Bind`)
- Modify: `internal/glob/glob.go`: delete `capv`, `parses`, `walkParses`, `cmpLen` and the old `Bind` (lines from `// parses enumerates` through the end of `Bind`)
- Create: `internal/glob/reference_test.go`: the enumerator, moved, with a budget
- Modify: `internal/glob/glob_test.go`: move `TestBindingIsTotal` and `sameCaps` into `reference_test.go`, switched to `refParses`
- Create: `internal/glob/differential_test.go`

**Interfaces:**
- Consumes: `token`, `tokKind` constants (`tLit tStar tQ tAlt tCap tSegs tSegsTail tMCap tMCapTail`) and `Glob.toks` from `glob.go`; `layer0Failures` from Task 2.
- Produces: `func (g *Glob) Bind(p string) ([]string, bool)` with the same contract as today: capture values in capture order, and ok=false when there is no match. Test-only: `func refParses(g *Glob, p string, budget int) (parses [][]string, exhausted bool)` and `func refBind(g *Glob, p string, budget int) (vals []string, ok, exhausted bool)`.

- [ ] **Step 1: Write the differential test** `TestAgreesWithReference` in `differential_test.go`. The generator is seeded (`rand.NewSource(11)`). Glob pieces: `a b - . é 日 * ? {x} {y} {z} {a,ab} {ts,s.ts} {-,a-}`. Segments: `**`, `{**p}`, or 1–4 pieces. 1–4 segments, at most 8 wildcard tokens (`* ? ** {**p}` and captures each count one). Keep globs `Compile` accepts. Generate 25 paths per glob from `a b - . é 日 /`, at most 64 code points. For each pair, call `refBind(g, p, 200000)`. If exhausted, `t.Fatalf("inconclusive: glob %q path %q exhausted the reference budget", ...)`. Otherwise compare with `g.Bind(p)`, ok and values both. Run at least 20,000 accepted globs; `t.Fatalf` if fewer than 5,000 are accepted. Also, for every Task 2 row without a `Related`, assert `refBind` and `Bind` agree on each match glob (`07` Gate A: every row also checked against the reference).

- [ ] **Step 2: Move the enumerator to `reference_test.go`** as `refParses`/`refBind`. They have the same transitions as the deleted `walkParses`, but count one step per `walk` call, stop at `budget`, and choose the longest parse first-capture-first by code points. The old `Bind` is still in place, so run:

Run: `go test ./internal/glob/ -run 'TestAgreesWithReference|TestBindingIsTotal' -count=1`
Expected: PASS. The old `Bind` and the reference are the same algorithm, which proves the harness.

- [ ] **Step 3: Implement the new `Bind` in `bind.go`.** Then delete the old enumerator from `glob.go`. The algorithm (the signature does not determine it):

```text
Positions are byte offsets that start a rune, plus len(p). For each position,
precompute its rune index (so length = runeIdx[e]-runeIdx[q]) and the start
of its segment.

can[i] (bool per position) = tokens toks[i:] can consume p[pos:]; can[len(toks)]
is true only at len(p). Fill backwards. Each token kind is one linear sweep
over positions, mirroring walkParses' transitions:
  tLit: can[i][pos] = p[pos:] has prefix s && can[i+1][pos+len(s)]
  tQ:   one rune, not '/'
  tAlt: OR over alternatives of tLit
  tStar: exists e in [pos, end of pos's segment] with can[i+1][e]
         (sweep right-to-left within each segment, carrying an OR)
  tCap:  as tStar but e > pos (at least one rune)
  tSegs/tMCap: can[i+1][pos] or can[i+1][e] for some segment start e>pos
         reachable by whole segments (sweep right-to-left over segment starts)
  tSegsTail/tMCapTail: pos < len(p)  (everything after is consumed)

Forward pass, captures in order:
  frontier = {0} (filtered by can[0])
  for each capture token c (index ci), after the non-capture tokens between
  the previous capture and ci:
    starts = advance(frontier, prevIndex, ci), keeping positions with can[ci]
    (advance applies the forward transitions token by token, each a sweep)
    for each end e with can[ci+1][e]: best start for e = the earliest start
    in starts the capture can extend from to e (same segment for tCap and
    q < e; for tMCap q is a segment start and e a later segment start or q
    itself; for tail kinds e = len(p))
    L(e) = runeIdx[e]-runeIdx[bestStart(e)]; Lmax = max L(e)
    candidates = all e with L(e) == Lmax; value = p[bestStart(e):e] with the
    trailing '/' trimmed for tMCap (and "" when q == e)
    if candidates disagree on value: tie (unreachable for accepted globs);
      choose the smallest e, and set the package-level test hook
      tieSeen = true
    frontier = {candidates}
  finally, ok = advance(frontier, lastIndex, len(toks)) contains len(p)
```

Add `var tieSeen bool` (unexported, test-only signal). `TestAgreesWithReference` asserts `!tieSeen` at the end.

- [ ] **Step 4: Run the matcher suite**

Run: `go test ./internal/glob/ -count=1`
Expected: PASS for every test (`TestLayer0Rows`, `TestAgreesWithReference`, `TestBindingIsTotal`, `TestAgreesWithDoublestar`, and the existing unit tests).

- [ ] **Step 5: Confirm production no longer enumerates**

Run: `grep -n "walkParses\|refParses" internal/glob/*.go | grep -v _test.go`
Expected: no output.

- [ ] **Step 6: Commit**

```bash
git add internal/glob
git commit -m "feat(glob): bind in linear sweeps; keep the enumerator as a bounded oracle"
```

---

### Task 4: Work bound

**Files:**
- Create: `internal/glob/work_test.go`

**Interfaces:**
- Consumes: `Compile`, `(*Glob).Bind`.

- [ ] **Step 1: Write `TestBindWorkBound`.** Cases, each with a 4,096-code-point path:
  - `src/*a*a*a*a*a*a*a*b` on `src/` + 4,092 × `a` (near-miss, no `b`) and on the same path ending in `b` (match)
  - `{n}-*-*-*-*-*-*-*-*.go` on 4,093 × `-` + `.go`
  - `**/a/**/a/**/a/**/x.go` on `a/` × 2,045 + `y.go` (near-miss) and `… + x.go` (match)
  - `src/{**p}/{n}.go` on a path 2,000 segments deep

  For each case, take the minimum wall time over 5 `Bind` calls and assert `< 100*time.Millisecond`. Assert the expected ok value too. Add `BenchmarkBindWorst` over the same cases.

- [ ] **Step 2: Run it**

Run: `go test ./internal/glob/ -run TestBindWorkBound -count=1 -v`
Expected: PASS, each case far under 100 ms (the sweep is O(tokens × path)).

- [ ] **Step 3: Commit**

```bash
git add internal/glob/work_test.go
git commit -m "test(glob): bind within 100 ms on 4,096-code-point worst cases"
```

---

### Task 5: Mutation check (and the spec correction it needs)

The `07` mutation "comparing capture lengths in bytes instead of code points" can never be caught. Measured at `4e58f2e`: across 42,009 accepted globs with `é`-heavy paths, the byte comparator and the code-point comparator chose the same binding every time. Every capture's candidates share an anchor (the binding rule makes them nested), so a longer value is longer in both units. The observable code-point rule is `?` taking one code point. This task plants that mutation instead and fixes the spec.

**Files:**
- Modify: `internal/glob/bind.go`: declare `var mut struct{ qByte, shortest, shapeIndependent bool }` (unexported; zero value = correct behavior). Read `qByte` in the `tQ` transitions (one byte instead of one rune) and `shortest` in the candidate choice (minimum L instead of maximum)
- Modify: `internal/glob/template.go`: read `mut.shapeIndependent` in `matchParts`/`matchSegs` (an already-bound variable re-binds freely instead of requiring equal text)
- Create: `internal/glob/mutation_test.go`
- Modify: `docs/design/v3/07-conformance.md` (Oracles, mutation bullet; Gate A Binding row): replace "comparing capture lengths in bytes instead of code points" with "`?` matching one byte instead of one code point". Delete "length counted in code points;" from the Binding row and add one sentence: "Counting capture length in bytes or code points cannot change a binding (every capture's candidates share an anchor), so it is not tested."

**Interfaces:**
- Consumes: `loadLayer0`, `layer0Failures` (Task 2).

- [ ] **Step 1: Write `TestMutationsAreCaught`.** For each of `qByte`, `shortest`, `shapeIndependent`: set the flag, compute `layer0Failures(rows)`, reset the flag (`defer`), and `t.Errorf("mutation %s survived layer 0", name)` if there are no failures. The rows expected to catch each: `q-multibyte` (qByte), `longest-first` (shortest), `shape-repeat-differ` (shapeIndependent).

- [ ] **Step 2: Run it before adding the flags**

Run: `go test ./internal/glob/ -run TestMutationsAreCaught -count=1`
Expected: FAIL to compile (`mut` undefined).

- [ ] **Step 3: Add the `mut` flags** (zero value = correct behavior) at the three points named under Files.

- [ ] **Step 4: Run the whole package**

Run: `go test ./internal/glob/ -count=1`
Expected: PASS, with `TestMutationsAreCaught` passing.

- [ ] **Step 5: Edit `07-conformance.md`** as listed under Files.

- [ ] **Step 6: Commit**

```bash
git add internal/glob docs/design/v3/07-conformance.md
git commit -m "test(glob): mutation check catches every planted matcher bug"
```

---

### Task 6: Gate A sign-off

**Files:**
- Modify: none, unless a check fails

- [ ] **Step 1: Run the format, vet and race checks**

Run: `test -z "$(gofmt -l internal/glob)" && go vet ./internal/glob/ && go test -race -count=1 ./internal/glob/`
Expected: silent gofmt, silent vet, `ok`.

- [ ] **Step 2: Run the whole repository**

Run: `go test ./... -count=1 && go build ./cmd/kyn`
Expected: every package `ok`. v2 is untouched, because nothing imports `internal/glob` yet.

- [ ] **Step 3: Run the lint gate**

Run: `make lint` (golangci-lint v2, as in CI). If the local binary cannot load Go 1.27 export data, push the branch and read the CI `lint` job instead. Record which one was used in the PR description.
Expected: `0 issues`.

- [ ] **Step 4: Open the PR** titled `feat(glob): production v3 matcher (Plan 1)`. Its description lists which of the `07` Gate A groups each test covers.
