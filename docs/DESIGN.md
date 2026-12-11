# cdlock design: secure-by-default continuous deployment in GitHub Actions syntax

Status: design, 2026-12-10. v0.1 of the checker, transposition, refine and in-cluster verifier is implemented in this repository; the runner and broker are not. The README says what is built.

Research behind it: `research-prior-art.md` (CI/CD credential attacks, GitHub's roadmap, hardening tools, other CD systems) and `research-supply-chain-taxonomy.md` (the whole supply-chain attack surface, organized by the SLSA threat model).

## 1. The thesis in five sentences

Every CI credential theft since Codecov (2021) ends the same way: attacker code runs in a process that holds a credential. Masking, in-VM egress agents and even provenance did not stop it, because tj-actions and Trivy read secrets out of `Runner.Worker` memory, and Ultralytics and mistralai shipped malware with valid provenance from inside the real publish job. So cdlock does not try to make a job that holds a secret safe. It makes the deploy job hold no secret and run no third-party code, and it makes the target verify before it acts. The syntax stays GitHub Actions, so the people writing it already know it, and every workflow transposes to a signed policy and back, so the security-relevant content of a change can be computed and gated.

## 2. Threat model

The attacker can do any one of these (and in the real incidents usually chains two or three):

| # | Capability | Real incident |
|---|---|---|
| T1 | Open a PR or issue with arbitrary text (title, branch name, body) | Ultralytics 2024-12, Nx s1ngularity 2025-08 |
| T2 | Get code into a dependency, action, or tool the pipeline runs | tj-actions/reviewdog 2025-03, Trivy 2026-03, Codecov 2021, Shai-Hulud 2025 |
| T3 | Move a tag or publish a new version of something referenced by name | tj-actions v1-v45, Trivy 75 tags |
| T4 | Push a workflow file with a stolen write token | GhostAction 2025-09 (817 repos), Shai-Hulud v1/v2 |
| T5 | Write a cache or artifact from a lower-trust job | Ultralytics, mistralai 2026-05, ArtiPACKED 2024-08 |
| T6 | Persist on a reused runner | PyTorch 2024-01, Shai-Hulud v2 runner registration |
| T7 | Steal a long-lived token or a hosted secret store | CircleCI 2023-01, Ultralytics leftover PyPI token |
| T8 | Exploit an over-broad OIDC trust policy (missing or wildcard `sub`) | AWS/GCP trust-policy research 2023-2025 |
| T9 | Compromise the build host or toolchain | SolarWinds 2020, 3CX 2023 |
| T10 | Ship a malicious commit as a trusted maintainer | xz-utils 2024 |

Goal: T1-T8 must yield no deploy credential and no unapproved deploy. T9 must be detectable. T10 is out of reach for any pipeline (section 9).

## 3. The language: a strict subset of GitHub Actions

A cdlock file lives in `.cdlock/workflows/*.yml`. It reads like a GitHub workflow. It is not meant to run on GitHub-hosted runners, because escaping "secrets in the job VM" is the point.

### 3.1 Kept unchanged

`name`, `on`, `jobs`, `jobs.<id>.needs`, `steps[].id`, `steps[].name`, `steps[].uses`, `steps[].with`, `steps[].run`, `steps[].env`, `outputs`, `timeout-minutes`, `concurrency` (with `cancel-in-progress: false` as the only value for deploy jobs), `environment`, `workflow_dispatch.inputs`.

### 3.2 Removed: the parser refuses them

| Removed | Why (incident) |
|---|---|
| `pull_request_target`, `workflow_run`, `issue_comment`, `pull_request_review*`, `discussion*` triggers | pwn requests: spotbugs, Nx, Trivy, mistralai |
| `pull_request` in a file that has a deploy job | a deploy file never runs PR code |
| `secrets.*`, `secrets: inherit`, `toJSON(secrets)` | there is no secret store reachable from a job; GhostAction and Shai-Hulud dumped `toJSON(secrets)` |
| `github.event.*` anywhere in an expression | the injection source in ARGUS's 4,307 vulnerable workflows |
| `${{ }}` inside `run:` | template expansion before shell parse (judge invariant W1) |
| `actions/cache`, `cache:` inputs on setup actions, in any job of a deploy file | Ultralytics, mistralai cache poisoning |
| `container:`, `services:`, `docker://` steps | cannot run hardened (cilockd SLSA L3 limit) |
| `permissions:` other than `{}` | the job token is replaced by brokered capabilities (3.4) |
| `continue-on-error`, `if: always()` on deploy jobs | an error refuses (W9) |
| Unknown keys and unknown expression functions | fail-closed parsing, as `ci-workflow-model` already does |

### 3.3 Narrowed

- **`on.push`** only for refs Pushgate protects. The tip is the one Pushgate serves, not the one a webhook claims.
- **`workflow_dispatch.inputs`** has types beyond GitHub's: `digest` (`sha256:` + 64 hex), `semver`, `enum`, `bool`. No free `string`. An input reaches a step only as an env var or `with:` value, never as shell text.
- **`uses:`** must be a 40-hex commit or `sha256:` digest, and it must appear in `.cdlock/lock.json`. The lock records the transitive closure: composite actions, the Docker image digest of Docker actions, and the `node_modules` tree hash of JS actions. The runner refuses to fetch anything the lock doesn't name. GitHub's own 2026 lockfile covers transitive actions but not the runner image or inputs. Ours covers those too.
- **`runs-on`** names a runner class (`cdlock/hermetic`, `cdlock/build`, `cdlock/deploy`), not a host label. A class is a trust boundary: a fresh microVM per job, a fixed node identity, and a separate host pool for `cdlock/deploy` (judge's deploy-pool-isolation decision).
- **Expressions** use a closed grammar: `inputs.<name>`, `needs.<job>.outputs.<name>`, `steps.<id>.outputs.<name>`, `github.sha`, `github.ref`, `vars.<name>`, plus `==`, `!=`, `&&`, `||`, `!`, `success()`. Outputs are typed. A `digest`-typed output that fails its regex fails the job.

### 3.4 Added: three keys

```yaml
egress: [proxy.golang.org, ghcr.io]   # per job; default is []. Enforced outside the VM.
artifacts:                             # per job; content-addressed handoff, replaces upload/download-artifact
  produces: [image]
  consumes: [image]
```

And one class of `uses:`: **built-in verbs** under `cdlock/*` (`cdlock/verify`, `cdlock/oci-promote`, `cdlock/k8s-promote`, `cdlock/cf-worker-deploy`, `cdlock/aws-deploy`, `cdlock/approve`). The runner resolves them from its own signed bundle and never fetches them from GitHub.

Credentials are not declared in the workflow. They belong to the `environment`, which is defined in the signed policy (section 5), the same way GitHub keeps environments in settings rather than YAML. A PR can name `environment: production` but cannot change what production means.

### 3.5 Two job kinds, inferred

| | Build job (no `environment:`) | Deploy job (`environment:` present) |
|---|---|---|
| Steps allowed | `run:`, locked `uses:`, verbs | **verbs only**: no `run:`, no third-party `uses:` |
| Credentials | none, ever | brokered per call, never in the VM (section 4.3) |
| Inputs | checkout at Pushgate tip, locked deps | only `artifacts.consumes` digests from verified build jobs |
| Egress | the job's `egress:` list | the broker endpoint only |
| Runner class | `cdlock/hermetic` or `cdlock/build` | `cdlock/deploy` (separate host pool) |
| Caches | build-domain cache keyed by trust domain | none |

That table is the main rule. A deploy job runs zero code the repo or a dependency supplied, so T2, T3 and T5 have nothing to land in. Judge's `TestProdRoleJobsRunNoSourceBuild` is the same rule enforced by a test. Here the grammar enforces it.

### 3.6 Example

```yaml
name: deploy-api
on:
  push:
    branches: [main]
  workflow_dispatch:
    inputs:
      rollback_to:
        type: digest
        required: false

permissions: {}

jobs:
  build:
    runs-on: cdlock/hermetic
    egress: [proxy.golang.org]
    artifacts:
      produces: [image]
    steps:
      - uses: actions/checkout@8e5e7e5ab8b370d6c329ec480221332ada57f0ab
      - id: image
        run: make image OUT=out/image.tar
      - uses: cdlock/oci-publish
        with:
          artifact: image
          path: out/image.tar
          repository: 123456789012.dkr.ecr.us-east-1.amazonaws.com/api

  deploy-prod:
    needs: build
    environment: production
    runs-on: cdlock/deploy
    concurrency: { group: prod-api, cancel-in-progress: false }
    artifacts:
      consumes: [image]
    steps:
      - uses: cdlock/verify          # checks build evidence against the signed policy
        with: { artifact: image }
      - uses: cdlock/approve         # waits for signed approvals over the deploy intent
      - uses: cdlock/k8s-promote     # writes a promotion record; the in-cluster promoter applies it
        with: { artifact: image, target: prod-us-east-1/api }
```

A GitHub Actions author reads this without a manual. The things they would normally reach for (`secrets.AWS_ROLE`, `actions/cache`, `aws-actions/configure-aws-credentials`, `run: kubectl apply`) are refused at parse time with a message naming the replacement.

## 4. Execution model

### 4.1 Compile, sign, run

1. **Compile.** `cdlock plan` parses the file, resolves the lock, transposes the workflow to a policy (section 5), and checks that the policy refines the signed one. The output is a run plan: the workflow digest, the lock digest, the policy version, and the ordered jobs. Anything unknown refuses.
2. **Build lane.** Each build job runs in a fresh microVM on a `cdlock/hermetic` or `cdlock/build` node. Every step is wrapped by `cilock run`, which signs with the node's identity (the TPM-backed SPIFFE ID from cilockd SLSA L3), not with a token the job holds. Egress is enforced by the node, outside the VM, and recorded as `none`/`observed`/`unknown` (cilockd node egress record).
3. **Deploy lane.** It runs on a separate host pool, in verb-only jobs. `cdlock/verify` checks the upstream attestations against the transposed policy. `cdlock/approve` collects human signatures. The deploy verb asks the broker for authority.
4. **Target.** Where the target can pull (Kubernetes with Flux, anything with an admission controller), the deploy verb writes a signed promotion record and nothing else. The in-cluster promoter (judge's `cdpull` today, Ring E for Cloudflare) verifies again and applies. CI never holds cluster credentials. The broker path (4.3) applies only to targets that can't pull.

### 4.2 Deploy intent

The unit a human approves and a broker honors is a **deploy intent**:

```json
{
  "artifact": "sha256:…",
  "environment": "production",
  "target": "prod-us-east-1/api",
  "policy": "sha256:… (signed policy version)",
  "workflow": "sha256:… (workflow + lock digest at the Pushgate tip)",
  "evidence": ["sha256:… build attestations that verified"],
  "not_after": "2026-12-10T19:00:00Z"
}
```

An approval is a passkey-backed signature over the intent's digest (`cilock attest --human`), never a button on a run page. The environment policy states the quorum, for example 2 of the release group with approver ≠ commit author ≠ run triggerer. That closes the gap in GitHub's "prevent self-review", which blocks only the triggerer. Intents and approvals go to Archivista, which makes a deploy with no intent on record detectable.

### 4.3 The broker: credentials never enter the job

For push-only targets (Cloudflare API, AWS APIs, a registry), the deploy verb sends the request to the broker without credentials. The broker:

1. Authenticates the caller by node identity plus run ID. Repo write access counts for nothing.
2. Re-verifies the intent: signatures, quorum, evidence against the policy, and `not_after`.
3. Mints a credential bound to exact claims, with a TTL of 15 minutes or less: platform `federation-token` → AWS STS or the Cloudflare broker rule, keyed to the exact SPIFFE ID.
4. **Makes the call itself**, or proxies it and injects the credential per request, and returns the response.

The credential exists only in the broker process. Memory-scraping payloads (tj-actions, Trivy) find nothing to scrape, and an exfil channel has nothing to carry. A GhostAction-style injected workflow fails at step 2: its transposed policy doesn't refine the signed one, so no intent can verify.

### 4.4 What the trigger can and cannot do

The trigger only proposes a run. The Pushgate tip decides what code runs, the signed policy decides what that code may do, and the intent decides what reaches prod. A forged webhook, a replayed `workflow_dispatch` or an injected workflow can at most start a run that refuses.

## 5. Transposition: workflow ⇄ policy

### 5.1 Why

A workflow says what to run. A policy (cilock/witness format: `steps` with `functionaries`, `attestations` with Rego, `artifactsFrom`) says what evidence must exist and who may produce it. Today they are written separately and drift apart. cdlock makes them two views of one object:

- **Workflow → policy** (`cdlock transpose --to policy`). Run it and you get the verifier for that pipeline automatically.
- **Policy → workflow** (`cdlock transpose --to workflow`). Start from a signed policy and you get a runnable workflow. This is the agent-led-gates loop: an agent reads the policy and produces the steps that satisfy it.
- **Diff of the transposed policy = security diff of the change.** That is the part that matters most (5.4).

### 5.2 The mapping

| Workflow | Policy |
|---|---|
| `jobs.<job>.steps[<id>]` | `steps."<job>.<id>"` |
| `run: <script>` | `command-run` attestation + `command-pin` Rego on the script digest and interpreter argv + `command-succeeded` |
| `uses: owner/repo@<sha>` | `command-run` + Rego pinning the action's lock digest (tree hash, image digest) |
| `uses: cdlock/<verb>` | the verb's built-in attestation type with its typed `with:` as Rego constants |
| `runs-on: <class>` | `functionaries[].certConstraint.uris` = the class's SPIFFE pattern, e.g. `spiffe://…/node-class/hermetic/*` |
| `egress: [hosts]` | Rego over the node egress record: `observed ⊆ hosts`, and `unknown` denies |
| `needs:` + `artifacts.consumes` | `artifactsFrom: [<producer step>]` + a digest-equality Rego |
| `on.push.branches` | `git` attestor Rego on ref + a Pushgate tip-authority check |
| `environment: <env>` | a step `"<job>.approve"` whose functionaries are the env's human signers (passkey roots), threshold N, attestation `deploy-intent/v1` |
| `inputs.<x>: type: digest` | Rego type constraint on the intent field |
| `name`, `timeout-minutes`, `concurrency` | `annotations` (carried for a lossless round trip, never used in verification) |

### 5.3 Laws (these are the tests)

Let `T` be workflow→policy and `U` be policy→workflow, both producing canonical forms.

1. **T is total** on valid cdlock files and deterministic: the same bytes give the same policy digest.
2. **U is total** on policies in normal form, meaning every step carries a `command-pin` or an action pin, plus one functionary class. A non-normal policy step (arbitrary Rego, such as a human code-review VSA or a Ring T result) transposes to a `cdlock/verify` step with `policy-step: <name>`. The workflow checks that evidence but cannot produce it. So U is total in practice.
3. **Round trip.** `U(T(w)) = canon(w)` for every workflow w, and `T(U(p)) = canon(p)` for every normal-form p.
4. **Soundness.** A run of w that passes its own steps produces evidence that verifies against `T(w)`. The converse is the security property: evidence that did not come from running w's steps on w's runner classes fails `T(w)`.

Proof plan: property tests and fuzzing in Go, plus a Lean model next to `formal/ci-workflow` (which already extracts jobs, `needs` and `if:` from GitHub workflows) for laws 3 and 4.

### 5.4 The signed policy is the authority. The workflow is a proposal.

If a workflow edit could regenerate its own verifier, an attacker who controls the edit controls the verifier. So:

- The policy for each environment is **signed by humans** (threshold, passkeys), distributed with expiry and rollback protection (Pushgate policy TUF design).
- At plan time cdlock computes `T(w)` and checks **refinement**: `T(w) ⊑ P_signed`. Each capability in `T(w)` must be allowed by `P_signed`. Allowed means egress hosts a subset, action digests in the allowed set, runner classes no weaker, environments and credentials already granted, approval thresholds no lower.
- Refinement has two halves. `T(w)` must grant **no more capability** than `P_signed`, and it must require **no less evidence**. The signed policy marks its required steps (`verify`, `approve` with threshold N, any `cdlock/verify` of a review VSA). Dropping one of them counts as a widening, even though the workflow got shorter.
- **A change that only removes capability lands freely.** Removing an egress host, an action or a credential grant needs no signature. The broker re-verifies the intent against `P_signed` itself, so even a workflow that skipped `cdlock/verify` would get nothing. The refinement check exists to refuse such a workflow early and to show a reviewer why.
- **A widening change is refused** with code `policy-widening`, and the refusal lists exactly what widened:

```
policy-widening: deploy-api @ 3f2c1a9
  + egress  build: registry.npmjs.org
  + uses    build: some-org/setup-thing@a1b2c3… (not in allowed set)
  ~ approve deploy-prod: threshold 2 → 1
Re-sign required: production policy (2 of release-signers)
```

That diff is the review artifact. A reviewer no longer reads 400 lines of YAML hunting for the dangerous line, because the transposition finds it. This also defeats the injected-workflow attacks (GhostAction, Shai-Hulud). Their workflows transpose to steps, runner classes and egress the signed policy never granted, so planning refuses before anything runs.

### 5.5 Lossy edges, stated plainly

- `command-pin` pins the script text and interpreter, not what the script does. A pinned `make image` still runs whatever the Makefile says at that commit. Behavior is covered by the hermetic build, egress record and reproducible-build check, not by transposition.
- Free-form Rego in a hand-written policy cannot become an executable step. It becomes a verify step (law 2).
- `annotations` round-trip but carry no security meaning. A change to them is never a widening.

## 6. Attack coverage

### 6.1 Changes driven by the wider supply-chain survey

The GitHub Actions incidents shaped sections 3-5. Surveying the whole supply chain (SLSA threats A-I plus deploy and runtime, `research-supply-chain-taxonomy.md`) added six rules:

| Attack class | Rule added |
|---|---|
| Deploy-time config injection (Helm values, `--set`, Kustomize patches change behavior without changing the image digest) | Deploy verbs take a **rendered-manifest artifact** built and attested in the build lane. No values, overrides or patches at deploy time. The manifest digest is part of the intent. |
| Rollback or freeze to an old, validly signed version | Each environment policy carries a **version floor and a revocation list**, with TUF expiry. `rollback_to` must clear the floor. |
| Fresh malicious dependency (chalk/debug, Shai-Hulud, ChainDrop 2026-08) | **Lock entries younger than 7 days are refused** by default. It's a policy knob, and an override is a widening. The cited 2025-26 worms were pulled within about 2-48 hours. That figure is inferred from their timelines, not measured, so measure it in the harness. |
| Signature without policy, reusable-workflow identity confusion, ChainDrop's valid provenance from hijacked trusted publishers | Functionaries pin the **exact** builder SPIFFE ID and source `repository_id`. No regex, no org-wide issuer match. Provenance is required, and on its own it never suffices: the intent and the policy refinement also have to hold. |
| Repo-jacking, renamed owners, Go proxy caching a typosquat | Every identity in a policy uses immutable `repository_id`/`owner_id`, never names. Lock entries are content hashes. |
| Dev-tool config as persistence (ChainDrop planted `.claude/settings.json` and `.vscode/tasks.json`) | Changes under `.cdlock/**`, `.github/**`, `.claude/**`, `.vscode/**` count as a policy widening and need a second person. Build microVMs never run repo-local dev-tool hooks. |

### 6.2 Matrix

S stops, P partial (detects or slows), N does not stop, `·` not relevant.

| Attack class | Closed grammar | Lock + cooldown | Ephemeral hermetic build | Verb-only deploy | Broker, no secret in VM | Egress outside VM | Signed policy ⊑ | Signed intent | Target verifies |
|---|---|---|---|---|---|---|---|---|---|
| Injection via PR or branch text (Ultralytics, Nx) | S | · | P | S | P | · | P | · | · |
| Pwn-request triggers (spotbugs, mistralai) | S | · | · | · | · | · | S | · | · |
| Moved tag or ref rewrite (tj-actions, Trivy) | · | S | · | S | · | · | P | · | P |
| Compromised action or tool reads secrets (Codecov, tj-actions) | · | P | P | S | S | S | · | · | · |
| Injected workflow via stolen token (GhostAction) | P | · | · | · | S | · | S | S | · |
| Cache or artifact poisoning (Ultralytics, mistralai, ArtiPACKED) | S | · | S | S | P | · | · | · | · |
| Runner persistence (PyTorch, Shai-Hulud v2) | · | · | S | · | P | P | P | · | · |
| Long-lived token or vendor store theft (CircleCI) | · | · | · | · | S | · | · | · | P |
| Wildcard OIDC trust, audience confusion | · | · | · | · | S | · | P | · | · |
| Fresh malicious dependency, npm worm (ChainDrop) | · | P | P | · | S | S | · | · | · |
| Dependency confusion, typosquat, slopsquat | · | S | P | · | · | P | · | · | · |
| Registry or image tag swap (Trivy images) | · | S | · | · | · | · | · | S | S |
| Rollback or freeze to old signed version | · | · | · | · | · | · | S | P | P |
| Signature without policy, identity confusion | · | · | · | · | · | · | S | P | S |
| Deploy-time config injection, GitOps repo write | · | · | · | S | · | · | P | S | S |
| Builder compromise (SolarWinds, 3CX) | · | · | P | · | · | P | · | · | P |
| Approver endpoint compromise (LastPass-style) | · | · | · | · | · | · | · | P | · |
| Malicious commit by trusted maintainer (xz) | N | N | N | N | N | N | N | N | N |

How to read it: for "fresh malicious dependency" the S marks are against **credential theft and exfiltration**. The malicious code still lands in the artifact. cdlock keeps a poisoned build from becoming a stolen deploy credential, but it does not make the artifact clean. Builder compromise is only P everywhere. An optional `rebuild: independent` on prod environments (a second builder on a different node class must reproduce the digest) would move it to S for reproducible artifacts, which most container images are not today. The xz row is N across the board: every control here verifies who and how, and none verifies intent.

## 7. Building blocks we already have

| cdlock part | Existing TestifySec component |
|---|---|
| Step attestation, keyless signing | `cilock run`, platform Fulcio + TSA |
| Node identity, hermetic runner classes | cilockd SLSA L3 (TPM node key, `builder.id` = SPIFFE ID), Mode A JIT registrar |
| Egress record | `cilockd-egress` (`none`/`observed`/`unknown`) |
| Tip authority, refusal codes | Pushgate (served `main`, `challenge_version: 2`, `explain_refusal`) |
| Hermetic build | Ring D (`--network none`, `GOPROXY=off`, TPM-quoted build statement) |
| Verify-then-promote, two-key split | `jade cdpull` (V1-V6, publish key vs promote key), Ring E / `deployfollow.Decide` |
| Broker | platform OIDC `federation-token` (5 min, exact audience, proof of possession), CF broker rules bound to an exact SPIFFE ID |
| Exact-claim workflow identity | Pushgate workflow principals (no wildcards, `pull_request_target` never allowed) |
| Signed policy distribution | Pushgate policy TUF (human threshold `targets`) |
| Human approval signature | `cilock attest --human`, passkey step-up ceremonies |
| Workflow model for proofs | `formal/ci-workflow` (fail-closed `${{ }}` extraction) |
| Invariants already enforced by tests | W1 (no caller input in `run:`), W2 (credentialed job runs no PR code), W3 (CAS ref writes), W9 (errors refuse) |

Most of cdlock is a grammar, a compiler and a broker policy laid over parts that exist. The language spec and the transposition laws are the asset. With those written down, the runtime can be rebuilt quickly.

## 8. Measurement before claims

Build the harness first, and keep the agent that builds the compiler away from the holdout.

- **Attack-replay corpus.** One fixture per real incident: the vulnerable workflow plus the attacker's input (Ultralytics branch name, Nx PR title, tj-actions moved tag, GhostAction injected file, mistralai cache poison, ArtiPACKED workspace upload, Shai-Hulud runner registration, OIDC wildcard trust). Pass means the compiler refuses or the run yields no credential and no deploy. Report per incident.
- **Holdout.** Hold back a third of the incidents from whoever builds the compiler. Report the holdout pass rate, not the training rate.
- **Familiarity.** Run `cdlock import` over a corpus of real public deploy workflows. Report the share that transpose with only mechanical rewrites, and list the refusals by code. If most real workflows need redesign, the subset is too narrow, and that number should decide it.
- **Round-trip.** Fuzz `U(T(w))` and `T(U(p))` over generated and real inputs. The target is zero diffs.

## 9. What this cannot fix

- **A malicious commit from a trusted maintainer (xz-utils).** cdlock deploys exactly what was approved. Review and two-person source rules are upstream of it.
- **Malicious code inside the build.** A poisoned dependency can still poison the artifact. cdlock keeps it from reaching credentials and records its egress, and an independent rebuild can catch digest divergence. It cannot make the artifact benign.
- **The broker, the promoter and the policy signers are the new crown jewels.** They need their own isolation, two-person changes and monitoring. Kargo CVE-2026-27111 (promote endpoints skipped their RBAC check) shows the gate is code too.
- **Terraform-style targets need read credentials to plan.** The likely answer is a `plan` environment with a read-only role, producing a plan artifact the deploy job applies. Not designed yet.

## 10. Open questions

1. Name, and whether this ships as a Pushgate feature or a standalone runner.
2. Should a cdlock file also be a valid GitHub workflow (a degraded mode on GitHub runners)? It would help adoption and weaken the guarantee. Leaning no.
3. Verb set for v1: OCI promote, Kubernetes promote, Cloudflare Worker, AWS (CloudFormation/ECS/Lambda). What else do design partners deploy to?
4. Approval UX: passkey on a phone over the intent digest, plus a human-readable rendering of the intent that is itself attested.
5. Cooldown default: 7 days is a guess. Measure it against the worm timelines in the replay corpus before fixing it.
6. `rebuild: independent` for prod: worth the doubled build cost on the artifacts that do reproduce (Go binaries, Workers bundles)?
7. The broker, promoter and policy root are the new targets (Argo CD CVE-2025-55190, Kargo CVE-2026-27111, Storm-0558). Who reviews and red-teams them, and how often?
