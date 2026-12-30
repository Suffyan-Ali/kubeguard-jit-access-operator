# Test and evidence record

[Home](../README.md) · [GitHub Actions runs](https://github.com/Suffyan-Ali/kubeguard-jit-access-operator/actions/workflows/verify.yml) · [Ubuntu reproduction](ubuntu.md)

## What the tests mean

Local development used Debian 13 x86-64, Go 1.27.5, Helm 3.19.2, Python 3.12, Kyverno CLI 1.20.0, promtool 3.17.0 and actionlint 1.7.12. The local host had no Docker daemon or live Kubernetes cluster. The [workflow](../.github/workflows/verify.yml) is the separate source of live acceptance results. Check that the run is green for the commit you intend to use. Never infer cluster acceptance from a successful local check.

## Local verification · 30 December 2026

| Check | Result and scope |
|---|---|
| `go vet ./...` and `CGO_ENABLED=0 go build -trimpath -o bin/kubeguard ./operator` | Static analysis and Linux build passed |
| `go test -race -count=1 -cover ./...` | Passed with 78.5% statement coverage. Seven test functions plus 31 named subtests. No race reported for the executed paths. |
| `helm lint chart -n kubeguard-system` and `helm template kubeguard chart -n kubeguard-system` | Passed. The chart has 16 resources. The informational chart icon suggestion does not affect deployment. |
| `python3 tests/static.py` via [check.sh](../tests/check.sh) | Passed. Checked selected request schema constraints, permissions, admission bindings, container protections, 18 unique panels across two boards, query source IDs and links |
| `kyverno apply` via the same script | The current CEL policy accepts a 120-second fixture and refuses the 901-second fixture. The script checks pass and fail counts so a tool crash cannot count as policy success. |
| `promtool check metrics`, `check config`, `test rules` and `--experimental promql format` | Passed. Checked exported samples, the monitoring configuration, all four alerts and all 22 panel expressions |
| `bash -n` on shell files and `actionlint .github/workflows/verify.yml` | Shell and workflow syntax checks passed |

The Go suite uses a stateful TLS test server. It exercises real client requests, token rereads, continuation tokens, update conflicts, duplicate reconciliation, binding drift, stale approvals, delete preconditions, rejections, a failed delete, a fresh controller instance and retry. It does not implement the Kubernetes authorizer, admission stack or garbage collector.

## Live acceptance

Run the following on a fresh disposable Ubuntu environment after the [setup prerequisites](ubuntu.md).

```bash
bash tools.sh
bash tests/check.sh
bash lab.sh up
bash lab.sh verify
cat .lab/evidence.md
bash lab.sh down
```

The [live suite](../tests/cluster.sh) exercises inputs under impersonated identities. It confirms an actual log response, Forbidden results, no Secret or exec grant, normal expiry, old-UID rejection, loss of metrics during an outage, a deliberately persistent overdue grant, recovery and the two audit outcomes. It requests both dashboards and evaluates each expression through Grafana. The Actions job writes completed checks to the run summary and always attempts cleanup. An incomplete run may have partial passing evidence. Require the final job result too.

The test uses synthetic logs and a one-node cluster. Manual browser appearance, multi-cluster behavior, real identity provider integration, heavy load, hard real-time expiry and production high availability are outside its scope. Optional Kyverno checks run in the CLI. The default cluster uses native admission.
