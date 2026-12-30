"""Validate the rendered chart, request fixtures, privileges and dashboard queries."""
import json
import re
import sys
from pathlib import Path

from jsonschema import Draft7Validator
import yaml

if not __debug__:
    raise SystemExit("Run without -O")
root = Path(__file__).resolve().parents[1]
node = yaml.safe_load((root / "labs/kind.yaml").read_text())["nodes"][0]
patch = yaml.safe_load(node["kubeadmConfigPatches"][0])
assert patch["apiVersion"] == "kubeadm.k8s.io/v1beta3" and patch["kind"] == "ClusterConfiguration"
args = patch["apiServer"]["extraArgs"]
volumes = {v["name"]: v for v in patch["apiServer"]["extraVolumes"]}
mount = node["extraMounts"][0]
assert mount["readOnly"] and (root / mount["hostPath"]).resolve() == root / "labs/audit.yaml"
assert mount["containerPath"] == volumes["policy"]["hostPath"]
assert volumes["policy"]["readOnly"] and volumes["policy"]["mountPath"] == args["audit-policy-file"]
assert args["audit-log-path"] == "/var/log/kg-audit/audit.log"
assert volumes["logs"]["hostPath"] == volumes["logs"]["mountPath"] == "/var/log/kg-audit"
assert not volumes["logs"]["readOnly"] and volumes["logs"]["pathType"] == "DirectoryOrCreate"
policy = yaml.safe_load((root / "labs/audit.yaml").read_text())
assert policy["rules"][0]["level"] == "Metadata" and policy["rules"][0]["namespaces"] == ["payments"]
assert any(x["group"] == "" and "pods/log" in x["resources"] for x in policy["rules"][0]["resources"])
resources = list(yaml.safe_load_all(Path(sys.argv[1]).read_text()))
obj = {(o["kind"], o["metadata"]["name"]): o for o in resources}
assert len(obj) == len(resources) == 16, len(obj)
rules = obj["Role", "kg-controller"]["rules"]
assert not any("*" in r[k] for r in rules for k in ("resources", "verbs"))
assert not any("secrets" in r["resources"] for r in rules)
assert [r["resourceNames"] for r in rules if "bind" in r["verbs"]] == [["kg-pod-logs"]]
assert obj["Role", "kg-pod-logs"]["rules"] == [
    {"apiGroups": [""], "resources": ["pods/log"], "verbs": ["get"]}
]
assert not any(kind.startswith("ClusterRole") for kind, _ in obj)
for name in ("identities.kubeguard.io", "grants.kubeguard.io"):
    assert obj["ValidatingAdmissionPolicy", name]["spec"]["failurePolicy"] == "Fail"
    b = obj["ValidatingAdmissionPolicyBinding", name]["spec"]
    assert b["policyName"] == name and b["validationActions"] == ["Deny"]
    assert b["matchResources"]["namespaceSelector"]["matchLabels"]["kubernetes.io/metadata.name"] == "payments"


def validator(resource):
    crd = obj["CustomResourceDefinition", resource + ".security.kubeguard.io"]
    assert crd["spec"]["scope"] == "Namespaced"
    schema = crd["spec"]["versions"][0]["schema"]["openAPIV3Schema"]["properties"]["spec"]
    assert schema["x-kubernetes-validations"][0]["rule"] == "self == oldSelf"
    return Draft7Validator(schema)


req = validator("accessrequests")
base = yaml.safe_load((root / "labs/request.yaml").read_text())["spec"]
assert req.is_valid(base)
for n in [-1, 0, 29, 30, 900, 901]:
    assert req.is_valid(dict(base, ttlSeconds=n)) == (30 <= n <= 900)
for field in base:
    assert not req.is_valid({k: v for k, v in base.items() if k != field})
assert not req.is_valid(dict(base, accessProfile="unknown"))
decision = validator("accessdecisions")
d = dict(requestUID="4e1737d0-8b2a-4539-babe-9eae01db108c", reviewer="sam", verdict="Approved")
assert decision.is_valid(d)
assert not decision.is_valid(dict(d, requestUID="bad"))
assert not decision.is_valid(dict(d, verdict="yes"))
stack = list(yaml.safe_load_all((root / "monitoring/stack.yaml").read_text()))
for item in resources + stack:
    if item["kind"] == "Deployment":
        pod = item["spec"]["template"]["spec"]
        assert pod["securityContext"]["runAsNonRoot"]
        assert pod["securityContext"]["seccompProfile"]["type"] == "RuntimeDefault"
        assert pod["automountServiceAccountToken"] == (item["metadata"]["name"] == "kubeguard")
        for c in pod["containers"]:
            guard = c["securityContext"]
            assert guard["capabilities"]["drop"] == ["ALL"]
            assert guard["allowPrivilegeEscalation"] is False and guard["readOnlyRootFilesystem"]
    if item["kind"] == "Service":
        assert item["spec"].get("type", "ClusterIP") == "ClusterIP"
names = set(re.findall(r"^(kubeguard_\w+)", Path(sys.argv[2]).read_text(), re.M))
queries = []
for name, size in [("access", 10), ("reliability", 8)]:
    board = json.loads((root / f"monitoring/{name}.json").read_text())
    assert board["uid"] == "kg-" + name
    assert len(board["panels"]) == len({p["id"] for p in board["panels"]}) == size
    occupied = set()
    for p in board["panels"]:
        pos = p["gridPos"]
        for x in range(pos["x"], pos["x"] + pos["w"]):
            for y in range(pos["y"], pos["y"] + pos["h"]):
                assert 0 <= x < 24 and (x, y) not in occupied
                occupied.add((x, y))
        for t in p["targets"]:
            assert t["datasource"]["uid"] == "kg-prom"
            assert set(re.findall(r"kubeguard_\w+", t["expr"])) <= names
            queries.append(t["expr"])
Path(sys.argv[3]).write_text("\n".join(queries) + "\n")
for f in root.rglob("*.md"):
    if ".tools" in f.parts or ".lab" in f.parts:
        continue
    for target in re.findall(r'\]\(([^)\s]+)\)', f.read_text()):
        if not target.startswith(("https://", "http://", "#")):
            assert (f.parent / target.split("#")[0]).exists(), (f, target)
print(f"PASS {len(resources)} chart objects, request schemas, permissions, 18 panels, {len(queries)} expressions and local file links")
