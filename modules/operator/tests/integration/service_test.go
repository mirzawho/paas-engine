package integration

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"
)

// Move a protected input after a Service read, before the next verification.
type serviceReadRace struct {
	client.Reader
	after func()
	reads int
}

func (r *serviceReadRace) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	err := r.Reader.Get(ctx, key, obj, opts...)
	if _, ok := obj.(*corev1.Service); !ok {
		return err
	}
	r.reads++
	if r.after != nil {
		after := r.after
		r.after = nil
		after()
	}
	return err
}

func TestServiceReconcile(t *testing.T) {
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
	for _, ns := range []string{"project", "project-other", api.SystemNamespace} {
		if _, err := kube.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile("../../config/samples/application_minimal.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var app api.Application
	if err := yaml.UnmarshalStrict(data, &app); err != nil {
		t.Fatal(err)
	}
	app.Name, app.Namespace = "service-test", "project"
	if err := c.Create(ctx, &app); err != nil {
		t.Fatal(err)
	}
	control := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(app.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: app.Name, Namespace: app.Namespace, UID: app.UID}, Intent: api.IntentRunning}}
	if err := c.Create(ctx, control); err != nil {
		t.Fatal(err)
	}
	r := operator.ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
	reconcile := func() error {
		key := client.ObjectKeyFromObject(&app)
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		if readErr := c.Get(ctx, key, &app); readErr != nil {
			t.Fatal(readErr)
		}
		return err
	}
	name, _ := operator.ResourceName(app.Name, "service")
	key := client.ObjectKey{Namespace: app.Namespace, Name: name}
	var svc corev1.Service
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); !apierrors.IsNotFound(err) {
		t.Fatalf("worker Service: %v", err)
	}
	port := int32(8080)
	app.Spec.Port = &port
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); err != nil {
		t.Fatal(err)
	}
	if svc.Spec.ClusterIP == "" || !metav1.IsControlledBy(&svc, &app) || len(svc.Spec.Ports) != 1 || svc.Spec.Ports[0].TargetPort != intstr.FromString("app") {
		t.Fatal("incorrect allocated Service")
	}
	allocated := svc.DeepCopy()
	// An independent worker in the same project has no Service; an Application
	// with the same name in another namespace gets a distinct identity.
	for _, tc := range []struct {
		name, namespace string
		port            *int32
	}{{"worker", "project", nil}, {app.Name, "project-other", &port}} {
		other := app.DeepCopy()
		other.ObjectMeta = metav1.ObjectMeta{Name: tc.name, Namespace: tc.namespace}
		other.Spec.Port = tc.port
		if err := c.Create(ctx, other); err != nil {
			t.Fatal(err)
		}
		otherControl := &api.ApplicationControl{ObjectMeta: metav1.ObjectMeta{Name: api.ControlName(other.UID), Namespace: api.SystemNamespace}, Spec: api.ApplicationControlSpec{ApplicationRef: api.ApplicationReference{Name: other.Name, Namespace: other.Namespace, UID: other.UID}, Intent: api.IntentRunning}}
		if err := c.Create(ctx, otherControl); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(other)}); err != nil {
			t.Fatal(err)
		}
		otherName, _ := operator.ResourceName(other.Name, "service")
		var found corev1.Service
		err := c.Get(ctx, client.ObjectKey{Namespace: other.Namespace, Name: otherName}, &found)
		if tc.port == nil {
			if !apierrors.IsNotFound(err) {
				t.Fatalf("independent worker Service: %v", err)
			}
			continue
		}
		if err != nil || found.Spec.ClusterIP == allocated.Spec.ClusterIP || found.Spec.Selector["paas.mhmirzaei.ir/application-uid"] != string(other.UID) {
			t.Fatal("cross-project Service identity failed")
		}
	}
	svc.Annotations = map[string]string{"example.test/user": "kept"}
	svc.Spec.Selector = map[string]string{"wrong": "selector"}
	if err := c.Update(ctx, &svc); err != nil {
		t.Fatal(err)
	}
	port = 9090
	app.Spec.Port = &port
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); err != nil {
		t.Fatal(err)
	}
	if svc.Spec.ClusterIP != allocated.Spec.ClusterIP || !reflect.DeepEqual(svc.Spec.ClusterIPs, allocated.Spec.ClusterIPs) || !reflect.DeepEqual(svc.Spec.IPFamilies, allocated.Spec.IPFamilies) || !reflect.DeepEqual(svc.Spec.IPFamilyPolicy, allocated.Spec.IPFamilyPolicy) || svc.Annotations["example.test/user"] != "kept" || svc.Spec.Ports[0].Port != 9090 || !reflect.DeepEqual(svc.Spec.Selector, operator.SelectorLabels(&app)) {
		t.Fatal("Service projection lost allocation or unmanaged fields")
	}
	version := svc.ResourceVersion
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); err != nil || svc.ResourceVersion != version {
		t.Fatal("unchanged Service written")
	}
	// A no-op over an unchanged Service is still stale if an input moved.
	r.Reader = &serviceReadRace{Reader: c, after: func() {
		app.Spec.Image = "nginx:stable"
		if err := c.Update(ctx, &app); err != nil {
			t.Fatal(err)
		}
	}}
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&app)})
	r.Reader = c
	if err != nil || result.RequeueAfter <= 0 {
		t.Fatalf("stale Service observation was accepted: %v, %v", result, err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	control.Spec.Intent = api.IntentStopped
	if err := c.Update(ctx, control); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	app.Spec.Image = "nginx:latest"
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); err != nil || svc.ResourceVersion != version {
		t.Fatal("stopped Service changed")
	}
	control.Spec.Intent = api.IntentRunning
	if err := c.Update(ctx, control); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); err != nil || svc.Spec.ClusterIP != allocated.Spec.ClusterIP || svc.UID != allocated.UID {
		t.Fatal("start lost the Service allocation")
	}
	// A port restored after the live child read must prevent deletion. Only
	// the verified child may be used for the conditional delete.
	app.Spec.Port = nil
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	r.Reader = &serviceReadRace{Reader: c, after: func() {
		app.Spec.Port = &port
		if err := c.Update(ctx, &app); err != nil {
			t.Fatal(err)
		}
	}}
	result, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&app)})
	r.Reader = c
	if err != nil || result.RequeueAfter <= 0 {
		t.Fatalf("superseded removal was accepted: %v, %v", result, err)
	}
	if err := c.Get(ctx, key, &svc); err != nil || svc.UID != allocated.UID || svc.ResourceVersion != version {
		t.Fatal("superseded removal changed the Service")
	}
	// An explicit port removal also applies while stopped. Only the route
	// is deleted, and the workload remains at zero.
	control.Spec.Intent = api.IntentStopped
	if err := c.Update(ctx, control); err != nil {
		t.Fatal(err)
	}
	app.Spec.Port = nil
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	removal := &serviceReadRace{Reader: c}
	r.Reader = removal
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	r.Reader = c
	if removal.reads != 1 {
		t.Fatalf("expected one verified Service read before deletion, got %d", removal.reads)
	}
	if err := c.Get(ctx, key, &svc); !apierrors.IsNotFound(err) {
		t.Fatal("stopped route was not removed")
	}
	control.Spec.Intent = api.IntentRunning
	if err := c.Update(ctx, control); err != nil {
		t.Fatal(err)
	}
	depName, _ := operator.ResourceName(app.Name, "deployment")
	var dep appsv1.Deployment
	if err := c.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: depName}, &dep); err != nil {
		t.Fatal(err)
	}
	if dep.Spec.Replicas == nil || *dep.Spec.Replicas != 0 {
		t.Fatal("stopped route removal started workload")
	}
	// Envtest has no Deployment controller. Supply observed generations and a
	// matching zero-count ReplicaSet, leaving actual capacity to the Operator.
	dep.Status.ObservedGeneration = dep.Generation
	if err := c.Status().Update(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(&dep), &dep); err != nil || *dep.Spec.Replicas != 0 || len(dep.Spec.Template.Spec.Containers[0].Ports) != 0 {
		t.Fatal("expected the worker template staged at zero", err)
	}
	dep.Status.ObservedGeneration = dep.Generation
	if err := c.Status().Update(ctx, &dep); err != nil {
		t.Fatal(err)
	}
	rs := &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{Name: "worker-target", Namespace: app.Namespace, Labels: dep.Spec.Template.Labels,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(&dep, appsv1.SchemeGroupVersion.WithKind("Deployment"))}},
		Spec: appsv1.ReplicaSetSpec{Replicas: dep.Spec.Replicas, Selector: dep.Spec.Selector.DeepCopy(), Template: *dep.Spec.Template.DeepCopy()},
	}
	if err := c.Create(ctx, rs); err != nil {
		t.Fatal(err)
	}
	rs.Status.ObservedGeneration = rs.Generation
	if err := c.Status().Update(ctx, rs); err != nil {
		t.Fatal(err)
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); !apierrors.IsNotFound(err) {
		t.Fatalf("Service not removed: %v", err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(&dep), &dep); err != nil || *dep.Spec.Replicas != 1 {
		t.Fatal("worker did not resume at the default count", err)
	}
	// A delayed event after a port removal must still use the current spec.
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); !apierrors.IsNotFound(err) {
		t.Fatal("stale request restored a removed Service")
	}
	r.Reader = &serviceReadRace{Reader: c, after: func() {
		control.Spec.Intent = api.IntentStopped
		if err := c.Update(ctx, control); err != nil {
			t.Fatal(err)
		}
	}}
	result, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(&app)})
	r.Reader = c
	if err != nil || result.RequeueAfter <= 0 {
		t.Fatalf("absent route accepted a stale control: %v, %v", result, err)
	}
	control.Spec.Intent = api.IntentRunning
	if err := c.Update(ctx, control); err != nil {
		t.Fatal(err)
	}
	owner := *metav1.GetControllerOf(allocated)
	previous := owner
	previous.UID = "previous-application"
	owner.Name = "another-application"
	for _, owners := range [][]metav1.OwnerReference{nil, {owner}, {previous}} {
		foreign := &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace, OwnerReferences: owners},
			Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 80}}},
		}
		if err := c.Create(ctx, foreign); err != nil {
			t.Fatal(err)
		}
		for _, requested := range []*int32{nil, &port} {
			app.Spec.Port = requested
			if err := c.Update(ctx, &app); err != nil {
				t.Fatal(err)
			}
			var conflict *operator.OwnershipConflict
			if err := reconcile(); !errors.As(err, &conflict) || conflict.Kind != "Service" {
				t.Fatalf("expected Service ownership conflict: %v", err)
			}
			var actual corev1.Service
			if err := c.Get(ctx, key, &actual); err != nil || !bytes.Equal(snapshot(t, &actual), snapshot(t, foreign)) {
				t.Fatal("foreign Service changed")
			}
		}
		if err := c.Delete(ctx, foreign); err != nil {
			t.Fatal(err)
		}
	}
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, &svc); err != nil {
		t.Fatal("Service did not recover")
	}
	// Replace the child between the live read and conditional deletion.
	app.Spec.Port = nil
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	race := &ownershipRaceClient{Client: c}
	var replacement *corev1.Service
	race.beforeDelete = func() {
		if err := c.Delete(ctx, &svc); err != nil {
			t.Fatal(err)
		}
		replacement = &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace}, Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 81}}}}
		if err := c.Create(ctx, replacement); err != nil {
			t.Fatal(err)
		}
	}
	r.Client = race
	if err := reconcile(); err != nil {
		t.Fatal(err)
	}
	r.Client = c
	if err := c.Get(ctx, key, &svc); err != nil || svc.UID != replacement.UID || svc.ResourceVersion != replacement.ResourceVersion {
		t.Fatal("replacement Service deleted or changed")
	}
	var conflict *operator.OwnershipConflict
	if err := reconcile(); !errors.As(err, &conflict) {
		t.Fatalf("replacement ownership conflict: %v", err)
	}
	if err := c.Delete(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	app.Spec.Port = &port
	if err := c.Update(ctx, &app); err != nil {
		t.Fatal(err)
	}
	// An AlreadyExists race must reread the collision and refuse adoption.
	race = &ownershipRaceClient{Client: c}
	race.beforeCreate = func() {
		replacement = &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace}, Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 82}}}}
		if err := c.Create(ctx, replacement); err != nil {
			t.Fatal(err)
		}
	}
	r.Client = race
	if err := reconcile(); !errors.As(err, &conflict) {
		t.Fatalf("create collision: %v", err)
	}
	r.Client = c
	if err := c.Get(ctx, key, &svc); err != nil || svc.UID != replacement.UID || svc.ResourceVersion != replacement.ResourceVersion {
		t.Fatal("create collision changed")
	}
	t.Logf("application=%s generation=%d control=%s generation=%d", app.UID, app.Generation, control.UID, control.Generation)
}
