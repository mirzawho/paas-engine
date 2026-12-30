# Operator installation security

The checked-in manager and RBAC components are inputs to a future installation
bundle; they are not a complete installation. The manager runs as UID and GID
65532, with a read-only root filesystem, no privilege escalation or added
capabilities, and the runtime default seccomp profile. It uses no writable
runtime directory. The only configured file path is the admission certificate
directory. The manager reads the CA and serving files there. It exposes no
writable path setting. The disposable fixture checks a missing certificate
directory fails at startup and verifies the installed Pod has no writable
mounts. Its admission certificate Secret and the projected
ServiceAccount credentials are mounted read-only. The manager needs its own
ServiceAccount token for Kubernetes API access; workload token policy is
separate. Protect the admission Secret and do not copy credentials into logs or
support artifacts.

The manager serves health and readiness on Pod port 8081, and admission TLS on
port 9443 via the webhook ClusterIP Service. Restrict network access to these
internal endpoints using the cluster's network controls; the manifest does not
itself provide network isolation. Metrics and profiling listeners are disabled
in the baseline. Future metrics must use authenticated HTTPS and an authorized
reader. There is no supported diagnostic listener in this baseline.

The initial manager requests are 100m CPU and 128 MiB memory, with limits of
500m CPU and 256 MiB memory. The termination grace period is 40 seconds, above
the default 30-second manager shutdown timeout. These are conservative starting
values, not capacity or availability guarantees; revise them using load-test
evidence. The values are independent of workload resource quantities.

The disposable cluster checks the API server's active Application and control
watches immediately before scaling the manager to zero. It requires a clean
shutdown message and a decrease in each active count after termination. The
counts include other Kubernetes controllers, so the fixture compares them
with the pre-start baseline and does not require the entire cluster to stop
watching these objects. This uses the fixture's
administrative access to API server metrics. The Operator does not require
metrics access or expose a metrics listener for this check.
