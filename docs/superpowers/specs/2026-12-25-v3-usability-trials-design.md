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
