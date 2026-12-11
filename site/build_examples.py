#!/usr/bin/env python3
"""Generate the examples tabs on cdlock.dev from the repository's examples.

  cdlock check -profile github -format json examples/*/github.yml > findings.json
  python3 -I site/build_examples.py findings.json

Each tab shows an SVG film drawn from an asciinema recording of a real run of
site/walkthrough/scenes.sh for the target (site/walkthrough/casts/), next to
examples/<target>/github.yml with the refused lines marked and the refusals
listed. A film may show only text its recording contains, plus its station
labels; the build stops otherwise (`--selftest` proves the check fires). The section is rewritten between the
examples markers in site/public/index.html, so the page cannot drift from
the examples or the checker.
"""
import html
import json
import os
import re
import shutil
import sys
import time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TARGETS = [
    ("kubernetes", "Kubernetes"), ("helm", "Helm"), ("aws-ecs", "Amazon ECS"),
    ("aws-lambda", "AWS Lambda"), ("aws-s3-static-site", "Amazon S3"),
    ("gcp-cloud-run", "Cloud Run"), ("azure-container-apps", "Azure Container Apps"),
    ("cloudflare-workers", "Cloudflare Workers"), ("terraform", "Terraform"),
    ("vm-systemd", "VMs (systemd)"),
]
HEADER = re.compile(r"^# (profile|expect):")

# The walkthrough films. Each is drawn from an asciinema recording of a real
# run (site/walkthrough/scenes.sh, recorded by record.sh): the commands, their
# output and its order come from the cast; only the pacing is the film's.
# render_cast refuses to draw a line the cast does not contain.
CASTS = os.path.join(ROOT, "site", "walkthrough", "casts")
ANSI = re.compile(r"\x1b\[([0-9;]*)m|\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07")
FONT, LH = 13, 18       # px; DM Mono advances 0.6em per character
CW = FONT * 0.6
# Station labels: chrome, not recorded text, keyed by the scene's narration.
ACTS = [
    ("today's deploy workflow", "today's workflow", "cdlock check", "today"),
    ("the same deploy, hardened", "hardened workflow", "cdlock check", "hardened"),
    ("the deploy job verifies", "verify", "signed evidence", "verify"),
    ("an image nobody built", "unsigned image", "verify", "unsigned"),
    ("one byte added", "edited artifact", "verify", "edited"),
    ("the role the deploy assumes", "role trust", "cdlock trust", "role"),
    ("someone loosens", "loosened role", "cdlock trust", "loosened"),
    ("in the cluster", "admission", "webhook", "admit"),
    ("helm installs", "helm + admission", "webhook", "helm"),
]
BAD = re.compile(r"[1-9]\d* refusal\(s\)|does not satisfy|denied the request|^Error:|^error:")
GOOD = re.compile(r"\b0 refusal\(s\)|satisfies the signed policy|created$|STATUS: deployed")


def read_cast(slug):
    """Lines of a cast: (time, kind, text), kind narration|command|output|blank."""
    path = os.path.join(CASTS, slug + ".cast")
    events = [json.loads(l) for l in open(path).read().split("\n") if l.strip()]
    header, out = events[0], []
    buf, t0, style = "", None, ""
    for ev in events[1:]:
        if ev[1] != "o":
            continue
        for piece in re.split(r"(\n)", ev[2]):
            if piece == "\n":
                text = ANSI.sub("", buf).replace("\r", "")
                kind = "blank" if not text.strip() else ("narration" if style == "2" and text.startswith("# ") else "command" if style == "1" and text.startswith("$ ") else "output")
                out.append((t0 if t0 is not None else ev[0], kind, text))
                buf, t0, style = "", None, ""
                continue
            if piece:
                if t0 is None:
                    t0 = ev[0]
                m = re.match(r"\x1b\[([0-9;]*)m", piece)
                if m and not buf:
                    style = m.group(1)
                buf += piece
    return header, out


def wrap(text, cols):
    """Wrap like a terminal, but at the last space when one is near the edge;
    continuation rows are indented two spaces. Every row is a substring of the
    line, so the recording check still applies to each."""
    rows, first = [], True
    while text or first:
        width = cols if first else cols - 2
        cut = width
        if len(text) > width:
            sp = text.rfind(" ", 0, width + 1)
            if sp > width * 0.6:
                cut = sp + 1
        rows.append(text[:cut].rstrip(" ") if len(text) > cut else text)
        text, first = text[cut:], False
    return rows


def render_cast(slug, label, cols=116, vis=20, width=960, variant="d"):
    header, lines = read_cast(slug)
    plain = "\n".join(t for _, _, t in lines)
    esc = html.escape
    uid = f"exw{variant}-{slug}"
    top, pad = 40, 14
    stage_h = vis * LH + 2 * pad
    st_y = top + stage_h + 22
    height = st_y + 60
    # Schedule: (start, kind, text, typing_seconds)
    sched, t = [], 0.8
    acts = []  # (time, label, sub, verdict)
    for i, (rt, kind, text) in enumerate(lines):
        if kind == "blank":
            t += 0.3
            continue
        if kind == "narration":
            t += 0.4
            act = next((a for a in ACTS if text[2:].startswith(a[0])), None)
            assert act, f"{slug}: narration without a station: {text!r}"
            acts.append([t, act[3] if variant == "m" else act[1], "" if variant == "m" else act[2], "good"])
            sched.append((t, kind, text, 0))
            t += 1.1
            continue
        if kind == "command":
            typing = min(0.028 * len(text), 1.5)
            sched.append((t, kind, text, typing))
            nxt = lines[i + 1][0] if i + 1 < len(lines) else rt
            t += typing + min(max(nxt - rt - 0.8, 0.25), 1.2)
            continue
        if acts and BAD.search(text):
            acts[-1][3] = "bad"
        sched.append((t, kind, text, 0))
        t += 0.11
    total = round(t + 4.5, 2)
    # Rows, scroll offsets.
    rows, offs, row = [], [(0.0, 0)], 0
    for start, kind, text, typing in sched:
        segs = wrap(text, cols)
        for j, seg in enumerate(segs):
            rows.append((start + (typing if j else 0), kind, seg, typing if j == 0 else 0, row, j > 0, text))
            row += 1
            if row > vis and row - vis != offs[-1][1]:
                offs.append((start + (typing if j else 0), row - vis))
    k = lambda x: f"{min(max(x / total, 0), 1):.4f}"
    o = [f'<svg class="exw exw-{variant}" data-t="{total}" viewBox="0 0 {width} {height}" role="img" aria-label="{esc(label)}: a recorded run of {len(acts)} steps, {sum(a[3] == "bad" for a in acts)} refused">']
    o.append(f'<defs><clipPath id="{uid}-vp"><rect x="0" y="{top}" width="{width}" height="{stage_h}"/></clipPath></defs>')
    o.append(f'<rect class="exw-win" x="0.5" y="0.5" width="{width - 1}" height="{height - 1}" rx="12"/>')
    o.append(f'<circle class="exw-dot" cx="20" cy="20" r="5"/><circle class="exw-dot" cx="36" cy="20" r="5"/><circle class="exw-dot" cx="52" cy="20" r="5"/>')
    o.append(f'<text class="exw-title" x="70" y="24">{esc(label)}</text><g class="exw-rec"><circle cx="{width - 112}" cy="20" r="4"/><text x="{width - 102}" y="24">recorded run</text></g>')
    o.append(f'<line class="exw-rule" x1="0" y1="{top}" x2="{width}" y2="{top}"/>')
    o.append(f'<g clip-path="url(#{uid}-vp)"><g>')
    # Scroll keyframes, strictly increasing: a scroll that starts before the
    # last one ends retargets it instead of adding overlapping frames.
    vals = [(0.0, 0)]
    for tt, off in offs[1:]:
        if tt <= vals[-1][0]:
            vals[-1] = (vals[-1][0], off)
        else:
            vals.append((tt, vals[-1][1]))
            vals.append((min(tt + 0.18, total - 0.01), off))
    vals.append((total, vals[-1][1]))
    if len(vals) > 2:
        o.append(f'<animateTransform attributeName="transform" type="translate" dur="{total}s" repeatCount="indefinite" keyTimes="{";".join(k(v[0]) for v in vals)}" values="{";".join(f"0 {-v[1] * LH}" for v in vals)}"/>')
    for n, (start, kind, seg, typing, r, cont, full) in enumerate(rows):
        y = top + pad + (r + 1) * LH - 5
        x = 16 + (2 * CW if cont else 0)
        c = {"narration": "exw-say", "command": "exw-cmd"}.get(kind, "exw-out")
        if kind == "output":
            if BAD.search(full) or full.startswith("::error"):
                c += " exw-bad"
            elif GOOD.search(full):
                c += " exw-good"
            elif full.startswith("[verified-source]"):
                c += " exw-log"
        body = esc(seg)
        if kind == "output":
            body = re.sub(r"(deploy(?:\.hardened)?\.yml:\d+: |loosened\.json:\d+: )([a-z-]+)(:)", r'\1<tspan class="exw-code">\2</tspan>\3', body)
        attrs = f' clip-path="url(#{uid}-c{n})"' if typing else ""
        if typing:
            o.append(f'<clipPath id="{uid}-c{n}"><rect x="0" y="{y - LH + 4}" height="{LH}" width="0"><animate attributeName="width" dur="{total}s" repeatCount="indefinite" keyTimes="0;{k(start)};{k(start + typing)};1" values="0;0;{width};{width}"/></rect></clipPath>')
        o.append(f'<text class="{c}" x="{x:.1f}" y="{y}" opacity="0"{attrs}><animate attributeName="opacity" dur="{total}s" repeatCount="indefinite" calcMode="discrete" keyTimes="0;{k(start)};{k(total - 0.6)}" values="0;1;0"/>{body}</text>')
    o.append('</g></g>')
    # Stations.
    n = len(acts)
    gap = (width - 32) / n
    for i, (at, name, sub, verdict) in enumerate(acts):
        cx = 16 + gap * i + gap / 2
        if i:
            o.append(f'<line class="exw-edge" x1="{cx - gap + 14:.0f}" y1="{st_y}" x2="{cx - 14:.0f}" y2="{st_y}"/>')
        o.append(f'<g class="exw-st exw-{verdict}" opacity="0.28"><animate attributeName="opacity" dur="{total}s" repeatCount="indefinite" calcMode="discrete" keyTimes="0;{k(at)};{k(total - 0.6)}" values="0.28;1;0.28"/>'
                 f'<circle cx="{cx:.0f}" cy="{st_y}" r="9"/><text class="exw-mark" x="{cx:.0f}" y="{st_y + 4}" text-anchor="middle">{"✕" if verdict == "bad" else "✓"}</text>'
                 f'<text class="exw-sn" x="{cx:.0f}" y="{st_y + 28}" text-anchor="middle">{esc(name)}</text>' + (f'<text class="exw-ss" x="{cx:.0f}" y="{st_y + 43}" text-anchor="middle">{esc(sub)}</text>' if sub else '') + '</g>')
    o.append('</svg>')
    return "".join(o), header, total


# What each recording must contain for its scene to have gone right: a take
# where a passing step failed (an expired token, a stale verifier) is refused
# rather than published as a walkthrough.
MUST = {
    "*": ["1 file(s), 0 refusal(s)", "satisfies the signed policy", "does not satisfy the signed policy"],
    "kubernetes": ["deployment.apps/api created", "image-not-digest"],
    "helm": ["STATUS: deployed", "UPGRADE FAILED"],
    "aws-ecs": ["1 polic(ies), 0 refusal(s)", "trust-sub-environment"],
    "aws-lambda": ["1 polic(ies), 0 refusal(s)", "trust-sub-environment"],
    "aws-s3-static-site": ["1 polic(ies), 0 refusal(s)", "trust-sub-environment"],
    "terraform": ["1 polic(ies), 0 refusal(s)", "trust-sub-environment"],
}


def missing_outcomes(slug):
    _, lines = read_cast(slug)
    plain = "\n".join(t for _, _, t in lines)
    return [m for m in MUST["*"] + MUST.get(slug, []) if m not in plain]


def chrome(label):
    """Text a film may show that is not recorded: its title and station labels."""
    return {label, "recorded run", "✓", "✕"} | {a[i] for a in ACTS for i in (1, 2, 3)}


def unrecorded(svg, slug, label):
    """Every <text> in a rendered film that is neither in the cast nor chrome."""
    _, lines = read_cast(slug)
    plain = "\n".join(t for _, _, t in lines)
    ok = chrome(label)
    bad = []
    for m in re.finditer(r"<text\b[^>]*>(.*?)</text>", svg, re.S):
        txt = html.unescape(re.sub(r"<[^>]+>", "", m.group(1)))
        if txt not in ok and txt not in plain:
            bad.append(txt)
    return bad


def selftest():
    """The gate must refuse a film with a line the recording does not have."""
    svg, _, _ = render_cast("kubernetes", "Kubernetes")
    assert not unrecorded(svg, "kubernetes", "Kubernetes"), "the real film failed the gate"
    forged = svg.replace("</svg>", '<text x="0" y="0">cdlock verify: sha256:00 satisfies the signed policy</text></svg>')
    assert unrecorded(forged, "kubernetes", "Kubernetes") == ["cdlock verify: sha256:00 satisfies the signed policy"], "the gate passed a forged line"
    print("selftest: the gate refuses a forged line")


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
    if sys.argv[1:] == ["--selftest"]:
        selftest()
        return
    findings = json.load(open(sys.argv[1]))["findings"]
    by_file = {}
    for f in findings:
        by_file.setdefault(os.path.normpath(f["file"]), []).append(f)
    tabs, panels, films = [], [], {}
    os.makedirs(os.path.join(ROOT, "site", "public", "casts"), exist_ok=True)
    for slug, label in TARGETS:
        miss = missing_outcomes(slug)
        if miss:
            sys.exit(f"{slug}: the recording is missing {miss}; re-record it (site/walkthrough/record.sh {slug})")
        d, header, total = render_cast(slug, label)
        m, _, _ = render_cast(slug, label, cols=44, vis=24, width=384, variant="m")
        for svg in (d, m):
            bad = unrecorded(svg, slug, label)
            if bad:
                sys.exit(f"{slug}: the film shows text the recording does not have: {bad}")
        shutil.copyfile(os.path.join(CASTS, slug + ".cast"), os.path.join(ROOT, "site", "public", "casts", slug + ".cast"))
        when = time.strftime("%Y-%m-%d", time.gmtime(header["timestamp"]))
        films[slug] = (d + m + f'<p class="exw-src">Recorded {when} with asciinema: <a href="/casts/{slug}.cast">{slug}.cast</a> · '
                       f'<a href="https://github.com/aflock-ai/cdlock/blob/main/site/walkthrough/scenes.sh">the script</a></p>')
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
  <div class="ex-col ex-film">{films[slug]}</div>
  <div class="ex-col">
    <div class="ex-head"><span>Today · <code>.github/workflows/deploy.yml</code></span><span class="pill pill-bad">{n} refusal{"s" if n != 1 else ""}</span></div>
    <pre class="ex-code"><code>{gh_html}</code></pre>
  </div>
  <div class="ex-col">
    <div class="ex-head"><span>What cdlock check says</span><span class="pill pill-bad">{len({f["code"] for f in fs})} rule{"s" if len({f["code"] for f in fs}) != 1 else ""}</span></div>
    <ol class="ex-refusals">{items}</ol>
  </div>
</div>''')
    section = f'''<!-- examples:start (generated by site/build_examples.py; do not edit by hand) -->
<section id="examples" class="section ex-section">
  <div class="wrap">
    <span class="eyebrow">Examples</span>
    <h2>What the Action finds in the deploys you have.</h2>
    <p class="lede wide">Pick a target. Each film is a recording of a real run: cdlock check on the deploy workflow teams write today, then on the same deploy hardened, then the deploy gate verifying signed build evidence from the TestifySec platform, and the target's own last step, admission in a live cluster or the AWS role's trust policy. Beside it is today's workflow, every refused line marked.</p>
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
