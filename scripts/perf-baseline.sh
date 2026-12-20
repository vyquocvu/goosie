#!/bin/sh
set -eu

# Perf baseline harness for the perf-scan setup phase (docs/perf-scan/).
# Builds a FRESH binary from the working tree into a temp dir (never reuses
# ./goosie or bin/, which may be stale), renders a fixed URL set headless,
# and prints one JSON line per URL plus raw macOS `time -l` logs in the
# evidence dir. This is a measurement harness, not a gate: it asserts
# nothing and changes no threshold.
#
# Usage: scripts/perf-baseline.sh [evidence-dir]
# Env:   PERF_TIMEOUT (seconds per URL, default 120)
#        PERF_ONLY_FIRST=1  only the first URL (quick smoke of the harness)
#        PERF_WIDTH / PERF_HEIGHT / PERF_DPR (default 1440 / 900 / 1)

TIMEOUT_S=${PERF_TIMEOUT:-120}
WIDTH=${PERF_WIDTH:-1440}
HEIGHT=${PERF_HEIGHT:-900}
DPR=${PERF_DPR:-1}

URLS='https://vi.wikipedia.org/wiki/Trang_Ch%C3%ADnh
https://vi.wikipedia.org/wiki/Vi%E1%BB%87t_Nam'

if command -v timeout >/dev/null 2>&1; then
	WRAP="timeout $TIMEOUT_S"
else
	WRAP=""
fi

SHA=$(git rev-parse --short HEAD 2>/dev/null || echo unknown)
if [ -n "$(git status --porcelain 2>/dev/null)" ]; then DIRTY=true; else DIRTY=false; fi

OUT=${1:-artifacts/perf-scan/$(date +%Y%m%dT%H%M%S)-$SHA}
mkdir -p "$OUT"
BIN_DIR=$(mktemp -d)
trap 'rm -rf "$BIN_DIR"' EXIT
BIN="$BIN_DIR/goosie"

printf 'building %s (dirty=%s) -> %s\n' "$SHA" "$DIRTY" "$BIN" >&2
go build -o "$BIN" ./cmd/goosie

printf '{"sha":"%s","dirty":%s,"host":"%s/%s","go":"%s","width":%s,"height":%s,"dpr":%s,"timeout_s":%s}\n' \
	"$SHA" "$DIRTY" "$(uname -s)" "$(uname -m)" "$(go version | awk '{print $3}')" \
	"$WIDTH" "$HEIGHT" "$DPR" "$TIMEOUT_S" | tee "$OUT/meta.json"

i=0
for url in $URLS; do
	i=$((i + 1))
	[ -n "${PERF_ONLY_FIRST:-}" ] && [ "$i" -gt 1 ] && break
	png="$OUT/page$i.png"
	timelog="$OUT/page$i.time.log"
	start=$(date +%s)
	set +e
	/usr/bin/time -l -o "$timelog" $WRAP "$BIN" -backend headless \
		-width "$WIDTH" -height "$HEIGHT" -dpr "$DPR" \
		-screenshot -out "$png" -url "$url" >"$OUT/page$i.stdout.log" 2>"$OUT/page$i.stderr.log"
	rc=$?
	set -e
	end=$(date +%s)
	png_bytes=0
	[ -f "$png" ] && png_bytes=$(stat -f %z "$png" 2>/dev/null || stat -c %s "$png")
	maxrss=$(grep 'maximum resident set size' "$timelog" 2>/dev/null | awk '{print $1}' || echo 0)
	printf '{"page":%s,"url":"%s","exit":%s,"wall_s":%s,"png_bytes":%s,"max_rss_bytes_bsd":%s}\n' \
		"$i" "$url" "$rc" "$((end - start))" "$png_bytes" "${maxrss:-0}" | tee -a "$OUT/results.jsonl"
done

printf 'evidence: %s\n' "$OUT" >&2
