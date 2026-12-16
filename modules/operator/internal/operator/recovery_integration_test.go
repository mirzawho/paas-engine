//go:build integration

package operator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

var recoveryManagerTestSequence atomic.Uint64

// TestRecoverManagedResourcesThroughAPIEventsAndRestart uses production Manager
// events only. An isolated API has no workload controllers or real GC, so this
// test makes no process, HTTP, rollout-time or garbage-collection claim.
func TestRecoverManagedResourcesThroughAPIEventsAndRestart(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run make test-integration")
	}
	environment := &envtest.Environment{
		CRDDirectoryPaths: []string{filepath.Join("..", "..", "config", "crd", "bases")}, ErrorIfCRDPathMissing: true,
		WebhookInstallOptions: envtest.WebhookInstallOptions{Paths: []string{filepath.Join("..", "..", "config", "webhook")}},
	}
	cfg, err := environment.Start()
	if err != nil {
		t.Fatal("isolated recovery API server setup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated recovery API server shutdown failed")
		}
	})
	cfg.Timeout = 15 * time.Second
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{paasv1alpha1.AddToScheme, corev1.AddToScheme, appsv1.AddToScheme, networkingv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	admin, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("recovery admin client setup failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const namespace = "recovery-example"
	if err := admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}); err != nil {
		t.Fatalf("synthetic namespace Create failed (%T)", err)
	}
	wait := func(t *testing.T, label string, condition func() bool) {
		t.Helper()
		deadline := time.NewTimer(15 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			if condition() {
				return
			}
			select {
			case <-deadline.C:
				t.Fatalf("timed out waiting for %s", label)
			case <-tick.C:
			}
		}
	}
	serving := environment.WebhookInstallOptions
	config := Config{Namespaces: []string{namespace}, IngressClassName: "test-class", CertDir: serving.LocalServingCertDir, WebhookPort: serving.LocalServingPort, HealthAddress: "0"}
	var stopManager func() error
	t.Cleanup(func() {
		if stopManager != nil {
			if err := stopManager(); err != nil {
				t.Error(err)
			}
		}
	})
	startManager := func(t *testing.T) {
		t.Helper()
		instance := config
		instance.ControllerName = fmt.Sprintf("recovery-fixture-%d", recoveryManagerTestSequence.Add(1))
		operator, err := NewManager(cfg, instance)
		if err != nil {
			if strings.Contains(err.Error(), "controller with name") && strings.Contains(err.Error(), "already exists") {
				t.Fatal("recovery Manager construction blocked by duplicate in-process controller-name registration")
			}
			t.Fatalf("recovery Manager construction failed (%T)", err)
		}
		managerContext, managerCancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		stopped := false
		stopManager = func() error {
			if stopped {
				return nil
			}
			stopped = true
			managerCancel()
			select {
			case err := <-done:
				if err != nil {
					return errors.New("recovery Manager shutdown returned an error")
				}
				return nil
			case <-time.After(10 * time.Second):
				return errors.New("recovery Manager did not stop")
			}
		}
		go func() { done <- operator.Start(managerContext) }()
		ready := operator.GetWebhookServer().StartedChecker()
		wait(t, "production admission readiness", func() bool { return ready(nil) == nil })
	}
	startManager(t)
	base := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "shared-base", Namespace: namespace, Labels: map[string]string{"example.test/shared": "preserve"}, Annotations: map[string]string{"example.test/note": "preserve"}}, Data: map[string]string{"APP_MODE": "old", "SHARED": "base"}}
	if err := admin.Create(ctx, base); err != nil {
		t.Fatalf("base fixture Create failed (%T)", err)
	}
	otherLabels := map[string]string{"example.test/consumer": "other"}
	replicas := int32(1)
	other := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "other-consumer", Namespace: namespace}, Spec: appsv1.DeploymentSpec{Replicas: &replicas, Selector: &metav1.LabelSelector{MatchLabels: otherLabels}, Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: otherLabels}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "other", Image: "nginx:latest", EnvFrom: []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: base.Name}}}}}}}}}}
	if err := admin.Create(ctx, other); err != nil {
		t.Fatalf("other consumer Create failed (%T)", err)
	}
	var otherBefore appsv1.Deployment
	if err := admin.Get(ctx, client.ObjectKeyFromObject(other), &otherBefore); err != nil {
		t.Fatal("other consumer Get failed")
	}
	port := int32(80)
	domain := "app.example.test"
	application := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{Name: "recovery-app", Namespace: namespace}, Spec: paasv1alpha1.ApplicationSpec{Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}, Port: &port, Domain: &domain, BaseEnv: &paasv1alpha1.BaseEnvSource{Kind: "ConfigMap", Name: base.Name}}}
	if err := json.Unmarshal([]byte(`[{"name":"APP_MODE","value":"new-mode","overwrite":false},{"name":"PUBLIC","value":"v1"},{"name":"TOKEN","value":"synthetic-secret-fixture","secret":true}]`), &application.Spec.Env); err != nil {
		t.Fatal(err)
	}
	if err := admin.Create(ctx, application); err != nil {
		t.Fatalf("Application Create through admission failed (%T)", err)
	}
	originalGeneration := application.Generation
	type resources struct {
		deployment *appsv1.Deployment
		service    *corev1.Service
		ingress    *networkingv1.Ingress
		configMap  *corev1.ConfigMap
		secret     *corev1.Secret
	}
	snapshot := func(t *testing.T) (resources, bool) {
		result := resources{}
		var deployments appsv1.DeploymentList
		var services corev1.ServiceList
		var ingresses networkingv1.IngressList
		if admin.List(ctx, &deployments, client.InNamespace(namespace)) != nil || admin.List(ctx, &services, client.InNamespace(namespace)) != nil || admin.List(ctx, &ingresses, client.InNamespace(namespace)) != nil {
			return result, false
		}
		owned := func(object metav1.Object) bool {
			owner := metav1.GetControllerOf(object)
			return owner != nil && owner.UID == application.UID && owner.Kind == "Application" && owner.Name == application.Name
		}
		for i := range deployments.Items {
			if owned(&deployments.Items[i]) {
				if result.deployment != nil {
					t.Fatal("duplicate owned Deployments")
				}
				result.deployment = deployments.Items[i].DeepCopy()
			}
		}
		for i := range services.Items {
			if owned(&services.Items[i]) {
				if result.service != nil {
					t.Fatal("duplicate owned Services")
				}
				result.service = services.Items[i].DeepCopy()
			}
		}
		for i := range ingresses.Items {
			if owned(&ingresses.Items[i]) {
				if result.ingress != nil {
					t.Fatal("duplicate owned Ingresses")
				}
				result.ingress = ingresses.Items[i].DeepCopy()
			}
		}
		if result.deployment == nil || result.service == nil || result.ingress == nil || len(result.deployment.Spec.Template.Spec.Containers) != 1 {
			return result, false
		}
		container := result.deployment.Spec.Template.Spec.Containers[0]
		if len(container.EnvFrom) != 1 || container.EnvFrom[0].ConfigMapRef == nil || container.EnvFrom[0].ConfigMapRef.Name != base.Name || container.EnvFrom[0].SecretRef != nil {
			return result, false
		}
		if len(result.service.Spec.Ports) != 1 || len(result.ingress.Spec.Rules) != 1 || result.ingress.Spec.Rules[0].HTTP == nil || len(result.ingress.Spec.Rules[0].HTTP.Paths) != 1 || result.ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service == nil {
			return result, false
		}
		foundPublic, foundSecret := false, false
		for _, entry := range container.Env {
			if entry.Name == "APP_MODE" {
				t.Fatal("overwrite:false shadowed the consumed base value")
			}
			if entry.Name == "PUBLIC" && entry.ValueFrom != nil && entry.ValueFrom.ConfigMapKeyRef != nil {
				ref := entry.ValueFrom.ConfigMapKeyRef
				source := &corev1.ConfigMap{}
				if admin.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, source) != nil || !owned(source) || source.Data[ref.Key] != "v1" {
					return result, false
				}
				result.configMap = source
				foundPublic = true
			}
			if entry.Name == "TOKEN" && entry.ValueFrom != nil && entry.ValueFrom.SecretKeyRef != nil {
				ref := entry.ValueFrom.SecretKeyRef
				source := &corev1.Secret{}
				if admin.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, source) != nil || !owned(source) || string(source.Data[ref.Key]) != "synthetic-secret-fixture" || entry.Value != "" {
					return result, false
				}
				result.secret = source
				foundSecret = true
			}
		}
		return result, foundPublic && foundSecret
	}
	var current resources
	wait(t, "owned workload, network and environment sources", func() bool { var ok bool; current, ok = snapshot(t); return ok })
	deleteOwned := func(t *testing.T, object client.Object) {
		t.Helper()
		uid := object.GetUID()
		if uid == "" {
			t.Fatal("cannot delete a recovery fixture without a UID")
		}
		if err := admin.Delete(ctx, object, &client.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}); err != nil {
			t.Fatalf("owned recovery resource Delete failed (%T)", err)
		}
	}
	for _, kind := range []string{"ConfigMap", "Secret", "Deployment", "Service", "Ingress"} {
		t.Run("recreate deleted "+kind+" from events", func(t *testing.T) {
			wait(t, "current recovery resource references", func() bool { var ok bool; current, ok = snapshot(t); return ok })
			var previous client.Object
			switch kind {
			case "ConfigMap":
				previous = current.configMap
			case "Secret":
				previous = current.secret
			case "Deployment":
				previous = current.deployment
			case "Service":
				previous = current.service
			case "Ingress":
				previous = current.ingress
			}
			oldUID := previous.GetUID()
			deleteOwned(t, previous)
			wait(t, "fresh owned "+kind+" after delete event", func() bool {
				next, ok := snapshot(t)
				if !ok {
					return false
				}
				var replacement client.Object
				switch kind {
				case "ConfigMap":
					replacement = next.configMap
				case "Secret":
					replacement = next.secret
				case "Deployment":
					replacement = next.deployment
				case "Service":
					replacement = next.service
				case "Ingress":
					replacement = next.ingress
				}
				if replacement.GetUID() == "" || replacement.GetUID() == oldUID {
					return false
				}
				current = next
				return true
			})
			var unchanged paasv1alpha1.Application
			if err := admin.Get(ctx, client.ObjectKeyFromObject(application), &unchanged); err != nil {
				t.Fatal("Application Get failed")
			}
			if unchanged.Generation != originalGeneration {
				t.Error("resource recovery required or changed Application Spec")
			}
		})
	}
	t.Run("managed drift corrected through events", func(t *testing.T) {
		wait(t, "current resources before drift", func() bool { var ok bool; current, ok = snapshot(t); return ok })
		d := current.deployment.DeepCopy()
		before := d.DeepCopy()
		d.Spec.Template.Spec.Containers[0].Image = "nginx:unexpected"
		if err := admin.Patch(ctx, d, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
			t.Fatal("synthetic Deployment drift patch failed")
		}
		service := current.service.DeepCopy()
		serviceBefore := service.DeepCopy()
		service.Spec.Ports[0].Port = 8081
		service.Spec.Ports[0].TargetPort = intstr.FromInt32(8081)
		if err := admin.Patch(ctx, service, client.MergeFromWithOptions(serviceBefore, client.MergeFromWithOptimisticLock{})); err != nil {
			t.Fatal("synthetic Service drift patch failed")
		}
		wait(t, "managed fields restored without a Spec change", func() bool {
			next, ok := snapshot(t)
			if !ok {
				return false
			}
			return next.deployment.Spec.Template.Spec.Containers[0].Image == "nginx:latest" && next.service.Spec.Ports[0].Port == 80 && next.service.Spec.Ports[0].TargetPort.IntVal == 80
		})
	})
	t.Run("named base event starts a new execution without mutation", func(t *testing.T) {
		wait(t, "current resources before base update", func() bool { var ok bool; current, ok = snapshot(t); return ok })
		beforeTemplate := current.deployment.Spec.Template.DeepCopy()
		if err := admin.Get(ctx, client.ObjectKeyFromObject(base), base); err != nil {
			t.Fatal("base Get failed")
		}
		base.Data["APP_MODE"] = "changed-by-test"
		if err := admin.Update(ctx, base); err != nil {
			t.Fatal("synthetic base update failed")
		}
		expectedBase := base.DeepCopy()
		wait(t, "base resourceVersion event to update execution", func() bool {
			next, ok := snapshot(t)
			if !ok {
				return false
			}
			return !reflect.DeepEqual(beforeTemplate, &next.deployment.Spec.Template)
		})
		var afterBase corev1.ConfigMap
		if err := admin.Get(ctx, client.ObjectKeyFromObject(base), &afterBase); err != nil {
			t.Fatal("updated base Get failed")
		}
		if !reflect.DeepEqual(expectedBase, &afterBase) {
			t.Error("Operator changed consumed base data, metadata or ownership")
		}
		var afterOther appsv1.Deployment
		if err := admin.Get(ctx, client.ObjectKeyFromObject(other), &afterOther); err != nil {
			t.Fatal("other consumer Get failed")
		}
		if !reflect.DeepEqual(&otherBefore, &afterOther) {
			t.Error("Operator changed another base consumer")
		}
	})
	t.Run("restored ownership unblocks unchanged Spec", func(t *testing.T) {
		wait(t, "current resources before conflict", func() bool { var ok bool; current, ok = snapshot(t); return ok })
		foreign := current.service.DeepCopy()
		originalOwners := append([]metav1.OwnerReference(nil), foreign.OwnerReferences...)
		uid := foreign.UID
		before := foreign.DeepCopy()
		foreign.OwnerReferences = nil
		if err := admin.Patch(ctx, foreign, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
			t.Fatal("synthetic ownership conflict patch failed")
		}
		var baseline corev1.Service
		if err := admin.Get(ctx, client.ObjectKeyFromObject(foreign), &baseline); err != nil {
			t.Fatal("foreign Service Get failed")
		}
		if err := admin.Get(ctx, client.ObjectKeyFromObject(application), application); err != nil {
			t.Fatal("Application Get failed")
		}
		newPort := int32(81)
		application.Spec.Port = &newPort
		if err := admin.Update(ctx, application); err != nil {
			t.Fatal("valid Application port update failed")
		}
		generation := application.Generation
		wait(t, "ownership conflict observation", func() bool {
			var app paasv1alpha1.Application
			if admin.Get(ctx, client.ObjectKeyFromObject(application), &app) != nil {
				return false
			}
			condition := meta.FindStatusCondition(app.Status.Conditions, "Ready")
			return condition != nil && condition.Reason == "OwnershipConflict" && condition.ObservedGeneration == generation
		})
		var untouched corev1.Service
		if err := admin.Get(ctx, client.ObjectKeyFromObject(foreign), &untouched); err != nil {
			t.Fatal("conflicting Service Get failed")
		}
		if !reflect.DeepEqual(&baseline, &untouched) {
			t.Error("foreign Service was changed despite ownership conflict")
		}
		if untouched.UID != uid {
			t.Fatal("cannot restore ownership after fixture UID changed")
		}
		restoreBefore := untouched.DeepCopy()
		untouched.OwnerReferences = originalOwners
		if err := admin.Patch(ctx, &untouched, client.MergeFromWithOptions(restoreBefore, client.MergeFromWithOptimisticLock{})); err != nil {
			t.Fatal("owned fixture restoration failed")
		}
		wait(t, "ownership restoration to converge the unchanged Spec", func() bool {
			next, ok := snapshot(t)
			if !ok {
				return false
			}
			return next.service.Spec.Ports[0].Port == 81 && next.service.Spec.Ports[0].TargetPort.IntVal == 81 && next.ingress.Spec.Rules[0].HTTP.Paths[0].Backend.Service.Port.Number == 81
		})
		var after paasv1alpha1.Application
		if err := admin.Get(ctx, client.ObjectKeyFromObject(application), &after); err != nil {
			t.Fatal("recovered Application Get failed")
		}
		if after.Generation != generation {
			t.Error("conflict recovery required a further Spec change")
		}
	})
	t.Run("fresh Manager recovers a resource deleted while stopped", func(t *testing.T) {
		wait(t, "current resources before restart", func() bool { var ok bool; current, ok = snapshot(t); return ok })
		previous := current.configMap.DeepCopy()
		if err := stopManager(); err != nil {
			t.Fatal(err)
		}
		deleteOwned(t, previous)
		var absent corev1.ConfigMap
		if err := admin.Get(ctx, client.ObjectKeyFromObject(previous), &absent); !apierrors.IsNotFound(err) {
			t.Fatal("deleted stopped-Manager fixture was not absent")
		}
		startManager(t)
		wait(t, "fresh Manager to recreate the missing source", func() bool {
			next, ok := snapshot(t)
			if !ok {
				return false
			}
			return next.configMap.UID != "" && next.configMap.UID != previous.UID
		})
	})
	for _, kind := range []string{"ConfigMap", "Secret"} {
		t.Run(kind+" base events recover missing sources and update two independent consumers", func(t *testing.T) {
			name := "event-base-" + strings.ToLower(kind)
			apps := make([]*paasv1alpha1.Application, 2)
			for i := range apps {
				app := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("event-%s-%d", strings.ToLower(kind), i), Namespace: namespace}, Spec: paasv1alpha1.ApplicationSpec{
					Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}, BaseEnv: &paasv1alpha1.BaseEnvSource{Kind: kind, Name: name},
				}}
				raw := fmt.Sprintf(`[{"name":"SHARED","value":"synthetic-consumer-%d","secret":true,"overwrite":%t},{"name":"ADDED","value":"application-added-%d","overwrite":false}]`, i, i == 1, i)
				if err := json.Unmarshal([]byte(raw), &app.Spec.Env); err != nil {
					t.Fatal(err)
				}
				if err := admin.Create(ctx, app); err != nil {
					t.Fatal("valid reference to initially missing base was rejected")
				}
				apps[i] = app
			}
			findDeployment := func(app *paasv1alpha1.Application) *appsv1.Deployment {
				t.Helper()
				var list appsv1.DeploymentList
				if err := admin.List(ctx, &list, client.InNamespace(namespace)); err != nil {
					t.Fatal("event consumer Deployment list unavailable")
				}
				var result *appsv1.Deployment
				for i := range list.Items {
					owner := metav1.GetControllerOf(&list.Items[i])
					if owner != nil && owner.UID == app.UID {
						if result != nil {
							t.Fatal("event consumer has duplicate Deployments")
						}
						result = list.Items[i].DeepCopy()
					}
				}
				return result
			}
			assertMissing := func() {
				t.Helper()
				wait(t, "both consumers to report the missing base", func() bool {
					for _, app := range apps {
						var actual paasv1alpha1.Application
						if admin.Get(ctx, client.ObjectKeyFromObject(app), &actual) != nil {
							return false
						}
						condition := meta.FindStatusCondition(actual.Status.Conditions, "Ready")
						if condition == nil || condition.Status != metav1.ConditionFalse || condition.Reason != "ReconcileFailed" || condition.ObservedGeneration != app.Generation || actual.Status.ObservedGeneration != app.Generation {
							return false
						}
						if actual.Generation != app.Generation || !reflect.DeepEqual(actual.Spec, app.Spec) {
							t.Fatal("base events changed an Application Spec or generation")
						}
						raw, _ := json.Marshal(actual.Status)
						if bytes.Contains(raw, []byte("synthetic-consumer-")) {
							t.Error("missing-source Status disclosed an environment value")
						}
					}
					return true
				})
			}
			assertMissing()
			for _, app := range apps {
				if findDeployment(app) != nil {
					t.Error("initially missing base created a fallback execution")
				}
			}
			newBase := func(changed bool) client.Object {
				metadata := metav1.ObjectMeta{Name: name, Namespace: namespace, Labels: map[string]string{"example.test/preserve": "external"}}
				key := "SHARED"
				if changed {
					key = "ADDED"
				}
				if kind == "ConfigMap" {
					return &corev1.ConfigMap{ObjectMeta: metadata, Data: map[string]string{key: "external-base"}}
				}
				return &corev1.Secret{ObjectMeta: metadata, Data: map[string][]byte{key: []byte("synthetic-external-base")}}
			}
			base := newBase(false)
			if err := admin.Create(ctx, base); err != nil {
				t.Fatal("missing base creation failed")
			}
			inspect := func(changed bool, old []*appsv1.Deployment) []*appsv1.Deployment {
				t.Helper()
				result := make([]*appsv1.Deployment, len(apps))
				wait(t, "both managed base consumers to converge through events", func() bool {
					for i, app := range apps {
						d := findDeployment(app)
						if d == nil || len(d.Spec.Template.Spec.Containers) != 1 {
							return false
						}
						if old != nil && reflect.DeepEqual(d.Spec.Template, old[i].Spec.Template) {
							return false
						}
						container := d.Spec.Template.Spec.Containers[0]
						if len(container.EnvFrom) != 1 || (kind == "ConfigMap" && (container.EnvFrom[0].ConfigMapRef == nil || container.EnvFrom[0].SecretRef != nil || container.EnvFrom[0].ConfigMapRef.Name != name)) || (kind == "Secret" && (container.EnvFrom[0].SecretRef == nil || container.EnvFrom[0].ConfigMapRef != nil || container.EnvFrom[0].SecretRef.Name != name)) {
							return false
						}
						want := map[string]string{}
						if changed || i == 1 {
							want["SHARED"] = fmt.Sprintf("synthetic-consumer-%d", i)
						}
						if !changed {
							want["ADDED"] = fmt.Sprintf("application-added-%d", i)
						}
						if len(container.Env) != len(want) {
							return false
						}
						seen := map[string]bool{}
						for _, entry := range container.Env {
							value, ok := want[entry.Name]
							if !ok || seen[entry.Name] || entry.Value != "" || entry.ValueFrom == nil {
								return false
							}
							seen[entry.Name] = true
							var source client.Object
							if entry.Name == "SHARED" && entry.ValueFrom.SecretKeyRef != nil && entry.ValueFrom.ConfigMapKeyRef == nil {
								ref := entry.ValueFrom.SecretKeyRef
								s := &corev1.Secret{}
								if admin.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, s) != nil || string(s.Data[ref.Key]) != value {
									return false
								}
								source = s
							} else if entry.Name == "ADDED" && entry.ValueFrom.ConfigMapKeyRef != nil && entry.ValueFrom.SecretKeyRef == nil {
								ref := entry.ValueFrom.ConfigMapKeyRef
								s := &corev1.ConfigMap{}
								if admin.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, s) != nil || s.Data[ref.Key] != value {
									return false
								}
								source = s
							} else {
								return false
							}
							owner := metav1.GetControllerOf(source)
							if owner == nil || owner.UID != app.UID {
								t.Fatal("one consumer was wired to another consumer's overlay")
							}
						}
						var actual paasv1alpha1.Application
						if admin.Get(ctx, client.ObjectKeyFromObject(app), &actual) != nil {
							return false
						}
						condition := meta.FindStatusCondition(actual.Status.Conditions, "Ready")
						if condition == nil || condition.Reason == "ReconcileFailed" {
							return false
						}
						if actual.Generation != app.Generation || !reflect.DeepEqual(actual.Spec, app.Spec) {
							t.Fatal("base recovery changed an Application Spec/generation")
						}
						result[i] = d
					}
					return true
				})
				return result
			}
			before := inspect(false, nil)
			if err := admin.Get(ctx, client.ObjectKeyFromObject(base), base); err != nil {
				t.Fatal(err)
			}
			changed := newBase(true)
			changed.SetResourceVersion(base.GetResourceVersion())
			if err := admin.Update(ctx, changed); err != nil {
				t.Fatal("external base key update failed")
			}
			expected := changed.DeepCopyObject().(client.Object)
			after := inspect(true, before)
			actual := expected.DeepCopyObject().(client.Object)
			if admin.Get(ctx, client.ObjectKeyFromObject(actual), actual) != nil || !reflect.DeepEqual(expected, actual) {
				t.Error("Operator modified externally updated base data/metadata/ownership")
			}
			labels := changed.GetLabels()
			labels["example.test/revision"] = "metadata-only"
			changed.SetLabels(labels)
			if err := admin.Update(ctx, changed); err != nil {
				t.Fatal("external base metadata update failed")
			}
			expected = changed.DeepCopyObject().(client.Object)
			after = inspect(true, after)
			if err := admin.Delete(ctx, changed); err != nil {
				t.Fatal("base deletion failed")
			}
			assertMissing()
			for i, app := range apps {
				if current := findDeployment(app); current == nil || !reflect.DeepEqual(after[i].Spec, current.Spec) {
					t.Error("missing base damaged an existing consumer execution")
				}
			}
			recreated := newBase(true)
			recreated.SetLabels(expected.GetLabels())
			if err := admin.Create(ctx, recreated); err != nil {
				t.Fatal("base recreation failed")
			}
			inspect(true, after)
			actual = recreated.DeepCopyObject().(client.Object)
			if admin.Get(ctx, client.ObjectKeyFromObject(actual), actual) != nil || !reflect.DeepEqual(recreated, actual) {
				t.Error("recreated external base was changed or adopted")
			}
		})
	}
}
