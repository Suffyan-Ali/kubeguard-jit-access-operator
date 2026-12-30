# Implementation references

[Home](../README.md) · [Architecture](architecture.md) · [Verification](validation.md)

Reviewed 30 December 2026. KubeGuard is an independent educational implementation. The following references describe the underlying mechanisms.

| Area | Documentation and design choice |
|---|---|
| Controller | [Kubernetes operator pattern](https://kubernetes.io/docs/concepts/extend-kubernetes/operator/) and [in-cluster API access](https://kubernetes.io/docs/tasks/run-application/access-api-from-pod/) explain reconciliation and the service identity. |
| API types | [Custom resource definitions](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/) cover structural schemas, transition rules and the status endpoint. |
| Authorization | [RBAC](https://kubernetes.io/docs/reference/access-authn-authz/rbac/) and [RBAC good practices](https://kubernetes.io/docs/concepts/security/rbac-good-practices/) explain scoped grants, bind privilege and additive permissions. |
| Admission | [ValidatingAdmissionPolicy](https://kubernetes.io/docs/reference/access-authn-authz/validating-admission-policy/) evaluates API-side conditions for authenticated requests. |
| Optional policy | [Kyverno CEL migration](https://kyverno.io/docs/guides/migration-to-cel/) and [ValidatingPolicy](https://kyverno.io/docs/policy-types/validating-policy/) describe the CLI fixture format. |
| Evidence | [API auditing](https://kubernetes.io/docs/tasks/debug/debug-cluster/audit/) and [kind auditing](https://kind.sigs.k8s.io/docs/user/auditing/) cover stages, policy and mounts. |
| Lifecycle | [Owners and dependents](https://kubernetes.io/docs/concepts/overview/working-with-objects/owners-dependents/) and [API resource versions](https://kubernetes.io/docs/reference/using-api/api-concepts/) explain identity, pagination and concurrency checks. |
| Test environment | [kind 0.33.0 release](https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0), [Helm charts](https://helm.sh/docs/topics/charts/) and [Go race detector](https://go.dev/doc/articles/race_detector) support reproduction. |
| Observability | [Prometheus rule testing](https://prometheus.io/docs/prometheus/latest/configuration/unit_testing_rules/), [Grafana provisioning](https://grafana.com/docs/grafana/latest/administration/provisioning/) and [Grafana dashboards](https://grafana.com/docs/grafana/latest/dashboards/) explain the monitoring configuration. |

The client checksums and kind image digest are pinned for the Linux x86-64 workshop. Container tags are convenience pins, not immutable identities. Before any wider use verify publisher identity, choose reviewed digests, scan binaries and document the results.
