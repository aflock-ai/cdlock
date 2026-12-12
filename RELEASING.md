# Releasing cdlock

Every cdlock release can be checked by anyone, offline, with
[cilock](https://cilock.dev). Two checks are available, and they are independent:

1. **Rebuild it.** `scripts/release.sh verify` rebuilds every binary from the
   tagged source and refuses unless each sha256 equals the one committed in
   `shim/release.json` before the tag existed.
2. **Verify its provenance.** `cilock verify` checks that the binary was produced
   by this repository's release workflow, from the tagged commit, by a build
   command that exited 0, and that the signed release policy allows all of it.

## Verify a release

You need `cilock` ([install](https://cilock.dev)), `gh` or `curl`, and a POSIX shell.

```sh
TAG=v0.1.1
mkdir "cdlock-$TAG" && cd "cdlock-$TAG"
gh release download "$TAG" -R aflock-ai/cdlock
sha256sum -c SHA256SUMS            # macOS: shasum -a 256 -c SHA256SUMS
COMMIT=$(gh api "repos/aflock-ai/cdlock/commits/$TAG" -q .sha)
curl -fsSLO "https://raw.githubusercontent.com/aflock-ai/cdlock/$TAG/scripts/verify-release.sh"
sh verify-release.sh . "$TAG" "$COMMIT"
```

Each binary prints one `ok` line with its sha256. Anything else exits non-zero
and prints cilock's reason.

`verify-release.sh` is a thin wrapper. The command it runs for each binary is:

```sh
cilock verify cdlock_linux_amd64 \
  --policy release-policy.json \
  --platform-url "" --enable-archivista=false \
  -a "cdlock-$TAG.source-git.att.json" \
  -a "cdlock-$TAG.build.att.json" \
  --policy-ca-roots fulcio-roots.pem \
  --policy-timestamp-servers tsa-cert-1.pem \
  --policy-timestamp-servers tsa-cert-2.pem \
  --policy-emails colek42@gmail.com \
  --policy-fulcio-oidc-issuer https://platform.testifysec.com/fulcio/oidc \
  -s "sha1:$COMMIT"
```

(`tsa-cert-1.pem` and `tsa-cert-2.pem` are the two certificates in
`tsa-chain.pem`; cilock takes them one per flag.)

What a pass means:

| Check | Where it is enforced |
| --- | --- |
| `release-policy.json` was signed by `colek42@gmail.com` through the TestifySec platform's Fulcio | `--policy-emails`, `--policy-fulcio-oidc-issuer`, `--policy-ca-roots` |
| Both envelopes were signed by `.github/workflows/release.yml` in `aflock-ai/cdlock` (repository id 1492080903), on a GitHub-hosted runner, started by a push of a `v*` tag | the policy's functionary certificate constraints |
| The attested commit carries a release tag | `release/rego/release-tag-at-commit.rego` |
| The build command (`scripts/release.sh verify`) exited 0, so every binary matched its committed sha256 | `release/rego/commandrun-exit-zero.rego` |
| The signing key could not be read from the signer's memory during the build | `release/rego/commandrun-keyguard-l3.rego` |
| This binary's sha256 is one of the build step's products | cilock's product check against the Merkle tree in `build.att.json` |
| The build step is tied to `$COMMIT` | `-s sha1:$COMMIT` |

`fulcio-roots.pem` and `tsa-chain.pem` are committed in `release/`, so you can
compare the copy in the release with the copy in git, or fetch them yourself
from `https://platform.testifysec.com/.well-known/judge-configuration`
(`signing.trust_bundle_pem` and `signing.tsa_cert_chain_url`).

The Rego modules in `release/rego/` are the same files TestifySec's own cilock
release policy uses.

## Cut a release

Maintainers only. A release is a reviewed pull request, then a tag push.

1. **Pin.** `scripts/release.sh pin vX.Y.Z` builds every target with Go
   1.27.4 and writes `shim/release.json`.
2. **List the tag** in the `on.push.tags` list of `.github/workflows/release.yml`.
   cdlock's own `push-glob` rule refuses a pattern there, so each release is
   authorized by the commit that adds its tag.
3. **Open a pull request** with both changes. CI rebuilds and refuses any sha256
   that differs from the pin.
4. **Tag the merged commit** and push the tag. Only repository admins can create
   `v*` tags (tag ruleset "release tags"), and the `release` environment accepts
   only `v*` tags.

The workflow then:

- checks that the tag names the pinned version, and that the platform still
  serves the trust roots committed in `release/`;
- installs cilock at a pinned sha256;
- signs `source-git` and `build` envelopes keyless with the workflow's GitHub
  identity, through the platform Fulcio and timestamp authority, and stores them
  in Archivista;
- uploads that evidence as the `evidence` artifact;
- runs `scripts/verify-release.sh` on every binary, the same check users run;
- and only then publishes: a separate job holding `contents: write` checks out
  nothing, builds nothing, and uploads only files whose sha256 the build job
  reported.

A `-rc.N` tag publishes a prerelease.

## Change the release policy

The policy body is generated, and it is signed by a person.

```sh
release/make-policy.py trust   # only when the platform's PKI changes
release/make-policy.py body    # writes release/release-policy.body.json
cilock policy validate -p release/release-policy.body.json --strict
```

CI refuses a stale body. Before signing, test the body against real evidence:
sign it with a throwaway key, check that `cilock verify` passes the binaries from
an `evidence` artifact, then remove a pin (for example the tag ref) and check
that it fails. Then sign it as `colek42@gmail.com`, the identity verify-release.sh pins:

```sh
cilock sign --human -f release/release-policy.body.json -o release/release-policy.json
```

`--human` opens a browser to log in to the platform; the signature is keyless,
by that identity.

The body expires 2029-12-31, when the platform Fulcio CA expires.
