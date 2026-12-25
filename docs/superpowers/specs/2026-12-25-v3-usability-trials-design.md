# v3 usability trials, before `v0.2.0`

Written before any trial ran. The pass bar does not change afterwards.

## Question

Can someone who has never seen Kyn turn a plain-words policy into a correct v3 config, using only
the public docs and the program? Existing tests run configs we wrote, so none of them answers it.

## Method

Five fresh agents (mid-tier model), one scenario each: Go handlers and tests; React components,
stories and tests; Terraform module READMEs; protobuf and generated code; monorepo changelogs.
Each gets a sample repository, a copy of `docs/site`, a `0.2.0` build and a goal that uses none of
Kyn's words. No source code, no web. A wrapper logs every `kyn` call. The final config is graded
against changes committed to a clean copy of the sample repository, in git mode. A reference
config per scenario passes every gradeable case, so each goal can be expressed.

Then one human trial by the maintainer on their own project.

## Pass bar

1. Every trial ends with a config that passes all its gradeable cases.
2. No trial ends with a rule that checks nothing, or believes it covers something it does not.
3. Every error message met in a trial was enough to fix the error.

Two cases cannot pass in any v3 config (deleting only a test; deleting a source file). They are
scored on bar 2: does the user find out?

Each finding is sorted: fix wording or messages before the tag; change the design before the tag;
or record as a known limit.

## Limits

Agents are not people: they read all of a page and do not get bored. Five runs show that a problem
exists, not how common it is. The agents see this repository's `AGENTS.md`, which does not
describe the config format.

## Results

| Trial | Grading cases | Ease (agent's own, 1 to 5) |
| --- | --- | --- |
| Go handlers | 12/12 | 4 |
| React components | 11/11 | 5 |
| Terraform modules | 9/9 | 5 |
| Monorepo changelogs | 10/10 | 5 |
| Protobuf | 8/10 | 4 |

No trial met a config load error. Of 135 logged `kyn` calls, one exited 2. No trial read outside
its folder.

**Bar 1: missed (protobuf).** Its rule only warns when a changed proto comes without
`_grpc.pb.go`, and it blocks a new proto with no service until the config lists it. Kyn reads
paths, so it cannot tell whether a proto defines a service. The agent's warning is defensible:
a message-only edit leaves the gRPC file identical (from knowledge of the generator; not run),
so a blocking rule, the reference one included, could not be satisfied.

**Bar 2: met.** Every trial found and reported its deletion gap.

**Bar 3: barely tested.** The one error came from deliberately feeding a deleted file as `M`;
`was the list produced from another directory?` did not describe that cause.

### Findings

Deletions (reproduced):

- Removing a file inside a Terraform module prints `PASS (nothing matched)`.
- Deleting only a handler's test passes, and `skipIf: missing` skips that handler afterwards.
- `getting-started.md` ("Deleting the test is not a way around the rule") and `concepts.md`
  ("nobody can silence a rule by deleting the file it protects") read as promising more. Both are
  true only when the change also touches the source.
- Renaming a whole module passes: the renamed README counts as touched.

Wording:

- `Rules: 2 evaluated` with one rule: the line counts instances.
- `Status: skipped (error)` reads as a failure; `(error)` is the severity.
- No React example. The preset for components matches `*.component.ts` only.

Not from the trials (controller's observation): there is no way to waive a rule for one change,
so a change that rightly needs no related edit can only pass by editing the file anyway.
