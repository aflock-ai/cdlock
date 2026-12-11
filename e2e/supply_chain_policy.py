import json, base64, sys
base = json.load(open("policy.json"))  # roots and TSA from discovery (trust_roots_policy.py)
agent = sys.argv[1]
T = "https://aflock.ai/attestations/"
def fn():
    return [{"type": "root", "certConstraint": {"commonname": "*", "dnsnames": ["*"], "emails": ["*"], "organizations": ["*"],
             "uris": [agent], "roots": ["platform-fulcio"], "extensions": {"issuer": "https://platform.testifysec.com/fulcio/oidc/agent"}}}]
def rego(name, src):
    return [{"name": name, "module": base64.b64encode(src.encode()).decode()}]
SAST = """package cdlock_sast
deny[msg] { input.summary.scanComplete != true; msg := "semgrep scan did not complete" }
deny[msg] { count(input.summary.errors) > 0; msg := sprintf("semgrep reported %d errors", [count(input.summary.errors)]) }
deny[msg] { n := input.summary.bySeverity.critical + input.summary.bySeverity.high; n > 0; msg := sprintf("%d critical or high SAST findings", [n]) }
"""
SBOM = """package cdlock_sbom
deny[msg] { not startswith(input.spdxVersion, "SPDX-2"); msg := "not an SPDX 2.x document" }
deny[msg] { count(input.packages) == 0; msg := "the SBOM lists no packages" }
"""
VULN = """package cdlock_vuln
deny[msg] { input.summary.schemaVersion != 2; msg := "not a trivy schema v2 report" }
deny[msg] { input.summary.artifactType != "container_image"; msg := sprintf("trivy scanned a %v, not the container image", [input.summary.artifactType]) }
failing(v) = n { is_object(v); n := object.get(v, "fail", 0) }
failing(v) = v { is_number(v) }
deny[msg] { v := input.summary.bySeverity[sev]; lower(sev) == "critical"; n := failing(v); n > 0; msg := sprintf("%d %v vulnerabilities", [n, sev]) }
deny[msg] { v := input.summary.bySeverity[sev]; lower(sev) == "high"; n := failing(v); n > 0; msg := sprintf("%d %v vulnerabilities", [n, sev]) }
"""
BUILD = """package cdlock_build
deny[msg] { count(input.registrydigests) == 0; msg := "the build pushed no image" }
"""
pol = dict(base)
pol["steps"] = {
  "build": {"name": "build", "functionaries": fn(), "attestations": [
      {"type": T+"environment/v0.1"}, {"type": T+"git/v0.1"}, {"type": T+"command-run/v0.2"}]},
  "push": {"name": "push", "functionaries": fn(), "artifactsFrom": ["build"], "requiredArtifacts": ["image.tar"], "attestations": [
      {"type": T+"git/v0.1"}, {"type": T+"oci/v0.1", "regopolicies": rego("build-pushed", BUILD)}]},
  "sast": {"name": "sast", "functionaries": fn(), "attestations": [
      {"type": T+"git/v0.1"}, {"type": T+"semgrep/v0.1", "regopolicies": rego("sast-clean", SAST)}]},
  "sbom": {"name": "sbom", "functionaries": fn(), "artifactsFrom": ["build"], "requiredArtifacts": ["image.tar"], "attestations": [
      {"type": T+"git/v0.1"}, {"type": "https://spdx.dev/Document", "regopolicies": rego("sbom-present", SBOM)}]},
  "vuln": {"name": "vuln", "functionaries": fn(), "artifactsFrom": ["build"], "requiredArtifacts": ["image.tar"], "allowedUntracked": ["sbom.spdx.json"], "attestations": [
      {"type": T+"git/v0.1"}, {"type": T+"trivy/v0.1", "regopolicies": rego("no-high-vulns", VULN)}]},
}
json.dump(pol, open(sys.argv[2], "w"), indent=1)
print("steps", sorted(pol["steps"]))
