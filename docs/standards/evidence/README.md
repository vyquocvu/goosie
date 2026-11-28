# Manual evidence

Only gates declared `"manual": true` in [`../tiers.v1.json`](../tiers.v1.json) read files from this directory. `scripts/standards-gate.py` verifies two things and nothing else:

- a line `Commit: <sha>` whose value is a prefix of the code commit (`git log -1 --format=%H -- . ':(exclude)docs' ':(exclude)*.md'`);
- a non-empty line `Approved-by: <name or role>`.

A manual gate passes only for the commit it names. A later commit needs a new file or a new `Commit:` line, because a signature on a different commit is not evidence for this one.

Current manual gates:

| Gate | File | Why it cannot be automated |
| --- | --- | --- |
| `T8-G5` | `T8-native-cua.md` | Native macOS window, IME, file dialogs and accessibility require a display session; headless journeys cannot certify them. |

Template:

```
Commit: <40-char sha>
Approved-by: <name or role>
Date: 2026-11-28
Scope: <journeys exercised, window size, zoom, profile, OS build>
Result: PASS
Evidence: <paths to screenshots, logs or recordings>
Unverified: <what the session did not cover>
```
