"""Validate a generated installation inventory before image selection."""

import json
import sys
from pathlib import Path

import yaml

NS = "paas-engine-system"
MANAGER = "paas-engine-operator"
WEBHOOK = "paas-engine-webhook"
GROUP = "paas.mhmirzaei.ir"
CONFIG = Path(__file__).resolve().parents[2] / "modules/operator/config"


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def check_schema(crd):
    spec = crd["spec"]
    require(spec["scope"] == "Namespaced" and spec["group"] == GROUP and
            spec["names"]["kind"] == "Application" and spec["names"]["plural"] == "applications",
            "Expected a namespaced Application")
    version, = spec["versions"]
    require(version["name"] == "v1alpha1" and version["served"] and version["storage"] and
            version["subresources"] == {"status": {}, "scale": {
                "specReplicasPath": ".spec.replicas", "statusReplicasPath": ".status.replicas"}},
            "Unexpected Application subresources")
    fields = version["schema"]["openAPIV3Schema"]["properties"]
    desired = fields["spec"]
    observed = fields["status"]["properties"]
    require(set(desired["properties"]) == {"image", "resources", "port", "probe", "replicas"} and
            set(observed) == {"observedGeneration", "conditions", "replicas"},
            "Unexpected Application fields")
    replicas = desired["properties"]["replicas"]
    # Preserve null for admission. Only absence defaults to one.
    require(type(replicas["default"]) is int and "replicas" not in desired["required"] and replicas["nullable"] is True and
            replicas["type"] == "integer" and replicas["format"] == "int32" and
            replicas["default"] == 1 and replicas["minimum"] == 0 and replicas["maximum"] == 2147483647 and
            observed["replicas"]["type"] == "integer" and observed["replicas"]["format"] == "int32" and
            observed["replicas"]["minimum"] == 0, "Unexpected replica schema")


def check_roles(resources):
    read = ["get", "list", "watch"]
    manage = ["create", "delete", "get", "list", "patch", "update", "watch"]
    permissions = {
        MANAGER: {
            ("", "pods"): read, ("", "services"): manage,
            ("apps", "deployments"): manage, ("apps", "replicasets"): read,
            (GROUP, "applications"): read, (GROUP, "applications/status"): ["get", "patch", "update"],
            ("admissionregistration.k8s.io", "validatingwebhookconfigurations"): ["get"],
        },
        MANAGER + "-system": {("coordination.k8s.io", "leases"): ["create", "get", "update"]},
    }
    for name, expected in permissions.items():
        rules = resources["ClusterRole", name]["rules"]
        require(len(rules) == len(expected), "Unexpected RBAC rule count")
        for rule in rules:
            group, = rule["apiGroups"]
            resource, = rule["resources"]
            verbs = expected.pop((group, resource), None)
            names = {"resourceNames": [WEBHOOK]} if resource == "validatingwebhookconfigurations" else {}
            require(verbs is not None and rule == {
                "apiGroups": [group], "resources": [resource], "verbs": verbs, **names},
                "Unexpected manager permissions")


def check_manager(resources):
    deployment = resources["Deployment", MANAGER]["spec"]
    pod = deployment["template"]["spec"]
    container, = pod["containers"]
    require(deployment["replicas"] == 1 and pod["serviceAccountName"] == MANAGER and
            container["name"] == "manager" and container["image"] == "ghcr.io/mirzawho/paas-engine-operator:unconfigured" and
            container["imagePullPolicy"] == "IfNotPresent" and container["command"] == ["/manager"] and
            container["args"] == ["--admission-cert-dir=/var/run/paas-engine/admission", "--leader-elect=true",
                                  f"--leader-election-namespace={NS}"] and
            pod["securityContext"] == {"runAsNonRoot": True, "runAsUser": 65532, "runAsGroup": 65532,
                                       "seccompProfile": {"type": "RuntimeDefault"}} and
            container["securityContext"] == {"allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True,
                                            "capabilities": {"drop": ["ALL"]}} and
            pod["volumes"] == [{"name": "admission", "secret": {"secretName": "paas-engine-webhook-tls"}}] and
            container["volumeMounts"] == [{"name": "admission", "mountPath": "/var/run/paas-engine/admission",
                                           "readOnly": True}] and "initContainers" not in pod,
            "Unexpected manager configuration")
    service = resources["Service", WEBHOOK]["spec"]
    require(service["publishNotReadyAddresses"] and service["selector"] == deployment["selector"]["matchLabels"] and
            service["ports"] == [{"name": "https", "port": 443, "targetPort": 9443}], "Unsafe admission Service")
    template = resources["ConfigMap", "paas-engine-admission"]
    require(set(template["data"]) == {"registration.json"} and "binaryData" not in template,
            "Unexpected admission data")
    policy = json.loads(template["data"]["registration.json"])
    rule, = policy["webhooks"]
    require(policy == json.loads((CONFIG / "webhook/registration.json").read_text()) and
            rule["failurePolicy"] == "Fail" and rule["sideEffects"] == "None" and rule["timeoutSeconds"] == 5 and
            rule["clientConfig"] == {"service": {"name": WEBHOOK, "namespace": NS, "port": 443, "path": "/validate"}} and
            "namespaceSelector" not in rule and "objectSelector" not in rule and "matchConditions" not in rule and
            rule["rules"] == [
                {"operations": operations, "apiGroups": [GROUP], "apiVersions": ["v1alpha1"],
                 "resources": [resource], "scope": "Namespaced"}
                for resource, operations in [("applications", ["CREATE", "UPDATE"]), ("applications/scale", ["UPDATE"])]
            ], "Unsafe admission policy")


def validate(path):
    sources = [
        "default/namespace.yaml", "rbac/service_account.yaml", f"crd/bases/{GROUP}_applications.yaml",
        "rbac/role.yaml", "rbac/system/role.yaml", "rbac/role_binding.yaml", "webhook/service.yaml",
    ]
    expected = {}
    for source in sources:
        for obj in yaml.safe_load_all((CONFIG / source).read_text()):
            expected[obj["kind"], obj["metadata"]["name"]] = obj
    expected["ConfigMap", "paas-engine-admission"] = {
        "apiVersion": "v1", "kind": "ConfigMap",
        "metadata": {"name": "paas-engine-admission", "namespace": NS},
        "data": {"registration.json": (CONFIG / "webhook/registration.json").read_text()},
    }
    manager = yaml.safe_load((CONFIG / "manager/manager.yaml").read_text())
    # Kustomize replaces only the manager arguments to enable leader election.
    manager["spec"]["template"]["spec"]["containers"][0]["args"] = [
        "--admission-cert-dir=/var/run/paas-engine/admission", "--leader-elect=true",
        f"--leader-election-namespace={NS}",
    ]
    expected["Deployment", MANAGER] = manager
    objects = list(yaml.safe_load_all(path.read_text()))
    resources = {(obj["kind"], obj["metadata"]["name"]): obj for obj in objects}
    require(len(objects) == len(resources) == 10 and resources.keys() == expected.keys(),
            "Unexpected or duplicate installation resources")
    for (kind, name), obj in resources.items():
        require(json.dumps(obj, sort_keys=True) == json.dumps(expected[kind, name], sort_keys=True),
                f"Unexpected content for {kind}/{name}")
        namespace = NS if kind in {"ServiceAccount", "RoleBinding", "Deployment", "Service", "ConfigMap"} else None
        require(obj["metadata"].get("namespace") == namespace, f"Incorrect namespace for {kind}/{name}")
        if kind in {"RoleBinding", "ClusterRoleBinding"}:
            require(obj["subjects"] == [{"kind": "ServiceAccount", "name": MANAGER, "namespace": NS}] and
                    obj["roleRef"] == {"apiGroup": "rbac.authorization.k8s.io", "kind": "ClusterRole", "name": name},
                    "Incorrect binding")
        print(f"{kind}/{name}")
    check_schema(resources["CustomResourceDefinition", f"applications.{GROUP}"])
    check_roles(resources)
    check_manager(resources)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("Expected a rendered manifest path")
    validate(Path(sys.argv[1]))
