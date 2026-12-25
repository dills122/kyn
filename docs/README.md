# Kyn Documentation Index

Repository documentation for Kyn users, maintainers, and historical design work.

## Live Docs Site

- [GitHub Pages](https://dills122.github.io/kyn/) is the canonical user
  documentation.
- The published site is built only from [`docs/site/`](site). Keep installation,
  concepts, recipes, CLI reference, and troubleshooting current there.
- The site's look lives beside the content: the landing page and theme
  templates in [`docs/overrides/`](overrides), and styling in
  [`docs/site/stylesheets/kyn.css`](site/stylesheets/kyn.css).

## Current Contract

The CLI reads version 3 configs, and [`design/v3/`](design/v3/) is the contract
it is built and tested against.

- [design/v3/README.md](design/v3/README.md): index of the design documents
- [design/v3/04-grammar.md](design/v3/04-grammar.md): the config format; start
  here
- [design/v3/02-semantics.md](design/v3/02-semantics.md): input modes,
  related-file states, and the CI recipe
- [design/v3/03-instances-and-reports.md](design/v3/03-instances-and-reports.md):
  instances, ordering, and report fields
- [design/v3/07-conformance.md](design/v3/07-conformance.md): the suite that
  proves the implementation matches
- [design/v3/06-cutover.md](design/v3/06-cutover.md): the record of removing
  config versions 1 and 2, and the release acceptance list
- [design/v3/notes.md](design/v3/notes.md): measured v2 behavior, decisions, and
  review history

## Maintainer Guides

- [release-notes.md](release-notes.md): commit and PR conventions for meaningful
  generated release notes
- [release.md](release.md): release artifacts, container image, and install flow
- [superpowers/plans/](superpowers/plans/): implementation plans and the v3
  engine roadmap; working records, not behavior documentation

## Historical Design and Planning

Each of these opens with a banner. None describes the current CLI.

- [spec.md](spec.md): original product specification
- [decisions.md](decisions.md): MVP and v2 decisions, with the two that the v3
  design changed
- [cli-validation-matrix.md](cli-validation-matrix.md): MVP-era input-mode
  validation notes
- [ci.md](ci.md): earlier CI examples
- [presets.md](presets.md): notes on the v2 presets
- [troubleshooting.md](troubleshooting.md): earlier troubleshooting notes
- [ergonomics.md](ergonomics.md): v2 adoption contract; not all of it shipped
- [mvp-tasks.md](mvp-tasks.md): original MVP backlog
- [mvp-v2.md](mvp-v2.md): v2 proposal and design direction
- [mvp-v2-tasks.md](mvp-v2-tasks.md): v2 execution backlog
- [mvp-v2-finish-tasks.md](mvp-v2-finish-tasks.md): v2 closeout checklist
- [related-file-policy-exploration.md](related-file-policy-exploration.md):
  candidates explored after v0.1.2

## Working Norm

Update `docs/site/` from executable behavior and tests. The documentation tests
described in [`e2e/README.md`](../e2e/README.md) run the configs and commands of
the live pages. Treat historical documents and completed plans as evidence of
what was decided, not of what ships.
