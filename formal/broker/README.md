# Lean model: the broker's security and threat model

This model is part of the broker's open specification (`docs/broker.md`). The executor implementation is closed source; this model proves the specified decision is safe, and the conformance suite checks the implementation against the same decision.

Build: `lake build` (Lean 4.36, core only, about five seconds). CI builds it on every change.

## Threat model

The adversary is TestifySec, fully compromised: the control plane, its databases and every key it holds, including the platform's Fulcio CA. It writes every field of every work order and can replay any genuine signature it has seen.

| The adversary cannot | Why that holds in a deployment | Where the model assumes it |
|---|---|---|
| Sign with a key it does not hold | Standard signature unforgeability | `Obtainable`: a presented signature is made with a key the adversary holds, or is a genuine one it observed |
| Hold a customer policy root or approver key | Keys are customer-held: approver passkeys, policy signers | `hkeys` in `adversary_cannot_cause` |
| Change the executor's code or configuration | Customer-pinned launch template (Design A) or attested enclave measurement (Design B) | `Config` is a fixed parameter; `step` is the executor |
| Read the executor's memory | Customer-account instance with no shell; or enclave isolation | `State.secret` is observed only through `controlView` |

## What is proved (`Broker/Theorems.lean`)

| Theorem | Statement |
|---|---|
| `never_cause` | If the executor uses the credential, the work order met every pinned condition: policy threshold, approver quorum, policy allows the verb and target, not expired, nonce unused. |
| `adversary_cannot_cause`, `adversary_no_use` | A work order whose approvals the adversary could obtain, with no genuine approver signature over that intent, is refused and causes no credential use. Holding the platform CA buys nothing. |
| `never_see`, `never_see_run` | Noninterference: for any run, the control plane observes exactly the same reports whatever the credentials' values. |
| `single_use` | Across any run, each intent nonce causes at most one credential use, and none if it was already used. |

`Broker/Counterexamples.lean` checks concrete cases by evaluation: duplicate approvals do not make a quorum, approvals for another deploy do not carry over, expiry, reuse, a disallowed target, keys the adversary invents. Its last example is the trap the design avoids: an executor that trusts any approver certified by the platform CA deploys a work order signed only by keys a compromised TestifySec certified, and the specified executor refuses it.

`#print axioms` on the four main theorems shows only Lean's standard axioms (`propext`, `Classical.choice`, `Quot.sound`); there is no `sorry` and no `native_decide`.

## Not covered yet

- **Policy rollback.** The adversary may replay an older, genuinely signed policy with broader rules. The approver quorum over the exact intent still bounds the damage, but the executor needs a monotone minimum policy version and an expiry. Not modelled.
- **Replicated executors.** `single_use` holds per executor. Two replicas with separate nonce ledgers could each use an intent once; replicas need a shared ledger or partitioned nonces.
- **Implementation channels.** `never_see` shows the protocol has no path from the credential to the control plane. Logs, error strings and side channels in the executor binary are for the conformance suite and the audit.
- **Approver compromise.** If a quorum of approvers' devices or the customer's own keys are compromised, every property here is satisfied by a malicious deploy. That is outside any broker's reach.
