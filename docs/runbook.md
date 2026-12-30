# Operations and recovery

[Home](../README.md) · [Security model](security.md) · [Manual labs](../labs/README.md)

## First five checks

Use the repository root. Confirm the cluster guard succeeds. Never copy a personal kubeconfig into the lab directory.

```bash
bash lab.sh k get nodes
bash lab.sh k -n payments get accessrequests,accessdecisions
bash lab.sh k -n payments get rolebindings -l app.kubernetes.io/managed-by=kubeguard
bash lab.sh k -n kubeguard-system get deploy,pod,svc
bash lab.sh k -n kubeguard-system logs deploy/kubeguard --tail=20
```

Read the target namespace, request UID, exact UTC deadline, actual subjects and role. A status field can be stale. Check the new log request with alex and use an administrator log read as a positive control.

## Emergency withdrawal in the disposable lab

If a permission must end now, first stop the specific approval from recreating it. Preserve the synthetic evidence privately before removing the decision. An administrator can delete the decision. Only restore service through a **new, reviewed request**. If a name is unfamiliar, do not run the deletion.

1. Set `ticket` to the exact lab request. The example uses the outage exercise. Inspect the live objects and confirm their IDs match. Use the submitted ID in a decision only if it matches the live request.
2. Identify every overlapping grant. Withdrawing only one may leave the log readable.

```bash
ticket=outage
pay() { bash lab.sh k -n payments "$@"; }
pay get accessrequest "$ticket" -o yaml
pay get accessdecision "$ticket" -o yaml
pay get rolebindings -o custom-columns='ROLE:.roleRef.name,NAME:.metadata.name,SUBJECTS:.subjects[*].name'
bash lab.sh audit | tail -25
```

3. In this disposable environment, after checking the above objects, run this guarded procedure. An already absent binding is safe. A different label, owner or role stops the procedure. The API can still change between reading and deleting, so use this only on the single-administrator lab.

```bash
withdraw_demo() {
  local uid record name
  uid=$(pay get accessrequest "$ticket" -o jsonpath='{.metadata.uid}') || return 1
  [[ "$uid" =~ ^[a-f0-9-]{36}$ ]] || return 1
  [[ $(pay get accessdecision "$ticket" -o jsonpath='{.spec.requestUID}') == "$uid" ]] || return 1
  pay delete accessdecision "$ticket" || return 1
  name="kg-$uid"
  record=$(pay get rolebinding "$name" --ignore-not-found -o json) || return 1
  if [[ -n "$record" ]]; then
    jq -e --arg uid "$uid" '
      .metadata.labels["app.kubernetes.io/managed-by"] == "kubeguard" and
      .metadata.ownerReferences[0].uid == $uid and .roleRef.name == "kg-pod-logs"
    ' <<<"$record" >/dev/null || return 1
    pay delete rolebinding "$name" --ignore-not-found || return 1
  fi
}
withdraw_demo
```

4. Restore the controller, check for late writes and test a fresh authorization decision. The request may show Pending if its window remains open. The revoked approval must never be reused.

```bash
bash lab.sh k -n kubeguard-system scale deploy/kubeguard --replicas=1
bash lab.sh k -n kubeguard-system rollout status deploy/kubeguard --timeout=120s
pay get rolebindings -l app.kubernetes.io/managed-by=kubeguard
pay auth can-i get pods --subresource=log --as=alex
bash lab.sh k --as=alex get --raw /api/v1/namespaces/payments/pods/receipt/log
```

The final two checks should show no and Forbidden in a lab with no other grants. If new reads still succeed, check all other Roles, bindings and applicable ClusterRoleBindings. The safe reset in this lab is to destroy the owned cluster. For real incidents escalate through the organization's approved incident process. Preserve durable evidence, contain the responsible identity, review other access and rotate affected credentials as needed.

## Troubleshooting

| Observation | Investigate | Action |
|---|---|---|
| The helper refuses the context | Lab configuration, kind names and stored namespace UID | Stop. Find the original lab environment. Never replace the recorded UID to bypass the guard. |
| An access resource is unknown | CRD establishment and API discovery | Check `bash lab.sh k get crd` and the release installation. |
| Request stays Pending | Compare request and decision names in payments | Have the reviewer check the request and create the missing decision. |
| Rejected with InvalidDecision | Inspect both UIDs | Retire the stale decision. Do not edit a prior authorization to apply to a new object. |
| Rejected with InvalidRequest | Check TTL, caller, profile, creation timestamp and clock | Repair time sync or submit a valid new request. |
| Provisioning or Error persists | Operator errors, Role, bind permission, admission policy and subject | Restore the chart rules. If a foreign binding occupies the name, keep it for investigation. |
| A valid grant cannot read logs | Compare the exact log endpoint with a Pod metadata request | Test the raw path from Lab 2. Allow a moment for authorization changes. |
| Metrics unavailable | Deployment replicas, readiness, Service endpoints and target health | Restore one replica. A stale last success can remove the Pod from Service endpoints. Inspect controller logs. |
| Grafana 401 | Check `.lab/password` belongs to this installation | Use the lab password privately. Rebuild the lab if the initial database and password were lost. |
| API returns 403 on cleanup | Check admission denial and operator access | Use the scoped withdrawal procedure. Never add cluster-admin to the controller. |

## Interrupted setup

If `.lab/owned` exists and the API is healthy, `bash lab.sh down` checks ownership and removes the cluster. If setup failed before writing the marker, inspect `.tools/kind get clusters`, `docker ps -a` and the local `.lab/config` context list. Do not delete a cluster purely because its name looks familiar. If you independently confirmed the disposable cluster was created by this run and normal cleanup cannot work, use `.tools/kind delete cluster --name kubeguard-lab --kubeconfig "$PWD/.lab/config"`. Confirm absence before clearing only that run's local state. Avoid keeping old lab credentials.
