#!/usr/bin/env python3
"""Capture a walkthrough pull request from GitHub's API.

  python3 -I site/walkthrough/capture_github.py OWNER/REPO PR > site/walkthrough/github.json

Records what the films on cdlock.dev draw in GitHub's shape: the pull
request, its commits, every workflow run on it with each job's steps and
conclusions, the check-run annotations cdlock's `-format github` output
made, each job's log split by step, and the deploy workflows' text at each
commit. build_examples.py draws only text found here (or in the asciinema
casts) and stops otherwise.
"""
import datetime
import json
import re
import subprocess
import sys

TS = re.compile(r"^\d{4}-\d\d-\d\dT[\d:.]+Z ")


def gh(path, raw=False):
    out = subprocess.run(["gh", "api", path], check=True, capture_output=True, text=True).stdout
    return out if raw else json.loads(out)


def pages(path, key):
    items, page = [], 1
    while True:
        got = gh(f"{path}{'&' if '?' in path else '?'}per_page=100&page={page}")
        batch = got[key] if key else got
        items += batch
        if len(batch) < 100:
            return items
        page += 1


def seconds(step):
    """A step's duration as GitHub reports it, in whole seconds."""
    if not (step.get("started_at") and step.get("completed_at")):
        return None
    t = [datetime.datetime.fromisoformat(step[k].replace("Z", "+00:00")) for k in ("started_at", "completed_at")]
    return int((t[1] - t[0]).total_seconds())


def groups(log):
    """A job log as GitHub groups it: one entry per step that ran, with the
    step's script lines and its output. The env: block GitHub prints for a
    step is dropped (it can hold variable values, such as a policy)."""
    out, cur, part = [], None, None
    for line in log.splitlines():
        line = TS.sub("", line.lstrip("\ufeff"))
        m = re.match(r"##\[group\]Run (.*)", line)
        if m:
            cur = {"script": [m.group(1)], "output": []}
            out.append(cur)
            part = "script"
            continue
        if cur is None:
            continue
        if line.startswith("Post job cleanup.") or line.startswith("Cleaning up orphan processes"):
            cur, part = None, None
            continue
        if line.startswith("##[endgroup]"):
            part = "output"
            continue
        if part == "script":
            if re.match(r"(shell|env):", line.strip()) and line.startswith(" "):
                part = "skip"
            else:
                cur["script"].append(line)
        elif part == "output":
            cur["output"].append(line)
    return out


def attach(job, log):
    """Give each step that ran (not set-up or complete) its log group, in order."""
    ran = [s for s in job["steps"] if s["conclusion"] != "skipped" and s["name"] not in ("Set up job", "Complete job")]
    for step, g in zip(ran, groups(log)):
        # A continue-on-error step that failed still concludes "success" in
        # the API; GitHub's page marks it failed, and so does its log.
        failed = any(l.startswith("##[error]Process completed with exit code") for l in g["output"])
        step["outcome"] = "failure" if failed else step["conclusion"]
        # Checkout, toolchain and build logs are not drawn.
        drawn = not re.match(r"(Run |Post |build )", step["name"])
        step["script"] = g["script"] if drawn else g["script"][:1]
        step["output"] = g["output"] if drawn else []


def main():
    repo, num = sys.argv[1], sys.argv[2]
    pr = gh(f"repos/{repo}/pulls/{num}")
    commits = gh(f"repos/{repo}/pulls/{num}/commits")
    runs = pages(f"repos/{repo}/actions/runs?branch={pr['head']['ref']}&event=pull_request", "workflow_runs")
    # Commits whose walkthrough run was cancelled or never finished are not
    # part of the story the films tell.
    done = {r["head_sha"] for r in runs if r["name"] == "cdlock" and r["conclusion"] in ("success", "failure")}
    commits = [c for c in commits if c["sha"] in done]
    shas = [c["sha"] for c in commits]
    cap = {
        "repo": repo,
        "pr": {"number": pr["number"], "title": pr["title"], "base": pr["base"]["ref"], "head": pr["head"]["ref"], "draft": pr["draft"]},
        "commits": [{"sha": c["sha"], "message": c["commit"]["message"].split("\n")[0]} for c in commits],
        "runs": [],
    }
    for sha in shas:
        run = next(r for r in runs if r["head_sha"] == sha and r["name"] == "cdlock")
        jobs = pages(f"repos/{repo}/actions/runs/{run['id']}/jobs?filter=latest", "jobs")
        rec = {"sha": sha, "id": run["id"], "conclusion": run["conclusion"], "jobs": []}
        for j in jobs:
            job = {
                "name": j["name"], "conclusion": j["conclusion"],
                "steps": [{"name": s["name"], "conclusion": s["conclusion"], "outcome": s["conclusion"], "seconds": seconds(s)} for s in j["steps"]],
            }
            ann = gh(f"repos/{repo}/check-runs/{j['id']}/annotations")
            job["annotations"] = [{"path": a["path"], "line": a["start_line"], "level": a["annotation_level"],
                                   "title": a["title"], "message": a["message"]} for a in ann]
            attach(job, gh(f"repos/{repo}/actions/jobs/{j['id']}/logs", raw=True))
            rec["jobs"].append(job)
        cap["runs"].append(rec)
    cap["files"] = {}
    for sha in shas:
        files = {}
        listed = subprocess.run(["git", "ls-tree", "-r", "--name-only", sha, "examples"], check=True, capture_output=True, text=True).stdout.split()
        for path in sorted(p for p in listed if p.endswith("/github.yml")):
            files[path] = subprocess.run(["git", "show", f"{sha}:{path}"], check=True, capture_output=True, text=True).stdout
        cap["files"][sha] = files
    text = json.dumps(cap, indent=1, sort_keys=True)
    leak = re.search(r"/tenant/[0-9a-f-]{36}|testifysec-tenant|eyJ[A-Za-z0-9_-]{20}|/Users/|ghs_|ghp_", text)
    if leak:
        sys.exit(f"refusing to write the capture: it contains {leak.group(0)!r}: ...{text[max(leak.start() - 160, 0):leak.end() + 40]!r}...")
    sys.stdout.write(text)
    print()


if __name__ == "__main__":
    main()
