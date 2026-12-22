#!/usr/bin/env python3
"""Print a compact, read-only settings audit for GitHub repositories."""

import base64
import json
import re
import subprocess
import sys

USES = re.compile(r"^\s*(?:-\s*)?uses:\s*['\"]?([^\s'\"#]+)", re.M)


def get(path):
    """Return (data, error)."""
    result = subprocess.run(["gh", "api", path], capture_output=True, text=True, timeout=60)
    if result.returncode:
        return None, result.stderr.strip()
    return json.loads(result.stdout or "null"), None


def ruleset_lines(repo):
    listed, error = get(f"repos/{repo}/rulesets?per_page=100")
    if error:
        return ["rulesets: ?"]
    lines = []
    for item in listed:
        full, error = get(f"repos/{repo}/rulesets/{item['id']}")
        if error:
            lines.append(f"ruleset {item['name']}: ?")
            continue
        rules = {r["type"]: r.get("parameters") or {} for r in full["rules"]}
        parts = [full["target"], full["enforcement"], "rules=" + ",".join(rules)]
        if "pull_request" in rules:
            parts.append(f"approvals={rules['pull_request'].get('required_approving_review_count')}")
        if "required_status_checks" in rules:
            checks = rules["required_status_checks"].get("required_status_checks")
            parts.append("checks=" + ("?" if checks is None else
                                      ",".join(c["context"] for c in checks) or "NONE"))
        actors = full.get("bypass_actors")
        parts.append("bypass=" + ("?" if actors is None else
                                  ",".join(a["bypass_mode"] for a in actors) or "none"))
        lines.append(f"ruleset {full['name']}: " + " ".join(parts))
    return lines or ["rulesets: NONE"]


def workflow_line(repo, paths):
    unpinned = total = 0
    no_permissions = []
    for path in paths:
        data, error = get(f"repos/{repo}/contents/{path}")
        if error:
            return "workflows: ?"
        text = base64.b64decode(data["content"]).decode()
        refs = [u for u in USES.findall(text) if not u.startswith(("./", "docker://"))]
        total += len(refs)
        unpinned += sum(not re.search(r"@[0-9a-f]{40}$", u) for u in refs)
        if not re.search(r"^permissions:", text, re.M):
            no_permissions.append(path.rsplit("/", 1)[-1])
    return (f"workflows: {len(paths)} unpinned={unpinned}/{total} "
            f"no-top-level-permissions={','.join(no_permissions) or 'none'}")


def failing(repo, branch):
    """Judge each workflow by its latest completed run."""
    workflows, error = get(f"repos/{repo}/actions/workflows?per_page=100")
    if error:
        return "?"
    bad = []
    for workflow in workflows["workflows"]:
        if workflow["state"] != "active":
            continue
        runs, error = get(f"repos/{repo}/actions/workflows/{workflow['id']}/runs"
                          f"?branch={branch}&status=completed&per_page=1")
        if error:
            return "?"
        if any(r["conclusion"] not in ("success", "skipped") for r in runs["workflow_runs"]):
            bad.append(workflow["name"])
    return ", ".join(bad) or "none"


def audit(repo):
    info, error = get(f"repos/{repo}")
    if error:
        return [f"== {repo}: ? {error}"]
    security = info.get("security_and_analysis") or {}

    def status(key):
        return security.get(key, {}).get("status", "?")

    immutable, error = get(f"repos/{repo}/immutable-releases")
    lines = [
        f"== {repo} ({info['visibility']}{', archived' if info['archived'] else ''})",
        f"secret-scanning={status('secret_scanning')} "
        f"push-protection={status('secret_scanning_push_protection')} "
        f"dependabot-updates={status('dependabot_security_updates')} "
        f"immutable-releases={'?' if error else immutable['enabled']}",
    ]
    lines += ruleset_lines(repo)

    tree, error = get(f"repos/{repo}/git/trees/{info['default_branch']}?recursive=1")
    if error or tree.get("truncated"):
        lines.append("files: ?")
    else:
        files = {e["path"] for e in tree["tree"]}
        wanted = {
            "codeowners": ("CODEOWNERS", ".github/CODEOWNERS", "docs/CODEOWNERS"),
            "license": ("LICENSE", "LICENSE.md"),
            "security-policy": ("SECURITY.md", ".github/SECURITY.md"),
            "dependabot-config": (".github/dependabot.yml", ".github/dependabot.yaml"),
        }
        missing = [name for name, options in wanted.items() if not files.intersection(options)]
        lines.append("missing files: " + (", ".join(missing) or "none"))
        lines.append(workflow_line(repo, sorted(
            f for f in files if re.fullmatch(r"\.github/workflows/[^/]+\.ya?ml", f))))

    lines.append("failing on default branch: " + failing(repo, info["default_branch"]))

    pulls, page = [], 1
    while True:
        batch, error = get(f"repos/{repo}/pulls?state=open&per_page=100&page={page}")
        if error or len(batch) < 100:
            break
        pulls, page = pulls + batch, page + 1
    lines.append("open PRs: " + ("?" if error else
                 " ".join(f"#{p['number']}{'(draft)' if p['draft'] else ''}" for p in pulls + batch) or "none"))
    return lines


if __name__ == "__main__":
    if len(sys.argv) < 2:
        sys.exit("usage: audit.py OWNER/REPO [OWNER/REPO ...]")
    for name in sys.argv[1:]:
        print("\n".join(audit(name)))
