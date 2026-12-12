---
title: "cdlock example: VMs (systemd)"
url: "https://cdlock.dev/#examples"
---

# Deploying to VMs (systemd)

Today's workflow: An SSH private key in secrets, handed to third-party actions by tag.

`cdlock check -profile github` gives it 8 refusals:

- line 4, `push-glob`: deploy refs are literal; "v*" is a pattern
- line 13, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 13, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 13, `uses-unpinned`: actions/checkout@v4 is not pinned to a full commit SHA; tags and branches move
- line 15, `uses-unpinned`: actions/setup-go@v5 is not pinned to a full commit SHA; tags and branches move
- line 20, `deploy-build`: a deploy job builds or installs nothing while it holds the credential; build in another job and hand over the artifact
- line 22, `uses-unpinned`: appleboy/scp-action@v0.1.7 is not pinned to a full commit SHA; tags and branches move
- line 30, `uses-unpinned`: appleboy/ssh-action@v1 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# An SSH private key in secrets, handed to third-party actions by tag.
name: deploy daemon to vms
on:
  push:
    tags: ["v*"]
permissions:
  contents: read
jobs:
  deploy:
    runs-on: ubuntu-latest
    environment: fleet
    steps:
      - id: checkout
        uses: actions/checkout@v4
      - id: go
        uses: actions/setup-go@v5
        with:
          go-version: "1.24"
          cache: "false"
      - id: build
        run: CGO_ENABLED=0 go build -trimpath -o agentd ./cmd/agentd
      - id: copy
        uses: appleboy/scp-action@v0.1.7
        with:
          host: ${{ secrets.HOSTS }}
          username: deploy
          key: ${{ secrets.SSH_KEY }}
          source: agentd
          target: /usr/local/bin
      - id: restart
        uses: appleboy/ssh-action@v1
        with:
          host: ${{ secrets.HOSTS }}
          username: deploy
          key: ${{ secrets.SSH_KEY }}
          script: sudo systemctl restart agentd
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/vm-systemd/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: deploy daemon to vms
on:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      id-token: write
    outputs:
      digest: ${{ steps.digest.outputs.digest }}
    steps:
      - id: checkout
        uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: "false"
      - id: build
        name: build and attest
        uses: aflock-ai/cilock-action@833376bce2d638e8b3b3379d2937158953b27cae
        with:
          step: build
          argv: |
            make
            agentd
      - id: digest
        run: echo "digest=$(cat out/digest)" >> "$GITHUB_OUTPUT"
      - id: upload
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9
        with:
          name: agentd
          path: agentd
  deploy:
    needs: [build]
    runs-on: ubuntu-latest
    environment: fleet
    permissions:
      contents: read
    concurrency:
      group: deploy-fleet
      cancel-in-progress: false
    steps:
      - id: verify
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: verify
          digest: ${{ needs.build.outputs.digest }}
          policy: ${{ vars.CDLOCK_POLICY }}
          policy-key: ${{ vars.CDLOCK_POLICY_KEY }}
          archivista-token: ${{ secrets.CDLOCK_ARCHIVISTA_TOKEN }}
      - id: fetch
        uses: actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333
        with:
          name: agentd
      - id: same-bytes
        name: the file deployed is the file verify proved
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: echo "${DIGEST#sha256:}  agentd" | sha256sum -c -
      - id: install
        env:
          SSH_KEY: ${{ secrets.FLEET_SSH_KEY }}
          HOSTS: ${{ vars.FLEET_HOSTS }}
        run: |
          install -m 600 /dev/null key && printf '%s\n' "$SSH_KEY" > key
          for h in $HOSTS; do
            scp -i key -o StrictHostKeyChecking=yes agentd "deploy@$h:/tmp/agentd"
            ssh -i key "deploy@$h" 'sudo install -m 755 /tmp/agentd /usr/local/bin/agentd && sudo systemctl restart agentd'
          done
```

## Walkthrough transcript

VMs (systemd). This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks eight lines, each where the problem is: actions pinned by tag, a deploy job that builds code, and a deploy job that checks out the repository.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies agentd against the production policy. It passes. Add one byte to agentd, and it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/vm-systemd
