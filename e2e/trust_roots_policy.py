import json, base64, sys, urllib.request, subprocess, datetime
disc = json.load(urllib.request.urlopen("https://platform.testifysec.com/.well-known/judge-configuration"))
bundle = disc["signing"]["trust_bundle_pem"]
tsa = urllib.request.urlopen(disc["signing"]["tsa_cert_chain_url"]).read().decode()
def split(p):
    out, cur = [], []
    for l in p.splitlines():
        cur.append(l)
        if "END CERTIFICATE" in l:
            out.append("\n".join(cur) + "\n"); cur = []
    return out
def selfsigned(pem):
    r = subprocess.run(["openssl","x509","-noout","-subject","-issuer"], input=pem, capture_output=True, text=True).stdout.splitlines()
    return r[0].split("=",1)[1] == r[1].split("=",1)[1]
def root(pems):
    roots = [p for p in pems if selfsigned(p)]; rest = [p for p in pems if not selfsigned(p)]
    b = lambda s: base64.b64encode(s.encode()).decode()
    return {"certificate": b(roots[0]), "intermediates": [b(p) for p in rest]}
agent = sys.argv[1]
T = "https://aflock.ai/attestations/"
pol = {
  "expires": (datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(days=30)).strftime("%Y-%m-%dT%H:%M:%SZ"),
  "roots": {"platform-fulcio": root(split(bundle))},
  "timestampauthorities": {"platform-tsa": root(split(tsa))},
  "steps": {"build": {"name": "build",
    "functionaries": [{"type": "root", "certConstraint": {"commonname": "*", "dnsnames": ["*"], "emails": ["*"], "organizations": ["*"],
       "uris": [agent], "roots": ["platform-fulcio"], "extensions": {"issuer": "https://platform.testifysec.com/fulcio/oidc/agent"}}}],
    "attestations": [{"type": T+"environment/v0.1"}, {"type": T+"git/v0.1"}, {"type": T+"oci/v0.1"}]}}}
json.dump(pol, open("policy.json","w"), indent=1)
print("steps", list(pol["steps"]), "roots", {k: len(v["intermediates"]) for k, v in pol["roots"].items()}, "tsa", {k: len(v["intermediates"]) for k, v in pol["timestampauthorities"].items()})
