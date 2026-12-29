# Protected admission

The Service targets the Operator at port 9443 and selects Pods labeled `app.kubernetes.io/name=paas-engine-operator`. Use the manager and installation bundle to deploy it. Never install a standalone CRD as a usable API.

Supply a protected mount containing `tls.crt`, `tls.key` and `ca.crt`. Issue the serving certificate for `paas-engine-webhook.paas-engine-system.svc`. The installation supplies these files. Keep the private key out of manifests and source control. The serving path does not require cert-manager.

1. Withhold writer access. Install the CRDs, RBAC, Service and trusted serving files. Construct the manager server with `webhook.NewServer` and its uncached reader. Include the returned TLS check in readiness.
2. Wait for the protected server to be ready and reachable from the API server. Build the validating configuration with `webhook.Registration` using the public CA bundle. Register it only after readiness. Verify fail-closed admission and actual permissions before enabling writes or reconciliation.
3. For rotation, extend the trust bundle at the endpoint and in the validating configuration before replacing the serving pair. Verify the replacement certificate and admission before retiring the old trust. Keep admission available through upgrades.
4. Quiesce and revoke writers before removing the webhook. Unregister it before removing its backend. Restore and verify enforcement before restoring access.

The integration tests exercise the registration against a disposable API server with loopback routing. The manager, least-privilege RBAC and bundle tasks must verify the installed path separately.
