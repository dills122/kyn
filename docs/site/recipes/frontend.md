# Recipe: Keep Components, Stories, and Design Metadata in Sync

## The review problem

A component changes, but its Storybook story is left behind. Reviewers repeat
the same request, and visual regressions arrive later. Some components also have
design metadata that should trigger a downstream review or publish step.

Kyn can block the missing story update and raise a separate design-review flag.

## Example layout

```
src/ui/button/
├── button.component.ts
├── button.component.html
├── button.stories.ts
└── figma.button.json
```

## Policy

```yaml
version: 3

rules:
  # A changed component needs its existing story touched.
  story-sync:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/{name}.stories.ts"
    expect: touched
    skipIf: missing
    message: "Component changed but its existing story did not."
  # A component that has a Figma sidecar raises a flag.
  design-review-signal:
    match: "src/**/{name}.component.{ts,html}"
    related: "{dir}/figma.{name}.json"
    expect: none
    skipIf: absent
    flags: [designReviewRequired]
    message: "A component with a Figma sidecar changed."
```

For `src/ui/button/button.component.ts`, `{name}` is `button` and `{dir}` is
`src/ui/button`. The `.ts` and `.html` files share one instance of each rule.

`skipIf: missing` means `story-sync` applies only to components that already
have a story.

## The Figma rule is a flag

`design-review-signal` asks for nothing, so it can never fail:

- `expect: none` makes the rule informational. Its result is `info`, and it
  adds `designReviewRequired` to the report's flags.
- `skipIf: absent` skips the rule when there is no sidecar, or when the change
  deleted it. The flag therefore means "a component with a sidecar changed".

## See the failure locally

Change both component files and leave the story alone:

<!-- kyn-run: project=frontend-recipe exit=1 -->
```bash
kyn check --files src/ui/button/button.component.ts,src/ui/button/button.component.html
```

```text
FAIL
Instance: story-sync src/ui/button/button
  Status:   fail (severity: error)
  Source:   src/ui/button/button.component.html
            src/ui/button/button.component.ts
  Related:  src/ui/button/button.stories.ts (exists)
  Expected: touched
  Reason:   not touched
  Message:  Component changed but its existing story did not.

Instances: 2 evaluated, 0 passed, 1 failed, 1 info; Skipped: 0
Flags: designReviewRequired
Input: paths (no removal information)
```

The command exits 1 because the failed rule has `error` severity, which is the
default. The flag is raised all the same.

## Make it pass

Add the story to the change. `--show-passes` also lists the results that did not
fail:

<!-- kyn-run: project=frontend-recipe -->
```bash
kyn check --files src/ui/button/button.component.ts,src/ui/button/button.component.html,src/ui/button/button.stories.ts \
  --show-passes
```

```text
PASS
Instance: design-review-signal src/ui/button/button
  Status:   info (severity: info)
  Source:   src/ui/button/button.component.html
            src/ui/button/button.component.ts
  Related:  src/ui/button/figma.button.json (exists)
  Message:  A component with a Figma sidecar changed.
  Flags:    designReviewRequired

Instance: story-sync src/ui/button/button
  Status:   pass (severity: error)
  Source:   src/ui/button/button.component.html
            src/ui/button/button.component.ts
  Related:  src/ui/button/button.stories.ts (exists)

Instances: 2 evaluated, 1 passed, 0 failed, 1 info; Skipped: 0
Flags: designReviewRequired
Input: paths (no removal information)
```

The command exits 0. The flag remains because the component still has a Figma
sidecar.

## Run it in CI

`--files` is for trying a policy locally: a list of paths does not say what was
deleted. In CI, let Kyn read the change from git:

```bash
kyn check --base origin/main --head HEAD
```

The checkout needs the base with its history (`fetch-depth: 0`), and the commit
passed as `--head` must be the checked-out one. If a change edits a component and
deletes its story, git mode reports the story as `removed by this change`.
Deleting the story alone creates no instance, so nothing is checked. See
[CI integration](../ci.md).

## Put the flag to work

The JSON report has a sorted `flags` array:

```bash
kyn check --base origin/main --head HEAD --format json
```

A later CI step can look for `designReviewRequired` and select a design-review
or publishing job. Kyn only reports the signal; it does not call external APIs.

## Adapt the recipe

- To make the story rule strict, remove `skipIf: missing` from `story-sync`.
  Every changed component then needs its story in the change, and one that has
  no story fails with `does not exist`. If you try the strict rule with
  `--files`, write `expect: [exists, touched]`, because a listed path counts as
  touched there even when the file is not on disk.
- Keep `skipIf: absent` on the design rule. Without it, every component change
  raises the flag.
- Add a rule with `related: "{dir}/{name}.spec.ts"` and `severity: warn` for
  component tests.
- Use `exclude` to leave out generated component directories.
- Write a separate rule for each naming convention when React, Vue, or Angular
  areas differ.

The repository's
[executable frontend-recipe fixture](https://github.com/dills122/kyn/tree/main/e2e/projects/frontend-recipe)
runs this policy against a failing and a passing change.
