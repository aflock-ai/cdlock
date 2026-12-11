---
title: "cdlock pricing"
description: "The core is free. The TestifySec platform provides the attestations."
url: "https://cdlock.dev/pricing"
---

# cdlock pricing

The GitHub Action, the CLI and the in-cluster verifier are open source and
complete on their own. The TestifySec platform provides the attestations:
signed, stored evidence for every check, build and deploy.

- **Community**: $0, Apache-2.0. The Action (check, verify, trust, gate), the
  `cdlock` CLI including `trust generate`, `cdlock-verifier` (admission
  webhook or behind Kyverno), every refusal code, the incident suite and the
  examples. Your own keys and evidence store, kept as long as you keep it.
- **Developer**: from $8.99 per developer per month, billed monthly. Every
  cdlock check signed and stored automatically once the repository is
  enrolled; keyless signing; hosted evidence that verify and the cluster
  verifier read. Evidence is kept for 7 days: enough to gate deploys, not an
  audit trail.
- **Platform**: $59 per user per month, billed annually. Unlimited evidence
  retention for SOC 2 and other audits; policies approved by named people;
  the known-malicious package and CISA KEV gate; commit-to-production
  tracking; compliance mapping and read-only auditor seats.
- **Enterprise**: custom. Self-hosted platform or single-host appliance,
  air-gapped deployments, your key management and evidence storage, premium
  support with SLAs.

Already on Pushgate? cdlock is included: a Pushgate plan gives you cdlock's
platform features at the same level.

Is Developer enough for SOC 2? No. A SOC 2 Type II audit looks back over
months; Developer keeps evidence for 7 days. Audits need Platform.

Full terms: https://www.testifysec.com/pricing
