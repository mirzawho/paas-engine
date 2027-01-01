package integration

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/yaml"
)

// Exercise the cross-object race after a successful write, before the
// reconciler rechecks the input generations. No API transaction is implied.
type deploymentWriteObserver struct {
	client.Client
	after func()
}

func (c deploymentWriteObserver) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	err := c.Client.Create(ctx, obj, opts...)
	if err == nil {
		c.after()
	}
	return err
}
func (c deploymentWriteObserver) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	err := c.Client.Patch(ctx, obj, patch, opts...)
	if err == nil {
		c.after()
	}
	return err
}

func TestDeploymentAPI(t *testing.T) {
	_, cfg, kube := startAPI(t, "../../config/crd/bases")
	ctx := t.Context()
	s := runtime.NewScheme()
	_ = api.AddToScheme(s)
	_ = corev1.AddToScheme(s)
	_ = appsv1.AddToScheme(s)
	c, err := client.New(cfg, client.Options{Scheme: s})
	if err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{"project", systemNamespace} {
		if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("status watch", func(t *testing.T) { checkDeploymentWatch(t, cfg, c, s) })
	data, err := os.ReadFile("../../config/samples/application_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var app api.Application
	if err := yaml.UnmarshalStrict(data, &app); err != nil {
		t.Fatal(err)
	}
	app.Namespace = "project"
	app.Name = "deployment-test"
	app.Spec.Replicas = new(int32)
	if err := c.Create(ctx, &app); err != nil {
		t.Fatal(err)
	}
	name, _ := operator.ResourceName(app.Name, "deployment")
	key := client.ObjectKey{Namespace: app.Namespace, Name: name}
	r := operator.ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	reconcile := func() error {
		key := client.ObjectKeyFromObject(&app)
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		// Status patches advance resourceVersion. Base the next fixture edit on
		// the stored object, even after an observed reconciliation failure.
		if readErr := r.Reader.Get(ctx, key, &app); readErr != nil {
			t.Fatal(readErr)
		}
		return err
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	var dep appsv1.Deployment
	if err := c.Get(ctx, key, &dep); !apierrors.IsNotFound(err) {
		t.Fatalf("initial zero created deployment: %v", err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); !apierrors.IsNotFound(err) {
		t.Fatalf("stopped created deployment: %v", err)
	}
	app.Spec.Replicas = new(int32(1))
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	// Objects admitted before the protected webhook can contain parseable
	// quantities that violate the execution contract.
	app.Spec.Resources.Requests.CPU = "1m"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err == nil {
		t.Fatal("invalid stored request was accepted")
	}
	if err := c.Get(ctx, key, &dep); !apierrors.IsNotFound(err) {
		t.Fatal("invalid Application activated")
	}
	app.Spec.Resources.Requests.CPU = "100m"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	r.Client = deploymentWriteObserver{Client: c, after: func() {
		app.Spec.Replicas = new(int32)
		if err := c.Update(ctx, &app); err != nil {
			t.Fatal(err)
		}
	}}
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&app)})
	if err != nil || result.RequeueAfter <= 0 {
		t.Fatal("successful create did not recheck superseding zero")
	}
	r.Client = c
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil || dep.Spec.Replicas == nil || *dep.Spec.Replicas != 0 {
		t.Fatal("superseding stop left capacity active")
	}
	stoppedVersion := dep.ResourceVersion
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil || dep.ResourceVersion != stoppedVersion {
		t.Fatal("repeated stop changed workload")
	}
	app.Spec.Replicas = new(int32(1))
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 0 || dep.ResourceVersion != stoppedVersion {
		t.Fatal("unsafe reactivation of a drained deployment")
	}
	// The fixture removes this isolated API object to exercise a fresh create.
	if err := c.Delete(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if err := operator.VerifyOwned(&dep, &app); err != nil {
		t.Fatal(err)
	}
	if len(dep.Spec.Template.Spec.Containers) != 1 || dep.Spec.Template.Spec.Containers[0].Name != "app" {
		t.Fatal("incorrect container")
	}
	// API defaulting can populate the deprecated alias. Clear both account
	// fields on an owned Deployment and require a stable second reconcile.
	dep.Spec.Template.Spec.ServiceAccountName = "unexpected"
	dep.Spec.Template.Spec.DeprecatedServiceAccount = "unexpected"
	if err := c.Update(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if dep.Spec.Template.Spec.ServiceAccountName != "" || dep.Spec.Template.Spec.DeprecatedServiceAccount != "" {
		t.Fatal("named workload account survived reconciliation")
	}
	original := dep.DeepCopy()
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil || dep.ResourceVersion != original.ResourceVersion {
		t.Fatal("account correction caused repeated writes")
	}
	app.Spec.Resources.Limits.CPU = "50m"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err == nil {
		t.Fatal("stored request above limit accepted")
	}
	if err := c.Get(ctx, key, &dep); err != nil || dep.ResourceVersion != original.ResourceVersion {
		t.Fatal("invalid update changed the workload")
	}
	app.Spec.Resources.Limits.CPU = "250m"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if dep.ResourceVersion != original.ResourceVersion {
		t.Fatal("unchanged deployment was written")
	}
	app.Spec.Resources.Requests.CPU = "0.1"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil || dep.ResourceVersion != original.ResourceVersion {
		t.Fatalf("equivalent quantity caused a write: %v", err)
	}
	app.Spec.Image = "nginx:stable"
	app.Spec.Resources.Requests.Memory = "96Mi"
	app.Spec.Resources.Limits.Memory = "192Mi"
	port := int32(8080)
	app.Spec.Port = &port
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	r.Client = deploymentWriteObserver{Client: c, after: func() {
		app.Spec.Image = "nginx:stable"
		// Supersede the patch with a different valid port.
		changedPort := int32(9090)
		app.Spec.Port = &changedPort
		if err := c.Update(ctx, &app); err != nil {
			t.Fatal(err)
		}
	}}
	result, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&app)})
	if err != nil || result.RequeueAfter <= 0 {
		t.Fatal("successful patch did not recheck superseding specification")
	}
	r.Client = c
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	port = 9090
	if err := c.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if dep.UID != original.UID || dep.Spec.Template.Spec.Containers[0].Image != "nginx:stable" || dep.Spec.Template.Spec.Containers[0].Ports[0].Name != "app" || dep.Spec.Template.Spec.Containers[0].Ports[0].ContainerPort != port {
		t.Fatal("update did not preserve identity or set port")
	}
	res := dep.Spec.Template.Spec.Containers[0].Resources
	if res.Requests.Memory().String() != "96Mi" || res.Limits.Memory().String() != "192Mi" || res.Requests.Cpu().MilliValue() != 100 || res.Limits.Cpu().MilliValue() != 250 {
		t.Fatal("update did not project independent resource quantities")
	}
	// A conflict retry must reread the Application and abandon a superseded target.
	app.Spec.Image = "nginx:1.27"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	race := &ownershipRaceClient{Client: c}
	race.beforePatch = func() {
		var changed appsv1.Deployment
		if err := c.Get(ctx, key, &changed); err != nil {
			t.Fatal(err)
		}
		changed.Annotations = map[string]string{"fixture": "concurrent"}
		if err := c.Update(ctx, &changed); err != nil {
			t.Fatal(err)
		}
		app.Spec.Replicas = new(int32)
		if err := c.Update(ctx, &app); err != nil {
			t.Fatal(err)
		}
	}
	r.Client = race
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	r.Client = c
	if err := c.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if dep.Spec.Template.Spec.Containers[0].Image != "nginx:stable" {
		t.Fatal("retry activated superseded target")
	}
	app.Spec.Replicas = new(int32(1))
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil || dep.Spec.Template.Spec.Containers[0].Image != "nginx:1.27" {
		t.Fatalf("recovery after conflict: %v", err)
	}
	original = dep.DeepCopy()
	app.Spec.Replicas = new(int32)
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	app.Spec.Image = "nginx:latest"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 0 || !reflect.DeepEqual(dep.Spec.Template, original.Spec.Template) {
		t.Fatal("stop did not preserve the template at zero")
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	var held appsv1.Deployment
	if err := c.Get(ctx, key, &held); err != nil || held.ResourceVersion != dep.ResourceVersion || held.Spec.Replicas == nil || *held.Spec.Replicas != 0 {
		t.Fatal("repeated zero changed the drained Deployment")
	}
	if err := c.Delete(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	foreign := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace}, Spec: original.Spec}
	if err := c.Create(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	app.Spec.Replicas = new(int32(1))
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	var conflict *operator.OwnershipConflict
	if err := reconcile(); !errors.As(err, &conflict) {
		t.Fatalf("want ownership conflict: %v", err)
	}
	var unchanged appsv1.Deployment
	if err := c.Get(ctx, key, &unchanged); err != nil || unchanged.UID != foreign.UID || unchanged.ResourceVersion != foreign.ResourceVersion {
		t.Fatalf("foreign Deployment changed: %v", err)
	}
}

func TestDeploymentRBAC(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	actors := startAdmission(t, ctx)
	data, err := os.ReadFile("../../config/samples/application_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var app api.Application
	if err := yaml.UnmarshalStrict(data, &app); err != nil {
		t.Fatal(err)
	}
	app.Name = "deployment-protected"
	app.Namespace = "admission-test"
	port := int32(80)
	app.Spec.Port = &port
	if err := actors.writer.Create(ctx, &app); err != nil {
		t.Fatal(err)
	}
	r := operator.ApplicationReconciler{Client: actors.operator, Reader: actors.operator, Protected: func(context.Context) error { return nil }}
	reconcile := func() error {
		key := client.ObjectKeyFromObject(&app)
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		// Status patches advance resourceVersion. Base the next fixture edit on
		// the stored object, even after an observed reconciliation failure.
		if readErr := r.Reader.Get(ctx, key, &app); readErr != nil {
			t.Fatal(readErr)
		}
		return err
	}
	name, _ := operator.ResourceName(app.Name, "deployment")
	key := client.ObjectKey{Namespace: app.Namespace, Name: name}
	var dep appsv1.Deployment
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	serviceName, err := operator.ResourceName(app.Name, "service")
	if err != nil {
		t.Fatal(err)
	}
	serviceKey := client.ObjectKey{Namespace: app.Namespace, Name: serviceName}
	var service corev1.Service
	if err := actors.operator.Get(ctx, key, &dep); err != nil {
		t.Fatal(err)
	}
	if app.Status.Replicas == nil || *app.Status.Replicas != 0 || app.Status.ObservedGeneration != app.Generation {
		t.Fatal("operator did not record the current observed count")
	}
	if err := actors.writer.Status().Patch(ctx, app.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(`{"status":{"observedGeneration":0}}`))); !apierrors.IsForbidden(err) {
		t.Fatalf("configuration writer could patch status: %v", err)
	}
	before := dep.DeepCopy()
	if err := actors.writer.Delete(ctx, &dep); !apierrors.IsForbidden(err) {
		t.Fatalf("configuration writer deleted workload: %v", err)
	}
	if err := actors.writer.Patch(ctx, dep.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(`{"spec":{"replicas":3}}`))); !apierrors.IsForbidden(err) {
		t.Fatalf("configuration writer scaled the Deployment: %v", err)
	}
	if err := actors.operator.Get(ctx, serviceKey, &service); err != nil || !metav1.IsControlledBy(&service, &app) {
		t.Fatalf("missing owned Service: %v", err)
	}
	serviceVersion := service.ResourceVersion
	if err := actors.writer.Delete(ctx, &service); !apierrors.IsForbidden(err) {
		t.Fatalf("configuration writer deleted Service: %v", err)
	}
	three := int32(3)
	app.Spec.Replicas = &three
	if err := actors.writer.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := actors.operator.Get(ctx, key, &dep); err != nil || dep.UID != before.UID || !reflect.DeepEqual(dep.Spec.Template, before.Spec.Template) {
		t.Fatalf("scale changed workload identity or template: %v", err)
	}
	if err := actors.operator.Get(ctx, serviceKey, &service); err != nil || service.ResourceVersion != serviceVersion {
		t.Fatalf("scale changed Service: %v", err)
	}
	if app.Status.Replicas == nil || *app.Status.Replicas != 0 || apiMeta.FindStatusCondition(app.Status.Conditions, "Ready") == nil || apiMeta.FindStatusCondition(app.Status.Conditions, "Ready").Status != metav1.ConditionFalse {
		t.Fatal("scale retained usable readiness evidence")
	}
	if app.Spec.Replicas == nil || *app.Spec.Replicas != three || dep.Spec.Replicas == nil || *dep.Spec.Replicas != three {
		t.Fatal("requested and workload counts differ")
	}
}

type applicationReadCounter struct {
	client.Reader
	reads *atomic.Int32
}

func (r *applicationReadCounter) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, ok := obj.(*api.Application); ok {
		r.reads.Add(1)
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

// A zero-count Application settles without a timed retry. Observe its
// authoritative reads after creating the child and updating its status.
func checkDeploymentWatch(t *testing.T, cfg *rest.Config, c client.Client, s *runtime.Scheme) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	var reads atomic.Int32
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: s, Metrics: metricsserver.Options{BindAddress: "0"}, HealthProbeBindAddress: "0",
	})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	reader := &applicationReadCounter{Reader: mgr.GetAPIReader(), reads: &reads}
	r := operator.ApplicationReconciler{Client: mgr.GetClient(), Reader: reader, Protected: func(context.Context) error { return nil }}
	if err := r.SetupWithManager(mgr); err != nil {
		cancel()
		t.Fatal(err)
	}
	// Settle the initial status before starting the watches. The first cache
	// event then performs a write-free reconcile with no timed retry.
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "observed", Namespace: "project"}, Spec: api.ApplicationSpec{Replicas: new(int32), Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "100m", Memory: "64Mi"}}}}
	if err := c.Create(ctx, app); err != nil {
		t.Fatal(err)
	}
	initial := operator.ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	settled := func() {
		t.Helper()
		result, err := initial.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)})
		if err != nil || !result.IsZero() {
			t.Fatalf("unexpected retry while testing Deployment events: %v %v", result, err)
		}
	}
	settled()
	var stopped api.Application
	if err := c.Get(ctx, client.ObjectKeyFromObject(app), &stopped); err != nil || !apiMeta.IsStatusConditionTrue(stopped.Status.Conditions, "Stopped") {
		t.Fatalf("failed to establish an idle Application: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- mgr.Start(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	expect := func(previous int32) {
		t.Helper()
		err := wait.PollUntilContextTimeout(ctx, 50*time.Millisecond, 1500*time.Millisecond, true, func(context.Context) (bool, error) {
			return reads.Load() > previous, nil
		})
		if err != nil {
			t.Fatalf("no fresh Application reads after %d: %v", previous, err)
		}
	}
	// The initial cache event can still be finishing its last reads.
	// Wait beyond the two-second pending-work retry interval before each event.
	idle := func() int32 {
		t.Helper()
		current := reads.Load()
		last := time.Now()
		if err := wait.PollUntilContextTimeout(ctx, 50*time.Millisecond, 10*time.Second, true, func(context.Context) (bool, error) {
			if next := reads.Load(); next != current {
				current = next
				last = time.Now()
			}
			return time.Since(last) >= 2600*time.Millisecond, nil
		}); err != nil {
			t.Fatal("Application reads did not settle", err)
		}
		return current
	}
	expect(0)
	before := idle()
	// Use an owned child with a different name from the managed Deployment.
	// Its watch events must enqueue the owner without changing drain evidence.
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "owned", Namespace: app.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(app, api.GroupVersion.WithKind("Application"))}},
		Spec: appsv1.DeploymentSpec{
			Replicas: new(int32),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "owned"}},
			Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "owned"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}}},
		},
	}
	if err := c.Create(ctx, dep); err != nil {
		t.Fatal(err)
	}
	expect(before)
	settled()
	before = idle()
	generation := dep.Generation
	dep.Status.ObservedGeneration = generation
	if err := c.Status().Update(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if dep.Generation != generation {
		t.Fatal("status update changed generation")
	}
	expect(before)
	settled()
	before = idle()
	if err := c.Delete(ctx, dep); err != nil {
		t.Fatal(err)
	}
	expect(before)
}
