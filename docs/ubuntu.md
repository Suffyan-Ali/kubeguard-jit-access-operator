# Ubuntu workshop setup

[Home](../README.md) · [Labs](../labs/README.md) · [Troubleshooting](runbook.md)

Use a disposable Ubuntu 24.04 x86-64 workstation or VM. Allow about 4 CPUs, 8 GB free memory and 15 GB disk. These are planning estimates. Internet access is needed for tools and container images. No production cluster or cloud credentials are needed. Access to Docker can control the host. Use only a trusted installation.

## 1. Prepare the machine

Install [Docker Engine with Buildx](https://docs.docker.com/engine/install/ubuntu/), [Go](https://go.dev/doc/install) and [Helm](https://helm.sh/docs/intro/install/) from their official distributions. Use Go 1.27.5 and Helm 3.19.2 to match the original local checks. The module requires Go 1.24 or later. Use patched releases in long-lived environments. The race detector needs a working C compiler. Run the following as a regular user.

```bash
sudo apt-get update
sudo apt-get install -y git build-essential ca-certificates curl jq openssl python3 python3-venv
git clone https://github.com/Suffyan-Ali/kubeguard-jit-access-operator.git
cd kubeguard-jit-access-operator
docker context show
docker info >/dev/null
docker buildx version
go version
helm version
python3 -m venv .tools/venv
source .tools/venv/bin/activate
python3 -m pip install PyYAML==6.0.3 jsonschema==4.25.1
bash tools.sh
```

Inspect [tools.sh](../tools.sh) first. It verifies SHA-256 checksums for kind 0.33.0, kubectl 1.35.8 and Kyverno CLI 1.20.0 before placing them in `.tools`. The lab targets Kubernetes 1.35.8 with a pinned kind node digest. It requires the built-in ValidatingAdmissionPolicy API. The Kyverno controller is optional and is not installed. Prometheus 3.17.0 and Grafana 13.4.1 run as lab containers. Use the repository root in every terminal.

## 2. Check the project

```bash
bash tests/check.sh
```

Expect a race-enabled Go pass, Helm validation, request checks, an accepted and a rejected Kyverno fixture, metric checks and valid alert and dashboard expressions. The script prefers a locally installed promtool 3.17.0. Otherwise it runs the matching Prometheus container with no network access and a read-only project mount. Docker still needs network access to pull an uncached image. The script never sends requests to a real cluster.

## 3. Create the lab

```bash
bash lab.sh up
bash lab.sh k get nodes
bash lab.sh k -n kubeguard-system get deployments,services
bash lab.sh k -n payments get pods,roles,rolebindings
bash lab.sh k get validatingadmissionpolicy
```

Expect one Ready node, a running receipt Pod, three ready Deployments and two admission policies. The image is built locally under `kubeguard:lab` and loaded into kind. Use a clean Docker environment where this tag is free. The helper writes a lab-only kubeconfig at `.lab/config`. It selects `kind-kubeguard-lab` and checks the cluster's kube-system UID before lab commands. It does not merge access into your normal kubeconfig.

**Choose a path.** The automated verification needs a fresh cluster with no AccessRequests or AccessDecisions. For manual work use [the labs](../labs/README.md) on a separate fresh run.

```bash
bash lab.sh verify
cat .lab/evidence.md
bash lab.sh audit
```

The verification includes two real waits for expiry. It temporarily scales the operator to zero in this cluster. Keep the machine awake. Healthy completion leaves historical test records, no temporary grants and an active controller. Use [the dashboard guide](../monitoring/README.md) to view the result.

## 4. Clean up

Stop any local port-forward with Ctrl+C. Keep only the sanitized evidence you need. The next command deletes the owned cluster, its data and the private `.lab` directory.

```bash
bash lab.sh down
.tools/kind get clusters
docker image rm kubeguard:lab
```

The final image removal is optional. Do not remove a shared tag. The tools directory can stay for the next session. For recovery after an interrupted setup follow the [runbook](runbook.md). Never install this educational chart over existing request CRDs. The chart templates contain the CRDs and Helm removal can remove their data.
