# Threat model and security decisions

[Project](../README.md) · [Runbook](runbook.md) · [Evidence](validation.md)

## Assets and assumptions

The protected asset is access to **all Pod logs in payments**. A single example Pod makes the exercise repeatable. Kubernetes RBAC does not limit this Role to one specific Pod. Logs can contain private data. Only synthetic logs belong in this cluster.

We trust the cluster administrator, the API server, authentication, accurate time, the controller build and the Roles installed from this chart. Trust also extends to the host running Docker. The sample names alex and sam are simulated identities. Administrator impersonation is a demonstration tool. Do not issue impersonation privileges to real requesters.

| Identity | Allowed in payments | Deliberate exclusions |
|---|---|---|
| alex | Create and inspect requests. During a grant, get `pods/log` | No approval, Pod list, shell, Secret or policy changes |
| sam | Inspect requests and create or read decisions | No log access or permission changes |
| Operator | List and get both custom types, patch request status, list and manage RoleBindings, bind the named Role | No Secret access, creating Roles, arbitrary bind or cluster-wide grants |
| Grafana and Prometheus | Observe statistics through Services | No API token mounts or RBAC grants |

Because the Role grants only `get pods/log`, use the exact log endpoint in the labs. Some convenient clients first read Pod details. A failure on `get pods` does not imply the log subresource is denied.

## Threats and controls

| Threat | Prevent or limit | Detect and recover |
|---|---|---|
| Claim another identity | RBAC and API admission compare authenticated names with payloads. The controller checks the fixed identities again. | Review failed API actions. Stop new grants if admission is missing. |
| Approve your own request | Separate resource types and separate create privileges. The controller rejects identical actors. | Check the request and decision IDs and API impersonation fields. |
| Reuse an old approval | Require the same name and unique request UID. Specs cannot be edited. | The new request shows Rejected until the stale decision is retired. |
| Grant broader rights | Fixed log-only Role, scoped bind and admission checks on the operator's RoleBinding writes | Inspect the actual Role, subject and every other binding. Recover the reviewed Role from Git. |
| Hijack an existing name | Deterministic names, managed label, owner reference and conflict handling | Investigate Error. The operator leaves a foreign binding alone. |
| Controller or API outage | Short windows limit intended duration only while reconciliation works. | An independent Prometheus target alert signals lost visibility. Use emergency removal and verify the actual endpoint. |
| Leak through monitoring | Bounded phase and namespace labels. No names, UIDs, reasons or token values in metrics. | Protect logs, delete synthetic lab data and review who can reach the Services. |
| Resource exhaustion | Input lengths and time windows are bounded. | Add request quotas, per-user rate limits and retention policies before larger deployments. |

## Important limits

- The reserved prefix plus managed label identifies grants for cleanup. A trusted administrator can change those values or the role itself. Do not let tenants create, edit or delete RoleBindings, approvals, namespace labels or policy resources.
- A compromised controller remains powerful. The grant admission rule restricts the role and subject but cannot look up a live decision. The operator could still issue an unauthorized grant for alex. Use a separate enforcement service for stronger separation of duties.
- Kubernetes permissions add together. Overlapping requests create separate bindings. Expiring one does not withdraw another. An existing log stream or downloaded data can survive removal. Test a **new** request.
- Revocation is eventual. The normal delay includes reconciliation, API latency and authorization propagation. Downtime can make it unbounded. The controller and its own metrics cannot prove timely cleanup while offline.
- The lab audit policy records metadata for selected requests. It excludes object bodies and omits other activity. Local logs rotate and disappear with the cluster. Protect the original actor and impersonated identity when investigating.
- The internal Services are ClusterIP. They are not protected by a network policy here. The kind default network is for an isolated lab. Do not connect untrusted workloads. Use a policy-enforcing CNI, restricted ingress, authentication, TLS and protected audit destinations for a real deployment.
- The Go client contacts only the in-cluster TLS API and disallows redirects. Its five-second request timeout and eight MiB response limit trade reach for bounded resource use. Failed reads stop the pass. Watch the last success and API errors.

## Production design review

Require a real identity provider and trusted group mapping. Limit each requester's visibility of justification text. Bind reviewer identity to the request through an independent approval service. Require separate reviews for changing access profiles. Add a second cleanup path in a different failure domain. For strict time limits enforce expiry at the authorization or credential boundary on every new request and consider session termination separately.

Use signed images verified by digest, validate chart changes, enable durable off-cluster audit collection, protect the metrics plane, test a backup restore and measure outage behavior. Keep a reviewed emergency account and a manual response procedure. This example makes no compliance or production-readiness claim.
