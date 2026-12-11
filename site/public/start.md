# Check this repository's deploy workflows with cdlock

cdlock reads GitHub Actions workflows and refuses the patterns attackers have
used to steal deploy credentials: actions pinned by tag, `${{ }}` in shell,
long-lived cloud keys, checkouts and builds beside a deploy credential, deploy
jobs with no `environment:`. Each refusal has a stable code and the line it is
on, so you can fix it and run the check again.

You do the work. Say to your human only the lines marked SAY, plus anything
that blocks you.

## 1. Install the CLI

    go version
    go install github.com/aflock-ai/cdlock/cmd/cdlock@main
    cdlock version

It needs Go 1.27.4 or later. If `go` is missing or older, stop.
SAY: "cdlock's CLI needs Go 1.27.4 or later. Install it from https://go.dev/dl/ and I'll continue."

The CLI makes no network calls. Nothing leaves this machine.

## 2. Run the check

    cdlock check -profile github -format json .github/workflows

Exit status: 0 means no refusals, 1 means refusals (listed in `findings`), 2
means a usage or file error (fix the command, don't treat it as a pass).

Each finding is `{"code", "message", "file", "line"}`. The message says what
to change. The codes are listed at https://cdlock.dev/llms-full.txt.

If there are no deploy workflows (nothing logs in to a cloud, pushes an image
or runs a deploy command), there is little for cdlock to do.
SAY: "cdlock found no deploy workflows here; it checks the workflows that deploy."

## 3. Fix the refusals

Find the example closest to where this repository deploys and read its
hardened workflow. Each example has the workflow as most teams write it, the
refusals cdlock gives it, and the same deploy rewritten to pass:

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

Change one workflow at a time and run the check again after each change.
Show your human the diff before you commit it.

## 4. Run the check on every pull request

Add `.github/workflows/cdlock.yml`. Pin cdlock to the commit you installed:

    git ls-remote https://github.com/aflock-ai/cdlock main

Put that commit in place of COMMIT:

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
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0
        with:
          go-version: "1.27.4"
          cache: "false"
      - run: go install github.com/aflock-ai/cdlock/cmd/cdlock@COMMIT
      - run: cdlock check -profile github -format github .github/workflows
```

Run `cdlock check -profile github .github/workflows/cdlock.yml` on it too; it
passes. Once the Action's first release (v0.1.1) is published you can replace
the last two steps with `uses: aflock-ai/cdlock@<commit>`; see
https://github.com/aflock-ai/cdlock#add-it-to-github-actions.

## 5. Optional: verify and trust

These need decisions from your human; don't set them up unasked.

- Verify: the deploy job's first step proves the artifact's signed build
  evidence against a signed policy. It needs CI that signs evidence
  (https://cilock.dev) and a policy. Docs: https://www.testifysec.com/docs/cdlock/
- Trust: `cdlock trust generate -repo OWNER/NAME -environment production -account ID`
  writes an AWS role trust policy pinned to one repository and environment;
  `cdlock trust -environment production ROLE.json` lints one.

## Rules

- Never silence a refusal by moving code where the check can't see it, hiding
  a tool install inside an action, or renaming a secret. Fix the pattern.
- Never paste or ask for a secret, key or token in chat.
- Never change cloud roles, environments or repository settings without your
  human's approval.
