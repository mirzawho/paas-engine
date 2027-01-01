# ADR 0003 — Application schema and admission

**Status** Experimental evidence from Kubernetes 1.37.0. The [Yellow Paper](../../yellow-paper.md) distinguishes the accepted contract from these observations. The [dependencies](../dependencies.md) and [integration tests at the evaluation revision](https://github.com/mirzawho/paas-engine/blob/dab50685b751a02926def0c9a1fc71be88e78d32d86921aef83a54fd25298030/modules/operator/tests/integration/schema_spike_test.go) document the experiment.

## Representation

The experiment used a structural schema with atomic lists for `env` and `envFrom`. Preserve the original JSON for environment values. The previous experiment included an inline classifier. The revised schema excludes it and the admission test rejects its presence. Decode the wire data with number preservation and explicit field presence. A plain pointer cannot distinguish an absent value from JSON null. The generator's JSON type is useful for describing opaque data, but its zero value alone cannot represent that distinction.

The test uses ordinary JSON requests without strict field validation. Create, get, update and a second get preserved the omitted value, explicit null, empty string, booleans, ordered duplicate names, ordered sources and the integer `9007199254740993` in both direct and nested values. Structured JSON with escaped NUL survived the round trip. This covers the tested inputs, not arbitrary-precision decimals, every client encoding or a typed controller implementation.

The [earlier experiment](https://github.com/mirzawho/paas-engine/blob/7648f22201db47f85076fd03c66360f848ef0b720c9944647f7458f9266105b1/docs/papers/appendices/adr/0003-schema-and-admission.md) covered the former flat resource shape and classifier. The revised experiment exercises separate requests and limits with the four required quantities and request floors. It accepts equal and unequal pairs and rejects invalid quantities, inverted pairs and obsolete inputs. These are API results only.

## Admission

| Check | Observed behavior |
| --- | --- |
| Required image and resource fields, string quantities, integer port bounds, positive replicas, path prefix, boolean overwrite | OpenAPI rejected invalid creates and updates. |
| Domain and probe dependencies on port, exactly one source per reference | CEL rejected invalid combinations. |
| Explicit nulls and unknown fields | The initial schema silently pruned `port: null`, `overwrite: null` and a nested unknown probe field. Preserving unknown fields at the root and on each relevant object and retaining nullable inputs let the admission handler inspect them. |
| Malformed image, resource grammar, request minima and inverted pairs, removed inline classifier, direct NUL, invalid environment keys, unknown root fields and unknown or case-mismatched spec fields | The test webhook rejected the requests before persistence. Invalid updates preserved the original spec and generation. |
| ConfigMap keys | A real create and the Application handler agreed on the sample names. Leading digits, dots, underscores and hyphens were valid. A lone dot, a double-dot prefix, spaces, equals signs, non-ASCII and keys longer than 253 bytes were invalid. The relaxed environment-name validator accepts a leading digit. |
| Optional Certificate types | A manager and client started and read a namespace with Certificate types registered and no cert-manager API installed. |

Use OpenAPI and CEL for structural and cross-field constraints. Opaque JSON is unavailable to CEL for the required inspection. The [test webhook](https://github.com/mirzawho/paas-engine/blob/dab50685b751a02926def0c9a1fc71be88e78d32d86921aef83a54fd25298030/modules/operator/tests/integration/admission_test.go) demonstrates strict spec decoding, explicit-null checks and semantic validation. Preserving unknown input is necessary for inspection, but cannot reject it by itself. A webhook cannot recover fields pruned earlier.

The accepted production admission path requires a trusted serving certificate, registration after the endpoint is ready, bounded fail-closed behavior, certificate renewal, availability during upgrades and safe webhook removal before shutting down the service. This test uses a local TLS listener and disposable trust configuration. It does not install a production webhook.

The experiment rejected zero under the positive-only schema. The [revised replica contract](../../yellow-paper.md#replicas-and-scaling) requires zero, defaulting only on omission, and separate validation of full Application and Scale writes. The [admission requirements](../../yellow-paper.md#baseline-admission-installation) account for inputs normalized before validation.

## Native scale probe

A separate disposable Kubernetes 1.37.0 API server used a minimal namespaced Application CRD with status and scale. Its replica field was a nullable integer with bounds 0 through 2147483647 and default 1. A loopback TLS validating webhook recorded the delivered object and rejected explicit null counts. Each update started with two replicas. The probe read back the stored count and generation after each request.

| JSON request | Observed result |
| --- | --- |
| Application create or PUT with `.spec.replicas` omitted | Stored one replica. |
| Application PUT with `.spec.replicas` set to `0` | Stored zero. |
| Application PUT with `.spec.replicas` set to `null` | Rejected. Count and generation stayed unchanged. |
| Application merge PATCH with `.spec.replicas` set to `null` | Removed the field and defaulted to one. |
| Scale PUT with `.spec.replicas` omitted (`{"spec":{}}`), set to `null` (`{"spec":{"replicas":null}}`) or set to `0` (`{"spec":{"replicas":0}}`) | Each delivered an `autoscaling/v1` Scale with the same typed zero and `spec.replicas` omitted in the webhook JSON. Each stored zero and advanced generation by one. |
| Scale merge PATCH with `{"spec":{"replicas":null}}` | Stored zero and advanced generation by one. |
| Scale PUT with `.spec.replicas` set to a negative count, fraction, string, boolean or overflow | Rejected. Count and generation stayed unchanged. |

The [Kubernetes 1.37.0 Scale type](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/api/autoscaling/v1/types.go#L129-L137) uses an `int32` with `omitempty`. The [scale update path](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiextensions-apiserver/pkg/registry/customresource/etcd.go#L286-L338) copies that value into the parent. These observations apply only to the tested requests and server. The synthetic CRD and webhook provide no evidence of the replacement Operator, its RBAC or workload behavior. The [Scale integration tests](../../../../modules/operator/tests/integration/scale_test.go) repeat these requests against the generated schema and actual admission handler.

## Limits

The following limits describe the original schema experiment. The [historical S02 workload tests](../../yellow-paper.md#scope-and-validation-limits) exercised the earlier installed baseline separately.

The wire test sent invalid UTF-8 directly in a JSON string. The API server replaced the invalid byte with U+FFFD before admission. The handler rejects malformed UTF-8 when it receives it and rejects NUL in direct environment text. It cannot distinguish an upstream replacement character from a literal one. Strict rejection of malformed transport bytes requires a boundary before Kubernetes decoding. Do not silently reject valid U+FFFD text. Preserve the final text requirement and report this transport limitation.

The experiment covers the fields present in the generated schema. It did not test the earlier protected lifecycle, native scaling, their authorization boundaries or workload stopping and starting. The [lifecycle validation matrix](../../yellow-paper.md#required-lifecycle-validation) separates future API tests from cluster evidence. It does not establish rejection of all unknown metadata or malformed wire encodings. The full example is projected onto those fields for testing by omitting strategy and registrySecret. Registry credentials, strategy, runtime environment resolution, shared-source authorization, workload readiness and lifecycle behavior require separate implementation and tests. The disposable server has no kubelet or controller manager. It provides no evidence of Pod execution, garbage collection, traffic, certificate issuance or production availability.
