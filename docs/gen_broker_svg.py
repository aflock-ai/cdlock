#!/usr/bin/env python3
"""Generate docs/broker-how-it-works.svg, the simple version.
The detailed one is gen_broker_svg_detailed.py.

  python3 -I docs/gen_broker_svg.py docs/broker-how-it-works.svg
"""
import html
import sys

BG, PANEL, LINE, INK, MUTED = "#1a1d21", "#222529", "#34373d", "#e8eaed", "#aeb4c0"
AMBER, GREEN, BLUE, RED = "#ffa624", "#3dba83", "#9aaeff", "#f2655a"
F = "'DM Sans','Inter','Helvetica Neue',Arial,sans-serif"
M = "'DM Mono',ui-monospace,Menlo,Consolas,monospace"
out = []


def t(x, y, s, size=16, fill=INK, weight=400, anchor="start", font=F):
    out.append(f'<text x="{x}" y="{y}" font-family="{font}" font-size="{size}" font-weight="{weight}" '
               f'fill="{fill}" text-anchor="{anchor}">{html.escape(s)}</text>')


def card(x, y, w, h, color, label, title, body):
    out.append(f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="16" fill="{PANEL}" stroke="{color}" stroke-width="2"/>')
    t(x + 24, y + 34, label, 13, color, 600, font=M)
    t(x + 24, y + 70, title, 23, INK, 700)
    for i, line in enumerate(body):
        t(x + 24, y + 104 + i * 24, line, 16, MUTED)


def step(cx, cy, n):
    t0 = (n - 1) / 5
    kt = f"0;{t0:.2f};{t0 + 0.06:.2f};{t0 + 0.12:.2f};1"
    out.append(f'<circle cx="{cx}" cy="{cy}" r="17" fill="{AMBER}"/>'
               f'<circle cx="{cx}" cy="{cy}" r="17" fill="none" stroke="{AMBER}" stroke-width="3" opacity="0">'
               f'<animate attributeName="r" dur="10s" repeatCount="indefinite" values="17;17;30;17;17" keyTimes="{kt}"/>'
               f'<animate attributeName="opacity" dur="10s" repeatCount="indefinite" values="0;0;0.9;0;0" keyTimes="{kt}"/></circle>')
    t(cx, cy + 6, str(n), 16, BG, 700, "middle", M)


def arrow(d, color):
    out.append(f'<path d="{d}" fill="none" stroke="{color}" stroke-width="3" marker-end="url(#a{color[1:]})"/>')


W, H = 1400, 700
out.append(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {W} {H}" width="{W}" height="{H}" role="img" aria-labelledby="t d">')
out.append('<title id="t">How the cdlock broker works</title>')
out.append('<desc id="d">Your people sign the policy and each deploy with keys only they hold. TestifySec carries the sealed work order but cannot read or forge it. In your account, the executor checks every signature against keys you pinned, gets a short-lived credential and makes the deploy call itself. Only the result goes back.</desc>')
out.append("<defs>" + "".join(
    f'<marker id="a{c[1:]}" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto"><path d="M0,0 L10,5 L0,10 z" fill="{c}"/></marker>'
    for c in (AMBER, GREEN, BLUE)) + "</defs>")
out.append(f'<rect width="{W}" height="{H}" fill="{BG}"/>')

t(60, 74, "How the cdlock broker works", 36, INK, 800)
t(60, 108, "Your keys decide. TestifySec only carries sealed envelopes. The credential never leaves your account.", 19, MUTED)

# three cards, left to right
card(60, 170, 330, 230, GREEN, "YOUR PEOPLE", "Sign with keys", ["only they hold: the policy,", "and each exact deploy."])
card(470, 170, 330, 230, AMBER, "TESTIFYSEC", "Carries it sealed", ["Can't read it.", "Can't forge it."])
out.append(f'<rect x="870" y="140" width="470" height="400" rx="20" fill="none" stroke="{BLUE}" stroke-opacity="0.5" stroke-width="1.5"/>')
t(894, 168, "YOUR CLOUD ACCOUNT", 13, BLUE, 600, font=M)
out.append(f'<rect x="894" y="188" width="422" height="212" rx="16" fill="{PANEL}" stroke="{BLUE}" stroke-width="2"/>')
t(918, 228, "Executor", 23, INK, 700)
for i, line in enumerate(["signatures match keys you pinned", "this exact deploy, never used before", "allowed by your signed policy"]):
    y = 266 + i * 34
    out.append(f'<path d="M920 {y - 9} l5 5 l10 -11" fill="none" stroke="{GREEN}" stroke-width="2.6" stroke-linecap="round"/>')
    t(944, y, line, 16, INK)
t(918, 384, "then it gets a credential for minutes", 15, MUTED)
out.append(f'<rect x="894" y="440" width="422" height="76" rx="16" fill="{PANEL}" stroke="{LINE}" stroke-width="1.5"/>')
t(918, 486, "Cloud API", 21, INK, 700)
t(1300, 486, "ECS, Lambda, Workers…", 15, MUTED, anchor="end")
# where the credential lives
out.append(f'<rect x="882" y="176" width="446" height="352" rx="20" fill="none" stroke="{RED}" stroke-width="2" stroke-dasharray="9 7"/>')
t(1328, 560, "the credential lives only inside the red line", 14, RED, 500, "end", M)

# deploy job, also in the customer's account
out.append(f'<rect x="470" y="450" width="330" height="90" rx="16" fill="{PANEL}" stroke="{LINE}" stroke-width="1.5"/>')
t(494, 488, "Your deploy job", 21, INK, 700)
t(494, 516, "asks; holds no credential", 15, MUTED)

# flows
arrow("M390 285 H462", GREEN); step(426, 252, 1)
arrow("M800 285 H886", AMBER); step(843, 252, 2)
arrow("M800 470 H840 V345 H886", AMBER); step(840, 412, 3)
arrow("M1105 400 V434", BLUE); step(1150, 418, 4)
arrow("M892 375 H866 V515 H808", AMBER); step(866, 458, 5)

# step legend
steps = ["Your people sign", "TestifySec delivers the sealed work order", "The deploy job asks the executor",
         "The executor checks, then calls the cloud itself", "Only the result goes back"]
for i, s in enumerate(steps):
    x = 60 + (i % 3) * 430
    y = 616 + (i // 3) * 34
    t(x, y, f"{i + 1}", 15, AMBER, 700, font=M)
    t(x + 24, y, s, 16, INK)
t(60, 590, "If TestifySec is breached, deploys stop. No credential is ever used.  Proved in Lean: formal/broker", 15, GREEN, 500)

out.append("</svg>")
open(sys.argv[1], "w").write("\n".join(out))
