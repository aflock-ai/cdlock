#!/usr/bin/env python3
"""Generate docs/broker-how-it-works-detailed.svg."""
import html, sys

C = dict(bg="#1a1d21", panel="#222529", panel2="#26292e", line="#34373d", ink="#e8eaed",
         muted="#aeb4c0", amber="#ffa624", green="#3dba83", red="#f2655a", blue="#9aaeff")
F = "'DM Sans','Inter','Helvetica Neue',Arial,sans-serif"
M = "'DM Mono',ui-monospace,Menlo,Consolas,monospace"
out = []
def e(s): return html.escape(s, quote=True)
def text(x, y, s, size=16, fill=None, weight=400, font=F, anchor="start", extra=""):
    out.append(f'<text x="{x}" y="{y}" font-family="{font}" font-size="{size}" font-weight="{weight}" fill="{fill or C["ink"]}" text-anchor="{anchor}" {extra}>{e(s)}</text>')
def lines(x, y, rows, size=14, fill=None, lh=1.45, font=F, weight=400):
    for i, r in enumerate(rows):
        text(x, y + i * size * lh, r, size, fill or C["muted"], weight, font)
def box(x, y, w, h, title, sub=(), stroke=None, fill=None, tsize=17, icon=None):
    out.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="12" fill="{fill or C["panel"]}" stroke="{stroke or C["line"]}" stroke-width="1.5"/>')
    tx = x + 18
    if icon == "key": key(x + 26, y + 27); tx = x + 46
    if icon == "seal": seal(x + 26, y + 26); tx = x + 46
    text(tx, y + 32, title, tsize, C["ink"], 650)
    lines(x + 18, y + 58, sub, 13.5)
def zone(x, y, w, h, title, sub, color):
    out.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="18" fill="{color}" fill-opacity="0.05" stroke="{color}" stroke-opacity="0.45" stroke-width="1.5"/>')
    text(x + 22, y + 34, title, 15, color, 600, M, extra='letter-spacing="1.5"')
    text(x + 22, y + 56, sub, 14, C["muted"])
def key(cx, cy):
    out.append(f'<g transform="translate({cx-10} {cy-8})"><circle cx="6" cy="8" r="5.5" fill="none" stroke="{C["green"]}" stroke-width="2.2"/><path d="M11 8 H22 M18 8 V12 M21 8 V11" stroke="{C["green"]}" stroke-width="2.2" fill="none" stroke-linecap="round"/></g>')
def seal(cx, cy):
    out.append(f'<g transform="translate({cx-11} {cy-8})"><rect x="0" y="0" width="22" height="16" rx="2" fill="none" stroke="{C["amber"]}" stroke-width="2"/><path d="M0 1 L11 9 L22 1" fill="none" stroke="{C["amber"]}" stroke-width="2"/><circle cx="17" cy="13" r="4.5" fill="{C["red"]}"/></g>')
def arrow(d, color, label=None, lx=0, ly=0, dash=False, anchor="start", n=None, nx=0, ny=0):
    da = ' stroke-dasharray="7 6"' if dash else ""
    mid = {"#ffa624": "a", "#3dba83": "g", "#9aaeff": "b"}[color]
    out.append(f'<path d="{d}" fill="none" stroke="{color}" stroke-width="2.4"{da} marker-end="url(#ah-{mid})"/>')
    if label:
        for i, l in enumerate(label.split("\n")):
            text(lx, ly + i * 18, l, 13.5, C["ink"], 500, F, anchor)
    if n is not None:
        step(nx, ny, n)
STEPS = 9
def step(cx, cy, n):
    t0 = (n - 1) / STEPS
    t1 = t0 + 0.6 / STEPS
    kt = f"0;{t0:.3f};{(t0+t1)/2:.3f};{t1:.3f};1"
    out.append(f'<g><circle cx="{cx}" cy="{cy}" r="15" fill="{C["amber"]}"/>'
               f'<circle cx="{cx}" cy="{cy}" r="15" fill="none" stroke="{C["amber"]}" stroke-width="3" opacity="0">'
               f'<animate attributeName="r" dur="13.5s" repeatCount="indefinite" values="15;15;26;15;15" keyTimes="{kt}"/>'
               f'<animate attributeName="opacity" dur="13.5s" repeatCount="indefinite" values="0;0;0.9;0;0" keyTimes="{kt}"/></circle>'
               f'<text x="{cx}" y="{cy+5}" font-family="{M}" font-size="14" font-weight="600" fill="{C["bg"]}" text-anchor="middle">{n}</text></g>')

W, H = 1600, 1110
out.append(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" width="{W}" height="{H}" role="img" aria-labelledby="t d">')
out.append('<title id="t">How the cdlock broker works</title>')
out.append('<desc id="d">Your people sign the policy and each deploy with keys only they hold. TestifySec stores and forwards sealed envelopes it cannot read or forge. In your cloud account, the deploy job asks the executor, which pulls the sealed work order, decrypts it with your key, checks every signature against roots you pinned, gets a short-lived credential with its own workload identity, makes the call itself, and returns only the result. The credential never leaves the executor.</desc>')
out.append('<defs>' + "".join(
    f'<marker id="ah-{k}" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0 L10,5 L0,10 z" fill="{v}"/></marker>'
    for k, v in (("a", C["amber"]), ("g", C["green"]), ("b", C["blue"]))) + '</defs>')
out.append(f'<rect width="{W}" height="{H}" fill="{C["bg"]}"/>')

text(40, 58, "How the cdlock broker works", 34, C["ink"], 800)
text(40, 88, "Your keys decide. TestifySec carries sealed envelopes. The credential exists only in your account, for minutes.", 17, C["muted"])

# zones
zone(40, 120, 380, 330, "YOUR PEOPLE", "keys only they hold", C["green"])
zone(460, 120, 700, 330, "TESTIFYSEC CONTROL PLANE", "stores and forwards sealed envelopes; can't read them, can't forge them", C["amber"])
zone(40, 490, 1180, 560, "YOUR CLOUD ACCOUNT", "everything that can touch a credential runs here", C["blue"])

box(62, 190, 336, 100, "Policy signers", ["2 of 3 hardware keys sign what", "production may run, and where"], C["green"], icon="key")
box(62, 318, 336, 110, "Approvers", ["passkeys; each reads the exact deploy", "(digest, target, policy) in their own", "browser, then signs it"], C["green"], icon="key")

box(482, 190, 320, 100, "Policy store", ["signed policies, sealed", "to your key"], icon="seal")
box(826, 190, 312, 100, "Approval queue", ["deploy intents and approvals,", "sealed to your key"], icon="seal")
box(482, 318, 320, 110, "Ledger", ["sealed results; blind-index", "lookups (HMAC under your key)"], icon="seal")
box(826, 318, 312, 110, "Billing", ["signed totals from your executor:", "environments, deploys; no events"], icon="seal")

# cloud account contents
box(62, 560, 270, 150, "Deploy job", ["runs on cdlock/deploy", "holds no credential", "can't run arbitrary code"], C["blue"])
box(62, 900, 270, 120, "Your KMS key", ["opens sealed envelopes", "only for the executor"], C["green"], icon="key")
# credential boundary
out.append(f'<rect x="420" y="540" width="760" height="330" rx="16" fill="none" stroke="{C["red"]}" stroke-width="2" stroke-dasharray="9 7"/>')
text(1166, 860, "the credential exists only inside this line, for minutes", 13.5, C["red"], 500, M, "end")
box(444, 580, 380, 270, "Executor", [], C["blue"], C["panel2"], 19)
text(462, 638, "pinned launch template · you pinned:", 13.5, C["muted"], 400, M)
lines(462, 660, ["policy roots, approver keys, quorum"], 13.5, C["ink"], font=M)
text(462, 698, "refuses unless all hold:", 13.5, C["muted"], 400, M)
for i, s in enumerate(["policy signed by 2 of your 3 roots", "quorum of distinct approvers on", "  this exact intent", "verb and target allowed by policy", "not expired · never used before"]):
    y = 722 + i * 22
    if not s.startswith("  "):
        out.append(f'<path d="M466 {y-9} l4 4 l8 -9" fill="none" stroke="{C["green"]}" stroke-width="2.2" stroke-linecap="round"/>')
    text(486, y, s.strip(), 13.5, C["ink"])
box(918, 580, 240, 100, "Cloud STS", ["workload identity in,", "credential out: ≤15 min, one ARN"])
box(918, 720, 240, 120, "Target API", ["ECS, Lambda, Cloud Run,", "Workers, Terraform…", "the executor calls it itself"])
box(918, 900, 240, 120, "CloudTrail", ["every real credential use,", "reconciled against the ledger"])

# right column notes
nx = 1250
out.append(f'<rect x="{nx}" y="120" width="310" height="330" rx="18" fill="{C["panel"]}" stroke="{C["line"]}"/>')
text(nx + 22, 156, "IF TESTIFYSEC IS BREACHED", 14, C["red"], 600, M, extra='letter-spacing="1.2"')
lines(nx + 22, 188, ["The attacker can queue work orders.", "The executor refuses every one: the", "signatures don't chain to your roots.", "", "Even the platform's own certificate", "authority buys nothing, because only", "keys you pinned count.", "", "Worst case: deploys stop. Never a", "credential use."], 14.5, C["ink"])
out.append(f'<rect x="{nx}" y="490" width="310" height="300" rx="18" fill="{C["panel"]}" stroke="{C["line"]}"/>')
text(nx + 22, 526, "PROVED IN LEAN", 14, C["green"], 600, M, extra='letter-spacing="1.2"')
for a, b, y in [("never_cause", "a use means every pinned check held", 560),
                ("adversary_cannot_cause", "forged work orders are refused", 606),
                ("never_see_run", "TestifySec sees the same reports,", 652),
                ("single_use", "each intent works once", 718)]:
    text(nx + 22, y, a, 14, C["ink"], 500, M)
    text(nx + 22, y + 20, b, 13.5, C["muted"])
text(nx + 22, 692, "whatever the credential is", 13.5, C["muted"])
text(nx + 22, 776, "formal/broker in aflock-ai/cdlock", 13, C["muted"], 400, M)
out.append(f'<rect x="{nx}" y="830" width="310" height="220" rx="18" fill="{C["panel"]}" stroke="{C["line"]}"/>')
text(nx + 22, 866, "WHAT TESTIFYSEC SEES", 14, C["amber"], 600, M, extra='letter-spacing="1.2"')
lines(nx + 22, 898, ["Which tenant is active, when, and", "roughly how much.", "", "Not targets, digests, approvers or", "results: those are sealed to your key.", "Never a credential."], 14.5, C["ink"])

# flows
arrow("M398 240 H478", C["green"], "sign", 406, 266, n=1, nx=440, ny=212)
arrow("M398 372 H440 V309 H814 V240 H822", C["green"], "sign this exact deploy", 560, 302, n=2, nx=440, ny=372)
arrow("M332 620 H440", C["amber"], "request,\nno credential", 340, 596, n=3, nx=388, ny=650)
arrow("M640 428 V576", C["amber"], "pull sealed work order\n(outbound only)", 626, 466, dash=True, anchor="end", n=4, nx=664, ny=500)
arrow("M332 960 H500 V854", C["green"], "decrypt with your key", 344, 990, n=5, nx=430, ny=960)
text(810, 640, "", 1)
step(800, 730, 6)
arrow("M824 620 H914", C["blue"], "credential,\n≤15 min", 832, 644, n=7, nx=870, ny=596)
arrow("M824 780 H914", C["blue"], "call", 852, 770)
arrow("M444 800 H404 V700 H336", C["amber"], "result only", 340, 690, n=8, nx=404, ny=760)
arrow("M790 576 V470 H982 V432", C["amber"], "sealed ledger entry + signed total", 994, 462, dash=True)
arrow("M914 960 H700 V854", C["green"], "reconcile: a use with no intent alarms", 574, 985, n=9, nx=760, ny=960)
lines(712, 742, ["checks"], 13, C["muted"], font=M)

# legend
ly = 1078
for i, (col, lab, dash) in enumerate([(C["green"], "signed with your keys", False), (C["amber"], "requests and sealed data", False), (C["blue"], "credential use, inside your account", False)]):
    x = 40 + i * 330
    out.append(f'<line x1="{x}" y1="{ly}" x2="{x+34}" y2="{ly}" stroke="{col}" stroke-width="3"/>')
    text(x + 44, ly + 5, lab, 14, C["muted"])
out.append(f'<line x1="1030" y1="{ly}" x2="1064" y2="{ly}" stroke="{C["red"]}" stroke-width="2" stroke-dasharray="9 7"/>')
text(1074, ly + 5, "the credential never crosses", 14, C["muted"])

out.append("</svg>")
open(sys.argv[1], "w").write("\n".join(out))
