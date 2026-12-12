# Check this repository's deploy workflows with cdlock

cdlock reads GitHub Actions workflows and refuses the patterns attackers have
used to steal deploy credentials: actions pinned by tag, `${{ }}` in shell,
long-lived cloud keys, checkouts and builds beside a deploy credential, deploy
jobs with no `environment:`, deploy jobs on self-hosted runners. Each refusal
has a stable code and the line it is on, so you can fix it and run the check
again.

Start read-only. Run the check and report what it found before you change
anything, and ask your human before you edit or commit.

## 1. Install the CLI

    curl -fsSL https://cdlock.dev/install.sh | sh
    cdlock version

The installer downloads the release binary for this machine and refuses it
unless its SHA-256 matches the hash pinned in the script. It installs to
`~/.local/bin` and needs no Go, account or sudo. If `~/.local/bin` is not on
PATH, run it as `~/.local/bin/cdlock`. Alternatives:
`brew install aflock-ai/tap/cdlock`, or with Go 1.27.4 or later,
`go install github.com/aflock-ai/cdlock/cmd/cdlock@latest`.

The CLI makes no network calls. Nothing leaves this machine.

## 2. Run the check (read-only)

    cdlock check -profile github -format json .github/workflows

Exit status: 0 means no refusals, 1 means refusals (listed in `findings`), 2
means a usage or file error (fix the command, don't treat it as a pass).

Each finding is `{"code", "message", "file", "line"}`. The message says what
to change. Every code is explained at
https://www.testifysec.com/docs/cdlock/codes.

Report to your human: the files checked, and the findings grouped by file and
code. If no workflow deploys (nothing logs in to a cloud, pushes an image or
runs a deploy command), say so; cdlock checks the workflows that deploy.

## 3. Fix the refusals, with your human's go-ahead

Find the example closest to where this repository deploys and read its
hardened workflow. Each example has the workflow as most teams write it, the
refusals cdlock gives it, and the same deploy rewritten to pass. The hardened
files are templates: keep this repository's triggers, targets, paths and
credentials, and change only what the refusals name.

- Kubernetes: https://cdlock.dev/examples/kubernetes.md
- GKE: https://cdlock.dev/examples/gke.md
- Helm: https://cdlock.dev/examples/helm.md
- Amazon ECS: https://cdlock.dev/examples/aws-ecs.md
- AWS Lambda: https://cdlock.dev/examples/aws-lambda.md
- Elastic Beanstalk: https://cdlock.dev/examples/elastic-beanstalk.md
- Amazon S3: https://cdlock.dev/examples/aws-s3-static-site.md
- Cloud Run: https://cdlock.dev/examples/gcp-cloud-run.md
- App Engine: https://cdlock.dev/examples/app-engine.md
- Azure Container Apps: https://cdlock.dev/examples/azure-container-apps.md
- Azure App Service: https://cdlock.dev/examples/azure-app-service.md
- Cloudflare Workers: https://cdlock.dev/examples/cloudflare-workers.md
- Vercel: https://cdlock.dev/examples/vercel.md
- Heroku: https://cdlock.dev/examples/heroku.md
- Fly.io: https://cdlock.dev/examples/fly-io.md
- Terraform: https://cdlock.dev/examples/terraform.md
- VMs (systemd): https://cdlock.dev/examples/vm-systemd.md

The hardened pattern: a build job builds and publishes the artifact by digest;
a deploy job with `environment:` (required reviewers) checks out nothing and
builds nothing, takes a short-lived OIDC credential, and deploys exactly that
digest. Actions are pinned to full commit SHAs.

Propose the changes as a diff and wait for approval. Change one workflow at a
time and run the check again after each change.

## 4. Run the check on every pull request

With your human's approval, add `.github/workflows/cdlock.yml`. It runs the
cdlock Action pinned to a release commit, reads the repository and nothing
else, and with `attest: "false"` sends nothing anywhere:

```yaml
name: cdlock
on:
  pull_request:
    paths: [".github/workflows/**"]
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: "false"
      - uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          attest: "false"
```

Run `cdlock check -profile github .github/workflows/cdlock.yml` on it too; it
passes. cdlock runs this exact file on its own repository.

## 5. Optional: verify and trust

These need decisions from your human; don't set them up unasked.

- Verify: the deploy job's first step proves the artifact's signed build
  evidence against a signed policy, from the platform or from your own
  Archivista (`archivista-url`). It needs CI that signs evidence
  (https://cilock.dev) and a policy. Docs: https://www.testifysec.com/docs/cdlock/
- Trust: `cdlock trust generate -repo OWNER/NAME -environment production -account ID`
  writes an AWS IAM role trust policy pinned to one repository and
  environment. Repositories created after 2026-07-15 use GitHub's immutable
  OIDC subjects: add `-owner-id` and `-repo-id`
  (`gh api repos/OWNER/NAME -q '.owner.id, .id'`). `cdlock trust -environment
  production ROLE.json` lints one.

## When you finish

Tell your human what you checked, what you changed (with the diffs), what
still refuses and why, and any GitHub or cloud settings they need to make
themselves, such as required reviewers on the deploy environment.

## Rules

- Never silence a refusal by moving code where the check can't see it, hiding
  a tool install inside an action, or renaming a secret. Fix the pattern.
- Never paste or ask for a secret, key or token in chat.
- Never change cloud roles, environments or repository settings without your
  human's approval.
