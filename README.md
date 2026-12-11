# cdlock

cdlock locks down continuous deployment. It is a GitHub Action and an in-cluster verifier that put four checks between a pull request and production:

1. **Check**: on every pull request, refuse the workflow patterns attackers used to steal deploy credentials: pull-request triggers with secrets, `${{ }}` in shell, tags that can move, caches a release restores, long-lived cloud keys, checkouts and builds beside the credential.
2. **Verify**: the deploy job's first step proves the image digest's build evidence against your signed policy, before the job takes a cloud credential.
3. **Trust**: the cloud role trusts one repository and environment; cdlock writes that trust policy, lints it in CI and re-reads the live one before every deploy.
4. **Admit**: in the cluster, `cdlock-verifier` admits an image only by digest and only if its evidence satisfies the namespace's signed policy.

It is the CD half of [cilock](https://cilock.dev): cilock signs what CI did, cdlock decides what may reach production.

```
pull request ──check──▶ refusals on the exact lines
CI (cilock) ──signs──▶ build · push · sbom · vuln · sast evidence in Archivista
deploy job ──verify──▶ digest + commit against the signed policy ──▶ 15 min OIDC credential ──trust──▶ deploy
cluster ◀── cdlock-verifier (admission webhook, or Kyverno ≤ 1.19) admits only verified digests
```

## Use it in GitHub Actions

**Check** deploy workflows on every pull request:

```yaml
jobs:
  cdlock:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      id-token: write   # lets the Action sign an attestation when the repository is enrolled
    steps:
      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683
        with:
          persist-credentials: "false"
      - uses: aflock-ai/cdlock@<commit>
        with:
          paths: .github/workflows/deploy.yml   # your deploy workflows, not the one running cdlock
          profile: github
```

**Verify** in the deploy job, before it takes a cloud credential. The deploy job checks out nothing and builds nothing; its first step checks the artifact's build evidence against your signed policy, then it takes a short OIDC credential for one role and makes one call. `examples/hardened-github/deploy.yml` is the full workflow, and tests keep it clean.

```yaml
  deploy:
    needs: [build]
    environment: production            # required reviewers
    permissions: { contents: read, id-token: write }
    steps:
      - uses: aflock-ai/cdlock@<commit>
        with:
          mode: verify
          digest: ${{ needs.build.outputs.digest }}
          policy: ${{ vars.CDLOCK_PRODUCTION_POLICY }}   # organization variables: a pull request can't change them
          policy-key: ${{ vars.CDLOCK_POLICY_KEY }}
          archivista-token: ${{ secrets.CDLOCK_ARCHIVISTA_TOKEN }}
      - uses: aws-actions/configure-aws-credentials@dc15517bef6b1d2dbba9c6871a971c61ecfbc08e
        with: { role-to-assume: arn:aws:iam::123456789012:role/deploy-api-production, role-duration-seconds: "900", aws-region: us-east-1 }
      - env: { DIGEST: "${{ needs.build.outputs.digest }}" }
        run: aws lambda update-function-code --function-name api --image-uri "123456789012.dkr.ecr.us-east-1.amazonaws.com/api@$DIGEST"
```

The policy can require any evidence your CI signs. `e2e/supply_chain_policy.py` builds one that requires five steps, each signed by your CI's identity: `build`, `push` (the pushed digest), `sbom` (an SPDX document), `vuln` (no critical or high vulnerabilities) and `sast` (a complete scan with no critical or high findings). `push`, `sbom` and `vuln` must have used exactly the `image.tar` that `build` produced. Steps are linked by the commit they were built from: verify seeds the commit (`commit:`, or found from the image's own push collection) and counts only collections that name it.

**Trust**: every role a GitHub job assumes through OIDC needs a trust policy, and hand-written ones are where most leaks start. cdlock writes it, checks it, and re-checks the live one at deploy time:

- `cdlock trust generate -repo acme/api -environment production -account 123456789012 -format terraform` writes the role's trust policy as JSON, Terraform or CloudFormation: only that repository's jobs in that environment can assume it. Tests lint every generated policy with the same rules.
- `mode: trust` with `paths:` lints trust policies committed with your infrastructure code. Files with no `Principal` (permission policies) are skipped. The policies must name this repository; an infrastructure repository that holds roles for several repositories sets `repo: any` (or `repo: OWNER/NAME`).
- `mode: trust` with `role-arn:` in the deploy job reads the role's live trust policy (it needs `iam:GetRole` on that one role) and stops the deploy if someone loosened it in the console, or if it trusts a repository other than the one running the job.

The lint refuses a missing or wildcard subject, a missing audience, a subject that names another repository, and a subject that does not pin the deploy environment. Kubernetes deployed by Flux needs none of this: CI holds no cluster credential at all.

**Gate** (optional, any mode): before the Action does anything else, it can require that the commit it runs on passed a Pushgate release, satisfies a signed cilock CI policy, or both. A refusal stops the Action before it checks, reads a role or verifies anything.

```yaml
      - uses: aflock-ai/cdlock@<commit>
        with:
          mode: verify
          # ...
          gate-pushgate-release: 0f0e3c2a-7b1d-4c5e-9a8f-2d4b6c8e0a1b      # Pushgate policy release id
          gate-ci-policy: ${{ vars.CDLOCK_CI_POLICY }}                    # signed cilock CI policy (DSSE)
          gate-ci-policy-signer: alice@example.com                         # who approved it with `cilock policy publish`
          archivista-token: ${{ secrets.CDLOCK_ARCHIVISTA_TOKEN }}
```

- The subject is the commit (`gate-commit`, by default the pull request head or `github.sha`), checked by rookery's policy engine with commit binding, so evidence for any other commit cannot satisfy it.
- `gate-pushgate-release`: a `PASSED` Pushgate verdict (any accepted `pushgate.dev/verification_summary` version) for this commit, signed by the platform's verdict signer under the platform's Fulcio and TSA roots, naming this repository, its GitHub repository id and that release. `gate-pushgate-policy-digest` and `gate-pushgate-tenant` pin further.
- `gate-ci-policy`: the commit's CI evidence must satisfy the signed policy. It verifies under `gate-ci-policy-key` (PEM) or, for a policy published keyless with `cilock policy publish`, `gate-ci-policy-signer` (the approvers' emails, under the platform roots).
- The gate runs the verifier binary, so it needs a linux/amd64 runner, and reading evidence needs `archivista-token`.
- A Pushgate verdict names the commit that was pushed. If your landing process rewrites commits (a rebase or merge on landing), gate on the pushed commit.

By default (`attest: auto`) the Action signs an attestation of the result with the platform's keyless signing and stores it in the TestifySec platform when the repository is enrolled there (bound to a product); otherwise it runs the check unsigned and says how to enroll. `attest: "true"` requires signing; `attest: "false"` turns it off. `platform-url` points at a self-hosted platform.

Pin the action to a commit. The commit pins the binary: `shim/release.json` carries the sha256 of every release asset, and the action refuses a download that differs. Release builds are reproducible, and CI proves a runner rebuilds the pinned sha256s on every change.

## What check refuses

Every refusal has a stable code and lands on the line that has it. `testdata/attacks/` replays real incidents (ArtiPACKED, Ultralytics, tj-actions, Nx s1ngularity, GhostAction, mistralai, HashiCorp HCSEC-2026-64) and the tests require exactly the expected codes for each. Among them:

- `trigger-forbidden`, `event-expression`, `run-interpolation`: attacker-controlled text reaching shell, and privileged pull-request triggers.
- `uses-unpinned`: actions by tag or branch.
- `cache-in-deploy-file`, `checkout-persist-credentials`, `deploy-checkout`, `deploy-build`: what a deploy job may hold beside its credential.
- `static-cloud-key`, `secrets-reference`: long-lived cloud keys, and secrets read outside a deploy job, where any workflow pushed to any branch can read a repository secret.
- `terraform-lockfile`, `terraform-upgrade`, `terraform-version-unpinned`: Terraform deploy jobs install exactly the providers the committed `.terraform.lock.hcl` names, from an exact Terraform version.
- `trust-*`: cloud role trust policies (above).

## The CLI

```
cdlock check [-profile github] [-format text|json|github] PATH...
cdlock trust [-environment NAME] [-repo OWNER/NAME] ROLE.json...
cdlock trust generate -repo OWNER/NAME -environment NAME -account ID [-format json|terraform|cloudformation]
cdlock digest image.tar
```

The CLI makes no network calls. Its only dependency outside its own packages is `gopkg.in/yaml.v3`.

## Examples

Each directory holds a deploy workflow the way teams write it today, with the refusals `cdlock check -profile github` gives it listed at the top.

| Target | What the familiar version gets wrong |
|---|---|
| [kubernetes](examples/kubernetes) | workflow-wide `id-token: write`, tag pins, checkout token on disk |
| [helm](examples/helm) | `--set` at deploy time, `${{ }}` in shell, kubeconfig secret |
| [aws-ecs](examples/aws-ecs) | long-lived access keys, no permissions block |
| [aws-lambda](examples/aws-lambda) | pip cache in a deploy file |
| [aws-s3-static-site](examples/aws-s3-static-site) | `permissions: write-all`, npm cache |
| [gcp-cloud-run](examples/gcp-cloud-run) | tag pins |
| [azure-container-apps](examples/azure-container-apps) | tag pins |
| [cloudflare-workers](examples/cloudflare-workers) | account-wide API token handed to an action pinned by tag |
| [terraform](examples/terraform) | static keys in job env, unlocked providers, cancellable apply |
| [vm-systemd](examples/vm-systemd) | SSH key in secrets, tag glob trigger |
| [hardened-github](examples/hardened-github) | nothing: the full verify, credential, trust and deploy job, with its trust and permission policies |

## In-cluster verifier

`cdlock-verifier` admits a workload only if every container image is pinned by digest and that digest satisfies the signed cdlock policy of the namespace's environment, with evidence read from Archivista. It runs as a ValidatingAdmissionWebhook (`deploy/kubernetes/cdlock-verifier.yaml`) or, on Kyverno 1.19 and earlier, behind Kyverno (`deploy/kyverno/clusterpolicy.yaml`, using Kyverno's service `apiCall`); on Kyverno 1.20 use the webhook. Label a namespace `cdlock.dev/enforce=true` to enforce it.

The subject is the image digest. For a policy whose steps are linked by commit, the verifier finds the commit from the image's own push collection (a hardened git attestation beside the registry digest) and binds every collection it counts to that commit. `cdlock digest image.tar` prints an OCI layout tarball's digest so anyone can check it.

The verifier never calls the Kubernetes API, runs with no service-account token, a read-only root, no capabilities and a static non-root image, refuses to start with an unsigned policy or empty trust roots, and fails closed. `e2e/RESULTS.md` records it admitting and refusing real images in k3s, as a webhook and behind Kyverno.

## Development

```
go test ./...
scripts/release.sh pin vX.Y.Z   # before tagging: pins sha256 of reproducible builds
```

Apache-2.0.
