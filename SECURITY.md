# Security policy

cdlock decides what may reach production, so we treat a way around it as a serious bug: a workflow pattern `cdlock check` should refuse but passes, an image the verifier admits without satisfying evidence, a trust policy the lint accepts that lets another repository or branch assume the role, or a way to make the Action or verifier fail open.

## Report a vulnerability

Report privately through GitHub: on this repository's **Security** tab, choose **Report a vulnerability**. Please don't open a public issue for a vulnerability.

Include what you ran, what cdlock did, and what you expected. A minimal workflow file, policy or image digest that reproduces it helps most. We'll acknowledge the report, keep you informed while we fix it, and credit you in the advisory unless you'd rather we didn't.

## Supported versions

Fixes go into the latest release. Pin the Action to a commit SHA and update to the release that carries the fix.

## Missed refusals that aren't vulnerabilities

A workflow pattern cdlock doesn't check yet, with no bypass of a check it claims to make, is a normal issue: open one with the workflow snippet and the incident or reasoning behind it.
