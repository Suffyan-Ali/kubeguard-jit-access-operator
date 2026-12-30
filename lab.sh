#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
umask 077
export PATH="$PWD/.tools:$PATH" KUBECONFIG="$PWD/.lab/config"
export KIND_EXPERIMENTAL_PROVIDER=docker
name=kubeguard-lab
ctx=kind-$name
sys=kubeguard-system
k() { kubectl --context "$ctx" "$@"; }
system() { k -n "$sys" "$@"; }
check() {
  [[ -f .lab/owned && -s .lab/config && $(kubectl config current-context) == "$ctx" ]] || { echo 'No owned KubeGuard cluster selected.' >&2; exit 1; }
  [[ $(k get ns kube-system -o jsonpath='{.metadata.uid}') == "$(cat .lab/owned)" ]] || { echo 'Cluster UID mismatch.' >&2; exit 1; }
}
cm() { local cmname=$1; shift; system create configmap "$cmname" "$@" --dry-run=client -o yaml | system apply -f -; }
monitoring() {
  cm kg-prometheus --from-file=monitoring/prometheus.yaml --from-file=monitoring/alerts.yaml
  cm kg-provider --from-file=monitoring/provider.yaml
  cm kg-sources --from-file=monitoring/datasources.yaml
  cm kg-boards --from-file=monitoring/access.json --from-file=monitoring/reliability.json
  openssl rand -hex 24 | tr -d '\n' > .lab/password
  system create secret generic kg-grafana --from-file=password=.lab/password
  k apply -f monitoring/stack.yaml
  for app in prometheus grafana; do system rollout status "deploy/$app" --timeout=4m; done
}
case "${1:-help}" in
 up)
  for x in docker helm kubectl kind jq openssl; do command -v "$x" >/dev/null; done
  docker info >/dev/null
  [[ ! -e .lab ]] || { echo 'Existing lab state. Inspect it before proceeding.'; exit 1; }
  names=$(kind get clusters)
  if grep -Fxq "$name" <<<"$names"; then echo 'The kind name is already in use.'; exit 1; fi
  mkdir -m 700 .lab
  docker build -t kubeguard:lab .
  kind create cluster --name "$name" --config labs/kind.yaml --kubeconfig "$KUBECONFIG" \
    --image kindest/node:v1.35.8@sha256:07b2536e30b803ed61d1677a79df6115f798ce64c80f9e22f6ed45afd09323c0 --wait 180s
  k get ns kube-system -o jsonpath='{.metadata.uid}' > .lab/owned
  check
  kind load docker-image kubeguard:lab --name "$name"
  for namespace in payments "$sys"; do
    k create namespace "$namespace"
    k label ns "$namespace" pod-security.kubernetes.io/enforce=restricted pod-security.kubernetes.io/enforce-version=v1.35
  done
  helm install kubeguard ./chart --namespace "$sys" --kube-context "$ctx" --wait --timeout 4m
  k wait --for=condition=Established crd/accessrequests.security.kubeguard.io crd/accessdecisions.security.kubeguard.io --timeout=1m
  k apply -f labs/receipt.yaml
  k -n payments wait --for=condition=Ready pod/receipt --timeout=3m
  monitoring
  echo 'Ready. Run bash lab.sh verify or follow the manual labs.'
  ;;
 k) check; shift; k "$@" ;;
 verify) check; bash tests/cluster.sh ;;
 dashboards) check; system port-forward --address 127.0.0.1 service/grafana 13000:3000 ;;
 audit)
  check
  docker exec "$name-control-plane" tail -n 1500 /var/log/kg-audit/audit.log |
    jq -r 'select(.stage=="ResponseComplete" and .objectRef.namespace=="payments") |
     [.stageTimestamp, .auditID, .user.username, (.impersonatedUser.username // "-"),
      .verb, .objectRef.resource, (.objectRef.subresource // "-"), (.objectRef.name // "-"), .responseStatus.code] | @tsv'
  ;;
 diagnose)
  check
  k get pods -A -o wide
  k -n payments get accessrequests,accessdecisions,rolebindings
  system logs deployment/kubeguard --tail=25 || true
  k get events -A --sort-by=.metadata.creationTimestamp | tail -22
  ;;
 down)
  if [[ ! -f .lab/owned ]]; then echo 'Nothing owned. Inspect any partial setup manually.'; exit 0; fi
  check
  kind delete cluster --name "$name" --kubeconfig "$KUBECONFIG"
  rm -rf -- .lab
  ;;
 *) echo 'Usage: bash lab.sh up|verify|dashboards|audit|diagnose|down|k ...' ;;
esac
