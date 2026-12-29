#!/bin/bash
set -euo pipefail

COMMIT="${CHROMIUM_COMMIT:-44e6b740b1417c1dd55330c9b9aa45f1bb0cdff7}"
OUT_DIR="${OUT_DIR:-testdata/chromium-blink-tests}"
BASE_RAW="https://raw.githubusercontent.com/chromium/chromium/${COMMIT}/third_party/blink/web_tests"

if [[ $# -eq 0 ]]; then
  echo "Usage: scripts/fetch-chrome-tests.sh <blink/web_tests/path.html> [...]"
  echo "Example: scripts/fetch-chrome-tests.sh fast/dom/node-contains.html fast/css/calc-in-media-queries.html"
  echo "Run suite: go test -v ./test/chromecompat/"
  exit 1
fi

python3 - "$COMMIT" "$OUT_DIR" "$BASE_RAW" "$@" << 'PY'
import hashlib, json, os, sys, urllib.request

commit, out_dir, base_raw = sys.argv[1], sys.argv[2], sys.argv[3]
paths = sys.argv[4:]

manifest_path = os.path.join(out_dir, "manifest.json")
with open(manifest_path, "r") as f:
    manifest = json.load(f)

existing = {entry["path"]: entry for entry in manifest.get("tests", [])}

for rel in paths:
    url = f"{base_raw}/{rel}"
    req = urllib.request.Request(url, headers={"User-Agent": "goosie-test-fetcher"})
    with urllib.request.urlopen(req, timeout=15) as r:
        body = r.read()
    text = body.decode("utf-8", errors="replace")
    harness = "testharness" if "testharness.js" in text else "js-test"
    dest = os.path.join(out_dir, rel)
    os.makedirs(os.path.dirname(dest), exist_ok=True)
    with open(dest, "wb") as f:
        f.write(body)
    existing[rel] = {
        "path": rel,
        "harness": harness,
        "sha256": hashlib.sha256(body).hexdigest(),
        "url": f"https://github.com/chromium/chromium/blob/{commit}/third_party/blink/web_tests/{rel}",
    }
    print(f"Fetched [{harness}] {rel}")

manifest["commit"] = commit
manifest["tests"] = [existing[k] for k in sorted(existing.keys())]
with open(manifest_path, "w") as f:
    json.dump(manifest, f, indent=2)
print(f"Updated {manifest_path} ({len(manifest['tests'])} total tests)")
PY
