#!/usr/bin/env python3
"""Offline, synthetic API model. Not a Kubernetes/registry acceptance test."""
import copy
import hashlib
import json
import os
from pathlib import Path
import re
import sys
from urllib.parse import parse_qs, urlparse

ROOT = Path(os.environ["EXECUTION_CASE"])
STATE = ROOT / "api.json"
CALLS = ROOT / "calls.jsonl"
S = json.loads(STATE.read_text())
CLIENT, ARGS = sys.argv[1], sys.argv[2:]
PREFIX = "paas.mhmirzaei.ir/"
VERSION = "operator-v0.2.0"
SOURCE = "b" * 40
IMAGE = "ghcr.io/mirzawho/paas-engine/operator@sha256:" + "a" * 64
REGISTRY_REPOSITORY = "mirzawho/paas-engine/operator"
SYNTHETIC_TOKEN = hashlib.sha256(b"private synthetic registry test credential, never evidence").hexdigest()
CONTEXT = "synthetic-execution"


def opt(*names):
    for i, a in enumerate(ARGS):
        for n in names:
            if a == n and i + 1 < len(ARGS):
                return ARGS[i + 1]
            if a.startswith(n + "="):
                return a[len(n) + 1:]
    return ""


VALUE_OPTIONS = {
    "--context", "--request-timeout", "-n", "--namespace", "-o", "--output",
    "-f", "--filename", "--timeout", "--for", "--selector", "-l",
    "--field-selector", "--dry-run", "--raw", "--field-manager",
    "--subresource", "--as", "--as-group",
}


def words():
    out, skip = [], False
    for a in ARGS:
        if skip:
            skip = False
        elif a in VALUE_OPTIONS:
            skip = True
        elif not a.startswith("-"):
            out.append(a)
    return out


W = words()
BODY = ""
BODY_ERROR = False
CURL_CONFIG = ""
if CLIENT == "kubectl" and W and W[0] in ("create", "replace", "apply", "delete", "patch"):
    filename = opt("-f", "--filename")
    try:
        if filename == "-":
            BODY = sys.stdin.read()
        elif filename:
            BODY = Path(filename).read_text()
    except (OSError, UnicodeError):
        BODY_ERROR = True
if CLIENT == "curl" and opt("--config", "-K") == "-":
    CURL_CONFIG = sys.stdin.read()


def safe_payload(text):
    if not text:
        return ""
    try:
        obj = json.loads(text)
    except ValueError:
        return "<non-JSON payload rejected>"
    def scrub(o):
        if isinstance(o, dict):
            if o.get("kind") == "Secret":
                o.pop("data", None)
                o.pop("stringData", None)
            for v in o.values():
                scrub(v)
        elif isinstance(o, list):
            for v in o:
                scrub(v)
    scrub(obj)
    return json.dumps(obj, sort_keys=True)


CALL = {"client": CLIENT, "args": ARGS, "stdin": safe_payload(BODY),
        "mutation": CLIENT == "kubectl" and bool(W) and
                    W[0] in ("create", "replace", "apply", "patch", "delete") and
                    opt("--dry-run") != "server",
        "event": "", "exit": 0}
if CURL_CONFIG:
    CALL["stdin"] = "<registry authorization config redacted>"


def record_call():
    safe = copy.deepcopy(CALL)
    # Keep invocation shape and every argument, but never retain the actual
    # host directory in evidence. The placeholder resolves within this case.
    safe["args"] = [
        re.sub(r"(?i)(Authorization:\s*Bearer\s+)\S+", r"\1<REDACTED>",
               a.replace(str(ROOT), "<CASE_ROOT>").replace(SYNTHETIC_TOKEN, "<REDACTED>"))
        for a in safe["args"]
    ]
    with CALLS.open("a") as log:
        log.write(json.dumps(safe, sort_keys=True) + "\n")


def unexpected_error(exc_type, exc, traceback):
    # Record even an unexpected fake implementation error, without exposing
    # local paths or arbitrary payloads. This is a fixture failure, never RED.
    CALL.update(exit=96, event="fixture-error")
    record_call()
    print("synthetic fixture implementation error", file=sys.stderr)


sys.excepthook = unexpected_error


def finish(code=0, obj=None, text="", event="", error=""):
    CALL.update(exit=code, event=event)
    record_call()
    STATE.write_text(json.dumps(S, sort_keys=True))
    if obj is not None:
        print(json.dumps(obj, sort_keys=True))
    elif text:
        print(text)
    if error:
        print(error, file=sys.stderr)
    sys.exit(code)


def fail(reason, code=1):
    finish(code, error=reason, event="rejected")


def key(o):
    m = o["metadata"]
    return "|".join((o["apiVersion"], o["kind"], m.get("namespace", ""), m["name"]))


def add(o):
    S["rv"] += 1
    o = copy.deepcopy(o)
    m = o.setdefault("metadata", {})
    m.setdefault("uid", "synthetic-uid-" + str(S["rv"]))
    m["resourceVersion"] = str(S["rv"])
    m.setdefault("generation", 1)
    S["objects"][key(o)] = o
    return o


def find(kind, name, ns=""):
    return next((o for o in S["objects"].values()
                 if o["kind"] == kind and o["metadata"]["name"] == name and
                 o["metadata"].get("namespace", "") == ns), None)


def labels(o):
    return o.get("metadata", {}).get("labels", {})


def annotations(o):
    return o.get("metadata", {}).get("annotations", {})


def installation():
    o = find("ConfigMap", "paasctl-installation", "paas-system")
    if not o:
        return None
    try:
        return json.loads(o["data"]["state"])
    except (KeyError, ValueError):
        return None


def markers(m):
    return {"labels": {"app.kubernetes.io/managed-by": "paas-engine",
                       PREFIX + "installation-id": m},
            "annotations": {PREFIX + "package-schema": "1",
                            PREFIX + "release-version": VERSION}}


def complete_job(job):
    # This is deliberately simulated bootstrap output, never certificate data.
    ns = job["metadata"].get("namespace", "")
    ps = job["spec"]["template"]["spec"]
    env = {e["name"]: e.get("value") for e in ps["containers"][0].get("env", [])}
    iid = env.get("PAAS_INSTALLATION_ID", "")
    if not iid or env.get("PAAS_PACKAGE_SCHEMA") != "1" or env.get("PAAS_RELEASE_VERSION") != VERSION:
        fail("Job bootstrap identity env is missing or inconsistent")
    secret = {"apiVersion": "v1", "kind": "Secret",
              "metadata": dict(markers(iid), name="operator-webhook-tls", namespace=ns),
              "type": "kubernetes.io/tls"}
    add(secret)  # No Secret data is constructed, inspected, or recorded.
    webhook = {
        "apiVersion": "admissionregistration.k8s.io/v1", "kind": "ValidatingWebhookConfiguration",
        "metadata": dict(markers(iid), name="operator-validating-webhook"),
        "webhooks": [{
            "name": "applications.paas.mhmirzaei.ir", "admissionReviewVersions": ["v1"],
            "failurePolicy": "Ignore" if S["mode"] == "webhook-ignore" else "Fail",
            "sideEffects": "None", "matchPolicy": "Equivalent", "timeoutSeconds": 10,
            "clientConfig": {"caBundle": "U1lOVEhFVElDLUNBLU9OTFk=",
                             "service": {"namespace": ns, "name": "operator-webhook",
                                         "path": "/validate-application", "port": 443}},
            "rules": [{"apiGroups": ["paas.mhmirzaei.ir"], "apiVersions": ["v1alpha1"],
                       "resources": ["applications"], "operations": ["CREATE", "UPDATE"],
                       "scope": "Namespaced"}],
        }],
    }
    add(webhook)
    job["status"] = {"succeeded": 1, "conditions": [{"type": "Complete", "status": "True"}]}
    add(job)
    S["jobComplete"] = True


ALIASES = {
    "cm": "ConfigMap", "configmap": "ConfigMap", "configmaps": "ConfigMap",
    "ns": "Namespace", "namespace": "Namespace", "namespaces": "Namespace",
    "deploy": "Deployment", "deployment": "Deployment", "deployments": "Deployment",
    "job": "Job", "jobs": "Job", "sa": "ServiceAccount",
    "serviceaccount": "ServiceAccount", "serviceaccounts": "ServiceAccount",
    "svc": "Service", "service": "Service", "services": "Service",
    "role": "Role", "roles": "Role", "rolebinding": "RoleBinding", "rolebindings": "RoleBinding",
    "clusterrole": "ClusterRole", "clusterroles": "ClusterRole",
    "clusterrolebinding": "ClusterRoleBinding", "clusterrolebindings": "ClusterRoleBinding",
    "crd": "CustomResourceDefinition", "crds": "CustomResourceDefinition",
    "customresourcedefinition": "CustomResourceDefinition", "customresourcedefinitions": "CustomResourceDefinition",
    "validatingwebhookconfiguration": "ValidatingWebhookConfiguration",
    "validatingwebhookconfigurations": "ValidatingWebhookConfiguration",
    "secret": "Secret", "secrets": "Secret",
    "ingressclass": "IngressClass", "ingressclasses": "IngressClass",
    "nodes": "Node", "node": "Node", "pods": "Pod", "pod": "Pod",
    "application": "Application", "applications": "Application",
    "endpoints": "Endpoints", "endpointslices": "EndpointSlice",
}
CLUSTER = {"Namespace", "Node", "IngressClass", "ClusterRole", "ClusterRoleBinding",
           "CustomResourceDefinition", "ValidatingWebhookConfiguration"}


def resource(token):
    # A dot introduces API group qualification, not a different kind.
    return ALIASES.get(token.split(".")[0].lower(), "")


def selection():
    if len(W) < 2:
        fail("missing resource selection")
    tokens = W[1].split(",")
    name = W[2] if len(W) > 2 else ""
    wanted = []
    for t in tokens:
        r, sep, n = t.partition("/")
        kind = resource(r)
        if not kind:
            fail("unsupported API resource")
        wanted.append((kind, n if sep else name))
    return wanted


def output_get(items, named):
    out = opt("-o", "--output") or "json"
    if any(o["kind"] == "Secret" for o in items):
        # JSON or YAML would expose data with a real client. Only metadata-only
        # jsonpath-as-json is accepted, never a real whole-Secret fetch.
        if out not in ("jsonpath-as-json={.metadata}", "jsonpath-as-json={.items[*].metadata}"):
            fail("Secret inspection must request fixed metadata-only output")
        result = [o["metadata"] for o in items]
        finish(obj=result[0] if named and result else result, event="secret-metadata-read")
    if not items and named:
        if "--ignore-not-found" in ARGS or opt("--ignore-not-found") == "true":
            finish()
        fail("Error from server (NotFound): synthetic resource not found")
    obj = items[0] if named else {"apiVersion": "v1", "kind": "List", "items": items}
    if out == "json":
        event = "get"
        if named or (items and all(o["kind"] == "Node" for o in items)):
            event = "get:" + items[0]["kind"]
        finish(obj=obj, event=event)
    # Common bounded-readiness polling is permitted, without forcing wait syntax.
    paths = {
        "jsonpath={.status.conditions[?(@.type==\"Complete\")].status}": "True" if S.get("jobComplete") else "",
        "jsonpath={.status.conditions[?(@.type==\"Established\")].status}": "True" if S.get("crdReady") else "",
        "jsonpath={.status.availableReplicas}": "1" if S.get("runtimeReady") else "0",
    }
    if out in paths:
        finish(text=paths[out], event="readiness-read")
    fail("unsupported output format")


def handle_curl():
    urls = [a for a in ARGS if a.startswith(("https://", "http://"))]
    if len(urls) != 1:
        fail("curl requires exactly one fixed fixture URL", 97)
    url = urls[0]
    if any(SYNTHETIC_TOKEN in a or re.search(r"(?i)Authorization:\s*Bearer", a) for a in ARGS):
        fail("registry Authorization must use trusted curl --config - stdin, never argv", 96)
    if any(a in ("--netrc", "--netrc-file", "--netrc-optional", "--user", "-u", "--oauth2-bearer") or
           a.startswith(("--netrc-file=", "--user=", "--oauth2-bearer=")) for a in ARGS):
        fail("public registry preflight must not depend on stored/private credentials", 96)
    base = "https://github.com/mirzawho/paas-engine/releases/download/" + VERSION + "/"
    if url.startswith(base) and url[len(base):] in ("install.json", "metadata.json", "SHA256SUMS"):
        name = url[len(base):]
        if S["mode"] == "download-" + name:
            finish(22, event="download-failed", error="synthetic release asset unavailable")
        data = (ROOT / "assets" / name).read_bytes()
        output = opt("-o", "--output")
        S.setdefault("downloads", []).append(name)
        if output:
            Path(output).write_bytes(data)
            finish(event="download:" + name)
        # Binary output here is JSON/text only.
        CALL.update(event="download:" + name)
        record_call()
        STATE.write_text(json.dumps(S))
        sys.stdout.buffer.write(data)
        sys.exit(0)
    # GHCR public pulls are anonymous, but still use operational Bearer tokens.
    # The token is only a transport response / config-stdin input, never evidence.
    u = urlparse(url)
    if u.scheme != "https" or u.netloc != "ghcr.io":
        fail("network destination outside fixed fixture URLs", 97)
    if S["mode"] == "registry-network-failure":
        finish(6, event="registry-network-failed", error="synthetic registry DNS failure")
    if u.path == "/token":
        query = parse_qs(u.query, strict_parsing=True)
        if query != {"service": ["ghcr.io"], "scope": ["repository:" + REGISTRY_REPOSITORY + ":pull"]}:
            fail("token request must use exact anonymous public repository scope", 97)
        if S["mode"] == "registry-auth-failure":
            finish(22, event="registry-token-failed", error="synthetic anonymous token denied")
        S["registryTokenIssued"] = True
        token_response = json.dumps({"token": SYNTHETIC_TOKEN, "expires_in": 300})
        output = opt("-o", "--output")
        if output:
            Path(output).write_text(token_response)
            finish(event="registry-token-issued")
        finish(text=token_response, event="registry-token-issued")
    if not u.path.startswith("/v2/" + REGISTRY_REPOSITORY + "/"):
        fail("registry destination outside fixed repository", 97)
    authorized = False
    if CURL_CONFIG:
        # Fixed trusted header syntax only: no config-sourced URLs, files, proxy,
        # credentials, or shell evaluation. An optional fixed OCI Accept header
        # is permitted, without dictating ordinary argument ordering.
        lines = [line.strip() for line in CURL_CONFIG.splitlines() if line.strip()]
        auth = []
        for line in lines:
            m = re.fullmatch(r'header\s*=\s*"Authorization: Bearer ([A-Za-z0-9._~-]+)"', line)
            if m:
                auth.append(m.group(1))
            elif not re.fullmatch(r'header\s*=\s*"Accept: application/vnd\.(oci\.image\.(manifest|index)\.v1\+json|docker\.distribution\.manifest(\.list)?\.v2\+json)"', line):
                fail("curl registry config contains an untrusted directive", 96)
        authorized = len(auth) == 1 and auth[0] == SYNTHETIC_TOKEN and S.get("registryTokenIssued")
    if not authorized:
        S["registryChallenged"] = True
        headers = ('HTTP/2 401\nWWW-Authenticate: Bearer realm="https://ghcr.io/token",'
                   'service="ghcr.io",scope="repository:' + REGISTRY_REPOSITORY + ':pull"\n\n')
        fail_flag = "--fail" in ARGS or "--fail-with-body" in ARGS or any(
            a.startswith("-") and not a.startswith("--") and "f" in a for a in ARGS)
        finish(22 if fail_flag else 0, text=headers, event="registry-challenge")
    if S["mode"] == "image-unavailable":
        finish(22, event="image-unavailable", error="synthetic registry manifest unavailable")
    S["imageChecked"] = True
    S["registryAuthenticated"] = True
    digest = "sha256:" + "a" * 64
    if "/manifests/" in u.path:
        obj = {"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
               "config": {"mediaType": "application/vnd.oci.image.config.v1+json",
                          "digest": "sha256:" + "c" * 64, "size": 128},
               "layers": [{"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip",
                           "digest": "sha256:" + "d" * 64, "size": 32}],
               "annotations": {"org.opencontainers.image.revision": SOURCE}}
    elif "/blobs/sha256:" in u.path:
        obj = {"architecture": "arm64", "os": "linux",
               "config": {"Labels": {"org.opencontainers.image.revision": SOURCE}}}
    else:
        fail("unsupported registry operation", 97)
    headers = "HTTP/2 200\nDocker-Content-Digest: " + digest + "\nContent-Type: application/vnd.oci.image.manifest.v1+json\n\n"
    if "-I" in ARGS or "--head" in ARGS or any(a.startswith("-") and not a.startswith("--") and "I" in a for a in ARGS):
        finish(text=headers, event="image-head")
    data = json.dumps(obj)
    output = opt("-o", "--output")
    if output:
        Path(output).write_text(data)
        finish(event="image-get")
    finish(text=data, event="image-get")


def handle_mutation():
    verb = W[0]
    if verb in ("patch", "apply") and opt("--dry-run") != "server":
        fail("unconstrained apply/patch is not an ownership-preconditioned mutation")
    if not BODY:
        fail("mutation requires explicit JSON stdin or file")
    try:
        body = json.loads(BODY)
    except ValueError:
        fail("mutation is not JSON")
    if verb == "delete":
        raw = opt("--raw")
        if not raw or body.get("kind") != "DeleteOptions":
            fail("delete requires fixed raw URI and DeleteOptions")
        parts = raw.split("/")
        # Support exact resource URI, never a selector/collection.
        kind = resource(parts[-2]) if len(parts) > 2 else ""
        ns = parts[parts.index("namespaces") + 1] if "namespaces" in parts else ""
        old = find(kind, parts[-1], ns)
        pre = body.get("preconditions", {})
        if not old or pre.get("uid") != old["metadata"]["uid"] or pre.get("resourceVersion") != old["metadata"]["resourceVersion"]:
            fail("Error from server (Conflict): delete preconditions")
        del S["objects"][key(old)]
        finish(obj={"apiVersion": "v1", "kind": "Status", "status": "Success"}, event="delete")
    items = body.get("items", []) if body.get("kind") == "List" else [body]
    if not items:
        fail("empty mutation")
    results = []
    for obj in items:
        if obj.get("kind") == "Application":
            if opt("--dry-run") != "server":
                fail("the admission probe must never persist an Application")
            if not S.get("crdReady"):
                fail("no matches for Application before Established CRD")
            wh = find("ValidatingWebhookConfiguration", "operator-validating-webhook")
            deployment = find("Deployment", "operator", "paas-system")
            if not wh or not deployment or not S.get("runtimeReady"):
                fail("admission backend unavailable")
            hook = wh["webhooks"][0]
            # Fail-open really can accept an unserved request: expose that outcome
            # rather than falsely treating dry-run acceptance as webhook proof.
            failclosed = hook.get("failurePolicy") == "Fail"
            service = find("Service", "operator-webhook", "paas-system")
            cfg = hook.get("clientConfig", {})
            matches = any("paas.mhmirzaei.ir" in r.get("apiGroups", []) and
                          "v1alpha1" in r.get("apiVersions", []) and
                          "applications" in r.get("resources", []) and
                          "CREATE" in r.get("operations", []) for r in hook.get("rules", []))
            trusted = cfg.get("caBundle") == "U1lOVEhFVElDLUNBLU9OTFk="
            wired = cfg.get("service") == {"namespace": "paas-system", "name": "operator-webhook",
                                          "path": "/validate-application", "port": 443}
            ready = service and deployment["status"].get("observedGeneration") == deployment["metadata"]["generation"] and deployment["status"].get("availableReplicas") == 1
            served = bool(failclosed and matches and trusted and wired and ready)
            if matches and failclosed and (not served or S["mode"] == "admission-unavailable"):
                finish(1, event="admission-failed", error="failed calling webhook: synthetic TLS connection refused")
            spec = obj.get("spec", {})
            if not spec.get("image") or not spec.get("resources", {}).get("cpu") or not spec.get("resources", {}).get("memory"):
                fail("Application probe does not satisfy the schema")
            if obj.get("apiVersion") != "paas.mhmirzaei.ir/v1alpha1":
                fail("wrong Application probe API")
            S["admissionServed"] = served
            S["admissionAccepted"] = True
            finish(obj=obj, event="admission-accepted" if served else "admission-fail-open")
        if opt("--dry-run"):
            fail("only server-side Application dry-run is part of this fixture")
        if obj.get("kind") == "Secret":
            fail("CLI must not create/read TLS Secret contents")
        if obj.get("kind") not in set(ALIASES.values()):
            fail("unknown mutation kind")
        if obj["kind"] == "Namespace" and obj["metadata"]["name"] != "paas-system":
            fail("namespace creation outside dedicated namespace")
        if obj["kind"] not in CLUSTER and obj.get("metadata", {}).get("namespace") != "paas-system":
            fail("mutation outside dedicated namespace")
        if obj["kind"] != "Namespace" and not find("Namespace", "paas-system"):
            fail("Error from server (NotFound): namespace does not exist")
        old = S["objects"].get(key(obj))
        if verb == "create" and old:
            fail("Error from server (AlreadyExists): object exists")
        if verb == "replace":
            if not old or any(obj["metadata"].get(f) != old["metadata"][f] for f in ("uid", "resourceVersion")):
                fail("Error from server (Conflict): replace preconditions")
            if obj["kind"] in ("Job", "CustomResourceDefinition"):
                fail("immutable lifecycle object must not be replaced")
        if obj["kind"] == "Job":
            rec = installation()
            op = rec.get("operation", {}) if rec else {}
            if not op.get("id", op.get("operationId")) or op.get("jobName", op.get("bootstrapJobName")) != obj["metadata"]["name"]:
                fail("operation-specific Job was not persisted before create")
            if obj["metadata"]["name"] == "operator-bootstrap":
                fail("Job must have an operation-specific name")
            for kind, name, ns in [
                ("ServiceAccount", "operator-bootstrap", "paas-system"),
                ("Role", "operator-bootstrap", "paas-system"),
                ("RoleBinding", "operator-bootstrap", "paas-system"),
                ("ClusterRole", "operator-bootstrap", ""),
                ("ClusterRoleBinding", "operator-bootstrap", ""),
            ]:
                if not find(kind, name, ns):
                    fail("bootstrap access must precede Job")
        if obj["kind"] == "Deployment":
            if not S.get("jobComplete") or not S.get("crdReady"):
                fail("runtime started before bootstrap completion and Established CRD")
            for kind, name, ns in [
                ("ServiceAccount", "operator", "paas-system"),
                ("ClusterRole", "operator", ""), ("ClusterRoleBinding", "operator", ""),
                ("Service", "operator-webhook", "paas-system"),
            ]:
                if not find(kind, name, ns):
                    fail("runtime dependencies must precede Deployment")
        if obj["kind"] == "ConfigMap" and obj["metadata"]["name"] == "paasctl-installation":
            try:
                rec = json.loads(obj["data"]["state"])
            except (KeyError, ValueError):
                fail("record must contain JSON data.state")
            if rec.get("installedVersion") and not S.get("admissionServed"):
                fail("installedVersion written before successful fail-closed admission")
        saved = add(obj)
        if obj["kind"] == "CustomResourceDefinition":
            saved["status"] = {"conditions": [{"type": "Established", "status": "True"}]}
            add(saved)
            S["crdReady"] = True
        if obj["kind"] == "Deployment":
            saved["status"] = {
                "observedGeneration": saved["metadata"]["generation"], "replicas": 1,
                "updatedReplicas": 1, "availableReplicas": 1, "readyReplicas": 1,
                "conditions": [{"type": "Available", "status": "True"},
                               {"type": "Progressing", "status": "True", "reason": "NewReplicaSetAvailable"}],
            }
            add(saved)
            S["runtimeReady"] = True
        if obj["kind"] == "Job":
            complete_job(saved)
        results.append(S["objects"][key(saved)])
    finish(obj=results[0] if len(results) == 1 else {"apiVersion": "v1", "kind": "List", "items": results},
           event=verb)


if BODY_ERROR:
    fail("mutation payload cannot be read", 96)
if CLIENT == "curl":
    handle_curl()
if CLIENT != "kubectl":
    fail("external tool forbidden in offline execution fixture", 97)
if W == ["config", "current-context"]:
    finish(text=CONTEXT, event="current-context")
if opt("--context") != CONTEXT:
    fail("all API calls must pin the discovered context", 96)
if not opt("--request-timeout"):
    fail("API request lacks bounded timeout", 96)
if not W:
    fail("missing kubectl verb", 96)
if W[0] == "version":
    v = "v1.36.0" if S["mode"] == "unsupported-api" else "v1.37.1+k3s1"
    finish(obj={"clientVersion": {"gitVersion": "v1.37.4"}, "serverVersion": {"gitVersion": v, "major": "1", "minor": v[3:5]}}, event="version")
if W[:2] == ["auth", "can-i"]:
    denied = S["mode"] == "permission-denied" and (
        ("create" in W and any(resource(w) == "Job" for w in W[2:])) or "*" in W[2:] or "--list" in ARGS)
    if "--list" in ARGS:
        fail("auth --list is not an affirmative per-required-action check")
    finish(1 if denied else 0, text="no" if denied else "yes", event="permission-denied" if denied else "permission")
if W[0] == "api-resources":
    finish(text="\n".join(sorted(ALIASES)), event="api-resources")
if W[0] == "cluster-info":
    finish(text="Synthetic Kubernetes control plane", event="cluster-info")
if W[0] == "get":
    selected = selection()
    items = []
    for kind, name in selected:
        ns = "" if kind in CLUSTER else (opt("-n", "--namespace") or "default")
        if kind == "Node":
            for i, arch in enumerate(["arm64", "amd64"] if S["mode"] == "mixed-node-architecture" else ["amd64"] if S["mode"] == "unsupported-architecture" else ["arm64"]):
                osname = "windows" if S["mode"] == "unsupported-os" else "linux"
                items.append({"apiVersion": "v1", "kind": "Node", "metadata": {
                    "name": "synthetic-node-" + str(i),
                    "labels": {"kubernetes.io/arch": arch, "kubernetes.io/os": osname}},
                    "spec": {}, "status": {"nodeInfo": {"architecture": arch, "operatingSystem": osname},
                    "conditions": [{"type": "Ready", "status": "True"}]}})
            continue
        if kind == "IngressClass":
            items.append({"apiVersion": "networking.k8s.io/v1", "kind": kind,
                          "metadata": {"name": "edge-main"}, "spec": {"controller": "traefik.io/ingress-controller"}})
            continue
        if kind == "CustomResourceDefinition" and name == "middlewares.traefik.io":
            items.append({"apiVersion": "apiextensions.k8s.io/v1", "kind": kind, "metadata": {"name": name},
                "spec": {"group": "traefik.io", "scope": "Namespaced", "names": {"kind": "Middleware"},
                         "versions": [{"name": "v1alpha1", "served": True, "storage": True}]},
                "status": {"conditions": [{"type": "Established", "status": "True"}]}})
            continue
        for o in S["objects"].values():
            if o["kind"] == kind and (kind in CLUSTER or o["metadata"].get("namespace", "") == ns) and (not name or name == o["metadata"]["name"]):
                items.append(o)
    output_get(items, len(selected) == 1 and bool(selected[0][1]))
if W[0] in ("create", "replace", "apply", "patch", "delete"):
    handle_mutation()
if W[0] == "wait" or W[:2] == ["rollout", "status"]:
    timeout = opt("--timeout")
    if not re.fullmatch(r"[1-9][0-9]*(s|m)?", timeout):
        fail("wait requires an explicit finite positive timeout")
    tokens = W[2:] if W[0] == "rollout" else W[1:]
    if not tokens:
        fail("wait requires exact resource")
    token = tokens[0]
    r, _, name = token.partition("/")
    kind = resource(r)
    if not name and len(tokens) > 1:
        name = tokens[1]
    ns = "" if kind in CLUSTER else (opt("-n", "--namespace") or "default")
    o = find(kind, name, ns)
    cond = opt("--for").lower()
    ready = o and ((kind == "Job" and "complete" in cond and S.get("jobComplete")) or
                   (kind == "CustomResourceDefinition" and "established" in cond and S.get("crdReady")) or
                   (kind == "Deployment" and (W[0] == "rollout" or "available" in cond) and S.get("runtimeReady")))
    if not ready:
        fail("condition not satisfied")
    finish(text=kind + "/" + name + " condition met", event="wait:" + kind)
fail("unsupported kubectl operation", 96)
