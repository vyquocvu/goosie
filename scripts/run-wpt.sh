#!/bin/bash
# run-wpt.sh - Run Web Platform Tests against goosie's headless renderer.
#
# Usage:
#   scripts/run-wpt.sh                    # run full curated suite
#   scripts/run-wpt.sh --dirs css/css-color  # run one directory
#   scripts/run-wpt.sh --download         # download WPT first
#   scripts/run-wpt.sh --report-only      # generate report from existing results
#
# Environment:
#   WPT_DIR          - path to WPT checkout (default: /tmp/goosie-wpt)
#   WPT_GOOSIE_BINARY - path to goosie binary (default: ./goosie)
#   WPT_CONFIG       - path to config JSON (default: testdata/wpt-config.json)
#   WPT_OUTPUT_DIR   - where to write results (default: /tmp/wpt-results)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

# Defaults. WPT_COMMIT must match the "commit" pin in testdata/wpt-config.json
# (and DefaultWPTCommit in test/wpt/wpt.go): a stale default 404s the tarball
# download and the harness wipes the checkout it cannot verify.
WPT_DIR="${WPT_DIR:-/tmp/goosie-wpt}"
WPT_GOOSIE_BINARY="${WPT_GOOSIE_BINARY:-$PROJECT_ROOT/goosie}"
WPT_CONFIG="${WPT_CONFIG:-$PROJECT_ROOT/testdata/wpt-config.json}"
WPT_OUTPUT_DIR="${WPT_OUTPUT_DIR:-/tmp/wpt-results}"
WPT_COMMIT="${WPT_COMMIT:-11ae8c1179be2dd38070846b01c2e9338ef81770}"
WPT_DIRS=""
DOWNLOAD=false
REPORT_ONLY=false

# Parse arguments.
while [[ $# -gt 0 ]]; do
  case "$1" in
    --dirs)
      WPT_DIRS="$2"
      shift 2
      ;;
    --download)
      DOWNLOAD=true
      shift
      ;;
    --report-only)
      REPORT_ONLY=true
      shift
      ;;
    --wpt-dir)
      WPT_DIR="$2"
      shift 2
      ;;
    --binary)
      WPT_GOOSIE_BINARY="$2"
      shift 2
      ;;
    --output)
      WPT_OUTPUT_DIR="$2"
      shift 2
      ;;
    --commit)
      WPT_COMMIT="$2"
      shift 2
      ;;
    -h|--help)
      head -20 "$0" | tail -15
      exit 0
      ;;
    *)
      echo "Unknown argument: $1" >&2
      exit 1
      ;;
  esac
done

echo "=== Goosie WPT Runner ==="
echo "Binary:    $WPT_GOOSIE_BINARY"
echo "Config:    $WPT_CONFIG"
echo "WPT Dir:   $WPT_DIR"
echo "Output:    $WPT_OUTPUT_DIR"
echo "Commit:    $WPT_COMMIT"
echo ""

# Check that the goosie binary exists.
if [[ ! -x "$WPT_GOOSIE_BINARY" ]]; then
  echo "Building goosie..."
  cd "$PROJECT_ROOT"
  go build -trimpath -ldflags "-s -w" -o goosie ./cmd/goosie
  echo "Built: $WPT_GOOSIE_BINARY"
fi

# Download WPT if requested or if the directory doesn't exist.
if [[ "$DOWNLOAD" == "true" ]] || [[ ! -d "$WPT_DIR" ]]; then
  echo "Downloading WPT at commit $WPT_COMMIT..."
  mkdir -p "$(dirname "$WPT_DIR")"

  TARBALL="/tmp/wpt-${WPT_COMMIT}.tar.gz"
  if [[ ! -f "$TARBALL" ]]; then
    curl -sL "https://github.com/web-platform-tests/wpt/archive/${WPT_COMMIT}.tar.gz" -o "$TARBALL"
  fi

  rm -rf "$WPT_DIR"
  mkdir -p "$WPT_DIR"
  tar xzf "$TARBALL" -C "$WPT_DIR" --strip-components=1
  # The marker is the harness's reuse contract (test/wpt/wpt_checkout.go):
  # without it the next Ensure() wipes this checkout and downloads again.
  printf '%s\n' "$WPT_COMMIT" > "$WPT_DIR/.goosie-wpt-commit"
  echo "WPT extracted to $WPT_DIR"
fi

# Create output directory.
mkdir -p "$WPT_OUTPUT_DIR"
WPT_OUTPUT_DIR="$(cd "$WPT_OUTPUT_DIR" && pwd)"

# Export environment for the Go test.
export WPT_DIR
export WPT_GOOSIE_BINARY
export WPT_CONFIG
export WPT_OUTPUT_DIR
# Without this the suite skips and the script used to exit 0 anyway.
export WPT_RUN_SUITE=1

if [[ -n "$WPT_DIRS" ]]; then
  export WPT_DIRS
fi

# Run the WPT test suite.
echo ""
echo "Running WPT tests..."
echo ""

cd "$PROJECT_ROOT"
go test -v -timeout 30m -run TestWPTSuite ./test/wpt/ 2>&1 | tee "$WPT_OUTPUT_DIR/test-output.txt"

EXIT_CODE=${PIPESTATUS[0]}

# Print summary.
echo ""
echo "=== Results ==="
if [[ -f "$WPT_OUTPUT_DIR/results.json" ]]; then
  echo "JSON report: $WPT_OUTPUT_DIR/results.json"
  # Extract key numbers from JSON.
  if command -v python3 &>/dev/null; then
    python3 -c "
import json
with open('$WPT_OUTPUT_DIR/results.json') as f:
    r = json.load(f)
print(f\"Total: {r['total']}, Passed: {r['passed']}, Failed: {r['failed']}, Skipped: {r['skipped']}\")
print(f\"Pass Rate: {r['pass_rate']:.1f}%\")
" 2>/dev/null || true
  fi
fi
if [[ -f "$WPT_OUTPUT_DIR/report.html" ]]; then
  echo "HTML report: $WPT_OUTPUT_DIR/report.html"
fi

echo ""
if [[ $EXIT_CODE -ne 0 ]]; then
  echo "WPT run completed with failures (exit code: $EXIT_CODE)."
  exit "$EXIT_CODE"
fi

# Fail closed: a skipped suite (no results, or zero tests discovered) is not
# a successful run. This is the bug where make wpt printed "completed
# successfully" while TestWPTSuite never executed.
if [[ ! -s "$WPT_OUTPUT_DIR/results.json" ]]; then
  echo "WPT suite did not run: no results.json in $WPT_OUTPUT_DIR" >&2
  exit 1
fi
if command -v python3 &>/dev/null; then
  TOTAL=$(python3 -c "import json;print(json.load(open('$WPT_OUTPUT_DIR/results.json'))['total'])" 2>/dev/null || echo 0)
  if [[ "$TOTAL" == "0" ]]; then
    echo "WPT suite did not run: zero tests discovered" >&2
    exit 1
  fi
fi

echo "WPT run completed successfully."
exit 0
