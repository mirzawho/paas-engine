# Operator installation security

The checked-in manager and RBAC components are inputs to a future installation
bundle; they are not a complete installation. The manager runs as UID and GID
65532, with a read-only root filesystem, no privilege escalation or added
capabilities, and the runtime default seccomp profile. It uses no writable
runtime directory. Its admission certificate Secret and the projected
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
