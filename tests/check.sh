#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PWD/.tools:$PATH"
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
for file in lab.sh tools.sh tests/*.sh; do bash -n "$file"; done
test -z "$(gofmt -l operator)"
go vet ./...
KG_TEST_METRICS="$tmp/metrics" go test -count=1 -race -cover ./...
CGO_ENABLED=0 go build -trimpath -o "$tmp/kubeguard" ./operator
helm lint chart --namespace kubeguard-system
helm template kubeguard chart -n kubeguard-system > "$tmp/rendered.yaml"
python3 tests/static.py "$tmp/rendered.yaml" "$tmp/metrics" "$tmp/queries"
kyverno apply labs/kyverno.yaml -r labs/request.yaml | tee "$tmp/good"
grep -q 'pass: 1, fail: 0' "$tmp/good"
sed 's/ttlSeconds: 120/ttlSeconds: 901/' labs/request.yaml >"$tmp/too-long.yaml"
if kyverno apply labs/kyverno.yaml -r "$tmp/too-long.yaml" >"$tmp/bad" 2>&1; then
  echo "Expected a denial" >&2; exit 1
fi
grep -q 'pass: 0, fail: 1' "$tmp/bad"
echo 'PASS Kyverno accepted 120 seconds and denied 901 seconds'
if command -v promtool >/dev/null; then
  promcheck() { promtool "$@"; }
else
  promcheck() { docker run --rm -i --network none -v "$PWD:/repo:ro" -w /repo --entrypoint /bin/promtool prom/prometheus:v3.17.0 "$@"; }
fi
promcheck check metrics < "$tmp/metrics"
promcheck check config monitoring/prometheus.yaml
promcheck test rules monitoring/rules-test.yaml
while IFS= read -r expr; do
  promcheck --experimental promql format "$expr" </dev/null >/dev/null
done <"$tmp/queries"
echo 'PASS dashboard PromQL syntax'
