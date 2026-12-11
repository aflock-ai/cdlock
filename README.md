<p align="center">
  <img src="site/public/favicon.svg" width="56" height="56" alt="">
</p>

<h1 align="center">cdlock</h1>

<p align="center"><b>Lock the last mile.</b> A GitHub Action and an in-cluster verifier that refuse unsafe deploy workflows,<br>verify signed build evidence before anything deploys, and admit only images your CI really built.</p>

<p align="center">
  <a href="https://github.com/aflock-ai/cdlock/actions/workflows/ci.yml"><img src="https://github.com/aflock-ai/cdlock/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="Apache-2.0"></a>
  <a href="https://cdlock.dev"><img src="https://img.shields.io/badge/site-cdlock.dev-black" alt="cdlock.dev"></a>
</p>

<p align="center">
  <a href="https://cdlock.dev/#examples"><img src="site/public/walkthrough-kubernetes.svg" width="860" alt="A real pull request: cdlock check annotates seven lines of a Kubernetes deploy workflow, one hardening commit turns the checks green, the deploy gate verifies the signed image and refuses an unsigned one, and the cluster's admission webhook admits only the signed image."></a>
</p>

<p align="center"><a href="https://cdlock.dev/#examples">▶ Watch it narrated, with pause and scrub, for all 17 deploy targets</a></p>

---

Many of the CI/CD attacks of the last two years never touched the code being built. They took what the deploy job held: a cloud key in a repository secret, a token `actions/checkout` left on disk, an action pinned to a tag someone moved. cdlock puts four checks between a pull request and production:

| | What it does | Where it runs |
|---|---|---|
| **Check** | Refuses the workflow patterns behind real incidents (tj-actions, Ultralytics, Nx, GhostAction, HashiCorp HCSEC-2026-64), with an annotation on the exact line | every pull request |
| **Verify** | Proves the artifact's digest has signed build evidence that satisfies your policy, before the deploy job takes a credential | first step of the deploy job |
| **Trust** | Writes and lints the cloud role's trust policy, and re-reads the live one before every deploy | CI and the deploy job |
| **Admit** | Admits a pod only by digest, and only if its evidence satisfies the namespace's signed policy | your Kubernetes cluster |

Everything here is open source (Apache-2.0). `cdlock check` and `cdlock trust` make no network calls. Verify, the gate and the in-cluster verifier read evidence from an Archivista: the cluster verifier and `cdlock-verifier verify -archivista URL` take any Archivista, while the Action finds Archivista, and for the gate the signing roots, through a TestifySec platform's discovery document. The [TestifySec platform](https://cdlock.dev/pricing) signs and stores the evidence for you.

## Try it in two minutes

Check your own deploy workflows locally. The CLI makes no network calls.

```sh
go install github.com/aflock-ai/cdlock/cmd/cdlock@main     # Go 1.27.4 or later
cdlock check .github/workflows
```

Use `@main` until v0.1.1 is published: the Go module proxy has recorded the older v0.1.0, so `@latest` installs a build whose `check` defaults to the stricter `cdlock` profile.

Release binaries are reproducible and signed: each one ships with build and source attestations and a signed release policy, so `cilock verify` can tell you it came from this repository's release workflow at the tagged commit. [RELEASING.md](RELEASING.md#verify-a-release) has the commands.

What it says about [the ECS pipeline from AWS's docs](examples/aws-ecs/github.yml) (real output, first lines):

```text
$ cdlock check examples/aws-ecs/github.yml
examples/aws-ecs/github.yml:1: permissions-missing: set top-level permissions; the legacy default token can write to the repository
examples/aws-ecs/github.yml:13: checkout-persist-credentials: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
examples/aws-ecs/github.yml:13: deploy-checkout: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
examples/aws-ecs/github.yml:13: uses-unpinned: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
examples/aws-ecs/github.yml:15: static-cloud-key: with.aws-access-key-id passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
examples/aws-ecs/github.yml:15: static-cloud-key: with.aws-secret-access-key passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
examples/aws-ecs/github.yml:15: uses-unpinned: aws-actions/configure-aws-credentials@v4 is not pinned to a full commit SHA; tags and branches move
...
1 file(s), 11 refusal(s)
```

Every example also has a `hardened.yml`: the same deploy rewritten so it passes. Start from the one closest to yours.

## Examples: 17 deploy targets

Each directory holds the deploy workflow the way teams write it today (many follow the vendor's own docs or starter workflow) and the hardened version. Tests keep both honest: `github.yml` must produce exactly the refusal codes listed in its header, and `hardened.yml` must produce none.

| Target | Today | Hardened | Refusals today |
|---|---|---|---|
| Kubernetes | [github.yml](examples/kubernetes/github.yml) | [hardened.yml](examples/kubernetes/hardened.yml) | 7 |
| GKE | [github.yml](examples/gke/github.yml) | [hardened.yml](examples/gke/hardened.yml) | 4 |
| Helm | [github.yml](examples/helm/github.yml) | [hardened.yml](examples/helm/hardened.yml) | 6 |
| Amazon ECS | [github.yml](examples/aws-ecs/github.yml) | [hardened.yml](examples/aws-ecs/hardened.yml) | 11 |
| AWS Lambda | [github.yml](examples/aws-lambda/github.yml) | [hardened.yml](examples/aws-lambda/hardened.yml) | 7 |
| Elastic Beanstalk | [github.yml](examples/elastic-beanstalk/github.yml) | [hardened.yml](examples/elastic-beanstalk/hardened.yml) | 10 |
| Amazon S3 static site | [github.yml](examples/aws-s3-static-site/github.yml) | [hardened.yml](examples/aws-s3-static-site/hardened.yml) | 8 |
| Cloud Run | [github.yml](examples/gcp-cloud-run/github.yml) | [hardened.yml](examples/gcp-cloud-run/hardened.yml) | 5 |
| App Engine | [github.yml](examples/app-engine/github.yml) | [hardened.yml](examples/app-engine/hardened.yml) | 7 |
| Azure Container Apps | [github.yml](examples/azure-container-apps/github.yml) | [hardened.yml](examples/azure-container-apps/hardened.yml) | 5 |
| Azure App Service | [github.yml](examples/azure-app-service/github.yml) | [hardened.yml](examples/azure-app-service/hardened.yml) | 4 |
| Cloudflare Workers | [github.yml](examples/cloudflare-workers/github.yml) | [hardened.yml](examples/cloudflare-workers/hardened.yml) | 4 |
| Vercel | [github.yml](examples/vercel/github.yml) | [hardened.yml](examples/vercel/hardened.yml) | 12 |
| Heroku | [github.yml](examples/heroku/github.yml) | [hardened.yml](examples/heroku/hardened.yml) | 8 |
| Fly.io | [github.yml](examples/fly-io/github.yml) | [hardened.yml](examples/fly-io/hardened.yml) | 7 |
| Terraform | [github.yml](examples/terraform/github.yml) | [hardened.yml](examples/terraform/hardened.yml) | 9 |
| VMs (systemd) | [github.yml](examples/vm-systemd/github.yml) | [hardened.yml](examples/vm-systemd/hardened.yml) | 8 |

[`examples/hardened-github`](examples/hardened-github) is the full reference: build, verify, credential, trust and deploy, with its trust and permission policies.

## Add it to GitHub Actions

> **Release status:** `main` pins release v0.1.1, which is not published yet, so the Action's install step fails until it is. Until then, run cdlock with the CLI above; the snippets below show the Action's interface. Pin the Action to a full commit SHA.

**Check** deploy workflows on every pull request. Refusals appear as annotations on the changed lines.

```yaml
jobs:
  cdlock:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      id-token: write   # only used to sign an attestation if the repository is enrolled in the platform
    steps:
      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683
        with:
          persist-credentials: "false"
      - uses: aflock-ai/cdlock@<commit>
        with:
          paths: .github/workflows/deploy.yml   # your deploy workflows (default: all of .github/workflows)
```

**Verify** as the deploy job's first step, before it takes a cloud credential. The deploy job checks out nothing and builds nothing.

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

<details>
<summary><b>What the policy can require</b></summary>

The policy can require any evidence your CI signs with [cilock](https://cilock.dev). [`e2e/supply_chain_policy.py`](e2e/supply_chain_policy.py) builds one that requires five steps, each signed by your CI's identity: `build`, `push` (the pushed digest), `sbom` (an SPDX document), `vuln` (no critical or high vulnerabilities) and `sast` (a complete scan with no critical or high findings). `push`, `sbom` and `vuln` must have used exactly the `image.tar` that `build` produced. Steps are linked by the commit they were built from: verify seeds the commit (`commit:`, or found from the image's own push collection) and counts only collections that name it. A file artifact (a site bundle, a Terraform plan, a binary) verifies by its sha256 when it is its build step's only product; it has no push collection, so pass `commit:` for steps linked by commit. [`e2e/RESULTS.md`](e2e/RESULTS.md) records the passes and refusals on real evidence.
</details>

<details>
<summary><b>Trust: the cloud role's trust policy</b></summary>

Every role a GitHub job assumes through OIDC needs a trust policy, and hand-written ones are where most leaks start. cdlock writes it, checks it, and re-checks the live one at deploy time:

- `cdlock trust generate -repo acme/api -environment production -account 123456789012 -format terraform` writes the trust policy as JSON, Terraform or CloudFormation: only that repository's jobs in that environment can assume the role.
- `mode: trust` with `paths:` lints trust policies committed with your infrastructure code. Policies must name this repository; an infrastructure repository that holds roles for several sets `repo: any` (or `repo: OWNER/NAME`).
- `mode: trust` with `role-arn:` in the deploy job reads the role's live trust policy (it needs `iam:GetRole` on that one role) and stops the deploy if someone loosened it in the console.

The lint refuses a missing or wildcard subject, a missing audience, a subject that names another repository, and a subject that does not pin the deploy environment.
</details>

<details>
<summary><b>Gate: require a Pushgate verdict or a signed CI policy first</b></summary>

Before the Action does anything else, it can require that the commit passed a [Pushgate](https://pushgate.dev) release, satisfies a signed cilock CI policy, or both. A refusal stops the Action before it checks, reads a role or verifies anything.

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

The subject is the commit (`gate-commit`, by default the pull request head or `github.sha`), checked with commit binding, so evidence for any other commit cannot satisfy it. The gate needs a linux/amd64 runner and `archivista-token`. If your landing process rewrites commits, gate on the pushed commit.
</details>

<details>
<summary><b>Attestations and the platform</b></summary>

By default (`attest: auto`) the Action asks the TestifySec platform whether the repository is enrolled; if it is, it signs an attestation of the result with keyless signing and stores it. Otherwise it runs unsigned and says how to enroll. `attest: "true"` requires signing; `attest: "false"` turns it off, and then check mode and trust mode with `paths:` make no platform calls. Verify mode and the gate read the platform's discovery document and Archivista whatever `attest` says. `platform-url` points at a self-hosted platform. See [pricing](https://cdlock.dev/pricing).
</details>

## In-cluster verifier

`cdlock-verifier` admits a workload only if every container image is pinned by digest and that digest satisfies the signed policy for the namespace's environment. Run it as a ValidatingAdmissionWebhook ([`deploy/kubernetes/cdlock-verifier.yaml`](deploy/kubernetes/cdlock-verifier.yaml)) or behind Kyverno 1.19 and earlier ([`deploy/kyverno/clusterpolicy.yaml`](deploy/kyverno/clusterpolicy.yaml)); on Kyverno 1.20 use the webhook. Label a namespace `cdlock.dev/enforce=true` to enforce it. From the recorded run:

```text
$ kubectl -n prod-api create deployment api --image=$IMG@$GOOD
deployment.apps/api created
$ kubectl -n prod-api set image deployment/api cdlock-svc=$IMG:v6
error: failed to patch image update to pod template: admission webhook "verify.cdlock.dev" denied the request: cdlock: localhost:5555/cdlock-svc:v6: image-not-digest: images run by digest (repo@sha256:...); a tag can be moved after verification
```

The verifier never calls the Kubernetes API, runs with no service-account token, a read-only root, no capabilities and a static non-root image, refuses to start with an unsigned policy or trust roots that are not PEM certificates, and fails closed.

## What check refuses

Every refusal has a stable code and lands on the line that has it. [`testdata/attacks/`](testdata/attacks) replays real incidents, and the tests require exactly the expected codes for each.

| Codes | What they catch |
|---|---|
| `trigger-forbidden`, `event-expression`, `run-interpolation` | attacker-controlled text reaching a shell, and privileged pull-request triggers |
| `uses-unpinned` | actions pinned by tag or branch, which can be moved |
| `checkout-persist-credentials`, `deploy-checkout`, `deploy-build`, `cache-in-deploy-file` | what a deploy job holds beside its credential |
| `deploy-no-environment` | a job that deploys with no `environment:`, so no required reviewer gates it |
| `static-cloud-key`, `secrets-reference` | long-lived cloud keys, and secrets readable outside a deploy job |
| `permissions-missing`, `permissions-broad` | token permissions wider than the job needs |
| `terraform-lockfile`, `terraform-upgrade`, `terraform-version-unpinned` | Terraform deploys that install providers the lock file doesn't name |
| `trust-*` | cloud role trust policies (see Trust) |

```text
cdlock check [-profile github|cdlock] [-format text|json|github] PATH...
cdlock trust [-environment NAME] [-repo OWNER/NAME] [-skip-non-trust] [-format text|json] ROLE.json...
cdlock trust generate -repo OWNER/NAME -environment NAME -account ID [-format json|terraform|cloudformation]
cdlock digest image.tar
```

## How the films are made

The walkthrough above and on [cdlock.dev](https://cdlock.dev/#examples) are drawn from a real pull request in this repository: cdlock check and the deploy gate ran on GitHub-hosted runners, and [`site/walkthrough`](site/walkthrough) holds the capture, the asciinema recordings of the cluster runs and the scripts. The site build refuses to draw any text the capture doesn't contain.

## Contributing

```sh
go test ./...                                    # checker, verifier, trust, gate
python3 -I site/build_examples.py findings.json  # rebuild the site's examples (CI checks for drift)
```

Bug reports and new deploy targets are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md). Report security issues privately: see [SECURITY.md](SECURITY.md).

cdlock is the CD half of [cilock](https://cilock.dev): cilock signs what CI did, cdlock decides what may reach production. Apache-2.0, by [TestifySec](https://testifysec.com).
