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


def render_github(slug, label, cap, width=960, variant="d"):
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
            t += 0.035
        else:
            t += 0.45
        timeline.append((t, kind, payload, y, h))
        y += h + (8 if kind == "ann" else 0)
    t += 1.6
    s1_end = t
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
    s2_end = green_t + 2.2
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
    s3_end = t + 1.2
    # --- scene 4: cluster (kubernetes, helm) ------------------------------------
    cluster = []
    s4 = s3_end
    if slug in ("kubernetes", "helm"):
        _, lines = read_cast(slug)
        start = next(i for i, l in enumerate(lines) if l[1] == "narration" and (l[2][2:].startswith("in the cluster") or l[2][2:].startswith("helm installs")))
        cluster = [(k, x) for _, k, x in lines[start + 1:] if k != "blank"]
        s4_end = s4 + 1.0 + 0.9 * sum(k == "command" for k, _ in cluster) + 0.12 * len(cluster) + 3
    else:
        s4_end = s4
    total = round(s4_end + 3.0, 2)
    kt = lambda x: f"{min(max(x / total, 0), 1):.4f}"

    def window(a, b, base="0"):
        """Visible from a to b (b None: to the loop's end)."""
        if b is None or b >= total - 0.3:
            return f'<animate attributeName="opacity" dur="{total}s" repeatCount="indefinite" calcMode="discrete" keyTimes="0;{kt(a)};{kt(total - 0.4)}" values="{base};1;{base}"/>'
        return f'<animate attributeName="opacity" dur="{total}s" repeatCount="indefinite" calcMode="discrete" keyTimes="0;{kt(a)};{kt(b)}" values="{base};1;{base}"/>'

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
                vals.append((min(tt + 0.2, total - 0.01), off))
        vals.append((total, vals[-1][1]))
        o.append(f'<animateTransform attributeName="transform" type="translate" dur="{total}s" repeatCount="indefinite" keyTimes="{";".join(kt(v[0]) for v in vals)}" values="{";".join(f"0 {-v[1]}" for v in vals)}"/>')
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
                vals.append((min(tt + 0.25, total - 0.01), off))
        vals.append((total, vals[-1][1]))
        o.append(f'<animateTransform attributeName="transform" type="translate" dur="{total}s" repeatCount="indefinite" keyTimes="{";".join(kt(v[0]) for v in vals)}" values="{";".join(f"0 {-v[1]}" for v in vals)}"/>')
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
    head = f'<svg class="ghf ghf-{variant}" data-t="{total}" viewBox="0 0 {W} {H}" role="img" aria-label="{esc(label)} on GitHub: cdlock check refuses {len(anns)} lines of today\'s deploy workflow, the hardened commit passes, and the deploy gate verifies signed evidence">'
    return head + "".join(o)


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
    svg = render_github("kubernetes", "Kubernetes", cap)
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
        d = render_github(slug, label, cap)
        m = render_github(slug, label, cap, width=420, variant="m")
        for svg in (d, m):
            bad = gh_unrecorded(svg, slug, cap)
            if bad:
                sys.exit(f"{slug}: the film shows text neither GitHub nor the recording has: {bad}")
        shutil.copyfile(os.path.join(CASTS, slug + ".cast"), os.path.join(ROOT, "site", "public", "casts", slug + ".cast"))
        header, _ = read_cast(slug)
        when = time.strftime("%Y-%m-%d", time.gmtime(header["timestamp"]))
        films[slug] = (d + m + f'<p class="exw-src">Captured {when} from a real pull request: cdlock check and the deploy gate ran on GitHub-hosted runners, cdlock built from the pull request\'s commit. '
                       f'Terminal recording: <a href="/casts/{slug}.cast">{slug}.cast</a> · <a href="https://github.com/aflock-ai/cdlock/tree/main/site/walkthrough">how it was made</a></p>')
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
    <p class="lede wide">Pick a target. Each film is drawn from a real pull request on GitHub: cdlock's check annotating the deploy workflow teams write today, the hardening commit turning the checks green, and the deploy gate job verifying signed build evidence before anything ships. Kubernetes and Helm end in a live cluster, where cdlock's admission webhook checks the same evidence. Below it is today's workflow, every refused line marked.</p>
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
