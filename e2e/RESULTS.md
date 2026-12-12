# End-to-end results, 2026-12-11

Real evidence signed by cilock (keyless, an enrolled platform agent's SPIFFE identity on a build host under the TestifySec Platform Fulcio CA, platform TSA) and stored in the TestifySec platform's Archivista. Policies written with the scripts here and signed with a local P-256 key (`cilock sign -k ... --offline`). Verified with `cdlock-verifier` built from this branch, and with `cilock verify` where noted.

## The pipeline that produced the evidence

A small Go service in its own git repository, each stage its own `cilock run --material-manifest --upload-inventories`, all on one commit:

| step | command | attestors that matter |
|---|---|---|
| build | `go build` + `crane append -o image.tar` | git (hardened), command-run, product `image.tar` |
| push | `crane push image.tar <ref>` (must be direct: cilock records a registry digest only from a direct `crane`/`docker push`) | oci `registrydigest` subject |
| sbom | `syft scan docker-archive:image.tar -o spdx-json=...` | `https://spdx.dev/Document` |
| vuln | `trivy image --input image.tar --format json` | trivy (schema v2) |
| sast | `semgrep scan --config p/golang --json` | semgrep |

`supply_chain_policy.py` requires all five, from the pinned signer: push, sbom and vuln with `artifactsFrom: [build]` and `requiredArtifacts: [image.tar]` (they pushed and scanned exactly the bytes build produced), Rego on the push (an image was pushed), SAST (scan complete, no errors, no critical or high), SBOM (SPDX 2.x, at least one package) and vulns (no critical or high, failing count read from trivy's `{fail, pass}` objects).

## Verify mode (`cdlock-verifier verify`)

| case | result |
|---|---|
| single-step policy, real digest | pass |
| digest nobody built | refused: policy verification failed |
| policy checked under another key | refused: signature names another key |
| policy edited after signing | refused: no valid signature |
| policy pinning another signer identity | refused |
| no Archivista token | refused: 401 (fail closed) |
| supply-chain policy, clean image, commit seeded (`cilock verify`, person's session) | **pass**: build, push, sast, sbom, vuln all bound to the commit; the digest bound to push |
| supply-chain policy, image linking `golang.org/x/text` v0.3.7 | **refused: "3 high vulnerabilities"** (CVE-2022-32149 and two more) |
| supply-chain policy with only the digest as a seed | refused: rookery searches only the seeds it is given, so commit-linked steps are never found. Fixed: the verifier now finds the commit from the image's push collection and binds to it |
| supply-chain policy through `cdlock-verifier` with an enrolled agent's bearer | refused: the platform lets an agent bearer read attestation content only; the `artifactsFrom` producer lookup needs a person's session or an API token with the scope |

## Gate (`cdlock-verifier gate`)

| case | result |
|---|---|
| Pushgate verdict, the commit Pushgate judged (judge `764923ed`) | pass |
| another release, repository, repository id, tenant or policy digest | refused, each with the field |
| the landed commit (`cd0f69ed`; the lander rebases) | refused: no verdict for that commit |
| CI policy, the built commit | pass |
| CI policy, another commit | refused (commit binding) |
| CI policy pinning another signer | refused |

## In-cluster (k3s v1.32.5 in k3d, cert-manager v1.21.3)

cdlock's own admission webhook (`deploy/kubernetes/cdlock-verifier.yaml`, image built from this branch):

| case | result |
|---|---|
| Pod, built image by digest | admitted |
| Pod, same image by tag | denied: `image-not-digest` |
| Pod, digest nobody built | denied: `evidence-refused` |
| Deployment, built image by digest | admitted |
| Deployment, good image plus a tagged sidecar | denied: `busybox:1.36: image-not-digest` |
| namespace without `cdlock.dev/enforce=true` | untouched |
| verifier scaled to zero | denied: webhook has no endpoints (fails closed) |

Kyverno:

| Kyverno | ClusterPolicy (`apiCall` + `caBundle`) | ValidatingPolicy (`http.Client(ca)`) |
|---|---|---|
| 1.19.2 | works: digest admitted, tag and unbuilt digest denied, unenforced namespace untouched | broken in Kyverno: `no such overload: Post(libs.mockAwareHTTPContext, ...)`; denies everything |
| 1.20.0 | refused at create: Kyverno 1.20 no longer runs ClusterPolicy | broken in Kyverno: `unsupported conversion to ref.Val`; denies everything |

## Not covered by this run

- The Action's verify, trust and gate modes on a GitHub-hosted runner with real credentials. Its check mode has run there from the published v0.1.1 release: cdlock's own pull-request check (`.github/workflows/cdlock.yml`), run 48905251628, `3 file(s), 0 refusal(s)`.
- `trust` mode with `role-arn` against a real AWS role.
- The supply-chain policy through `cdlock-verifier` (CLI and cluster) with a credential that may do the producer lookup.

## Tracing cost (cilock run --trace), 2026-12-11

`go build -a` of cdlock and a two-request `curl` step, timed bare, under `cilock run` without tracing, and traced.

| where | bare | cilock, no trace | traced |
|---|---|---|---|
| GitHub-hosted `ubuntu-24.04` (2 vCPU), eBPF backend under `sudo`, 3 rounds | 14.3-14.4 s (19.4 s cold) | 14.2-14.6 s | 24.9-26.3 s (about 1.75x) |
| same runner, ptrace backend, 1 round | | | 51.6 s (about 3.6x) |
| agent-dfw1 (48 threads, load 17-34), ptrace backend (eBPF not permitted for that user), 5 rounds | 4.6-5.1 s | 4.6-5.0 s | 29.1-30.1 s (about 6x) |

- eBPF needs root on the runner (`unprivileged_bpf_disabled=2`); the runner user has passwordless sudo.
- With eBPF every process is listed with its network activity. Connections record destination IP and port; the TLS server name and the DNS query name are not recorded yet, so egress rules match IPs and CIDRs until they are.
- Untraced `cilock run` costs nothing measurable beyond about 0.1 s of start-up.
