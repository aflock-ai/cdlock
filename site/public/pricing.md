---
title: "cdlock pricing"
description: "The core is free. The TestifySec platform provides the attestations."
url: "https://cdlock.dev/pricing"
---

# cdlock pricing

The GitHub Action, the CLI and the in-cluster verifier are open source.
Check and trust need no account and make no network calls. Verify reads any
Archivista you run, with your own keys (`archivista-url` in the Action,
`-archivista` on the CLI). The TestifySec platform provides hosted,
signed evidence.

- **Community**: $0, Apache-2.0. The Action (check, verify, trust, gate), the
  `cdlock` CLI including `trust generate`, `cdlock-verifier` (admission
  webhook or behind Kyverno), every refusal code, the incident suite and the
  examples. Verify with your own keys and Archivista, kept as long as you
  keep it.
- **Developer**: $8.99 per developer per month, billed monthly, for 1 to 3
  developers. cdlock checks signed and stored once the repository is
  enrolled; keyless signing; hosted evidence that verify and the cluster
  verifier read. Evidence is kept for 7 days, long enough to gate a deploy.
- **Platform**: $59 per user per month, billed annually; a user is a
  committer in the last 90 days. 14-day free trial, no credit card.
  Unlimited evidence retention; policies approved by named people;
  compliance mapping and unlimited free read-only auditor seats.
- **Enterprise**: custom. Self-hosted platform or single-host appliance,
  air-gapped deployments, your key management and evidence storage, premium
  support with SLAs.

Already on Pushgate? cdlock is included: a Pushgate plan gives you cdlock's
platform features at the same level.

SOC 2: a Type II audit looks back over months. Developer keeps hosted
evidence for 7 days, so use Platform for an audit trail, or your own
Archivista with the retention you choose.

Full terms: https://www.testifysec.com/pricing
