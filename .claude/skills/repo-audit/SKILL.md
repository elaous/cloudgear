---
name: repo-audit
description: Audit GitHub repository settings and workflow hygiene (secret scanning, rulesets, immutable releases, CODEOWNERS, action pinning, failing runs, open PRs). Use when asked to check, re-check or compare the configuration of one or more repositories.
---

# Repository audit

```
python3 .claude/skills/repo-audit/audit.py OWNER/REPO [OWNER/REPO ...]
```

It needs `gh` logged in with admin access. It only reads.

Each repository prints one block. Report the script's output; make extra API calls only for a value shown as `?`,
which means the token or proxy could not read it.

Settings changes are the owner's decision: give the commands, and run them only when asked.
