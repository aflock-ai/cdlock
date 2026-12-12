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
import collections
import hashlib
import html
import json
import os
import re
import shutil
import subprocess
import sys
import time
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TARGETS = [
    ("kubernetes", "Kubernetes"), ("gke", "GKE"), ("helm", "Helm"), ("aws-ecs", "Amazon ECS"),
    ("aws-lambda", "AWS Lambda"), ("elastic-beanstalk", "Elastic Beanstalk"), ("aws-s3-static-site", "Amazon S3"),
    ("gcp-cloud-run", "Cloud Run"), ("app-engine", "App Engine"), ("azure-container-apps", "Azure Container Apps"),
    ("azure-app-service", "Azure App Service"), ("cloudflare-workers", "Cloudflare Workers"), ("vercel", "Vercel"),
    ("heroku", "Heroku"), ("fly-io", "Fly.io"), ("terraform", "Terraform"), ("vm-systemd", "VMs (systemd)"),
]
HEADER = re.compile(r"^# (profile|expect):")
# The target picker groups targets by where they deploy; every target is
# visible at once, wrapping instead of scrolling.
GROUPS = [
    ("Kubernetes", ["kubernetes", "gke", "helm"]),
    ("AWS", ["aws-ecs", "aws-lambda", "elastic-beanstalk", "aws-s3-static-site"]),
    ("Google Cloud", ["gcp-cloud-run", "app-engine"]),
    ("Azure", ["azure-container-apps", "azure-app-service"]),
    ("Edge and PaaS", ["cloudflare-workers", "vercel", "heroku", "fly-io"]),
    ("Infrastructure and hosts", ["terraform", "vm-systemd"]),
]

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
    "elastic-beanstalk": ["1 polic(ies), 0 refusal(s)", "trust-sub-environment"],
}


def missing_outcomes(slug):
    _, lines = read_cast(slug)
    plain = "\n".join(t for _, _, t in lines)
    return [m for m in MUST["*"] + MUST.get(slug, []) if m not in plain]


# ---------------------------------------------------------------------------
# GitHub-shaped films. Drawn from site/walkthrough/github.json, a capture of
# the walkthrough pull request through GitHub's API (capture_github.py): the
# deploy workflow as the PR adds it, the annotations cdlock's checks left on
# it, the checks turning green after the hardening commit, and the deploy
# gate job's steps and log. Kubernetes and Helm end on the cluster admission
# from their asciinema recording. Only GitHub's own UI labels are not
# captured text (GH_CHROME).
GH_JSON = os.path.join(ROOT, "site", "walkthrough", "github.json")
GH_CHROME = {
    "Pull requests", "Draft", "Conversation", "Commits", "Checks", "Files changed", "Check failure on line",
    "View details", "Run", "Error:", "succeeded", "failed", "cluster", "kubectl and helm against cdlock's admission webhook",
    "←", "/", "+", "✓", "✕", "·", "recorded on GitHub",
}
GH_DERIVED = re.compile(r"^(#\d+|R?\d+|\+\d+|\d+s|\d+m \d+s|[0-9a-f]{7})$")
ANSI_ANY = re.compile(r"\x1b\[[0-9;]*m")


def gh_capture():
    return json.load(open(GH_JSON))


def gh_corpus(cap):
    out = []
    def walk(x):
        if isinstance(x, str):
            out.append(x)
        elif isinstance(x, dict):
            for v in x.values():
                walk(v)
        elif isinstance(x, list):
            for v in x:
                walk(v)
    walk(cap)
    return "\n".join(out)


def fmt_secs(s):
    s = s or 0
    return f"{s // 60}m {s % 60}s" if s >= 60 else f"{s}s"


def render_github(slug, label, cap, width=960, variant="d", voice=None):
    """The film SVG and its scene start times. voice: each scene's narration
    length in seconds; a scene lasts at least that long plus a beat."""
    voice = list(voice or []) + [0, 0, 0, 0]
    esc = html.escape
    uid = f"ghf{variant}-{slug}"
    narrow = width < 600
    W, CWg, LHg = width, 7.2, 19
    cols = int((W - (60 if narrow else 96)) / CWg)
    o, T = [], [0.6]
    path = f"examples/{slug}/github.yml"
    run0, run1 = cap["runs"]
    jname, gname = f"cdlock check ({slug})", f"deploy gate ({slug})"
    j0 = next(j for j in run0["jobs"] if j["name"] == jname)
    g1 = next(j for j in run1["jobs"] if j["name"] == gname)
    anns = sorted([a for a in j0["annotations"] if a["path"] == path], key=lambda a: a["line"])
    src = cap["files"][run0["sha"]][path].rstrip("\n").split("\n")
    head_h = 150
    body_y = head_h + 10
    H = 640 if not narrow else 760
    body_h = H - body_y - 14
    events = []  # (start, end_or_None, svg)  end None = until loop end

    def txt(x, y, s, cls, anchor=""):
        a = f' text-anchor="{anchor}"' if anchor else ""
        return f'<text class="{cls}" x="{x:.1f}" y="{y:.1f}"{a}>{esc(s)}</text>'

    # --- header: repo, PR title, branches, tabs -------------------------------
    o.append(f'<rect class="gh-bg" x="0.5" y="0.5" width="{W - 1}" height="{H - 1}" rx="12"/>')
    o.append(f'<rect class="gh-top" x="1" y="1" width="{W - 2}" height="44" rx="11"/><rect class="gh-top" x="1" y="30" width="{W - 2}" height="15"/>')
    owner, name = cap["repo"].split("/")
    o.append(txt(18, 28, owner, "gh-repo") + txt(18 + len(owner) * 7.6 + 8, 28, "/", "gh-repo-m") + txt(18 + len(owner) * 7.6 + 22, 28, name, "gh-repo-b"))
    if not narrow:
        o.append(txt(W - 18, 28, "Pull requests", "gh-nav", "end"))
    pr = cap["pr"]
    title = pr["title"]
    o.append(txt(18, 76, f'#{pr["number"]}', "gh-num") + txt(18 + 26 + len(str(pr["number"])) * 8, 76, title if not narrow else title[:34] + ("…" if len(title) > 34 else ""), "gh-title"))
    o.append(f'<rect class="gh-draft" x="18" y="88" width="52" height="22" rx="11"/>' + txt(44, 103, "Draft", "gh-draft-t", "middle"))
    bx = 80
    o.append(f'<rect class="gh-branch" x="{bx}" y="88" width="{len(pr["base"]) * 7.2 + 14:.0f}" height="22" rx="6"/>' + txt(bx + 7, 103, pr["base"], "gh-branch-t"))
    bx += len(pr["base"]) * 7.2 + 22
    o.append(txt(bx, 103, "←", "gh-muted"))
    bx += 18
    o.append(f'<rect class="gh-branch" x="{bx:.0f}" y="88" width="{len(pr["head"]) * 7.2 + 14:.0f}" height="22" rx="6"/>' + txt(bx + 7, 103, pr["head"], "gh-branch-t"))
    tabs = ["Conversation", "Commits", "Checks", "Files changed"] if not narrow else ["Checks", "Files changed"]
    tx = 18
    tab_x = {}
    for tname in tabs:
        tab_x[tname] = (tx, len(tname) * 7.4 + 8)
        o.append(txt(tx, 138, tname, "gh-tab"))
        tx += len(tname) * 7.4 + 30
    o.append(f'<line class="gh-rule" x1="0" y1="{head_h}" x2="{W}" y2="{head_h}"/>')

    # --- scene 1: Files changed -----------------------------------------------
    t = 0.8
    s1 = t
    rows = []  # (kind, payload, height)
    by_line = {}
    for a in anns:
        by_line.setdefault(a["line"], []).append(a)
    for i, line in enumerate(src, 1):
        for seg_i, seg in enumerate(wrap(line, cols - 4) if line else [""]):
            rows.append(("code", (i if seg_i == 0 else None, seg), LHg))
        for a in by_line.get(i, []):
            msg = wrap(a["message"], cols - 6)
            rows.append(("ann", (a, msg), 68 + len(msg) * 17 + 24))
    y = 0
    timeline = []
    for kind, payload, h in rows:
        if kind == "code":
            if payload[0] is not None:  # one beat per source line, wrapped or not
                t += 0.035
        else:
            t += 0.45
        timeline.append((t, kind, payload, y, h))
        y += h + (8 if kind == "ann" else 0)
    t += 1.6
    s1_end = max(t, s1 + voice[0] + 0.8)
    # scroll keyframes keep the newest row in view
    view_h = body_h - 40
    offs = [(0.0, 0)]
    for (tt, kind, payload, ry, h) in timeline:
        need = max(0, ry + h - view_h)
        if need > offs[-1][1]:
            offs.append((tt, need))
    events.append(("scene", s1, s1_end))
    # --- scene 2: checks --------------------------------------------------------
    s2 = s1_end
    t = s2 + 1.2
    commit_t = t + 1.6
    green_t = commit_t + 1.8
    s2_end = max(green_t + 2.2, s2 + voice[1] + 0.8)
    # --- scene 3: the gate job --------------------------------------------------
    s3 = s2_end
    shown_steps = [s for s in g1["steps"] if s["conclusion"] != "skipped"]
    expand = [s for s in shown_steps if s.get("output") and not re.match(r"(Run |Post |build |Set up|Complete|the signed policy)", s["name"])]
    t = s3 + 0.8 + 0.12 * len(shown_steps)
    exp_times = []
    for s in expand:
        t += 0.5
        exp_times.append(t)
        t += 0.12 * (len([l for l in s["output"] if l.strip()]) + 2) + 1.4
    s3_end = max(t + 1.2, s3 + voice[2] + 0.8)
    # --- scene 4: cluster (kubernetes, helm) ------------------------------------
    cluster = []
    s4 = s3_end
    if slug in ("kubernetes", "helm"):
        _, lines = read_cast(slug)
        start = next(i for i, l in enumerate(lines) if l[1] == "narration" and (l[2][2:].startswith("in the cluster") or l[2][2:].startswith("helm installs")))
        cluster = [(k, x) for _, k, x in lines[start + 1:] if k != "blank"]
        s4_end = max(s4 + 1.0 + 0.9 * sum(k == "command" for k, _ in cluster) + 0.12 * len(cluster) + 3, s4 + voice[3] + 0.8)
    else:
        s4_end = s4
    total = round(s4_end + 1.5, 2)
    kt = lambda x: f"{min(max(x / total, 0), 1):.4f}"

    def window(a, b, base="0", fade=0.18):
        """Fade in at a, out at b (b None: hold to the loop's end)."""
        end = total - 0.05 if (b is None or b >= total - 0.3) else b
        pts = [(0.0, base), (max(a, 0.001), base), (a + fade, "1"), (end, "1"), (min(end + fade, total), base), (total, base)]
        clean = []
        for x, v in pts:
            x = min(max(x, 0.0), total)
            if clean and x < clean[-1][0]:
                x = clean[-1][0]
            clean.append((x, v))
        return (f'<animate attributeName="opacity" dur="{total}s" repeatCount="indefinite" '
                f'keyTimes="{";".join(kt(x) for x, _ in clean)}" values="{";".join(v for _, v in clean)}"/>')

    # tab underline: Files changed during s1, Checks after
    def tab_line(tname, a, b):
        if tname not in tab_x:
            return ""
        x, w = tab_x[tname]
        return f'<rect class="gh-tab-on" x="{x - 2:.0f}" y="{head_h - 3}" width="{w:.0f}" height="3" rx="1.5" opacity="0">{window(a, b)}</rect>'
    o.append(tab_line("Files changed", 0, s2))
    o.append(tab_line("Checks", s2, s4 if cluster else None))

    # scene 1 content
    o.append(f'<defs><clipPath id="{uid}-b"><rect x="0" y="{body_y}" width="{W}" height="{body_h}"/></clipPath></defs>')
    o.append(f'<g clip-path="url(#{uid}-b)" opacity="0">{window(s1, s2)}')
    o.append(f'<rect class="gh-filehead" x="14" y="{body_y + 4}" width="{W - 28}" height="30" rx="6"/>' + txt(26, body_y + 24, path, "gh-path") + txt(W - 26, body_y + 24, f"+{len(src)}", "gh-add-n", "end"))
    o.append(f'<defs><clipPath id="{uid}-d"><rect x="0" y="{body_y + 38}" width="{W}" height="{body_h - 38}"/></clipPath></defs><g clip-path="url(#{uid}-d)"><g>')
    if len(offs) > 1:
        vals = [(0.0, 0)]
        for tt, off in offs[1:]:
            if tt <= vals[-1][0]:
                vals[-1] = (vals[-1][0], off)
            else:
                vals.append((tt, vals[-1][1]))
                vals.append((min(tt + 0.35, total - 0.01), off))
        vals.append((total, vals[-1][1]))
        o.append(scroll_anim(vals, total, kt))
    top = body_y + 40
    for (tt, kind, payload, ry, h) in timeline:
        yy = top + ry
        if kind == "code":
            n, seg = payload
            g = f'<rect class="gh-addbg" x="14" y="{yy}" width="{W - 28}" height="{h}"/>'
            if n is not None:
                g += txt(56, yy + 14, str(n), "gh-ln", "end") + txt(66, yy + 14, "+", "gh-plus")
            g += txt(80 if n is not None else 92, yy + 14, seg, "gh-code")
            o.append(f'<g opacity="0">{window(tt, s2)}{g}</g>')
        else:
            a, msg = payload
            bx0 = 30 if narrow else 66
            g = f'<rect class="gh-ann" x="{bx0}" y="{yy}" width="{W - bx0 - 26}" height="{h}" rx="6"/><rect class="gh-ann-bar" x="{bx0}" y="{yy}" width="4" height="{h}" rx="2"/>'
            g += txt(bx0 + 16, yy + 20, "Check failure on line", "gh-ann-h") + txt(bx0 + 16 + 134, yy + 20, f'R{a["line"]}', "gh-ann-hb")
            g += txt(bx0 + 16, yy + 46, a["title"], "gh-ann-t")
            for k, m in enumerate(msg):
                g += txt(bx0 + 16, yy + 68 + k * 17, m, "gh-ann-m")
            fy = yy + 68 + len(msg) * 17 + 10
            g += txt(bx0 + 16, fy, "cdlock", "gh-ann-fb") + txt(bx0 + 16 + 52, fy, "/", "gh-muted") + txt(bx0 + 16 + 64, fy, jname, "gh-ann-f")
            o.append(f'<g class="gh-pop" opacity="0">{window(tt, s2)}{g}</g>')
    o.append('</g></g></g>')

    # scenes 2 and 3: the Checks tab, jobs in a sidebar (desktop)
    side_w = 0 if narrow else 250
    o.append(f'<g opacity="0">{window(s2, s4 if cluster else None)}')
    if not narrow:
        o.append(f'<rect class="gh-side" x="14" y="{body_y + 4}" width="{side_w - 14}" height="{body_h - 8}" rx="8"/>')
        o.append(txt(28, body_y + 30, "cdlock", "gh-side-h"))
        for i, (jn, bad0) in enumerate(((jname, True), (gname, False))):
            yy = body_y + 56 + i * 32
            sel = f'<rect class="gh-sel" x="20" y="{yy - 18}" width="{side_w - 26}" height="28" rx="6" opacity="0">{window(s3, s4 if cluster else None)}</rect>' if i == 1 else ""
            o.append(sel)
            if bad0:
                o.append(f'<g opacity="0">{window(s2, green_t)}<circle class="gh-bad-c" cx="34" cy="{yy - 4}" r="7"/>{txt(34, yy, "✕", "gh-ic", "middle")}</g>')
            else:
                o.append(f'<g opacity="0">{window(s2, commit_t + 0.6)}<circle class="gh-ok-c" cx="34" cy="{yy - 4}" r="7"/>{txt(34, yy, "✓", "gh-ic", "middle")}</g>')
                o.append(f'<g opacity="0">{window(commit_t + 0.6, green_t)}<circle class="gh-pend-c" cx="34" cy="{yy - 4}" r="6"/></g>')
            o.append(f'<g opacity="0">{window(green_t, None)}<circle class="gh-ok-c" cx="34" cy="{yy - 4}" r="7"/>{txt(34, yy, "✓", "gh-ic", "middle")}</g>')
            if bad0:
                o.append(f'<g opacity="0">{window(commit_t + 0.6, green_t)}<circle class="gh-pend-c" cx="34" cy="{yy - 4}" r="6"/></g>')
            o.append(txt(50, yy, jn, "gh-job"))
    # right pane, scene 2: the commits and the check results
    px = side_w + 14
    pw = W - px - 14
    o.append(f'<g opacity="0">{window(s2, s3)}')
    c0, c1 = cap["commits"]
    for i, (c, at, bad) in enumerate(((c0, s2, True), (c1, commit_t, False))):
        yy = body_y + 20 + i * 96
        msg = c["message"] if not narrow else c["message"][:40] + ("…" if len(c["message"]) > 40 else "")
        o.append(f'<g opacity="0">{window(at, s3)}<rect class="gh-card" x="{px}" y="{yy}" width="{pw}" height="84" rx="8"/>'
                 f'{txt(px + 16, yy + 26, c["sha"][:7], "gh-sha")}{txt(px + 84, yy + 26, msg, "gh-commit")}</g>')
        rows2 = [(jname, "failure" if bad else "success"), (gname, "success")]
        for k, (jn, concl) in enumerate(rows2):
            ry = yy + 52 + k * 0  # one row per card: the check job; the gate shown in the sidebar
            if k:
                continue
            ok = concl == "success"
            o.append(f'<g opacity="0">{window(at + (0 if bad else green_t - commit_t), s3)}<circle class="{"gh-ok-c" if ok else "gh-bad-c"}" cx="{px + 24}" cy="{ry - 4}" r="7"/>{txt(px + 24, ry, "✓" if ok else "✕", "gh-ic", "middle")}'
                     f'{txt(px + 40, ry, jn, "gh-job")}{txt(px + pw - 16, ry, "succeeded" if ok else "failed", "gh-ok-w" if ok else "gh-bad-w", "end")}</g>')
        if not bad:
            o.append(f'<g opacity="0">{window(commit_t + 0.6, green_t)}<circle class="gh-pend-c" cx="{px + 24}" cy="{yy + 48}" r="6"/>{txt(px + 40, yy + 52, jname, "gh-job")}</g>')
    o.append('</g>')
    # right pane, scene 3: the gate job's steps and log
    o.append(f'<g opacity="0">{window(s3, s4 if cluster else None)}')
    o.append(f'<rect class="gh-card" x="{px}" y="{body_y + 4}" width="{pw}" height="{body_h - 8}" rx="8"/>')
    o.append(f'<circle class="gh-ok-c" cx="{px + 24}" cy="{body_y + 28}" r="8"/>{txt(px + 24, body_y + 32, "✓", "gh-ic", "middle")}{txt(px + 42, body_y + 33, gname, "gh-jobh")}{txt(px + pw - 16, body_y + 33, "succeeded", "gh-ok-w", "end")}')
    lcols = int((pw - 70) / 6.9)
    yy = body_y + 62
    st = s3 + 0.4
    exp_by = {id(s): tt for s, tt in zip(expand, exp_times)}
    content = []
    for s in shown_steps:
        st += 0.12
        failed = s.get("outcome") == "failure"
        ok = not failed
        content.append((st, "step", s, yy))
        yy += 26
        if id(s) in exp_by:
            et = exp_by[id(s)]
            script = []
            for l in s["script"]:
                l = ANSI_ANY.sub("", l)
                if l.startswith("shell:"):
                    break
                if l not in script:
                    script.append(l)
            lines_ = [("run", x) for x in script] + [("out", x) for x in s["output"] if x.strip() and not x.startswith("##[error]Process completed")]
            k = 0
            for kind, l in lines_:
                err = l.startswith("##[error]")
                body = l[len("##[error]"):] if err else l
                for j, seg in enumerate(wrap(body, lcols - (7 if err else 0))):
                    content.append((et + 0.12 * k, "line", (kind, seg, err and j == 0, err, j > 0), yy))
                    yy += 17
                k += 1
            yy += 8
    view3 = body_h - 70
    offs3 = [(0.0, 0)]
    for tt, kind, p, ry in content:
        need = max(0, ry + 20 - (body_y + 62 + view3))
        if need > offs3[-1][1]:
            offs3.append((tt, need))
    o.append(f'<defs><clipPath id="{uid}-l"><rect x="{px}" y="{body_y + 48}" width="{pw}" height="{body_h - 56}"/></clipPath></defs><g clip-path="url(#{uid}-l)"><g>')
    if len(offs3) > 1:
        vals = [(0.0, 0)]
        for tt, off in offs3[1:]:
            if tt <= vals[-1][0]:
                vals[-1] = (vals[-1][0], off)
            else:
                vals.append((tt, vals[-1][1]))
                vals.append((min(tt + 0.35, total - 0.01), off))
        vals.append((total, vals[-1][1]))
        o.append(scroll_anim(vals, total, kt))
    for tt, kind, p, ry in content:
        if kind == "step":
            s = p
            failed = s.get("outcome") == "failure"
            ic = f'<circle class="{"gh-bad-c" if failed else "gh-ok-c"}" cx="{px + 24}" cy="{ry - 4}" r="6"/>{txt(px + 24, ry - 0.5, "✕" if failed else "✓", "gh-ic-s", "middle")}'
            o.append(f'<g opacity="0">{window(tt, None)}{ic}{txt(px + 40, ry, s["name"], "gh-step")}{txt(px + pw - 16, ry, fmt_secs(s["seconds"]), "gh-muted", "end")}</g>')
        else:
            kind2, seg, first_err, err, cont = p
            x = px + 40 + (14 if cont else 0)
            parts = ""
            if kind2 == "run" and not cont and seg == ANSI_ANY.sub("", seg):
                parts = txt(x, ry, "Run", "gh-run") + txt(x + 30, ry, seg, "gh-log")
            elif first_err:
                parts = txt(x, ry, "Error:", "gh-err-b") + txt(x + 50, ry, seg, "gh-err")
            else:
                parts = txt(x + (50 if err else 0), ry, seg, "gh-err" if err else "gh-log")
            o.append(f'<g opacity="0">{window(tt, None)}{parts}</g>')
    o.append('</g></g></g></g>')

    # scene 4: the cluster
    if cluster:
        o.append(f'<g opacity="0">{window(s4, None)}<rect class="gh-term" x="14" y="{body_y + 4}" width="{W - 28}" height="{body_h - 8}" rx="8"/>')
        o.append(txt(30, body_y + 30, "cluster", "gh-term-h") + txt(96, body_y + 30, "kubectl and helm against cdlock's admission webhook" if not narrow else "", "gh-term-m"))
        tcols = int((W - 70) / 6.9)
        yy, tt = body_y + 58, s4 + 0.6
        for k, x in cluster:
            if k == "command":
                tt += 0.9
            else:
                tt += 0.12
            cls = "gh-t-cmd" if k == "command" else ("gh-t-bad" if BAD.search(x) else "gh-t-ok" if GOOD.search(x) else "gh-t-out")
            for j, seg in enumerate(wrap(x, tcols)):
                o.append(f'<g opacity="0">{window(tt, None)}{txt(30 + (14 if j else 0), yy, seg, cls)}</g>')
                yy += 17
        o.append('</g>')
    o.append('</svg>')
    scenes = [round(x, 2) for x in ([s1, s2, s3] + ([s4] if cluster else []))]
    head = f'<svg class="ghf ghf-{variant}" data-t="{total}" viewBox="0 0 {W} {H}" role="img" aria-label="{esc(label)} on GitHub: cdlock check refuses {len(anns)} lines of today\'s deploy workflow, the hardened commit passes, and the deploy gate verifies signed evidence">'
    return head + "".join(o), scenes


def scroll_anim(vals, total, kt):
    """A translate that eases each move and holds still between them."""
    splines = []
    for (t0, a), (t1, b) in zip(vals, vals[1:]):
        splines.append("0.4 0 0.2 1" if a != b else "0 0 1 1")
    return (f'<animateTransform attributeName="transform" type="translate" dur="{total}s" repeatCount="indefinite" calcMode="spline" '
            f'keyTimes="{";".join(kt(v[0]) for v in vals)}" keySplines="{";".join(splines)}" values="{";".join(f"0 {-v[1]}" for v in vals)}"/>')


def gh_unrecorded(svg, slug, cap):
    corpus = gh_corpus(cap)
    _, lines = read_cast(slug)
    plain = "\n".join(t for _, _, t in lines)
    bad = []
    for m in re.finditer(r"<text\b[^>]*>(.*?)</text>", svg, re.S):
        txt = html.unescape(re.sub(r"<[^>]+>", "", m.group(1)))
        core = txt[:-1] if txt.endswith("…") else txt
        if txt in GH_CHROME or GH_DERIVED.match(txt) or not txt.strip():
            continue
        if core in corpus or core in plain:
            continue
        bad.append(txt)
    return bad


# ---------------------------------------------------------------------------
# Narration and subtitles. Each film has one short script per scene, built
# from the same capture the film draws (counts, names and outcomes are read
# from it, and asserted), spoken by ElevenLabs and mixed into one track per
# film. The subtitles are the script, timed across each scene's audio.
VOICE_DIR = os.path.join(ROOT, "site", "walkthrough", "voice")
NAR_DIR = os.path.join(ROOT, "site", "public", "narration")
VOICE_ID, VOICE_MODEL = "JBFqnCBsd6RMkjVDRZzb", "eleven_multilingual_v2"  # "George"
PHRASE = {
    "uses-unpinned": "actions pinned by tag", "deploy-checkout": "a deploy job that checks out the repository",
    "checkout-persist-credentials": "a checkout that leaves the token on disk", "deploy-build": "a deploy job that builds code",
    "permissions-broad": "token permissions broader than the job needs", "permissions-missing": "no limit on the token's permissions",
    "cache-in-deploy-file": "a build cache inside the deploy", "static-cloud-key": "a long-lived cloud key",
    "secrets-reference": "a secret readable outside the deploy job", "run-interpolation": "workflow input pasted into a shell command",
    "push-glob": "a deploy that runs on pushes to any matching branch", "terraform-lockfile": "no Terraform lock file",
    "terraform-version-unpinned": "an unpinned Terraform version", "terraform-upgrade": "provider upgrades during deploy",
    "deploy-concurrency-cancel": "deploys that cancel each other halfway",
}
SAY = [(r"\bcdlock\b", "C D lock"), (r"\bcilock\b", "C I lock"), (r"\bVMs \(systemd\)", "V M fleets"), (r"\bAWS\b", "A W S"),
       (r"site\.tar", "the site bundle"), (r"plan\.tar", "the Terraform plan"), (r"worker\.js", "the worker script"), (r"\bagentd\b", "the agent binary"),
       (r"deploy\.zip", "the application bundle"), (r"vercel-output\.tar", "the prebuilt output"), (r"\bGKE\b", "G K E"),
       (r"Fly\.io", "Fly dot I O")]


def number(n):
    words = "zero one two three four five six seven eight nine ten eleven twelve".split()
    return words[n] if n < len(words) else str(n)


def script(slug, label, cap):
    """The narration, one list of sentences per scene."""
    run0, run1 = cap["runs"]
    path = f"examples/{slug}/github.yml"
    j0 = next(j for j in run0["jobs"] if j["name"] == f"cdlock check ({slug})")
    g1 = next(j for j in run1["jobs"] if j["name"] == f"deploy gate ({slug})")
    anns = [a for a in j0["annotations"] if a["path"] == path]
    assert j0["conclusion"] == "failure" and anns
    codes = collections.Counter(a["title"].removeprefix("cdlock ") for a in anns)
    top = [PHRASE.get(c, c.replace("-", " ")) for c, _ in codes.most_common(3)]
    listing = top[0] if len(top) == 1 else ", ".join(top[:-1]) + ", and " + top[-1]
    s1 = [f"{label}. This pull request adds the deploy workflow most teams write today.",
          f"cdlock check reads it and marks {number(len(anns))} lines, each where the problem is: {listing}."]
    finals = [j for j in run1["jobs"] if j["name"] in (f"cdlock check ({slug})", f"deploy gate ({slug})")]
    assert all(j["conclusion"] == "success" for j in finals)
    s2 = ["The fix is one commit. The build job signs its evidence, and the deploy job verifies it before it deploys.",
          "Both checks pass."]
    steps = {s["name"]: s for s in g1["steps"] if s["conclusion"] != "skipped"}
    def outcome(prefix):
        st = next(s for n, s in steps.items() if n.startswith(prefix))
        return st["outcome"]
    if any(n.startswith("verify the image") for n in steps):
        assert outcome("verify the image") == "success" and outcome("an image nobody") == "failure"
        s3 = ["Before anything ships, the deploy gate verifies the image the build signed against the production policy. It passes.",
              "An image nobody built through cilock is refused."]
    else:
        f = next(n for n in steps if n.startswith("verify ")).split()[1]
        assert outcome("verify ") == "success" and outcome("one byte added") == "failure"
        s3 = [f"Before anything ships, the deploy gate verifies {f} against the production policy. It passes.",
              f"Add one byte to {f}, and it is refused."]
    if any(n.startswith("the deploy role") for n in steps):
        assert outcome("the deploy role") == "success" and outcome("a loosened role") == "failure"
        s3.append("Then it checks the deploy role. Trusting only production, it passes; loosened to any branch, it is refused.")
    out = [s1, s2, s3]
    if slug == "kubernetes":
        out.append(["In the cluster, cdlock's admission webhook checks the same evidence.",
                    "The signed image is admitted. An unsigned image is denied, and so is a tag."])
    if slug == "helm":
        out.append(["Helm installs into a namespace cdlock's admission webhook enforces.",
                    "The signed image installs. An upgrade to an unsigned image is denied."])
    return out


def spoken(text):
    for a, b in SAY:
        text = re.sub(a, b, text)
    return text


VOICE_USED = set()


def tts(text):
    """An mp3 of one sentence, cached by (voice, model, text)."""
    say = spoken(text)
    h = hashlib.sha256(f"{VOICE_ID}|{VOICE_MODEL}|0.9|{say}".encode()).hexdigest()[:20]
    path = os.path.join(VOICE_DIR, h + ".mp3")
    VOICE_USED.add(h + ".mp3")
    if not os.path.exists(path):
        if not shutil.which("security"):
            sys.exit("a narration line changed and has no recording; rebuild locally, where the ElevenLabs key is")
        key = subprocess.run(["security", "find-generic-password", "-s", "elevenlabs-api-key", "-w"],
                             capture_output=True, text=True, check=True).stdout.strip()
        body = json.dumps({"text": say, "model_id": VOICE_MODEL, "voice_settings": {"stability": 0.5, "similarity_boost": 0.75, "speed": 0.9}}).encode()
        req = urllib.request.Request(f"https://api.elevenlabs.io/v1/text-to-speech/{VOICE_ID}?output_format=mp3_44100_64",
                                     data=body, headers={"xi-api-key": key, "content-type": "application/json"})
        data = urllib.request.urlopen(req, timeout=60).read()
        os.makedirs(VOICE_DIR, exist_ok=True)
        open(path, "wb").write(data)
    return path


# Clip lengths and each film's mix inputs are recorded beside the clips, so a
# rebuild with nothing changed (CI's drift check) needs no ffmpeg, no ffprobe
# and no ElevenLabs.
DURATIONS = os.path.join(VOICE_DIR, "durations.json")
MIXES = os.path.join(VOICE_DIR, "mix.json")


def _load(path):
    try:
        return json.load(open(path))
    except FileNotFoundError:
        return {}


def _tool(name):
    if not shutil.which(name):
        sys.exit(f"{name} is needed: the narration is out of date. Rebuild locally (python3 -I site/build_examples.py findings.json) and commit site/walkthrough/voice and site/public/narration.")
    return name


def seconds_of(path):
    durs = _load(DURATIONS)
    key = os.path.basename(path)
    if key not in durs:
        durs[key] = float(subprocess.run([_tool("ffprobe"), "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path],
                                         capture_output=True, text=True, check=True).stdout.strip())
        json.dump(durs, open(DURATIONS, "w"), indent=1, sort_keys=True)
    return durs[key]


def voice_plan(slug, label, cap):
    """Per scene: [(sentence, mp3, seconds)], and each scene's spoken length."""
    plan = []
    for sentences in script(slug, label, cap):
        plan.append([(s, p, seconds_of(p)) for s in sentences for p in [tts(s)]])
    lengths = [sum(x[2] for x in sc) + 0.25 * (len(sc) - 1) for sc in plan]
    return plan, lengths


def mix(slug, plan, scenes, total):
    """One narration track for the film; returns subtitle cues [start, end, text]."""
    os.makedirs(NAR_DIR, exist_ok=True)
    inputs, filters, cues, n = [], [], [], 0
    for start, sc in zip(scenes, plan):
        t = start + 0.3
        for text, path, secs in sc:
            inputs += ["-i", path]
            ms = int(t * 1000)
            filters.append(f"[{n}]adelay={ms}|{ms}[a{n}]")
            cues.append([round(t, 2), round(t + secs, 2), text])
            n += 1
            t += secs + 0.25
    filt = ";".join(filters) + ";" + "".join(f"[a{i}]" for i in range(n)) + f"amix=inputs={n}:normalize=0,apad,atrim=0:{total}[out]"
    out = os.path.join(NAR_DIR, slug + ".mp3")
    sig = hashlib.sha256(json.dumps([[os.path.basename(x) for x in inputs[1::2]], filt]).encode()).hexdigest()
    mixes = _load(MIXES)
    if mixes.get(slug) != sig or not os.path.exists(out):
        subprocess.run([_tool("ffmpeg"), "-y", "-loglevel", "error", *inputs, "-filter_complex", filt, "-map", "[out]",
                        "-ac", "1", "-b:a", "64k", out], check=True)
        mixes[slug] = sig
        json.dump(mixes, open(MIXES, "w"), indent=1, sort_keys=True)
    return cues


def standalone(svg, cues, total):
    """The film as a self-contained, self-playing SVG for the README (GitHub
    shows a README's SVG as an image: no page CSS, no script, no audio). The
    site's GitHub-film styles are embedded with a dark variant, and the
    narration is burned in as subtitles."""
    css = open(os.path.join(ROOT, "site", "public", "style.css")).read()
    a = css.index(".ghf { display: block;")
    b = css.index(".exw-src { margin: 0;")
    rules = css[a:b]
    rules = re.sub(r"\.ghf-m \{ display: none; \}\n@media \(max-width: 640px\) \{[^}]*\}[^}]*\}\n", "", rules)
    root = re.search(r":root \{ (--gh-bg:.*?) \}", css, re.S).group(1)
    dark = re.search(r"\.dark \{ (--gh-bg:.*?) \}", css, re.S).group(1)
    fonts = "--sans: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'Noto Sans', Helvetica, Arial, sans-serif; --mono: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, monospace; --cap-bg: #f6f8fa; --cap-ink: #1f2328;"
    style = (f"svg.ghf {{ {fonts} {root} }}\n@media (prefers-color-scheme: dark) {{ svg.ghf {{ {dark} --cap-bg: #151b23; --cap-ink: #f0f6fc; }} }}\n"
             + rules + "\n.cap-bg { fill: var(--cap-bg); } .cap { fill: var(--cap-ink); font-size: 16px; }\n")
    m = re.match(r'<svg class="ghf ghf-d" data-t="[^"]*" viewBox="0 0 (\d+) (\d+)"', svg)
    w, h = int(m.group(1)), int(m.group(2))
    hh = h + 64
    kt = lambda x: f"{min(max(x / total, 0), 1):.4f}"
    caps = [f'<rect class="cap-bg" x="0" y="{h + 6}" width="{w}" height="58" rx="10"/>']
    for k, (start, end, text) in enumerate(cues):
        lines = wrap(text, 104)
        nxt = cues[k + 1][0] - 0.2 if k + 1 < len(cues) else total - 0.3
        a2, b2 = start, min(end + 0.4, nxt)
        anim = (f'<animate attributeName="opacity" dur="{total}s" repeatCount="indefinite" '
                f'keyTimes="0;{kt(a2)};{kt(a2 + 0.15)};{kt(b2)};{kt(min(b2 + 0.15, total))};1" values="0;0;1;1;0;0"/>')
        y0 = h + 35 - (len(lines) - 1) * 10
        body = "".join(f'<text class="cap" x="{w / 2:.0f}" y="{y0 + i * 21}" text-anchor="middle">{html.escape(l)}</text>' for i, l in enumerate(lines))
        caps.append(f'<g opacity="0">{anim}{body}</g>')
    inner = svg[svg.index(">") + 1:svg.rindex("</svg>")]
    return (f'<svg xmlns="http://www.w3.org/2000/svg" class="ghf" viewBox="0 0 {w} {hh}" width="{w}" height="{hh}" role="img" '
            f'aria-label="cdlock on a pull request: check refuses the deploy workflow, the hardening commit passes, the deploy gate verifies signed evidence, and the cluster admits only the signed image">'
            f'<style>{style}</style>{inner}{"".join(caps)}</svg>')


TRANSCRIPTS = {}
SITE = "https://cdlock.dev"
AGENTS = os.path.join(ROOT, "site", "agents")


# Public sources for the incidents the attack fixtures replay. Each URL was
# checked to resolve when it was added; an incident without one says so.
SOURCES = {
    "artipacked-2024-08": "https://unit42.paloaltonetworks.com/github-repo-artifacts-leak-tokens/",
    "ultralytics-2024-12": "https://blog.yossarian.net/2024/12/06/zizmor-ultralytics-injection",
    "tj-actions-2025-03": "https://github.com/advisories/GHSA-mrrh-fwg8-r2c3",
    "nx-s1ngularity-2025-08": "https://github.com/nrwl/nx/security/advisories/GHSA-cxm3-wv7p-598c",
    "ghostaction-2025-09": "https://blog.gitguardian.com/ghostaction-campaign-3-325-secrets-stolen/",
    "hashicorp-branch-2026-12": "https://discuss.hashicorp.com/t/hcsec-2026-64-security-update-regarding-hashicorp-ci-systems-updated-december-9-2026/78844",
    "hashicorp-release-2026-12": "https://www.aikido.dev/blog/stolen-hashicorp-release-keys-users-at-risk",
    "mistralai-2026-05": "https://nesbitt.io/2026/05/25/github-actions-security-in-python-packages.html",
    "shai-hulud-runner-2025-11": "https://www.wiz.io/blog/shai-hulud-2-0-ongoing-supply-chain-attack",
    "terraform-unlocked": "https://discuss.hashicorp.com/t/hcsec-2026-64-security-update-regarding-hashicorp-ci-systems-updated-december-9-2026/78844",
}


def why_md():
    """Why each rule exists, from the attack fixtures: the incident (the
    fixture's own comment), the workflow, and the codes cdlock gives it. The
    codes are the fixture's expect header, which TestAttackCorpus requires the
    checker to produce exactly, so every entry can be reproduced."""
    adir = os.path.join(ROOT, "testdata", "attacks")
    incidents, patterns = [], []
    for name in sorted(os.listdir(adir)):
        if not name.endswith(".yml"):
            continue
        text = open(os.path.join(adir, name)).read()
        comment, profile, expect, body = [], "github", "", []
        for line in text.rstrip("\n").split("\n"):
            m = re.match(r"^# (profile|expect): *(.*)$", line)
            if m:
                if m.group(1) == "profile":
                    profile = m.group(2).strip()
                else:
                    expect = m.group(2).strip()
            elif line.startswith("#") and not body:
                comment.append(line.lstrip("# ").rstrip())
            else:
                body.append(line)
        slug = name[:-4]
        cmd = f"cdlock check -profile {profile} testdata/attacks/{name}"
        entry = [f"## {comment[0].split(':')[0] if comment else slug}", "", " ".join(comment), ""]
        src = SOURCES.get(slug)
        if re.search(r"-\d{4}-\d{2}$", slug):
            entry += [f"Source: {src}" if src else "Source: no public write-up is linked here yet; the fixture records the pattern.", ""]
        entry += ["Reproduce it (from a clone of https://github.com/aflock-ai/cdlock):", "", "    " + cmd, "",
                  f"Expected: exit status 1, and exactly these codes: {', '.join('`' + c.strip() + '`' for c in expect.split(','))}.", "",
                  "<details><summary>The workflow</summary>", "", "```yaml", *[l for l in body if l.strip() or True], "```", "", "</details>", ""]
        (incidents if re.search(r"-\d{4}-\d{2}$", slug) else patterns).append("\n".join(entry))
    head = f"""---
title: "Why cdlock refuses what it refuses"
url: "{SITE}/why.md"
---

# Why cdlock refuses what it refuses

Each rule exists because a real attack used the pattern. Every incident below is
a workflow fixture in cdlock's repository, `testdata/attacks/`, and the test
suite requires `cdlock check` to give it exactly the codes listed. You can check
each claim yourself:

    git clone https://github.com/aflock-ai/cdlock && cd cdlock
    go run ./cmd/cdlock check -profile github testdata/attacks/tj-actions-2025-03.yml

or run the whole corpus as the tests do: `go test ./internal/check -run TestAttackCorpus`.

# Incidents
"""
    return head + "\n" + "\n".join(incidents) + "\n# Patterns without a named incident\n\n" + "\n".join(patterns)


def try_section(findings):
    """The in-browser checker: the ECS workflow and its real refusals at rest,
    the WebAssembly checker (cmd/cdlock-wasm) loaded only when used."""
    pub = os.path.join(ROOT, "site", "public")
    os.makedirs(os.path.join(pub, "check"), exist_ok=True)
    labels = dict(TARGETS)
    samples = {}
    for slug, _ in TARGETS:
        lines = open(os.path.join(ROOT, "examples", slug, "github.yml")).read().rstrip("\n").split("\n")
        samples[slug] = "\n".join(l for l in lines if not HEADER.match(l)) + "\n"
    json.dump(samples, open(os.path.join(pub, "check", "samples.json"), "w"))
    first = "aws-ecs"
    gh = os.path.join(ROOT, "examples", first, "github.yml")
    renum, n = {}, 0
    for i, l in enumerate(open(gh).read().rstrip("\n").split("\n"), 1):
        if not HEADER.match(l):
            n += 1
            renum[i] = n
    fs = sorted([f for f in findings if os.path.normpath(f["file"]) == os.path.join("examples", first, "github.yml")], key=lambda f: (f["line"], f["code"]))
    items = "".join(f'<li data-line="{renum.get(f["line"], f["line"])}"><span class="try-l">line {renum.get(f["line"], f["line"])}</span><code class="try-c">{html.escape(f["code"])}</code><span class="try-m">{html.escape(f["message"])}</span></li>' for f in fs)
    opts = "".join(f'<option value="{s_}"{" selected" if s_ == first else ""}>{html.escape(labels[s_])}</option>' for _, members in GROUPS for s_ in members)
    return f'''<!-- try:start (generated by site/build_examples.py) -->
<section id="try" class="section">
  <div class="wrap">
    <span class="eyebrow">Try it</span>
    <h2>Check a deploy workflow right here.</h2>
    <p class="lede wide">Paste a workflow, open a file, or pick a sample. The same checker as the CLI runs in your browser, compiled to WebAssembly. Your workflow never leaves this page.</p>
    <div class="try">
      <div class="try-in">
        <div class="try-bar">
          <label class="try-pick"><span>Sample</span><select id="try-sample" aria-label="Sample workflow">{opts}</select></label>
          <label class="try-file" for="try-upload">Open a file</label><input type="file" id="try-upload" accept=".yml,.yaml" class="sr-only">
          <button type="button" id="try-run" class="button">Check it</button>
        </div>
        <textarea id="try-text" spellcheck="false" autocomplete="off" aria-label="Workflow YAML">{html.escape(samples[first])}</textarea>
      </div>
      <div class="try-out">
        <p class="try-status" id="try-status" aria-live="polite"><b>{len(fs)} refusals</b> in the {html.escape(labels[first])} sample. Edit it and press Check it.</p>
        <ol class="try-list" id="try-list">{items}</ol>
      </div>
    </div>
  </div>
</section>
<!-- try:end -->'''


def write_agent_files(findings):
    """Markdown for agents, written from the same data as the page: llms.txt,
    llms-full.txt, start.md, index.md, pricing.md, one page per example,
    robots.txt and sitemap.xml."""
    pub = os.path.join(ROOT, "site", "public")
    os.makedirs(os.path.join(pub, "examples"), exist_ok=True)
    labels = dict(TARGETS)
    by_file = {}
    for f in findings:
        by_file.setdefault(os.path.normpath(f["file"]), []).append(f)
    pages = {}
    for slug, label in TARGETS:
        gh_path = os.path.join(ROOT, "examples", slug, "github.yml")
        today = [l for l in open(gh_path).read().rstrip("\n").split("\n") if not HEADER.match(l)]
        hardened = open(os.path.join(ROOT, "examples", slug, "hardened.yml")).read().rstrip("\n")
        fs = sorted(by_file.get(os.path.join("examples", slug, "github.yml"), []), key=lambda f: (f["line"], f["code"]))
        # findings carry the file's line numbers; the page shows it without the test headers
        renum, n = {}, 0
        for i, l in enumerate(open(gh_path).read().rstrip("\n").split("\n"), 1):
            if not HEADER.match(l):
                n += 1
                renum[i] = n
        src = today[0].lstrip("# ").strip() if today and today[0].startswith("#") else ""
        lines = [f"---", f'title: "cdlock example: {label}"', f'url: "{SITE}/#examples"', "---", "",
                 f"# Deploying to {label}", ""]
        if src:
            lines += [f"Today's workflow: {src}", ""]
        lines += [f"`cdlock check -profile github` gives it {len(fs)} refusal{'s' if len(fs) != 1 else ''}:", ""]
        lines += [f"- line {renum.get(f['line'], f['line'])}, `{f['code']}`: {f['message']}" for f in fs]
        lines += ["", "## The workflow today", "", "```yaml", *today, "```", "",
                  "## The same deploy, hardened (0 refusals)", "", "```yaml", hardened, "```", ""]
        if TRANSCRIPTS.get(slug):
            lines += ["## Walkthrough transcript", "", *[p + "\n" for p in TRANSCRIPTS[slug]]]
        lines += [f"Source: https://github.com/aflock-ai/cdlock/tree/main/examples/{slug}", ""]
        pages[slug] = "\n".join(lines)
        open(os.path.join(pub, "examples", slug + ".md"), "w").write(pages[slug])
    ex_list = "\n".join(f"- {labels[s]}: {SITE}/examples/{s}.md" for _, members in GROUPS for s in members)
    job = open(os.path.join(AGENTS, "cdlock-check-job.yml")).read().rstrip("\n")
    start = open(os.path.join(AGENTS, "start.md")).read().replace("EXAMPLES", ex_list).replace("JOB", job)
    index = open(os.path.join(AGENTS, "index.md")).read()
    pricing = open(os.path.join(AGENTS, "pricing.md")).read()
    open(os.path.join(pub, "start.md"), "w").write(start)
    why = why_md()
    open(os.path.join(pub, "why.md"), "w").write(why)
    open(os.path.join(pub, "index.md"), "w").write(index)
    open(os.path.join(pub, "pricing.md"), "w").write(pricing)
    codes = {}
    for f in findings:
        codes.setdefault(f["code"], f["message"])
    codes_md = "\n".join(f"- `{c}`: {codes[c]}" for c in sorted(codes))
    llms = f"""# cdlock

> cdlock is a GitHub Action and an in-cluster verifier for the deploy end of CI/CD. It refuses unsafe deploy workflows on the exact line, verifies an artifact's signed build evidence before the deploy job takes a credential, keeps the cloud role's trust policy pinned to one repository and environment, and admits only verified images in Kubernetes. Open source (Apache-2.0), by TestifySec.

## Get started

If you are an agent checking a repository's deploy workflows, fetch {SITE}/start.md and follow it.

1. Install the CLI: `go install github.com/aflock-ai/cdlock/cmd/cdlock@latest` (Go 1.27.4 or later). It makes no network calls.
2. Run `cdlock check -profile github -format json .github/workflows`. Exit 0: clean. Exit 1: refusals in `findings`. Exit 2: usage or file error.
3. Fix each refusal using the closest hardened example below, then run the check again.

## Pages (Markdown)

- [cdlock.dev]({SITE}/index.md): what cdlock is and the four checks
- [Agent runbook]({SITE}/start.md): install, check, fix, add to pull requests
- [Why each rule exists]({SITE}/why.md): the real incidents, each a fixture you can reproduce with one command
- [Pricing]({SITE}/pricing.md): Community, Developer, Platform, Enterprise

## Examples (the workflow most teams write, its refusals, the same deploy hardened)

{ex_list}

## Documentation

- [cdlock documentation](https://www.testifysec.com/docs/cdlock/)
- [Source and README](https://github.com/aflock-ai/cdlock)
- [CI/lock reference](https://cilock.dev/llms.txt): signs the build evidence verify reads
- [TestifySec documentation index](https://www.testifysec.com/llms.txt)

## Optional

- [Everything above in one file]({SITE}/llms-full.txt)
"""
    full = "\n\n".join([llms, index, start, why, pricing,
                         "# Refusal codes seen in the examples\n\n" + codes_md + "\n",
                         *[pages[s] for _, members in GROUPS for s in members]])
    open(os.path.join(pub, "llms.txt"), "w").write(llms)
    open(os.path.join(pub, "llms-full.txt"), "w").write(full)
    bots = ["GPTBot", "OAI-SearchBot", "ChatGPT-User", "ClaudeBot", "Claude-SearchBot", "Claude-User", "PerplexityBot",
            "Perplexity-User", "Google-Extended", "Applebot-Extended", "CCBot", "meta-externalagent"]
    robots = ("# robots.txt for cdlock.dev\n#\n# Every page is also Markdown: send Accept: text/markdown, or fetch\n"
              "# /index.md and /pricing.md. Start with /llms.txt.\n\n"
              "User-agent: *\nContent-Signal: search=yes, ai-input=yes, ai-train=yes\nAllow: /\n\n"
              "# AI crawlers and assistants are welcome. A crawler obeys only the most\n# specific group naming it, so the named group repeats the same rules.\n"
              + "".join(f"User-agent: {b}\n" for b in bots)
              + "Content-Signal: search=yes, ai-input=yes, ai-train=yes\nAllow: /\n\nSitemap: https://cdlock.dev/sitemap.xml\n")
    open(os.path.join(pub, "robots.txt"), "w").write(robots)
    # The installer, with the version and hashes the Action pins.
    rel = json.load(open(os.path.join(ROOT, "shim", "release.json")))
    pins = "\n".join(f'  {a}) want="{h}" ;;' for a, h in sorted(rel["sha256"].items()))
    pins += '\n  *) fail "no pinned build for $asset" ;;'
    inst = open(os.path.join(AGENTS, "install.sh")).read().replace("@VERSION@", rel["version"]).replace("@PINS@", pins)
    open(os.path.join(pub, "install.sh"), "w").write(inst)
    urls = ["/", "/start", "/pricing", "/llms.txt", "/llms-full.txt", "/start.md", "/why.md", "/index.md", "/pricing.md"] + [f"/examples/{s}.md" for s, _ in TARGETS]
    sitemap = ('<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n'
               + "".join(f"  <url><loc>{SITE}{u}</loc></url>\n" for u in urls) + "</urlset>\n")
    open(os.path.join(pub, "sitemap.xml"), "w").write(sitemap)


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
    """The gates must refuse a film with a line the recording does not have."""
    cap = gh_capture()
    svg, _ = render_github("kubernetes", "Kubernetes", cap)
    assert not gh_unrecorded(svg, "kubernetes", cap), gh_unrecorded(svg, "kubernetes", cap)
    forged = svg.replace("</svg>", '<text x="0" y="0">cdlock check passed every deploy</text></svg>')
    assert gh_unrecorded(forged, "kubernetes", cap) == ["cdlock check passed every deploy"], "the GitHub gate passed a forged line"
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
    cap = gh_capture()
    for slug, label in TARGETS:
        miss = missing_outcomes(slug)
        if miss:
            sys.exit(f"{slug}: the recording is missing {miss}; re-record it (site/walkthrough/record.sh {slug})")
        plan, lengths = voice_plan(slug, label, cap)
        d, scenes = render_github(slug, label, cap, voice=lengths)
        m, scenes_m = render_github(slug, label, cap, width=420, variant="m", voice=lengths)
        assert scenes == scenes_m, f"{slug}: the desktop and phone films do not share a timeline"
        for svg in (d, m):
            bad = gh_unrecorded(svg, slug, cap)
            if bad:
                sys.exit(f"{slug}: the film shows text neither GitHub nor the recording has: {bad}")
        total = float(re.search(r'data-t="([\d.]+)"', d).group(1))
        cues = mix(slug, plan, scenes, total)
        shutil.copyfile(os.path.join(CASTS, slug + ".cast"), os.path.join(ROOT, "site", "public", "casts", slug + ".cast"))
        header, _ = read_cast(slug)
        when = time.strftime("%Y-%m-%d", time.gmtime(header["timestamp"]))
        mm = lambda x: f"{int(x) // 60}:{int(x) % 60:02d}"
        TRANSCRIPTS[slug] = [" ".join(c[2] for c in cues if scenes[k] <= c[0] < (scenes[k + 1] if k + 1 < len(scenes) else 1e9)) for k in range(len(scenes))]
        transcript = "".join(f"<p>{html.escape(' '.join(c[2] for c in cues if scenes[k] <= c[0] < (scenes[k + 1] if k + 1 < len(scenes) else 1e9)))}</p>" for k in range(len(scenes)))
        if slug == "kubernetes":
            open(os.path.join(ROOT, "site", "public", "walkthrough-kubernetes.svg"), "w").write(standalone(d, cues, total))
        player = f'''<div class="wp" data-t="{total}" data-cues="{html.escape(json.dumps(cues))}">
  <div class="wp-stage">{d}{m}<button type="button" class="wp-cta"><svg class="wp-ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 9v6h4l5 4V5L8 9H4z"/><path class="wp-ico-w" d="M16 9a4 4 0 0 1 0 6M18.5 6.5a7.5 7.5 0 0 1 0 11"/></svg><span>Play with narration</span><small>{mm(total)}</small></button></div>
  <p class="wp-cap" aria-hidden="true"></p>
  <div class="wp-bar">
    <button type="button" class="wp-play" aria-label="Pause">Pause</button>
    <input type="range" class="wp-scrub" min="0" max="{total}" step="0.05" value="0" aria-label="Seek: {html.escape(label)} walkthrough">
    <span class="wp-time">0:00 / {mm(total)}</span>
    <button type="button" class="wp-cc" aria-pressed="true">CC</button>
    <button type="button" class="wp-full" aria-pressed="false" aria-label="Full screen"><svg class="wp-ico" viewBox="0 0 24 24" aria-hidden="true"><path class="wp-ico-w" d="M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5"/></svg></button>
    <button type="button" class="wp-voice" aria-pressed="false"><svg class="wp-ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 9v6h4l5 4V5L8 9H4z"/><path class="wp-ico-w" d="M16 9a4 4 0 0 1 0 6M18.5 6.5a7.5 7.5 0 0 1 0 11"/></svg><span class="wp-voice-t">Narration off</span></button>
  </div>
  <audio class="wp-audio" preload="none" src="/narration/{slug}.mp3"></audio>
  <details class="wp-transcript"><summary>Transcript</summary>{transcript}</details>
</div>'''
        os.makedirs(os.path.join(ROOT, "site", "public", "films"), exist_ok=True)
        open(os.path.join(ROOT, "site", "public", "films", slug + ".html"), "w").write(player + "\n")
        films[slug] = f'''<div class="wp-slot" data-film="/films/{slug}"><a class="wp-fallback" href="/films/{slug}">Open the {html.escape(label)} walkthrough</a></div>
<p class="exw-src">Captured {when} from a real pull request: cdlock check and the deploy gate ran on GitHub-hosted runners, cdlock built from the pull request's commit. Narration: ElevenLabs.
<a href="https://github.com/aflock-ai/cdlock/tree/main/examples/{slug}">The example on GitHub</a> · <a href="/casts/{slug}.cast">terminal recording</a> · <a href="https://github.com/aflock-ai/cdlock/tree/main/site/walkthrough">how it was made</a></p>'''
    for i, (slug, label) in enumerate(TARGETS):
        gh = os.path.join("examples", slug, "github.yml")
        fs = sorted(by_file.get(gh, []), key=lambda f: (f["line"], f["code"]))
        marks = {f["line"] for f in fs}
        gh_html, renum = render(os.path.join(ROOT, gh), marks)
        sel = "true" if i == 0 else "false"
        active = " active" if i == 0 else ""
        tabs.append((slug, f'<button class="ex-tab{active}" role="tab" id="tab-{slug}" aria-controls="ex-{slug}" aria-selected="{sel}" tabindex="{0 if i == 0 else -1}"><span class="ex-tab-name">{html.escape(label)}</span><span class="ex-tab-n" aria-label="{len(fs)} refusals">{len(fs)}</span></button>'))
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
    by_slug = dict(tabs)
    grouped = [s for _, members in GROUPS for s in members]
    assert sorted(grouped) == sorted(by_slug), "every target belongs to exactly one group"
    picker = "".join(
        f'<div class="ex-group" role="presentation"><span class="ex-group-h" aria-hidden="true">{html.escape(name)}</span>'
        f'<div class="ex-group-tabs" role="presentation">{"".join(by_slug[s] for s in members)}</div></div>'
        for name, members in GROUPS)
    labels = dict(TARGETS)
    select = ('<label class="ex-select"><span>Deploying to</span><select aria-label="Deploy target">'
              + "".join(f'<optgroup label="{html.escape(name)}">'
                        + "".join(f'<option value="{s}">{html.escape(labels[s])}</option>' for s in members)
                        + '</optgroup>' for name, members in GROUPS)
              + '</select></label>')
    section = f'''<!-- examples:start (generated by site/build_examples.py; do not edit by hand) -->
<section id="examples" class="section ex-section">
  <div class="wrap">
    <span class="eyebrow">Examples</span>
    <h2>What the Action finds in the deploys you have.</h2>
    <p class="lede wide">Pick where you deploy. Each film is a recording of a real pull request on GitHub: cdlock check marks the deploy workflow as most teams write it, one commit hardens it, and the deploy gate verifies signed build evidence before anything ships. Kubernetes and Helm finish in a live cluster. Turn on narration for a guided walkthrough.</p>
    <div class="examples tabs-on">
      {select}
      <div class="ex-tabs" role="tablist" aria-label="Deploy targets" aria-orientation="vertical">
        {picker}
      </div>
      <div class="ex-panels">
      {"".join(panels)}
      </div>
    </div>
  </div>
</section>
<!-- examples:end -->'''
    for name in os.listdir(VOICE_DIR):  # clips no script speaks any more
        if name.endswith(".mp3") and name not in VOICE_USED and VOICE_USED:
            os.remove(os.path.join(VOICE_DIR, name))
    page_path = os.path.join(ROOT, "site", "public", "index.html")
    page = open(page_path).read()
    tsec = try_section(findings)
    if "<!-- try:start" in page:
        a = page.index("<!-- try:start"); b = page.index("<!-- try:end -->") + len("<!-- try:end -->")
        page = page[:a] + tsec + page[b:]
    else:
        anchor = '<section id="checks" class="section">'
        assert anchor in page, "try section anchor not found"
        page = page.replace(anchor, tsec + "\n\n" + anchor, 1)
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
    write_agent_files(findings)
    print(f"{len(TARGETS)} tabs, {len(findings)} refusals")


if __name__ == "__main__":
    main()
