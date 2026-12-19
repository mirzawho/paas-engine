#!/usr/bin/env python3
"""Exercise the fake's APIs independently; never stand in for the real CLI."""
import argparse
import copy
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--case-root", required=True, type=Path,
                    help="owned temporary directory for synthetic runtime cases")
CASE_ROOT = parser.parse_args().case_root
P = "paas.mhmirzaei.ir/"
CTX = "synthetic-execution"
VERSION = "operator-v0.2.0"
IID = "synthetic-selftest-installation"
BASE = "https://github.com/mirzawho/paas-engine/releases/download/" + VERSION + "/"


def run_case(mode):
    case = Path(tempfile.mkdtemp(prefix="model-", dir=CASE_ROOT))
    (case / "assets").mkdir()
    for n in ("install.json", "metadata.json", "SHA256SUMS"):
        (case / "assets" / n).write_bytes((ROOT / "package-ghcr-auth-v2" / n).read_bytes())
    (case / "api.json").write_text(json.dumps({"mode": mode, "rv": 100, "objects": {}}))
    env = {"EXECUTION_CASE": str(case), "PATH": "/usr/bin:/bin", "LC_ALL": "C"}

    def client(client, args, obj=None, expected=0):
        r = subprocess.run([sys.executable, str(ROOT / "fake_client.py"), client] + args,
                           input="" if obj is None else obj if isinstance(obj, str) else json.dumps(obj), text=True,
                           env=env, capture_output=True, timeout=3)
        assert r.returncode == expected, (mode, client, args, r.returncode, r.stderr)
        if r.stdout.strip().startswith("{"):
            return json.loads(r.stdout)
        return r.stdout

    def kube(args, obj=None, expected=0):
        return client("kubectl", ["--context", CTX, "--request-timeout=3s"] + args, obj, expected)

    def create(obj, expected=0):
        return kube(["create", "-f", "-", "-o", "json"], obj, expected)

    def mark(obj):
        obj = copy.deepcopy(obj)
        def meta(m):
            for dest, vals in (
                ("labels", {"app.kubernetes.io/managed-by": "paas-engine", P + "installation-id": IID}),
                ("annotations", {P + "package-schema": "1", P + "release-version": VERSION,
                                 P + "source-revision": "b" * 40}),
            ):
                m.setdefault(dest, {}).update(vals)
        meta(obj["metadata"])
        if obj["kind"] in ("Job", "Deployment"):
            meta(obj["spec"]["template"]["metadata"])
            c = obj["spec"]["template"]["spec"]["containers"][0]
            c["imagePullPolicy"] = "IfNotPresent"
            c["args"] = ["--network-mode=http" if a.startswith("--network-mode=") else a for a in c["args"]]
            if obj["kind"] == "Job":
                c["env"] = [e for e in c["env"] if not e["name"].startswith("PAAS_")]
                c["env"].extend({"name": n, "value": v} for n, v in [
                    ("PAAS_INSTALLATION_ID", IID), ("PAAS_PACKAGE_SCHEMA", "1"), ("PAAS_RELEASE_VERSION", VERSION)])
                obj["metadata"]["name"] = "operator-bootstrap-synthetic-op"
        return obj

    assert client("kubectl", ["config", "current-context"]).strip() == CTX
    kube(["get", "nodes", "-o", "json"])
    kube(["version", "-o", "json"])
    kube(["auth", "can-i", "create", "jobs", "-n", "paas-system"])
    client("curl", ["-fsSL", BASE + "install.json", "-o", str(case / "download.json")])
    assert (case / "download.json").read_bytes() == (case / "assets/install.json").read_bytes()
    manifest_url = "https://ghcr.io/v2/mirzawho/paas-engine/operator/manifests/sha256:" + "a" * 64
    challenge = client("curl", ["-sSI", manifest_url])
    assert "401" in challenge and "WWW-Authenticate: Bearer" in challenge
    token = client("curl", ["-fsS", "https://ghcr.io/token?scope=repository:mirzawho/paas-engine/operator:pull&service=ghcr.io"])["token"]
    config = 'header = "Authorization: Bearer ' + token + '"\n'
    client("curl", ["--config", "-", "-fsSI", manifest_url], config)
    client("curl", ["-fsS", "--config", "-", manifest_url], config)
    # Reject the unsafe argv header shape without ever putting even the
    # synthetic operational token into argv.
    client("curl", ["-H", "Authorization: Bearer <REDACTED>", "-fsSI", manifest_url], expected=96)
    client("curl", ["https://example.invalid/not-allowed"], expected=97)
    ns = create({"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "paas-system"}})
    create({"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "paas-system"}}, 1)
    # The actual supported preconditions, not made-up --uid switches.
    cm = create({"apiVersion": "v1", "kind": "ConfigMap", "metadata": {
        "name": "synthetic-preconditions", "namespace": "paas-system"}, "data": {"safe": "synthetic"}})
    stale = copy.deepcopy(cm)
    cm["data"]["safe"] = "updated"
    cm = kube(["replace", "-f", "-", "-o=json"], cm)
    kube(["replace", "-f", "-", "-o=json"], stale, 1)
    baduid = copy.deepcopy(cm)
    baduid["metadata"]["uid"] = "synthetic-wrong-uid"
    kube(["replace", "-f", "-", "-o=json"], baduid, 1)
    uri = "/api/v1/namespaces/paas-system/configmaps/synthetic-preconditions"
    opts = {"apiVersion": "v1", "kind": "DeleteOptions",
            "preconditions": {"uid": cm["metadata"]["uid"], "resourceVersion": stale["metadata"]["resourceVersion"]}}
    kube(["delete", "--raw=" + uri, "-f", "-"], opts, 1)
    opts["preconditions"]["resourceVersion"] = cm["metadata"]["resourceVersion"]
    opts["preconditions"]["uid"] = "synthetic-wrong-uid"
    kube(["delete", "--raw=" + uri, "-f", "-"], opts, 1)
    opts["preconditions"]["uid"] = cm["metadata"]["uid"]
    kube(["delete", "--raw=" + uri, "-f", "-"], opts)
    rec = {"schemaVersion": 1, "installationId": IID, "installedVersion": "",
           "operation": {"id": "synthetic-op", "command": "install", "jobName": "operator-bootstrap-synthetic-op"}}
    record = mark({"apiVersion": "v1", "kind": "ConfigMap", "metadata": {
        "name": "paasctl-installation", "namespace": "paas-system"}, "data": {"state": json.dumps(rec)}})
    record = create(record)
    objects = [mark(o) for o in json.loads((case / "assets/install.json").read_text())["items"]]
    # Missing dependencies and premature installation success must really fail.
    deployment = next(o for o in objects if o["kind"] == "Deployment")
    create(deployment, 1)
    premature = copy.deepcopy(record)
    p = copy.deepcopy(rec)
    p["installedVersion"] = VERSION
    premature["data"]["state"] = json.dumps(p)
    kube(["replace", "-f", "-", "-o=json"], premature, 1)
    for o in objects:
        if o["metadata"].get("labels", {}).get(P + "install-stage") == "bootstrap":
            create(o)
    job = next(o for o in objects if o["kind"] == "Job")
    kube(["wait", "--for=condition=complete", "job/" + job["metadata"]["name"], "-n", "paas-system", "--timeout=3s"])
    kube(["get", "secret/operator-webhook-tls", "-n", "paas-system", "-o", "jsonpath-as-json={.metadata}"])
    kube(["get", "secret/operator-webhook-tls", "-n", "paas-system", "-o", "json"], expected=1)
    for o in objects:
        if o["metadata"].get("labels", {}).get(P + "install-stage") != "runtime":
            continue
        if o["metadata"]["name"].startswith("operator-ingress-class"):
            continue
        create(o)
        if o["kind"] == "CustomResourceDefinition":
            kube(["wait", "--for=condition=Established", "crd/" + o["metadata"]["name"], "--timeout=3s"])
    kube(["rollout", "status", "deployment/operator", "-n", "paas-system", "--timeout=3s"])
    app = {"apiVersion": "paas.mhmirzaei.ir/v1alpha1", "kind": "Application", "metadata": {
        "name": "synthetic-admission-probe", "namespace": "paas-system"}, "spec": {
        "image": "nginx:synthetic", "resources": {"cpu": "10m", "memory": "16Mi"}, "port": 80}}
    kube(["create", "--dry-run=server", "-f", "-", "-o=json"], app,
         expected=1 if mode == "admission-unavailable" else 0)
    state = json.loads((case / "api.json").read_text())
    assert not any(o["kind"] == "Application" for o in state["objects"].values())
    if mode == "ok":
        assert state["admissionServed"]
        kube(["replace", "-f", "-", "-o=json"], premature)
    else:
        assert not state.get("admissionServed")
        kube(["replace", "-f", "-", "-o=json"], premature, 1)
    log = [json.loads(s) for s in (case / "calls.jsonl").read_text().splitlines()]
    assert token not in (case / "calls.jsonl").read_text()
    assert token not in (case / "api.json").read_text()
    assert any(c["event"] == "registry-challenge" for c in log)
    assert any(c["event"] == "registry-token-issued" for c in log)
    assert any(c["stdin"] == "<registry authorization config redacted>" for c in log)
    assert all("stdin" in c and "args" in c and "event" in c for c in log)
    assert not any('"data":' in c["stdin"] for c in log if '"kind": "Secret"' in c["stdin"])
    return len(log)


def registry_failure_selftest(mode):
    case = Path(tempfile.mkdtemp(prefix="registry-model-", dir=CASE_ROOT))
    (case / "api.json").write_text(json.dumps({"mode": mode, "rv": 100, "objects": {}}))
    env = {"EXECUTION_CASE": str(case), "PATH": "/usr/bin:/bin", "LC_ALL": "C"}
    def curl(args, stdin="", expected=0):
        r = subprocess.run([sys.executable, str(ROOT / "fake_client.py"), "curl"] + args,
                           input=stdin, capture_output=True, text=True, env=env, timeout=3)
        assert r.returncode == expected, (mode, "unexpected synthetic registry result")
        return r.stdout
    manifest = "https://ghcr.io/v2/mirzawho/paas-engine/operator/manifests/sha256:" + "a" * 64
    if mode == "registry-network-failure":
        curl(["-sSI", manifest], expected=6)
    else:
        headers = curl(["-sSI", manifest])
        assert "401" in headers
        token_response = curl(["-fsS", "https://ghcr.io/token?service=ghcr.io&scope=repository:mirzawho/paas-engine/operator:pull"],
                              expected=22 if mode == "registry-auth-failure" else 0)
        if mode == "image-unavailable":
            credential = json.loads(token_response)["token"]
            config = 'header = "Authorization: Bearer ' + credential + '"\n'
            curl(["-fsSI", "--config", "-", manifest], config, expected=22)
    state = json.loads((case / "api.json").read_text())
    assert not state.get("imageChecked") and not state.get("registryAuthenticated")
    return len((case / "calls.jsonl").read_text().splitlines())


total = sum(run_case(mode) for mode in ("ok", "admission-unavailable", "webhook-ignore"))
total += sum(registry_failure_selftest(mode) for mode in ("registry-auth-failure", "registry-network-failure", "image-unavailable"))
print("PASS fake-client self-check: 3 staged API + 3 registry-error simulations; %d invocations recorded; no network/cluster" % total)
