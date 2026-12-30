# KubeGuard

**Just-in-time Kubernetes log access** · [Suffyan Ali](https://github.com/Suffyan-Ali)

[![KubeGuard verification](https://github.com/Suffyan-Ali/kubeguard-jit-access-operator/actions/workflows/verify.yml/badge.svg?branch=main)](https://github.com/Suffyan-Ali/kubeguard-jit-access-operator/actions/workflows/verify.yml)

**A 45-second grant expires while its controller is offline. Can the engineer still read the logs?**

Yes, if the RoleBinding still exists. This project makes that failure visible. It runs a real log read before approval, while access is active and after the deadline. Then it restarts the operator and checks the API again.

KubeGuard is a small Go operator for a disposable Kubernetes cluster. An engineer requests temporary access to logs in `payments`. A second identity reviews the request. The controller creates one narrow RoleBinding and removes it when the window closes. Prometheus and Grafana show both the access lifecycle and the health of the controller responsible for closing it.

[Ubuntu setup](docs/ubuntu.md) · [Five labs](labs/README.md) · [Architecture](docs/architecture.md) · [Threat model](docs/security.md) · [Dashboards](monitoring/README.md) · [Tests and evidence](docs/validation.md)

## The experiment

```mermaid
flowchart TD
  A["Alex requests log access"] --> I{"API accepts identity and time limit?"}
  I -->|No| B["Refusal in audit trail"]
  I -->|Yes| C["Pending request with unique ID"]
  C --> D{"Sam approves this ID?"}
  D -->|No| E["No temporary grant"]
  D -->|Yes| F{"Window still open?"}
  F -->|No| E
  F -->|Yes| G["RoleBinding in payments"]
  G --> H["Read synthetic receipt log"]
  G --> J{"Operator running at expiry?"}
  J -->|Yes| K["Delete grant and verify denial"]
  J -->|No| L["Alert and check for overdue access"]
  L -->|Recovery| K
```

The API server authenticates callers and enforces RBAC. The controller reconciles the two records with current RoleBindings. It never issues credentials. The time window begins when the API creates the request. Approval cannot extend it.

| Experiment | Expected evidence |
|---|---|
| Request a 901-second grant or claim another name | Server refuses the input |
| Try to approve your own request | Forbidden by RBAC |
| Approve a valid request | A new log call returns `demo receipt ready` |
| Try another namespace, Secrets or exec | No permission granted |
| Wait for normal expiry | Binding disappears and a fresh log call is forbidden |
| Reuse an earlier request name | Old decision fails the UID check |
| Stop the operator through expiry | Target goes down. The existing grant can still work |
| Restart the operator | The first successful reconciliation removes the overdue grant |

These are acceptance criteria. See the [test record](docs/validation.md) and the linked workflow for actual results.

## Run on Ubuntu

Use a dedicated Linux x86-64 Docker environment. Install the [prerequisites](docs/ubuntu.md) first. The commands create a local kind cluster, a test workload and two local dashboards. They do not need a cloud account.

```bash
git clone https://github.com/Suffyan-Ali/kubeguard-jit-access-operator.git
cd kubeguard-jit-access-operator
bash tools.sh
bash tests/check.sh
bash lab.sh up
bash lab.sh verify
cat .lab/evidence.md
bash lab.sh dashboards
```

Open [Grafana on localhost](http://127.0.0.1:13000). Sign in as `admin` using the generated value in `.lab/password`. Stop forwarding with Ctrl+C. Run `bash lab.sh audit` to inspect the scoped API record. Finish with `bash lab.sh down`. For guided practice, start with a fresh cluster and follow the [manual labs](labs/README.md).

## What to review in the code

| Question | Implementation |
|---|---|
| Which requests qualify? | [Time and identity rules](operator/model.go) |
| What happens after a restart or a partial failure? | [Reconciliation and guarded deletion](operator/sync.go) |
| How does it reach Kubernetes? | [TLS API client and token rotation](operator/api.go) |
| Who can change what? | [RBAC](chart/templates/permissions.yaml) · [Admission](chart/templates/admission.yaml) · [CRDs](chart/templates/resources.yaml) |
| How does it report health? | [Prometheus instrumentation](operator/metrics.go) · [Alert rules](monitoring/alerts.yaml) |
| How do we know it works? | [Go tests](operator/controller_test.go) · [Live checks](tests/cluster.sh) · [Workflow](.github/workflows/verify.yml) |

## Scope and limits

This is a security engineering lab with fixed identities and one namespace. It is unsuitable for production use as a hard expiry mechanism. Kubernetes permissions are additive. An independent grant can keep access open. Removing a binding affects new authorization checks. It cannot erase data already read or reliably close an existing log stream.

The Go implementation uses the standard library and a two-second reconciliation loop. The Helm chart installs native admission policies. An additional [Kyverno policy](labs/kyverno.yaml) is tested offline. Production changes, including external authentication, independent cleanup and durable audit storage, are discussed in the [security review](docs/security.md).

[Operations and recovery](docs/runbook.md) · [Official references](docs/references.md) · [Author profile](https://github.com/Suffyan-Ali)
