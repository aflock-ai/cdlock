#!/usr/bin/env python3
"""Generate the examples tabs on cdlock.dev from the repository's examples.

  cdlock check -profile github -format json examples/*/github.yml > findings.json
  python3 -I site/build_examples.py findings.json

Each tab shows a short SVG film for the target (the refusals cdlock gives the
workflow, then that target's path through check, signing, verify, trust and
admission), next to examples/<target>/github.yml with the refused lines
marked and the refusals listed. The section is rewritten between the
examples markers in site/public/index.html, so the page cannot drift from
the examples or the checker.
"""
import html
import json
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TARGETS = [
    ("kubernetes", "Kubernetes"), ("helm", "Helm"), ("aws-ecs", "Amazon ECS"),
    ("aws-lambda", "AWS Lambda"), ("aws-s3-static-site", "Amazon S3"),
    ("gcp-cloud-run", "Cloud Run"), ("azure-container-apps", "Azure Container Apps"),
    ("cloudflare-workers", "Cloudflare Workers"), ("terraform", "Terraform"),
    ("vm-systemd", "VMs (systemd)"),
]
HEADER = re.compile(r"^# (profile|expect):")

# Each target's path through cdlock once its workflow passes. trust covers AWS
# roles; admission covers Kubernetes. The deploy command names the artifact
# by digest, as verify requires.
FLOW = {
    "kubernetes": ("i-cluster", ["check", "sign", "verify", "apply", "admit"], "kubectl apply · image@sha256:…"),
    "helm": ("i-cluster", ["check", "sign", "verify", "apply", "admit"], "helm upgrade --set image.digest=sha256:…"),
    "aws-ecs": ("i-role", ["check", "sign", "verify", "trust", "deploy"], "aws ecs update-service · task image@sha256:…"),
    "aws-lambda": ("i-role", ["check", "sign", "verify", "trust", "deploy"], "aws lambda update-function-code --image-uri …@sha256:…"),
    "aws-s3-static-site": ("i-role", ["check", "sign", "verify", "trust", "deploy"], "aws s3 sync · the bundle verify proved"),
    "gcp-cloud-run": ("i-flow", ["check", "sign", "verify", "deploy"], "gcloud run deploy --image …@sha256:…"),
    "azure-container-apps": ("i-flow", ["check", "sign", "verify", "deploy"], "az containerapp update --image …@sha256:…"),
    "cloudflare-workers": ("i-flow", ["check", "sign", "verify", "deploy"], "wrangler deploy · the bundle verify proved"),
    "terraform": ("i-layers", ["check", "sign", "verify", "trust", "deploy"], "terraform init -lockfile=readonly && terraform apply plan"),
    "vm-systemd": ("i-lock", ["check", "sign", "verify", "deploy"], "install the binary verify proved · systemctl restart"),
}
STATION = {
    "check": ("i-pr", "check", "pull request"),
    "sign": ("i-seal", "CI signs", "cilock"),
    "verify": ("i-seal", "verify", "digest + policy"),
    "trust": ("i-role", "trust", "live role"),
    "deploy": ("i-key", "deploy", "by digest"),
    "apply": ("i-key", "deploy", "by digest"),
    "admit": ("i-cluster", "admit", "cdlock-verifier"),
}


def film(slug, label, fs, renum):
    """An SVG film: the refusals stamp in, then the target's cdlock path."""
    icon, stations, cmd = FLOW[slug]
    esc = html.escape
    t = 0
    out = [f'<svg class="exf" viewBox="0 0 640 420" role="img" aria-label="{esc(label)}: {len(fs)} refusals, then {esc(" → ".join(STATION[x][1] for x in stations))}">']
    out.append(f'<use href="#{icon}" class="exf-ico" x="20" y="18" width="22" height="22"/><text class="exf-h" x="52" y="35">{esc(label)}</text><text class="exf-m" x="620" y="35" text-anchor="end">deploy.yml · {len(fs)} refusal{"s" if len(fs) != 1 else ""}</text>')
    shown = fs[:6]
    for i, f in enumerate(shown):
        t = 3 + i * 4  # tenths of a second
        y = 62 + i * 34
        out.append(f'<g class="exf-a t{t}"><rect class="exf-bad" x="20" y="{y}" width="600" height="28" rx="7"/><text class="exf-l" x="34" y="{y + 19}">L{renum.get(f["line"], f["line"])}</text><text class="exf-c" x="80" y="{y + 19}">✕ {esc(f["code"])}</text></g>')
    if len(fs) > len(shown):
        t += 4
        out.append(f'<g class="exf-a t{t}"><text class="exf-m" x="34" y="{62 + len(shown) * 34 + 18}">+ {len(fs) - len(shown)} more on the right</text></g>')
    t += 8
    out.append(f'<g class="exf-a t{t}"><line class="exf-rule" x1="20" y1="286" x2="620" y2="286"/><text class="exf-m" x="20" y="308">with cdlock</text></g>')
    n = len(stations)
    gap = 600 / n
    for i, st in enumerate(stations):
        t += 5
        ic, name, sub = STATION[st]
        cx = 20 + gap * i + gap / 2
        if i:
            out.append(f'<path class="exf-edge exf-a t{t}" d="M{cx - gap + 26:.0f} 342 H{cx - 26:.0f}"/>')
        out.append(f'<g class="exf-a pop t{t}"><circle class="exf-st" cx="{cx:.0f}" cy="342" r="22"/><use href="#{ic}" class="exf-sti" x="{cx - 11:.0f}" y="331" width="22" height="22"/><text class="exf-sn" x="{cx:.0f}" y="384" text-anchor="middle">{esc(name)}</text><text class="exf-ss" x="{cx:.0f}" y="401" text-anchor="middle">{esc(sub)}</text></g>')
    t += 6
    out.append(f'<g class="exf-a t{t}"><text class="exf-cmdt" x="620" y="308" text-anchor="end">{esc(cmd)}</text></g>')
    out.append('</svg>')
    return "".join(out)


def hl(line):
    """Escape and lightly highlight one YAML line."""
    code, comment = line, ""
    m = re.search(r"(^|\s)#", line)
    if m:
        code, comment = line[: m.start()], line[m.start():]
    out = html.escape(code)
    out = re.sub(r"^(\s*(?:- )?)([\w./-]+)(:)", r'\1<span class="k">\2</span>\3', out)
    out = re.sub(r"(\$\{\{.*?\}\})", r'<span class="x">\1</span>', out)
    if comment:
        out += '<span class="c">' + html.escape(comment) + "</span>"
    return out


def render(path, marks=None):
    """Return (html, new_line_for_original) for a file, dropping test headers."""
    marks = marks or {}
    rows, renum, n = [], {}, 0
    for i, line in enumerate(open(path).read().rstrip("\n").split("\n"), 1):
        if HEADER.match(line):
            continue
        n += 1
        renum[i] = n
        cls = ' class="bad"' if i in marks else ""
        rows.append(f'<span{cls}><i>{n}</i>{hl(line) or " "}</span>')
    return "".join(rows), renum


def main():
    findings = json.load(open(sys.argv[1]))["findings"]
    by_file = {}
    for f in findings:
        by_file.setdefault(os.path.normpath(f["file"]), []).append(f)
    tabs, panels = [], []
    for i, (slug, label) in enumerate(TARGETS):
        gh = os.path.join("examples", slug, "github.yml")
        fs = sorted(by_file.get(gh, []), key=lambda f: (f["line"], f["code"]))
        marks = {f["line"] for f in fs}
        gh_html, renum = render(os.path.join(ROOT, gh), marks)
        sel = "true" if i == 0 else "false"
        active = " active" if i == 0 else ""
        tabs.append(f'<button class="ex-tab{active}" role="tab" id="tab-{slug}" aria-controls="ex-{slug}" aria-selected="{sel}" tabindex="{0 if i == 0 else -1}">{html.escape(label)}</button>')
        items = "\n".join(
            f'<li><span class="ann-file">L{renum.get(f["line"], f["line"])}</span><span class="ann-code">{html.escape(f["code"])}</span><span class="ann-msg">{html.escape(f["message"])}</span></li>'
            for f in fs)
        n = len(fs)
        panels.append(f'''<div class="ex-panel{active}" role="tabpanel" id="ex-{slug}" aria-labelledby="tab-{slug}">
  <div class="ex-col ex-film">{film(slug, label, fs, renum)}</div>
  <div class="ex-col">
    <div class="ex-head"><span>Today · <code>.github/workflows/deploy.yml</code></span><span class="pill pill-bad">{n} refusal{"s" if n != 1 else ""}</span></div>
    <pre class="ex-code"><code>{gh_html}</code></pre>
    <ol class="ex-refusals">{items}</ol>
  </div>
</div>''')
    section = f'''<!-- examples:start (generated by site/build_examples.py; do not edit by hand) -->
<section id="examples" class="section ex-section">
  <div class="wrap">
    <span class="eyebrow">Examples</span>
    <h2>What the Action finds in the deploys you have.</h2>
    <p class="lede wide">Pick a target. Each film shows what cdlock refuses in the deploy workflow teams write today, then that target's path through cdlock. Beside it is the workflow itself, every refused line marked. Both come straight from the repository's examples and the checker's real output.</p>
    <div class="examples tabs-on">
      <div class="ex-tabs" role="tablist" aria-label="Deploy targets">
        {"".join(tabs)}
      </div>
      {"".join(panels)}
    </div>
  </div>
</section>
<!-- examples:end -->'''
    page_path = os.path.join(ROOT, "site", "public", "index.html")
    page = open(page_path).read()
    start, end = "<!-- examples:start", "<!-- examples:end -->"
    if start in page:
        a = page.index(start)
        b = page.index(end) + len(end)
        page = page[:a] + section + page[b:]
    else:
        anchor = '<section class="section band">\n  <div class="wrap">\n    <span class="eyebrow">Today, honestly</span>'
        assert anchor in page, "insertion point not found"
        page = page.replace(anchor, section + "\n\n" + anchor, 1)
    open(page_path, "w").write(page)
    print(f"{len(TARGETS)} tabs, {len(findings)} refusals")


if __name__ == "__main__":
    main()
