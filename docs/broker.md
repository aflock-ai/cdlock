# The cdlock broker

Status: design, 2026-12-10. Not built. This expands DESIGN.md section 4.3.

The broker executor is a closed-source, paid TestifySec product. Its decision is modelled in Lean in `formal/broker`, with the threat model and what is and is not proved. What it must check is not: the work-order format and the verification rules in this document are the open specification, so customers and auditors can hold any implementation to them, and a customer can write their own executor.

## Why it exists

In every CI credential theft studied for cdlock, the deploy credential sat in the same VM as code an attacker could influence. GitHub's OIDC token does not change that: in the mistralai incident (2026-05) cache-poisoned code read the token out of runner memory. So in cdlock the deploy job never holds a credential. It asks the broker, and the broker decides and acts.

Targets that can pull do not need the broker at all. For Kubernetes with Flux or any cluster running cdlock-verifier, `cdlock/k8s-promote` writes a signed promotion record and the in-cluster promoter verifies and applies it. The broker serves the targets that cannot pull: AWS and other cloud APIs, Cloudflare, registries, VMs.

## One request, end to end

Take `cdlock/aws-deploy` with `service: ecs`.

1. **The runner asks with no credential.** The deploy VM posts `{verb, with, intent, run}` to the broker over mTLS. This is the only egress a deploy job has.
2. **The broker authenticates the node.** The mTLS client certificate must be the TPM-backed SPIFFE ID of a `cdlock/deploy` node (cilockd node identity). Build nodes, laptops and GitHub runners cannot present one. Write access to the repository grants nothing.
3. **The broker re-verifies everything itself.**
   - The deploy intent (`deploy-intent/v0.1`, see attestations.md) carries the environment's quorum of approver signatures, approver differs from author and triggerer, and `not_after` has not passed.
   - The requested verb and `with` equal what the signed policy pins for that step.
   - The artifact digest's evidence satisfies the signed policy. This is the same `internal/rookeryverify` code the in-cluster verifier runs, so one implementation sits behind both gates.
   - The intent has not been used before (single-use ledger keyed by intent digest).
4. **It mints a narrow, short-lived credential.** The platform's federation-token issuer signs a token whose subject names the exact environment and intent, with a 5 minute life and an audience per cloud. The cloud exchanges it:
   - AWS: `AssumeRoleWithWebIdentity` with a session policy limited to the target resource ARN, at most 15 minutes.
   - Google Cloud: workload identity federation with attribute conditions on the exact subject.
   - Azure: federated identity credential on the exact subject.
   - Cloudflare: the existing CF broker, with a rule bound to one exact SPIFFE ID.
   Trust policies match exact claims and never wildcards.
5. **It makes the call and returns only the result.** The credential lives in broker memory for seconds and is dropped. A memory-scraping payload in the deploy VM finds nothing, and an exfiltration channel has nothing to carry.
6. **It records evidence.** The broker signs a `cdlock-verb/v0.1` attestation (verb, `with`, resolved digests, result) and a credential-use record, stored in Archivista. A credential-use record with no matching intent is an alarm.

## Where it runs: TestifySec never holds the credentials

Two properties, both required:

1. **Never see.** No process TestifySec controls holds a customer credential in readable memory.
2. **Never cause.** TestifySec cannot make a customer credential get used, for example by forging an approval or a policy. A broker that hides credentials but executes whatever TestifySec's control plane sends is still a TestifySec-controlled credential.

### Design A (default): hosted control plane, executor in the customer's account

- TestifySec hosts the control plane: policies, approvals, the ledger, alarms, the UI.
- The **executor**, the only part that touches credentials, is a small container in the customer's account. It uses the customer's own workload identity (an IAM task role, GCP workload identity, Azure managed identity). It has no long-lived keys, and no TestifySec token is in its trust chain.
- The executor calls out to fetch signed work orders. Nothing at TestifySec can connect in.
- The executor verifies every work order against **trust roots the customer holds**, pinned at install:
  - the environment policy carries a threshold of signatures from the customer's own signers;
  - the deploy intent carries a quorum of approvals signed with the approvers' own passkeys, or certificates that chain to the customer's identity provider.
  Approvals that chain only to TestifySec's platform Fulcio are not enough: whoever controls that CA could mint a certificate for an approver who does not exist.
- The credential is minted inside the executor, scoped by a session policy to one resource ARN, used once and dropped. TestifySec receives the result and a signed credential-use record, which is metadata only.
- If TestifySec is fully compromised, an attacker can queue work orders, and the executor refuses them because the signatures do not chain to the customer's roots. The worst case is a denial of service, never a credential use.
- The customer can cut TestifySec off at any time by revoking the executor's outbound access or its role. There is nothing at TestifySec to rotate.

### Design B (premium): fully hosted, inside an attested enclave

For customers who want no infrastructure, TestifySec runs the executor in a confidential computing enclave, and the customer's trust policy pins the enclave's measured code rather than TestifySec:

- **Google Cloud:** Confidential Space with workload identity federation conditions on the attested image digest.
- **AWS:** the executor's token-signing key is generated inside a Nitro Enclave and never leaves it. KMS key policies can require `kms:RecipientAttestation:ImageSha384` to equal the published measurement, and the customer's OIDC trust pins the issuer key only that enclave holds.
- **Azure:** confidential containers with secure key release gated on the attestation policy.

The customer checks which code runs by measurement: the executor builds reproducibly, every released measurement is published to a transparency log, and the customer pins a specific measurement, so an upgrade needs the customer to pin again. Because the executor is closed source, what the measured code does rests on an independent audit, and source review under NDA or escrow for federal and enterprise customers; the pin makes any unreviewed change visible. Operators get no shell, no memory access, and no way to change the code without changing the measurement. Design A's customer-held policy and approval roots apply inside the enclave too.

### In both designs

- Credentials last 15 minutes or less, are scoped to one resource, and each intent works once.
- The customer's own cloud audit log (CloudTrail or its equivalent) is reconciled against the signed ledger. A credential use with no matching intent alarms on the customer's side as well as TestifySec's.
- Metadata sent to TestifySec (digests, targets, timing) can be encrypted to a customer key.

## Risks

- The broker, the policy signers and the federation issuer become the most valuable targets. They need two-person changes, their own isolated deploy path, and monitoring of every credential-use record. Kargo CVE-2026-27111, where promote endpoints skipped their authorization check, is the failure to design against.
- Every verb is code that runs with a real credential. The catalog stays small and typed, which is why deploy jobs cannot run arbitrary commands.
- Terraform needs read credentials to plan. The plan runs under a read-only role, the approvers sign the plan, and apply executes exactly that plan file.

## What exists and what is new

Exists in TestifySec's platform: the federation-token issuer, the Cloudflare broker with exact-SPIFFE rules, cilockd node identity, signed policy distribution through Pushgate, and `rookeryverify` in this repository.

New: the broker service, the verb adapters, the intent format and single-use ledger, and the runner that calls them. A reasonable first cut is AWS only, self-hosted, reusing `rookeryverify`.

## Metadata confidentiality

Credentials never reach the control plane, so its database holds metadata: policies, intents (targets, artifact digests), approvals and ledger entries. To keep TestifySec from reading that too:

- **End-to-end encryption under a customer key.** The executor and the customer's browser encrypt intents, approvals and ledger entries to a key the customer holds (in their KMS, or derived from approver passkeys). The control plane stores signed, opaque envelopes and forwards them.
- **Blind indexes.** Lookups the control plane must serve (by intent, by environment) use HMAC tags under the customer key, so the server matches equal values without learning them.
- **Plaintext work runs in the customer's account.** Alarms on a credential use with no matching intent, and reconciliation against CloudTrail, run in the executor, which already holds the plaintext. The approvals UI decrypts in the approver's browser.
- **Billing from signed counters.** The executor signs periodic totals (protected environments, deploys) and TestifySec bills from those, without seeing individual events.

What remains visible to TestifySec: which tenant is active, when, and roughly how much.

**Homomorphic encryption was considered and not used.** The credential cannot be ciphertext, because cloud APIs need it in the clear. The broker's central property is integrity (TestifySec cannot cause a deploy), which customer-held signatures provide and which homomorphic encryption does not: it hides inputs from a server but does not stop a server computing the wrong function. And the control plane mostly stores and forwards signed blobs, which needs ordinary encryption. The few computations it would run are cheaper to move into the executor than to run under a fully homomorphic scheme. Signed counters cover the one aggregate TestifySec needs, billing, without new cryptography.

## Where the executor runs: Pushgate compute

Pushgate compute (judge `docs/design/planned/pushgate-compute.md`, #25365) is the substrate, so the executor is a workspace role, not a new runtime:

- **Design A is compute phase 1.** NitroTPM workspaces launched in the customer's own AWS account through a CloudFormation role with an ExternalId, from a stack-pinned launch template (no sshd, no SSM agent, user data ignored). The pinned template is what keeps the platform from changing what the executor runs.
- **Design B is compute phase 2**, in TestifySec's account, and waits on the workspace attestation in that design's section 4.8. Today compute identifies a workspace (NitroTPM EK) but does not attest its measurement.
- **Runner classes map onto cilockd backends** (`cilockd-runner-backends.md`): `cdlock/hermetic` is the `compute` backend (Nix closure, ALPS 2, node-signed), `cdlock/deploy` is a separate workspace pool, and the deploy-node identity the executor authenticates is the workspace node identity compute enrolls.
- **Open question for the compute owner:** compute runs committed flake steps and takes no argv, while cdlock `run:` steps carry a script. Either the cdlock runner compiles `run:` into flake steps, or compute accepts a pinned argv step.
