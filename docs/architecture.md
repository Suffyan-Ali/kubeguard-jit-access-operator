# Architecture and access lifecycle

[Project](../README.md) · [Security model](security.md) · [Controller source](../operator/sync.go)

Think of a request as a ticket with a fixed closing time. The decision is a separate signed-in user's answer to that exact ticket. The permission is a third object that must match the first two.

## Trust boundaries

```mermaid
flowchart TD
  subgraph people["Lab identities"]
    A["alex · request"]
    B["sam · review"]
  end
  subgraph api["Kubernetes API"]
    C["Authentication and RBAC"]
    D["Schema and admission"]
    E["Request plus decision"]
    F["Namespaced RoleBinding"]
    H["Metadata audit"]
  end
  subgraph system["kubeguard-system"]
    G["Go reconciliation loop"]
    I["Prometheus"]
    J["Grafana"]
  end
  A --> C
  B --> C
  C --> D
  D --> E
  C --> H
  E -->|Read| G
  G -->|Status| E
  G -->|Create or delete through API| F
  F -->|Permission on new requests| C
  I -->|Scrape| G
  J -->|Query| I
```

Alex and Sam are Kubernetes user names simulated by the lab administrator using impersonation. They have no shared password. The operator uses a projected ServiceAccount token and the in-cluster CA. It rereads the token for each HTTP request. Neither monitoring Pod needs a Kubernetes API token.

The Helm chart installs two cluster-wide resource definitions. The custom objects themselves are namespaced. This controller reads only `payments`. The admission bindings match that namespace by its Kubernetes-managed name label. The experiment uses one operator replica with the Recreate strategy.

## The access contract

| Object or field | Meaning |
|---|---|
| `AccessRequest.spec.requester` | Must be alex. Admission compares the field with the authenticated caller. |
| `accessProfile` | The only allowed value is `pod-log-reader`. A user never chooses a Role name. |
| `ttlSeconds` | Whole seconds from 30 through 900, measured from server creation time |
| `reason` | Short human explanation, 8 to 200 characters. Keep sensitive incident data out. |
| `AccessDecision.spec.reviewer` | Must be sam. Only the reviewer receives create on this resource. |
| `requestUID` | Server-assigned ID of the request. The object names must match too. |
| `verdict` | Approved or Denied. Both documents have immutable specs. |
| `status` | Observed phase, detail, closing time and expected binding name. Only the controller gets status patch access. |
| `RoleBinding` | `kg-` followed by the request UID. One user, one Role, one owner reference. |

The operator does not use the text of the reason to decide access. It cannot be instructed to grant arbitrary privileges through that text. It does not write request bodies, bearer tokens or reasons to its logs.

## State transitions

```mermaid
stateDiagram-v2
  [*] --> Pending
  Pending --> Denied: negative review
  Pending --> Rejected: mismatched record
  Pending --> Expired: time elapsed
  Pending --> Provisioning: valid approval and create
  Provisioning --> Active: exact binding observed
  Provisioning --> Error: conflict
  Error --> Provisioning: repaired while eligible
  Active --> Revoking: expiry or review removed
  Revoking --> Expired: expired and binding absent
  Revoking --> Pending: decision absent and time remains
  Active --> Provisioning: binding removed while still eligible
```

This diagram shows the main paths. The phase is computed from current objects. It is not a permanent event history. For example a denied request eventually displays Expired because the time check runs first. Its separate decision still records Denied. A request being deleted can report Revoked internally. The operator skips a status write on a terminating object.

## One reconciliation pass

1. List requests, decisions and bindings page by page. A failed or malformed list aborts the pass. An empty response must be a valid empty collection.
2. Index decisions by name and requests by their deterministic grant name. For each owned binding, compare its subject, role, owner, namespace and current eligibility.
3. Remove expired, orphaned and mismatched managed grants first. Include the binding UID and resourceVersion in delete preconditions. A replacement or concurrent edit causes a conflict instead of deleting a different object.
4. For an eligible missing grant, read both source objects again. Compare UIDs, spec and current time. Create a binding with a nonblocking owner reference. A duplicate create will conflict and be retried after another read.
5. Set Provisioning until the grant has been observed. Mark Revoking until absence is observed. Use resourceVersion on status patches and skip identical status. A status conflict cannot authorize access.
6. Publish observed counts and record whether the whole pass succeeded. Wait two seconds before the next pass. A restart rebuilds the view from the API. There is no in-memory list of deadlines to restore.

## Why these choices matter

The controller is written directly against the Go HTTP and JSON libraries. The small codebase exposes the exact API calls, scopes, timeouts, credential handling and error paths. It uses full lists so a learner can reproduce each observation with kubectl. For a large installation use shared informers, an indexed cache, rate-limited work queues, timed requeues, periodic full checks and leader election. Keep the same authorization invariants.

The lists are separate reads. A decision could disappear between the last read and the create call. A large backlog can slow revocation. A single static Role is shared, so changes to that Role affect every matching grant. These are design limits. Review the [failure model](security.md) before adapting the code.

## Repository layout

The [chart](../chart) owns deployment resources. [operator](../operator) contains the binary and tests. [labs](../labs) holds disposable workload and audit fixtures. [monitoring](../monitoring) contains the stack and provisioning files. [tests](../tests) runs local checks and live verification. [lab.sh](../lab.sh) is the only cluster lifecycle entry point.
