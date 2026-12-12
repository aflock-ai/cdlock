---
title: "cdlock: lock the last mile"
description: "A GitHub Action and an in-cluster verifier that refuse unsafe deploy workflows, verify signed build evidence before anything deploys, and admit only images your CI built."
url: "https://cdlock.dev/"
---

# cdlock

tj-actions, Ultralytics, Nx and GhostAction all got in through a CI workflow
and left with credentials a job was holding. cdlock is a GitHub Action and an
in-cluster verifier that put four checks between a pull request and
production. Open source (Apache-2.0), by TestifySec.

TELL YOUR AGENT `Check this repository's deploy workflows with cdlock. Fetch https://cdlock.dev/start.md and follow it.`

## The four checks

- **Check** (every pull request): refuses the workflow patterns the incidents
  used (attacker text in shell, privileged triggers, actions pinned by tag,
  caches and checkouts in deploy jobs, long-lived cloud keys, deploy jobs with
  no `environment:`), with an annotation on the exact line.
- **Verify** (first step of the deploy job): proves the artifact digest's
  signed build evidence against your signed policy, with every step's evidence
  bound to the commit it was built from. Without it the job stops before it
  takes a credential.
- **Trust** (CI and the deploy job): writes the cloud role's trust policy
  pinned to one repository and environment, lints it in CI, and re-reads the
  live role before every deploy.
- **Admit** (your cluster): `cdlock-verifier` admits a workload only by digest
  and only with passing evidence, as an admission webhook or behind Kyverno
  1.19 and earlier. It fails closed.

## Try it

    go install github.com/aflock-ai/cdlock/cmd/cdlock@latest
    cdlock check -profile github .github/workflows

## Examples

Seventeen deploy targets, each with the workflow most teams write and the same
deploy hardened: https://cdlock.dev/llms.txt lists them.

## Status

The CLI installs with `go install` today. The Action's first release, v0.1.1,
is being published; until then a workflow can `go install` the CLI at a pinned
commit (see https://cdlock.dev/start.md).

## Links

- Source: https://github.com/aflock-ai/cdlock
- Documentation: https://www.testifysec.com/docs/cdlock/
- Pricing: https://cdlock.dev/pricing.md
- CI/lock, which signs the build evidence verify reads: https://cilock.dev/llms.txt
