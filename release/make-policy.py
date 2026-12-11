#!/usr/bin/env python3
"""Build the cdlock release policy body, or refresh the platform trust roots.

    release/make-policy.py trust    fetch the platform's Fulcio roots and TSA
                                    chain into release/fulcio-roots.pem and
                                    release/tsa-chain.pem
    release/make-policy.py body     write release/release-policy.body.json
    release/make-policy.py check    exit 1 unless the platform still serves the
                                    committed roots and the body is current

The body says: a cdlock release binary is trusted only when

  * step source-git was signed by a run of .github/workflows/release.yml in
    aflock-ai/cdlock (repository id 1492080903), on a GitHub-hosted runner,
    started by a push of a v* tag, and its git evidence shows a release tag
    at the attested commit;
  * step build was signed by the same workflow, the wrapped command
    (scripts/release.sh verify, which refuses any sha256 that differs from
    shim/release.json) exited 0, the signer's key was protected from memory
    reads while live, and the binary is one of the recorded products.

The policy signature is applied separately and by a person:
    cilock sign --human -f release/release-policy.body.json -o release/release-policy.json
The modules in release/rego are copied byte for byte from TestifySec's cilock
release policy, so cdlock is held to the same rules as cilock itself.
"""
import base64
import json
import pathlib
import re
import subprocess
import sys
import urllib.request

PLATFORM = "https://platform.testifysec.com"
REPO = "https://github.com/aflock-ai/cdlock"
REPO_ID = "1492080903"
WORKFLOW = REPO + "/.github/workflows/release.yml@refs/tags/v*"
EXPIRES = "2029-12-31T00:00:00Z"  # the platform Fulcio CA's notAfter

HERE = pathlib.Path(__file__).resolve().parent
CERT = re.compile(r"-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----\n?", re.S)
ATT = "https://aflock.ai/attestations/"

STEPS = {
    "source-git": [
        ("git/v0.1", ["release-tag-at-commit"]),
        ("github/v0.1", []),
        ("github-action/v0.1", []),
    ],
    "build": [
        ("command-run/v0.2", ["commandrun-keyguard-l3", "commandrun-exit-zero"]),
        ("github/v0.1", []),
        ("material/v0.3", ["compact-material-summary"]),
        ("product/v0.3", ["compact-product-inventory", "product-nonempty"]),
    ],
}


def fetch(url):
    with urllib.request.urlopen(url, timeout=20) as r:  # noqa: S310 (fixed https URL)
        return r.read().decode()


def platform_trust():
    signing = json.loads(fetch(PLATFORM + "/.well-known/judge-configuration"))["signing"]
    return signing["trust_bundle_pem"], fetch(signing["tsa_cert_chain_url"])


def self_signed(pem):
    out = subprocess.run(["openssl", "x509", "-noout", "-subject", "-issuer"],
                         input=pem, capture_output=True, text=True, check=True).stdout.splitlines()
    return out[0].split("=", 1)[1] == out[1].split("=", 1)[1]


def split(pem, kind):
    """Return (root, other) for a two-certificate chain: the root is the
    self-signed one."""
    certs = CERT.findall(pem)
    if len(certs) != 2:
        sys.exit(f"{kind}: expected 2 certificates, got {len(certs)}")
    roots = [c for c in certs if self_signed(c)]
    if len(roots) != 1:
        sys.exit(f"{kind}: expected 1 self-signed root, got {len(roots)}")
    return roots[0], next(c for c in certs if c is not roots[0])


def b64(pem):
    return base64.b64encode(pem.encode()).decode()


def functionary():
    return {
        "type": "root",
        "certConstraint": {
            "commonname": "*",
            "dnsnames": ["*"],
            "emails": ["*"],
            "organizations": ["*"],
            "uris": ["*"],
            "roots": ["platform-fulcio"],
            "extensions": {
                "Issuer": "https://token.actions.githubusercontent.com",
                "SourceRepositoryURI": REPO,
                "SourceRepositoryIdentifier": REPO_ID,
                "BuildConfigURI": WORKFLOW,
                "BuildSignerURI": WORKFLOW,
                "SourceRepositoryRef": "refs/tags/v*",
                "BuildTrigger": "push",
                "RunnerEnvironment": "github-hosted",
            },
        },
    }


def body():
    fulcio_root, fulcio_ca = split((HERE / "fulcio-roots.pem").read_text(), "fulcio")
    tsa_root, tsa_leaf = split((HERE / "tsa-chain.pem").read_text(), "tsa")
    if fulcio_root != tsa_root:
        sys.exit("the Fulcio and TSA chains do not share a root")
    steps = {}
    for name, atts in STEPS.items():
        steps[name] = {
            "name": name,
            "functionaries": [functionary()],
            "attestations": [
                {
                    "type": ATT + t,
                    "regopolicies": [
                        {"name": r, "module": base64.b64encode((HERE / "rego" / (r + ".rego")).read_bytes()).decode()}
                        for r in rego
                    ],
                }
                for t, rego in atts
            ],
        }
    return {
        "_comment": "cdlock release policy. Generated by release/make-policy.py; read that file for what it admits.",
        "expires": EXPIRES,
        "roots": {"platform-fulcio": {"certificate": b64(fulcio_root), "intermediates": [b64(fulcio_ca)]}},
        "timestampauthorities": {"platform-tsa": {"certificate": b64(tsa_root), "intermediates": [b64(tsa_leaf)]}},
        "steps": steps,
    }


def render():
    return json.dumps(body(), indent=2) + "\n"


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else ""
    if cmd == "trust":
        fulcio, tsa = platform_trust()
        (HERE / "fulcio-roots.pem").write_text(fulcio if fulcio.endswith("\n") else fulcio + "\n")
        (HERE / "tsa-chain.pem").write_text(tsa if tsa.endswith("\n") else tsa + "\n")
        print("wrote release/fulcio-roots.pem and release/tsa-chain.pem")
    elif cmd == "body":
        (HERE / "release-policy.body.json").write_text(render())
        print("wrote release/release-policy.body.json")
    elif cmd == "check":
        fulcio, tsa = platform_trust()
        bad = []
        if CERT.findall(fulcio) != CERT.findall((HERE / "fulcio-roots.pem").read_text()):
            bad.append("the platform serves different Fulcio roots than release/fulcio-roots.pem")
        if CERT.findall(tsa) != CERT.findall((HERE / "tsa-chain.pem").read_text()):
            bad.append("the platform serves a different TSA chain than release/tsa-chain.pem")
        if (HERE / "release-policy.body.json").read_text() != render():
            bad.append("release/release-policy.body.json is stale; run release/make-policy.py body")
        for b in bad:
            print(b)
        sys.exit(1 if bad else 0)
    else:
        print(__doc__)
        sys.exit(2)


if __name__ == "__main__":
    main()
