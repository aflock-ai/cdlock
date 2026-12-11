#!/usr/bin/env python3
"""Generate the "what cdlock adds, and why" section of cdlock.dev from
testdata/valid/site-annotated.yml, which CI proves checks clean and
round-trips through the policy transposition. Rewrites the section between
the additions markers in site/public/index.html.

  python3 -I site/build_additions.py
"""
import html
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from build_examples import hl  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SRC = os.path.join(ROOT, "testdata", "valid", "site-annotated.yml")

# Each addition: the text that must appear on its lines, title, what, why.
ADDITIONS = [
    (["runs-on: cdlock/hermetic", "runs-on: cdlock/deploy"], "Runner class",
     "A trust boundary instead of a host label. Every job gets a fresh VM, the node's hardware-backed identity signs the evidence, and deploy jobs run on a separate pool from builds.",
     "Reused self-hosted runners let attackers stay: PyTorch in 2024, and Shai-Hulud registering infected hosts as runners in 2025."),
    (["egress:"], "Egress",
     "The hosts a job may reach. A job with no list reaches nothing, and a deploy job reaches only the broker. Adding a host widens the policy, so people have to sign again.",
     "Stolen secrets have to leave somehow. Codecov's uploader and GhostAction's workflows posted them to servers the attackers ran."),
    (["artifacts: { produces", "artifacts: { consumes"], "Artifacts",
     "Build outputs move between jobs by digest, never through a cache or a shared workspace. A deploy job can only consume what a job it needs produced.",
     "Ultralytics (2024) and mistralai (2026) shipped code from a cache that a lower-trust job had poisoned."),
    (["uses: cdlock/oci-publish"], "Built-in verbs",
     "Steps the runner implements and never downloads. oci-publish computes the image digest and records it as the subject the cluster later verifies, so nobody copies a digest by hand.",
     "Steps that hold power should run no third-party code. In 2025 every tag of tj-actions/changed-files was moved to a malicious commit."),
    (["environment: production"], "Environment",
     "Marks a deploy job: cdlock verbs only, no run:, no third-party actions. What production means, its credentials, approvers and targets, lives in the signed policy, not in this file.",
     "A pull request can name production but cannot change it. GhostAction used stolen tokens to push new workflows straight into repositories."),
    (["uses: cdlock/verify"], "Verify",
     "Before anything changes, checks the artifact's build evidence against the signed policy: which steps ran, on which runners, with which exact commands.",
     "Ultralytics' malware shipped with valid signed provenance. Provenance says where something was built; the policy says whether people approved how."),
    (["uses: cdlock/approve"], "Approve",
     "Waits for the environment's quorum of people to sign this exact deploy: artifact digest, target and policy. The approver, the author and whoever triggered the run must all differ.",
     "GitHub's prevent-self-review setting only blocks whoever triggered the run, so a compromised maintainer can still author the change."),
    (["uses: cdlock/aws-deploy"], "Deploy verbs",
     "The broker checks the signed intent, mints a credential that lasts minutes, and makes the AWS call itself. The credential never enters this job.",
     "tj-actions (2025) and Trivy (2026) read secrets straight out of runner memory. Here there is nothing in that memory to read."),
    (["permissions: {}", "- id: image"], "No token, named steps",
     "The job token grants nothing, because capabilities come from the broker. Every step has an id, which names its policy step, so a reviewer's diff stays stable.",
     "Nx (2025) used a workflow's default read/write token to push a branch and start its own release."),
]


def main():
    lines = open(SRC).read().rstrip("\n").split("\n")
    marks = {}
    for n, (needles, *_rest) in enumerate(ADDITIONS, 1):
        hit = False
        for i, ln in enumerate(lines, 1):
            if any(nd in ln for nd in needles):
                marks.setdefault(i, n)
                hit = True
        if not hit:
            raise SystemExit(f"addition {n} matches no line of {SRC}")
    rows = []
    for i, ln in enumerate(lines, 1):
        n = marks.get(i)
        if n:
            rows.append(f'<span class="al" data-n="{n}"><i>{i}</i>{hl(ln)}<b class="mk" aria-hidden="true">{n}</b></span>')
        else:
            rows.append(f'<span><i>{i}</i>{hl(ln) or " "}</span>')
    items = []
    for n, (_needles, title, what, why) in enumerate(ADDITIONS, 1):
        items.append(f'<li data-n="{n}" tabindex="0"><span class="mk" aria-hidden="true">{n}</span><div><h3>{html.escape(title)}</h3><p>{html.escape(what)}</p><p class="why"><b>Why</b> {html.escape(why)}</p></div></li>')
    section = f'''<!-- additions:start (generated by site/build_additions.py; do not edit by hand) -->
<section id="language" class="section">
  <div class="wrap">
    <span class="eyebrow">What cdlock adds to a workflow</span>
    <h2>Everything else is plain GitHub Actions.</h2>
    <p class="lede wide">A cdlock workflow is a GitHub Actions workflow with a few additions, and each one answers a way deploy credentials were actually stolen. Today the checker requires every one of them, refine refuses a change that widens any of them, and the in-cluster verifier enforces the signed policy they become. The runner and broker that enforce them while a job runs are designed and not yet built.</p>
    <div class="additions">
      <div class="sample-terminal code-card add-code" role="region" aria-label="An annotated cdlock deploy workflow">
        <div class="terminal-top"><span class="dots" aria-hidden="true"><i></i><i></i><i></i></span><span>.cdlock/workflows/deploy.yml</span><span class="sample-tag">annotated</span></div>
        <pre class="ex-code"><code>{"".join(rows)}</code></pre>
      </div>
      <ol class="add-list">
        {"".join(items)}
      </ol>
    </div>
  </div>
</section>
<!-- additions:end -->'''
    page_path = os.path.join(ROOT, "site", "public", "index.html")
    page = open(page_path).read()
    if "<!-- additions:start" in page:
        a = page.index("<!-- additions:start")
        b = page.index("<!-- additions:end -->") + len("<!-- additions:end -->")
    else:
        # First run: replace the hand-written language section.
        marker = '<span class="eyebrow">The language</span>'
        m = page.index(marker)
        a = page.rindex("<section", 0, m)
        b = page.index("</section>", m) + len("</section>")
    page = page[:a] + section + page[b:]
    open(page_path, "w").write(page)
    print(f"{len(ADDITIONS)} additions on {len(marks)} lines")


if __name__ == "__main__":
    main()
