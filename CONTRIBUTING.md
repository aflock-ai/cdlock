# Contributing to cdlock

Thanks for helping. The most useful contributions are real deploy workflows: a pattern cdlock should refuse, a deploy target it has no example for, or a refusal that fires on something safe.

## Report a missed refusal or a false one

Open an issue with the smallest workflow that shows it, what `cdlock check -profile github` printed, and what you expected. For a missed refusal, say which incident or attack it enables. For a false one, say why the pattern is safe.

## Build and test

```sh
go test ./...
go run ./cmd/cdlock check -profile github examples/*/github.yml
```

Every refusal has a stable code. A new rule comes with:

- a fixture in `testdata/attacks/` (a real incident where there is one) whose header lists exactly the codes it must produce, and
- updated `# expect:` headers on any example whose findings change; `TestExamples` requires them to match exactly.

## Add a deploy target

Add `examples/<target>/github.yml`, the workflow as the vendor's docs or starter workflow show it, with `# profile: github` and `# expect: <codes>` on lines 2 and 3, and `examples/<target>/hardened.yml`, the same deploy rewritten so `cdlock check -profile github` reports nothing. Don't reach zero by hiding a tool install inside an action; deploy with a preinstalled CLI or the vendor's API.

## The site

`site/` is cdlock.dev. Its examples section is generated: run `python3 -I site/build_examples.py findings.json` (findings from `cdlock check -format json examples/*/github.yml`) and commit the result; CI fails if it drifts. The walkthrough films come from `site/walkthrough/` and are rebuilt by maintainers, since they need a recorded run and narration.

## Pull requests

Keep changes focused, include tests, and run `gofmt`. By contributing you agree your work is licensed under Apache-2.0.
