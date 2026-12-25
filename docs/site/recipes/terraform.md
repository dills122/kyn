# Recipe: Keep Terraform Modules and Their READMEs Aligned

## The review problem

A module's inputs, resources, or outputs change while its usage documentation
stays stale. The right rollout policy may be advisory at first rather than an
immediate hard gate.

Kyn can report the missing README update as a warning, then let each pipeline
choose whether warnings block.

## Example layout

```
terraform/network/
├── main.tf
└── README.md
```

## Policy

```yaml
version: 3

rules:
  # A changed module needs its existing README touched (advisory).
  terraform-docs-sync:
    match: "terraform/**/*.tf"
    related: "{dir}/README.md"
    expect: touched
    skipIf: missing
    severity: warn
    message: "Terraform module changed but module README did not."
```

The only variable in `related` is `{dir}`, so there is one instance for each
module directory, however many of its `.tf` files changed.

## Advisory rollout

<!-- kyn-run: project=terraform-iac -->
```bash
kyn check --files terraform/network/main.tf
```

```text
NON-BLOCKING
Instance: terraform-docs-sync terraform/network
  Status:   fail (severity: warn)
  Source:   terraform/network/main.tf
  Related:  terraform/network/README.md (exists)
  Expected: touched
  Reason:   not touched
  Message:  Terraform module changed but module README did not.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

The command exits 0, because the default threshold blocks only errors.
`NON-BLOCKING` says that something failed without stopping the run. This is a
useful first rollout: teams see the policy without breaking every pull request.

## Strict rollout

After the signal proves useful, block on warnings too:

<!-- kyn-run: project=terraform-iac exit=1 -->
```bash
kyn check --files terraform/network/main.tf --fail-on warn
```

```text
FAIL
Instance: terraform-docs-sync terraform/network
  Status:   fail (severity: warn)
  Source:   terraform/network/main.tf
  Related:  terraform/network/README.md (exists)
  Expected: touched
  Reason:   not touched
  Message:  Terraform module changed but module README did not.

Instances: 1 evaluated, 0 passed, 1 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

The same result now exits 1. You can make the policy blocking everywhere by
changing its severity to `error`, or keep it at `warn` and let different
pipelines choose their threshold.

## Pass with documentation

<!-- kyn-run: project=terraform-iac -->
```bash
kyn check --files terraform/network/main.tf,terraform/network/README.md \
  --fail-on warn --show-passes
```

```text
PASS
Instance: terraform-docs-sync terraform/network
  Status:   pass (severity: warn)
  Source:   terraform/network/main.tf
  Related:  terraform/network/README.md (exists)

Instances: 1 evaluated, 1 passed, 0 failed, 0 info; Skipped: 0
Input: paths (no removal information)
```

The README is part of the change, so the rule passes and Kyn exits 0.

## Run it in CI

`--files` is for trying a policy locally: a list of paths does not say what was
deleted. In CI, let Kyn read the change from git:

```bash
kyn check --base origin/main --head HEAD --fail-on warn
```

The checkout needs the base with its history (`fetch-depth: 0`), and the commit
passed as `--head` must be the checked-out one. If a change edits a module and
deletes its README, git mode reports the README as `removed by this change`.
Deleting the README alone creates no instance, so nothing is checked. See
[CI integration](../ci.md).

## Adapt the recipe

- To require a README for every module, remove `skipIf: missing`. A module
  without one then fails with `does not exist`. The rule still has `warn`
  severity, so it blocks only with `--fail-on warn`. If you try the strict rule
  with `--files`, write `expect: [exists, touched]`, because a listed path counts
  as touched there even when the file is not on disk.
- Add a rule for each other related file, such as `{dir}/CHANGELOG.md`.
- Use `exclude` to leave out generated `.tf` files.
- Split the rule when repository areas have different documentation
  requirements.

The repository's
[executable Terraform fixture](https://github.com/dills122/kyn/tree/main/e2e/projects/terraform-iac)
tests advisory, strict, and passing outcomes.
