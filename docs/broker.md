# The cdlock broker

Status: design, 2026-12-10. Not built. This expands DESIGN.md section 4.3.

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

## Where it runs

- **Self-hosted (recommended).** One container in the customer's account with its own workload identity. The customer's cloud roles trust their own broker.
- **Platform-hosted (opt-in).** TestifySec's broker, with customer roles trusting the TestifySec issuer for exact subjects. This makes TestifySec a credential vendor, the CircleCI risk class, so it needs dedicated isolation and is never the default.

## Risks

- The broker, the policy signers and the federation issuer become the most valuable targets. They need two-person changes, their own isolated deploy path, and monitoring of every credential-use record. Kargo CVE-2026-27111, where promote endpoints skipped their authorization check, is the failure to design against.
- Every verb is code that runs with a real credential. The catalog stays small and typed, which is why deploy jobs cannot run arbitrary commands.
- Terraform needs read credentials to plan. The plan runs under a read-only role, the approvers sign the plan, and apply executes exactly that plan file.

## What exists and what is new

Exists in TestifySec's platform: the federation-token issuer, the Cloudflare broker with exact-SPIFFE rules, cilockd node identity, signed policy distribution through Pushgate, and `rookeryverify` in this repository.

New: the broker service, the verb adapters, the intent format and single-use ledger, and the runner that calls them. A reasonable first cut is AWS only, self-hosted, reusing `rookeryverify`.
