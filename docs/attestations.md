# Attestations cdlock policies require

A policy transposed from a cdlock workflow requires these predicate types. Two exist in rookery today; two are new and are produced by the cdlock runner, which is not built yet.

| Step kind | Predicate type | Exists | Rego pins |
|---|---|---|---|
| `run:` | `https://aflock.ai/attestations/command-run/v0.2` | yes | `cmd` equals the full argv; `exitcode` is 0 |
| `uses: owner/repo@sha` | `https://aflock.ai/attestations/github-action/v0.2` | yes | `actionref` equals the pinned ref; `exitcode` is 0 |
| `uses: cdlock/<verb>` | `https://aflock.ai/attestations/cdlock-verb/v0.1` | new | `verb` and `with` equal the workflow's; `result` is `ok` |
| `uses: cdlock/approve` | `https://aflock.ai/attestations/deploy-intent/v0.1` | new | `environment` equals the job's environment |

## Run steps

The argv is `bash --noprofile --norc -eo pipefail -c <script>` (or `sh -e -c <script>` with `shell: sh`). The script is pinned byte for byte.

## cdlock-verb/v0.1

```json
{
  "verb": "oci-publish",
  "with": {"artifact": "image", "path": "out/image.tar", "repository": "ghcr.io/example/api"},
  "resolved": {"digest": "sha256:..."},
  "result": "ok"
}
```

- `with` is recorded exactly as written in the workflow, unresolved, so it matches the policy pin.
- `resolved` holds what the runner computed, such as digests. Policies do not pin it.
- `result` is `ok` or a refusal string.

## deploy-intent/v0.1

Signed by each approver (passkey-backed, through the platform's step-up signing), one envelope per approver; the policy's approve step requires `threshold` distinct functionaries.

```json
{
  "environment": "production",
  "artifacts": {"image": "sha256:...", "manifests": "sha256:..."},
  "target": "prod-us-east-1/api",
  "policy": "sha256:<signed policy>",
  "workflow": "sha256:<workflow and lock at the Pushgate tip>",
  "not_after": "2026-12-10T19:00:00Z"
}
```

## Subjects: what the verifier finds by digest

The in-cluster verifier starts from one subject, the image digest of each container, and asks rookery to verify the namespace's policy against it. rookery finds collections whose subjects include that digest, then follows back-references (the git commit the `git` attestor records) to the steps that never touch the image. For that chain to close, producers must record these subjects:

| Producer | Subjects it must record |
|---|---|
| `cdlock/oci-publish` | the pushed image digest (`cdlock digest` of the tarball), and the git commit as a back-reference |
| `cdlock/publish`, `cdlock/render` | the artifact digest; `render` also the image digests it pinned |
| deploy-lane verbs (`verify`, `approve`, deploy verbs) | the digest of every artifact the job consumes |
| `run:` and action steps | the git commit (recorded by cilock's `git` attestor by default) |

A Pod whose image digest has no `oci-publish` collection, or whose deploy steps never named that digest, has no chain and is refused.
