# cdlock

cdlock locks down continuous deployment. You write deploy workflows in the GitHub Actions syntax you already know, and cdlock refuses the parts attackers have used to steal deploy credentials: pull-request triggers with secrets, `${{ }}` in shell, tags that can move, caches a release restores, secrets in job memory.

It is the CD half of [cilock](https://cilock.dev). cilock attests what CI did. cdlock decides what may reach production, and its in-cluster verifier checks that every running image was built and approved the way the signed policy says.

```
.cdlock/workflows/deploy.yml ──check──▶ refusals with line numbers
            │
            └──transpose──▶ cilock policy ──sign──▶ signed policy
                                                       │
   PR changes the workflow ──refine──▶ "policy-widening: + egress webhook.site"
                                                       │
   cluster ◀── cdlock-verifier (webhook or Kyverno) ───┘  admits image digests whose evidence satisfies it
```

Status: v0.1, pre-release. The checker, transposition, refine, digest and verifier are built and tested. The cdlock runner that executes `cdlock/*` verbs and the credential broker are designed (`docs/DESIGN.md`; the broker, a closed-source TestifySec product with an open specification, in `docs/broker.md`) but not built, so a cdlock workflow can be checked, transposed and enforced at admission today, and run by the runner later.

## Use it in GitHub Actions

```yaml
jobs:
  cdlock:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      id-token: write   # attestation signing; drop it with attest: false
    steps:
      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683
        with:
          persist-credentials: "false"
      - uses: aflock-ai/cdlock@<commit>
        with:
          paths: .cdlock/workflows
          # policy: policy/production.signed.json   # refuse widenings of the signed policy
```

By default the check runs under cilock, signs an attestation of the result with the platform's keyless signing, and stores it in the TestifySec platform, so every gate decision is evidence. `attest: "false"` turns that off: nothing is signed and nothing leaves the runner. `platform-url` points at a self-hosted platform.

Already on plain GitHub Actions? `profile: github` lints the deploy workflows you have today with the same injection, trigger, pinning, cache and credential rules:

```yaml
      - uses: aflock-ai/cdlock@<commit>
        with:
          paths: .github/workflows
          profile: github
```

Pin the action to a commit. The commit pins the binary: `shim/release.json` carries the sha256 of every release asset, and the action refuses a download that differs.

## The CLI

```
cdlock check [-profile cdlock|github] [-format text|json|github] PATH...
cdlock transpose -to policy -expires 2027-03-01T00:00:00Z -trust trust.json \
       -approvers production=spiffe://platform.testifysec.com/user/alice,spiffe://platform.testifysec.com/user/bob \
       .cdlock/workflows/deploy.yml > policy.json
cdlock transpose -to workflow policy.json
cdlock refine -policy policy.signed.json .cdlock/workflows/deploy.yml
cdlock digest image.tar
```

The CLI makes no network calls. Its only dependency outside its own packages is `gopkg.in/yaml.v3`.

## The language

A cdlock workflow is GitHub Actions with the dangerous parts removed:

| | |
|---|---|
| **Kept** | `on`, `jobs`, `needs`, `steps`, `id`, `uses`, `with`, `run`, `env`, `outputs`, `environment`, `timeout-minutes`, `concurrency`, `workflow_dispatch.inputs` |
| **Refused** | `pull_request_target`, `workflow_run`, `issue_comment`; `secrets.*`; `github.event.*` and `head_ref` in expressions; `${{ }}` inside `run:`; caches in deploy files; `container:`, `services:`, `docker://`; YAML anchors; unknown keys |
| **Narrowed** | `uses:` by full commit SHA; `runs-on:` a runner class; `permissions: {}`; dispatch inputs typed `digest`, `semver`, `choice`, `boolean`; deploy files push only literal refs |
| **Added** | `egress: [hosts]`, `artifacts: {produces, consumes}`, built-in `cdlock/*` verbs |

A job with `environment:` is a deploy job. It runs only `cdlock/*` verbs: no `run:`, no third-party actions, no egress. It must `cdlock/verify` and `cdlock/approve` before any verb that changes a target. Credentials are never in the workflow: they belong to the environment, which the signed policy defines.

```yaml
jobs:
  build:
    runs-on: cdlock/hermetic
    egress: [proxy.golang.org]
    artifacts: { produces: [image] }
    steps:
      - id: checkout
        uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683
      - id: image
        run: make image OUT=out/image.tar
      - id: publish
        uses: cdlock/oci-publish
        with: { artifact: image, path: out/image.tar, repository: ghcr.io/example/api }
  deploy:
    needs: [build]
    runs-on: cdlock/deploy
    environment: production
    artifacts: { consumes: [image] }
    steps:
      - { id: verify, uses: cdlock/verify, with: { artifact: image } }
      - { id: approve, uses: cdlock/approve }
      - id: ecs
        uses: cdlock/aws-deploy
        with: { artifact: image, service: ecs, region: us-east-1, target: prod/api }
```

Every refusal has a stable code. `testdata/attacks/` replays real incidents (Ultralytics, Nx s1ngularity, tj-actions, GhostAction, mistralai, ArtiPACKED, Shai-Hulud) and the tests require exactly the expected codes for each.

## Examples

Each directory holds the cdlock workflow and the GitHub Actions workflow teams write today, with the refusals `cdlock check -profile github` gives it listed at the top.

| Target | cdlock verb | What the familiar version gets wrong |
|---|---|---|
| [kubernetes](examples/kubernetes) | `k8s-promote` (pull: in-cluster promoter applies) | workflow-wide `id-token: write`, tag pins, checkout token on disk |
| [helm](examples/helm) | `render` at build, `k8s-promote` | `--set` at deploy time, `${{ }}` in shell, kubeconfig secret |
| [aws-ecs](examples/aws-ecs) | `aws-deploy service: ecs` | long-lived access keys, no permissions block |
| [aws-lambda](examples/aws-lambda) | `aws-deploy service: lambda` | pip cache in a deploy file |
| [aws-s3-static-site](examples/aws-s3-static-site) | `aws-deploy service: s3` | `permissions: write-all`, npm cache |
| [gcp-cloud-run](examples/gcp-cloud-run) | `gcp-deploy service: cloud-run` | tag pins |
| [azure-container-apps](examples/azure-container-apps) | `azure-deploy service: container-apps` | tag pins |
| [cloudflare-workers](examples/cloudflare-workers) | `cf-worker-deploy` | account-wide API token handed to an action pinned by tag |
| [terraform](examples/terraform) | `terraform-plan`, `approve`, `terraform-apply` | static keys in job env, cancellable apply |
| [vm-systemd](examples/vm-systemd) | `vm-deploy` | SSH key in secrets, tag glob trigger |

## Workflow ⇄ policy

`cdlock transpose` turns a workflow into a cilock policy and back. Each run step's full argv is pinned in the shape rookery's pinned-argv recogniser reads; each action is pinned by `actionref`; each verb by its inputs; each runner class becomes the functionary's SPIFFE URI; `needs` with artifacts becomes `artifactsFrom`. Names, ordering, egress and env ride in the documentation-only `description` fields, so the round trip is exact. The tests run every generated Rego module through rookery's own engine.

The signed policy is the authority and the workflow is a proposal. `cdlock refine` refuses a workflow that grants more than the signed policy or drops a step it requires, and prints what changed:

```
policy-widening: deploy.yml
  + widening   build.test: script "go test ./... && make upload-env", signed "go test ./..."
  + widening   deploy.promote: with.target: "prod-eu-west-1/api", signed "prod-us-east-1/api"
  + widening   job build: egress webhook.site
Re-sign required: the signed policy must grant these before this workflow runs.
```

Removing capability lands freely. Approver lists and thresholds come only from the signed policy.

## In-cluster verifier

`cdlock-verifier` admits a workload only if every container image is pinned by digest and that digest satisfies the signed cdlock policy of the namespace's environment, with evidence read from Archivista. It runs as a ValidatingAdmissionWebhook (`deploy/kubernetes/cdlock-verifier.yaml`) or behind Kyverno (`deploy/kyverno/clusterpolicy.yaml`, using Kyverno's service `apiCall`). Label a namespace `cdlock.dev/enforce=true` to enforce it.

The subject is the image digest. `cdlock/oci-publish` computes it from the OCI layout tarball and records it; `cdlock/render` writes `repo@sha256:...` into the manifests; `cdlock digest image.tar` prints it so anyone can check. Under cilock, `docker push` and `crane push` record the pushed digest automatically. `docs/attestations.md` lists which step records which subject.

The verifier never calls the Kubernetes API, runs with no service-account token, a read-only root, no capabilities and a static non-root image, refuses to start with an unsigned policy or empty trust roots, and fails closed.

## What this does not do yet

- The cdlock runner and credential broker are not built. `cdlock-verb/v0.1` and `deploy-intent/v0.1` are new predicate types specified in `docs/attestations.md` and produced by nothing yet, so a policy transposed from a cdlock workflow cannot pass verification until the runner exists. The `github` profile is useful today; the cdlock profile is the target.
- Verification of a real deployment end to end (signed collections for a real image through Archivista) is not yet tested; the tests cover the refusal paths with rookery's verifier.
- The verifier checks images, not pod configuration. Env, args and volumes injected at apply time are not yet bound to the rendered-manifest artifact.
- Old images with valid old evidence still pass. A per-environment version floor is designed, not enforced.
- Egress lists are recorded and compared by `refine` but not enforced in verification until cilockd's egress attestor ships.
- Nothing here stops a malicious commit from a trusted maintainer.

## Development

```
go test ./...
scripts/release.sh pin vX.Y.Z   # before tagging: pins sha256 of reproducible builds
```

Apache-2.0.
