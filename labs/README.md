# Five hands-on labs

[Setup](../docs/ubuntu.md) · [Security model](../docs/security.md) · [Dashboards](../monitoring/README.md)

Start with `bash lab.sh up` on a fresh disposable cluster. Use one Bash terminal from the repository root. Do not mix these exercises with `bash lab.sh verify`. The helper below delegates every call to the context and UID guard. In this simulation only the cluster administrator impersonates users.

```bash
kg() { bash lab.sh k "$@"; }
pay() { kg -n payments "$@"; }
sys() { kg -n kubeguard-system "$@"; }
log_path=/api/v1/namespaces/payments/pods/receipt/log
read_receipt() { kg --as=alex get --raw "$log_path"; }
kg get nodes
pay get accessrequests,accessdecisions
```

## Lab 1 · Establish the boundary

**Goal** · Show the difference between application health, authorization and request admission.

The [first live test](https://github.com/Suffyan-Ali/kubeguard-jit-access-operator/actions/runs/52716241720) reached the recovery check without an audit file. A working cluster can still lack the expected audit settings. The [kind configuration](kind.yaml) now targets the kubeadm v1beta3 template for this pinned node. The automatic suite checks the running API server flags and a real log record first. When changing versions, check both again.

1. Confirm the application works as the administrator.
2. Ask the same question as alex. The fresh call should return Forbidden.
3. Preview invalid input without persisting it.

```bash
pay logs receipt
bash lab.sh audit | tail -5
read_receipt
pay auth can-i create accessrequests --as=alex
pay auth can-i create accessdecisions --as=alex
sed 's/requester: alex/requester: another/' labs/request.yaml |
  pay create --as=alex --dry-run=server -f -
sed 's/ttlSeconds: 120/ttlSeconds: 901/' labs/request.yaml |
  pay create --as=alex --dry-run=server -f -
pay get accessrequests
```

**Evidence** · Expect the synthetic log, a 403, yes and no. The last two previews should fail for different reasons. The first violates caller identity. The second is beyond the CRD limit. There should be no saved requests. If an invalid input passes, stop and inspect the policy and binding in [admission.yaml](../chart/templates/admission.yaml).

## Lab 2 · Approve a temporary grant

**Goal** · Read a log without listing Pods or retrieving Secrets. Work within two minutes of creating the request. Define the helper first.

```bash
review_request() {
  local name=$1 verdict=$2 uid
  uid=$(pay get accessrequest "$name" --as=sam -o jsonpath='{.metadata.uid}') || return 1
  jq -n --arg name "$name" --arg uid "$uid" --arg verdict "$verdict" '{
    apiVersion:"security.kubeguard.io/v1alpha1", kind:"AccessDecision",
    metadata:{namespace:"payments",name:$name},
    spec:{requestUID:$uid,reviewer:"sam",verdict:$verdict}
  }' | pay create --as=sam -f -
}
pay create --as=alex -f labs/request.yaml
pay wait --for=jsonpath='{.status.phase}'=Pending accessrequest/incident --timeout=25s
pay get accessrequest incident --as=sam -o yaml
review_request incident Approved
pay wait --for=jsonpath='{.status.phase}'=Active accessrequest/incident --timeout=25s
read_receipt
pay auth can-i get secrets --as=alex
pay auth can-i list pods --as=alex
kg -n default auth can-i get pods --subresource=log --as=alex
pay get rolebinding -l app.kubernetes.io/managed-by=kubeguard -o yaml
```

**Evidence** · Expect one binding to `kg-pod-logs`, the line `demo receipt ready`, and three no answers. Only the temporary log request should work. If the record already expired, use a new name and have the reviewer inspect it again. The deadline includes time spent waiting for review.

## Lab 3 · Verify expiry, stale approvals and denial

**Goal** · Confirm that removing a temporary permission affects a new API call and that an old review cannot approve a new object.

```bash
pay wait --for=jsonpath='{.status.phase}'=Expired accessrequest/incident --timeout=150s
read_receipt
pay get rolebindings -l app.kubernetes.io/managed-by=kubeguard
pay delete accessrequest incident
pay create --as=alex -f labs/request.yaml
pay wait --for=jsonpath='{.status.phase}'=Rejected accessrequest/incident --timeout=25s
pay get accessrequest incident -o jsonpath='{.metadata.uid}{"\n"}'
pay get accessdecision incident -o jsonpath='{.spec.requestUID}{"\n"}'
pay delete accessdecision incident
review_request incident Denied
pay wait --for=jsonpath='{.status.phase}'=Denied accessrequest/incident --timeout=25s
read_receipt
```

**Evidence** · The two UIDs differ. The earlier decision cannot authorize the replacement. The later denial leaves the log unavailable. Use admin privileges only for the demonstrated cleanup. No live binding should remain.

## Lab 4 · Observe the outage window

**Goal** · Measure what happens when automatic cleanup stops. Run this only in the dedicated cluster. Start the [dashboard](../monitoring/README.md) in another terminal first. Never run this drill with real log data.

```bash
sed 's/name: incident/name: outage/;s/ttlSeconds: 120/ttlSeconds: 60/' labs/request.yaml |
  pay create --as=alex -f -
review_request outage Approved
pay wait --for=jsonpath='{.status.phase}'=Active accessrequest/outage --timeout=20s
read_receipt
pay get accessrequest outage
sys scale deploy/kubeguard --replicas=0
sys wait --for=delete pod -l app=kubeguard --timeout=45s
sleep 62
date -u
pay get rolebindings -l app.kubernetes.io/managed-by=kubeguard
read_receipt
```

The API still has the binding. A new read can succeed after the displayed deadline. The status can remain Active because nothing is updating it. Grafana should show an unreachable target. An absent series cannot prove there are zero grants.

**Restore immediately**, even if a previous step failed.

```bash
sys scale deploy/kubeguard --replicas=1
sys rollout status deploy/kubeguard --timeout=120s
pay wait --for=jsonpath='{.status.phase}'=Expired accessrequest/outage --timeout=30s
read_receipt
pay get rolebindings -l app.kubernetes.io/managed-by=kubeguard
```

The new call should be forbidden and the managed list empty. If the grant survives use [emergency recovery](../docs/runbook.md). Record the actual time between the deadline and the last successful read. It is a lower bound on exposure, not the exact revocation time.

## Lab 5 · Investigate and close the case

**Goal** · Connect an API decision, a controller action and an observed user outcome.

```bash
bash lab.sh audit | awk -F'\t' '$6=="accessdecisions" || $6=="rolebindings" || $7=="log"'
sys logs deploy/kubeguard --tail=30
pay get accessrequests,accessdecisions
pay auth can-i get pods --subresource=log --as=alex
```

1. Find one successful and one forbidden log read. Compare their timestamp, audit ID and impersonated user.
2. Find the RoleBinding create and delete. Match its name to the request UID. The ID of the review request is a separate API audit ID.
3. Explain why a denied read does not prove every previously opened stream ended. Check the status and health charts against your notes.
4. Record only non-sensitive evidence. Delete the two synthetic requests and their decisions or destroy the cluster.

```bash
pay delete accessdecision incident outage --ignore-not-found
pay delete accessrequest incident outage --ignore-not-found
pay get rolebindings -l app.kubernetes.io/managed-by=kubeguard
bash lab.sh down
```

If events are missing, check log rotation and the audit policy. The helper only reads the latest 1,500 lines. A failed API request, a controller error and an unavailable metrics scrape are different observations.
