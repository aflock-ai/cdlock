---
title: "cdlock example: Elastic Beanstalk"
url: "https://cdlock.dev/#examples"
---

# Deploying to Elastic Beanstalk

Today's workflow: The einaregilsson/beanstalk-deploy README (AWS publishes no Beanstalk action): long-lived keys in repository secrets, zip and deploy in one job, actions by tag.

`cdlock check -profile github` gives it 10 refusals:

- line 1, `permissions-missing`: set top-level permissions; the legacy default token can write to the repository
- line 8, `deploy-no-environment`: job build deploys (einaregilsson/beanstalk-deploy@v22) but declares no environment:, so no required reviewer gates it, a cloud's OIDC trust cannot pin an environment, and any secret it reads is a repository secret any branch can read; give it environment: with required reviewers
- line 11, `checkout-persist-credentials`: actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)
- line 11, `deploy-checkout`: a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential
- line 11, `uses-unpinned`: actions/checkout@v6 is not pinned to a full commit SHA; tags and branches move
- line 15, `secrets-reference`: secrets.AWS_ACCESS_KEY_ID: read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC
- line 15, `secrets-reference`: secrets.AWS_SECRET_ACCESS_KEY: read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC
- line 15, `static-cloud-key`: with.aws_access_key passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
- line 15, `static-cloud-key`: with.aws_secret_key passes a long-lived cloud key; use OIDC so a stolen value expires in minutes
- line 15, `uses-unpinned`: einaregilsson/beanstalk-deploy@v22 is not pinned to a full commit SHA; tags and branches move

## The workflow today

```yaml
# The einaregilsson/beanstalk-deploy README (AWS publishes no Beanstalk action): long-lived keys in repository secrets, zip and deploy in one job, actions by tag.
name: Deploy master
on:
  push:
    branches:
      - main
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout source code
        uses: actions/checkout@v6
      - name: Generate deployment package
        run: zip -r deploy.zip . -x '*.git*'
      - name: Deploy to EB
        uses: einaregilsson/beanstalk-deploy@v22
        with:
          aws_access_key: ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws_secret_key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          application_name: MyApplicationName
          environment_name: MyApplication-Environment
          version_label: 12345
          region: us-west-2
          deployment_package: deploy.zip
```

## The same deploy, hardened (0 refusals)

```yaml
# examples/elastic-beanstalk/github.yml, hardened: the deploy that `cdlock check -profile github` passes.
# The build job builds, signs its evidence and publishes by digest. The deploy
# job checks out nothing and builds nothing: it verifies the digest against
# the signed policy, takes a short credential, and deploys exactly that digest.
name: Deploy master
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
            deploy.zip
      - id: digest
        run: echo "digest=$(cat out/digest)" >> "$GITHUB_OUTPUT"
      - id: upload
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9
        with:
          name: bundle
          path: deploy.zip
  deploy:
    needs: [build]
    runs-on: ubuntu-latest
    environment: production
    permissions:
      contents: read
      id-token: write
    concurrency:
      group: deploy-production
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
          name: bundle
      - id: same-bytes
        name: the file deployed is the file verify proved
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: echo "${DIGEST#sha256:}  deploy.zip" | sha256sum -c -
      - id: aws
        uses: aws-actions/configure-aws-credentials@dc15517bef6b1d2dbba9c6871a971c61ecfbc08e
        with:
          role-to-assume: arn:aws:iam::123456789012:role/eb-deploy-production
          role-duration-seconds: "900"
          aws-region: us-west-2
      - id: trust
        name: refuse to deploy if the role's live trust policy was loosened
        uses: aflock-ai/cdlock@072e0d96d287321b094b184eea0c2c5ad370e98f # v0.1.2
        with:
          mode: trust
          role-arn: arn:aws:iam::123456789012:role/eb-deploy-production
          environment: production
      - id: deploy
        name: the application version is named by the verified digest
        env:
          DIGEST: ${{ needs.build.outputs.digest }}
        run: |
          label="${DIGEST#sha256:}"
          aws s3 cp deploy.zip "s3://example-eb-bundles/MyApplicationName/$label.zip"
          aws elasticbeanstalk create-application-version --application-name MyApplicationName \
            --version-label "$label" --source-bundle "S3Bucket=example-eb-bundles,S3Key=MyApplicationName/$label.zip"
          aws elasticbeanstalk update-environment --environment-name MyApplication-Environment --version-label "$label"
```

## Walkthrough transcript

Elastic Beanstalk. This pull request adds the deploy workflow most teams write today. cdlock check reads it and marks ten lines, each where the problem is: actions pinned by tag, a long-lived cloud key, and a secret readable outside the deploy job.

The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys. Both checks pass.

Before anything ships, the deploy gate verifies deploy.zip against the production policy. It passes. Add one byte to deploy.zip, and it is refused. Then it checks the deploy role. Trusting only production, it passes; loosened to any branch, it is refused.

Source: https://github.com/aflock-ai/cdlock/tree/main/examples/elastic-beanstalk
