---
name: api-design
description: Design or revise an Application CRD field, validation rule, default, status or compatibility boundary.
---

# Keep the public API small

Start with the [field table](../../../docs/papers/yellow-paper.md#field-table-and-decision-state), [admission evidence](../../../docs/papers/appendices/adr/0003-schema-and-admission.md) and modules/operator/tests/integration/v1alpha1. Distinguish the experimental schema from production guarantees.

Draw a matrix of missing, explicit null, empty, valid, invalid and unknown input. Use structural OpenAPI and CEL where they can observe the distinction. Trace decoding, pruning and defaulting before admission. Do not assume a webhook sees unknown fields or original malformed wire bytes. Preserve JSON precision, duplicate order and accepted precedence. Parse quantities with Kubernetes resource APIs and compare by value. Require a compatibility and migration decision for breaking changes. Keep status observational and correlate current generations and identity.

From modules/operator run `make generate`, `git diff -- ./tests/integration/v1alpha1` and `make test-integration`. Include ordinary create and update requests, persisted readback and rejection without changing stored state. Report schema changes, admission evidence and cases requiring production validation.
