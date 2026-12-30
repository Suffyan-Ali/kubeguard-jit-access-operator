#!/usr/bin/env bash
# Called only by the owned cluster helper. Destructive to the disposable lab.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
[[ "$KUBECONFIG" == "$PWD/.lab/config" && -s .lab/owned ]]
ctx=kind-kubeguard-lab
k() { kubectl --context "$ctx" "$@"; }
p() { k -n payments "$@"; }
s() { k -n kubeguard-system "$@"; }
[[ $(k get ns kube-system -o jsonpath='{.metadata.uid}') == "$(cat .lab/owned)" ]]
[[ $(p get accessrequests -o json | jq '.items|length') == 0 ]] || { echo 'Run verification in a fresh lab.'; exit 1; }
[[ $(p get accessdecisions -o json | jq '.items|length') == 0 ]]
report=.lab/evidence.md
echo '# Live KubeGuard evidence' > "$report"
pass(){ printf -- '- PASS %s\n' "$*" | tee -a "$report"; }
fail(){ echo "FAIL $*" >&2; exit 1; }
await_check() {
  local until_sec=$((SECONDS+$1)); shift
  while (( SECONDS < until_sec )); do
    if "$@"; then return 0; fi
    sleep 1
  done
  fail "Timed out while checking $1"
}
must_refuse(){
  local pattern=$1;shift
  if "$@" >.lab/refused 2>&1; then fail "Unexpected acceptance for $pattern"; fi
  grep -Eiq "$pattern" .lab/refused || { cat .lab/refused; fail 'Wrong failure reason'; }
}
phase(){ [[ $(p get accessrequests "$1" -o jsonpath='{.status.phase}') == "$2" ]]; }
canread(){ [[ $(p auth can-i get pods --subresource=log --as=alex 2>/dev/null || true) == "$1" ]]; }
managed(){ p get rolebindings -l app.kubernetes.io/managed-by=kubeguard -o json | jq -e --argjson n "$1" '.items|length==$n' >/dev/null; }
request(){
  sed -e "s/name: incident/name: $1/" -e "s/ttlSeconds: 120/ttlSeconds: $2/" labs/request.yaml |
    p create --as=alex -f -
}
decide(){
  local uid
  uid=$(p get accessrequests "$1" --as=sam -o jsonpath='{.metadata.uid}')
  jq -n --arg uid "$uid" --arg name "$1" --arg v "$2" '{
    apiVersion:"security.kubeguard.io/v1alpha1",kind:"AccessDecision",metadata:{name:$name,namespace:"payments"},
    spec:{reviewer:"sam", requestUID:$uid, verdict:$v}}' >.lab/decision.json
  must_refuse 'Forbidden' p create --as=alex -f .lab/decision.json
  p create --as=sam -f .lab/decision.json
}
logpath=/api/v1/namespaces/payments/pods/receipt/log
userlog(){ k --as=alex get --raw "$logpath"; }
portpid=""
restore=0
cleanup(){
  if [[ "$restore" == 1 ]]; then s scale deploy/kubeguard --replicas=1 || true; fi
  if [[ -n "$portpid" ]]; then kill "$portpid" 2>/dev/null || true; wait "$portpid" 2>/dev/null || true; fi
  rm -f .lab/netrc
}
trap cleanup EXIT

k -n kube-system get pod kube-apiserver-kubeguard-lab-control-plane -o json | jq -e '
  .spec.containers[] | select(.name=="kube-apiserver") | .command |
  (index("--audit-policy-file=/etc/kg-audit/policy.yaml") != null and
   index("--audit-log-path=/var/log/kg-audit/audit.log") != null)' >/dev/null ||
  fail 'Missing API server audit flags. Check the kind and kubeadm template versions.'
p logs receipt >/dev/null
audit_ready(){
  bash lab.sh audit >.lab/audit-ready.tsv || return 1
  awk -F'\t' '$6=="pods" && $7=="log" && $8=="receipt" && $9=="200"{ok=1} END{exit !ok}' .lab/audit-ready.tsv
}
await_check 20 audit_ready
pass 'The API server loaded both audit flags and recorded an actual log read.'

s rollout status deploy/kubeguard --timeout=90s
must_refuse 'Forbidden' userlog
canread no || fail 'Unexpected initial grant'
sed 's/requester: alex/requester: visitor/' labs/request.yaml > .lab/incorrect.yaml
must_refuse 'authenticated lab identity' p create --as=alex --dry-run=server -f .lab/incorrect.yaml
sed 's/ttlSeconds: 120/ttlSeconds: 901/' labs/request.yaml > .lab/incorrect.yaml
must_refuse '900|maximum' p create --as=alex --dry-run=server -f .lab/incorrect.yaml
sed 's/pod-log-reader/unapproved/' labs/request.yaml > .lab/incorrect.yaml
must_refuse 'Unsupported value|supported values' p create --as=alex --dry-run=server -f .lab/incorrect.yaml
op=system:serviceaccount:kubeguard-system:kubeguard
[[ $(p auth can-i get secrets --as="$op" || true) == no ]]
[[ $(p auth can-i update roles --as="$op" || true) == no ]]
must_refuse 'reserved KubeGuard' p create rolebinding kg-invalid --role=kg-pod-logs --user=alex --dry-run=server --as="$op"
pass 'Initial log denial, identity checks, profile and time bounds, operator restrictions'

request refused 300
await_check 20 phase refused Pending
decide refused Denied
await_check 20 phase refused Denied
managed 0
must_refuse 'Forbidden' userlog
pass 'Requester cannot self-approve. A denied request creates no grant.'

request normal 45
await_check 15 phase normal Pending
must_refuse 'Forbidden' userlog
must_refuse 'Forbidden' p patch accessrequest normal --as=alex --type=merge -p '{"spec":{"ttlSeconds":900}}'
decide normal Approved
await_check 20 phase normal Active
await_check 10 canread yes
userlog | grep -Fx 'demo receipt ready'
managed 1
[[ $(p auth can-i get secrets --as=alex || true) == no ]]
[[ $(p auth can-i create pods --subresource=exec --as=alex || true) == no ]]
[[ $(k -n default auth can-i get pods --subresource=log --as=alex || true) == no ]]
[[ $(p auth can-i get pods --subresource=log --as=sam || true) == no ]]
p get rolebindings -l app.kubernetes.io/managed-by=kubeguard -o json |
 jq -e '.items[0] | .roleRef.name=="kg-pod-logs" and (.subjects|length)==1 and .subjects[0].name=="alex"' >/dev/null
pass 'One exact RoleBinding. Actual log read succeeded. Secrets, exec, reviewer logs and other namespaces denied.'

s port-forward --address 127.0.0.1 svc/grafana 13000:3000 >.lab/port-forward.log 2>&1 &
portpid=$!
printf 'machine 127.0.0.1 login admin password %s\n' "$(cat .lab/password)" >.lab/netrc
grafana(){ curl --max-time 8 --noproxy '*' -fsS --netrc-file .lab/netrc "http://127.0.0.1:13000$1"; }
dashboard(){ grafana "/api/dashboards/uid/kg-$1" | jq -e --argjson n "$2" '(.dashboard.panels|length)==$n' >/dev/null; }
prom(){
  local q
  q=$(jq -rn --arg v "$1" '$v|@uri')
  grafana "/api/datasources/proxy/uid/kg-prom/api/v1/query?query=$q"
}
metric_is(){ prom "$1" | jq -e --arg n "$2" '.status=="success" and .data.result[0].value[1]==$n' >/dev/null; }
await_check 30 dashboard access 10
await_check 30 dashboard reliability 8
await_check 25 metric_is 'up{job="kubeguard"}' 1
await_check 15 metric_is 'kubeguard_requests{phase="Active"}' 1
pass 'Both Grafana boards provisioned. Prometheus reports a healthy target and one active request through Grafana.'
await_check 70 phase normal Expired
await_check 12 canread no
managed 0
must_refuse 'Forbidden' userlog
pass 'Ordinary expiry removed the binding and the next log read was forbidden.'

p delete accessrequest normal
request normal 300
await_check 20 phase normal Rejected
managed 0
pass 'Reusing a request name cannot reuse an earlier decision UID.'

request recovery 45
await_check 12 phase recovery Pending
decide recovery Approved
await_check 16 phase recovery Active
await_check 10 canread yes
deadline=$(p get accessrequest recovery -o jsonpath='{.status.expiresAt}')
restore=1
s scale deploy/kubeguard --replicas=0
s wait --for=delete pod -l app=kubeguard --timeout=45s
await_check 25 metric_is 'up{job="kubeguard"}' 0
now=$(date +%s)
target=$(date -d "$deadline" +%s)
if ((target >= now)); then sleep "$((target-now+2))"; fi
managed 1
userlog | grep -Fx 'demo receipt ready'
pass 'Failure drill observed the expiry gap while the controller was offline. Access persisted past the deadline.'
s scale deploy/kubeguard --replicas=1
restore=0
s rollout status deploy/kubeguard --timeout=100s
await_check 30 phase recovery Expired
await_check 12 canread no
managed 0
must_refuse 'Forbidden' userlog
await_check 30 metric_is 'up{job="kubeguard"}' 1
pass 'Restart reconciled expired access. No managed binding remained. New log reads were denied.'

audit_pair(){
  bash lab.sh audit >.lab/audit.tsv || return 1
  awk -F'\t' '$4=="alex" && $6=="pods" && $7=="log"{seen[$9]=1} END{exit !(seen[200] && seen[403])}' .lab/audit.tsv
}
await_check 30 audit_pair
pass 'API audit confirmed both allowed and forbidden log reads for the impersonated requester.'
for board in monitoring/*.json; do
  while IFS= read -r expr; do
    prom "$expr" | jq -e '.status=="success"' >/dev/null
  done < <(jq -r '.panels[].targets[].expr' "$board")
done
pass 'All dashboard expressions executed through the Grafana data source.'
cat "$report"
