//go:build integration

package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

// TestReportLatestExecutionStatusThroughKubernetesAPI describes: Report latest execution status through Kubernetes API
//
// Issue #13 AC-1,2,4,5: exercise production reconciliation and Status-subresource behavior against isolated real Kubernetes API using delivered CRD, not fake clients. Use synthetic controlled Deployment/ReplicaSet/Pod status fixtures with real API-assigned UIDs; no workload controllers or actual ten-second timing claim. Establish A complete/observed/available/current-Pod healthy => Ready true, then valid Spec B while A remains healthy => Ready false. Observe B generation but only A Pod => still false; supply current B owned RS/Pod plus complete Deployment status => true; delayed A crash must not contaminate B. Application and Deployment generation counters must be checked independently. Repeated unchanged reconciliation preserves Application Status and resourceVersion. Use a real restricted API identity and narrowly scoped RBAC permitting needed resource operations but denying applications/status patch/update; production Reconcile must return observable Forbidden error and retain prior stored status and positive replicas/Always. Restore only Status permission and same Spec converges. Never fake denied writes, fabricate RED or derive expected readiness from implementation output; real statuses are explicitly simulated API fixtures, not Pods/processes/HTTP/GC or real minReadySeconds acceptance. Preserve existing tests and production code.
func TestReportLatestExecutionStatusThroughKubernetesAPI(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Fatal("KUBEBUILDER_ASSETS is required; run make test-integration")
	}
	// Never inherit USE_EXISTING_CLUSTER: all resources and RBAC belong to this
	// test's local control plane, not to a kubeconfig-selected cluster.
	useExistingCluster := false
	environment := &envtest.Environment{
		UseExistingCluster:    &useExistingCluster,
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,
	}
	environment.ControlPlane.GetAPIServer().Configure().Set("authorization-mode", "RBAC")
	config, err := environment.Start()
	if err != nil {
		t.Fatal("isolated Status API server startup failed")
	}
	t.Cleanup(func() {
		if err := environment.Stop(); err != nil {
			t.Error("isolated Status API server shutdown failed")
		}
	})
	config.Timeout = 10 * time.Second
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{
		paasv1alpha1.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme,
		networkingv1.AddToScheme, rbacv1.AddToScheme, authorizationv1.AddToScheme,
	} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	admin, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal("isolated Status admin client setup failed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const namespace = "status-api-example"
	if err := admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}); err != nil {
		t.Fatalf("synthetic namespace Create failed (%T)", err)
	}
	app := &paasv1alpha1.Application{
		ObjectMeta: metav1.ObjectMeta{Name: "latest-execution", Namespace: namespace},
		Spec: paasv1alpha1.ApplicationSpec{
			Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"},
		},
	}
	if err := admin.Create(ctx, app); err != nil {
		t.Fatalf("valid Application Create failed (%T)", err)
	}
	if app.UID == "" || app.Generation < 1 {
		t.Fatal("API did not assign Application UID and generation")
	}
	appKey := client.ObjectKeyFromObject(app)
	// Coalesce two valid Spec versions before any Deployment exists. The API,
	// not this fixture, owns both counters: Application A is already generation
	// two when the Deployment begins at its own initial generation.
	initialAppGeneration := app.Generation
	app.Spec.Image = "nginx:stable"
	if err := admin.Update(ctx, app); err != nil {
		t.Fatalf("coalesced valid Spec update failed (%T)", err)
	}
	if app.Generation != initialAppGeneration+1 {
		t.Fatal("API did not advance Application generation for the Spec change")
	}
	reconciler := &Reconciler{Client: admin, APIReader: admin, Scheme: scheme, IngressClassName: "test-class"}
	request := ctrl.Request{NamespacedName: appKey}
	reconcile := func(t *testing.T, r *Reconciler) {
		t.Helper()
		if _, err := r.Reconcile(ctx, request); err != nil {
			t.Fatalf("production Reconcile failed (%T)", err)
		}
	}
	readApp := func(t *testing.T) *paasv1alpha1.Application {
		t.Helper()
		var current paasv1alpha1.Application
		if err := admin.Get(ctx, appKey, &current); err != nil {
			t.Fatalf("Application Get failed (%T)", err)
		}
		return &current
	}
	readDeployment := func(t *testing.T) *appsv1.Deployment {
		t.Helper()
		var list appsv1.DeploymentList
		if err := admin.List(ctx, &list, client.InNamespace(namespace)); err != nil {
			t.Fatalf("Deployment List failed (%T)", err)
		}
		if len(list.Items) != 1 {
			t.Fatalf("got %d Deployments; want exactly one", len(list.Items))
		}
		d := list.Items[0].DeepCopy()
		owner := metav1.GetControllerOf(d)
		if d.UID == "" || d.Generation < 1 || owner == nil || owner.UID != app.UID || owner.Name != app.Name {
			t.Fatal("Deployment lacks real API identity or the Application controller UID")
		}
		if d.Spec.Replicas == nil || *d.Spec.Replicas != 1 || d.Spec.Template.Spec.RestartPolicy != corev1.RestartPolicyAlways {
			t.Fatal("Status reconciliation must retain positive replicas and Always recovery")
		}
		if d.Spec.MinReadySeconds != 10 {
			t.Fatal("Deployment must delegate continuous availability to minReadySeconds=10")
		}
		return d
	}
	assertReady := func(t *testing.T, expected metav1.ConditionStatus) *paasv1alpha1.Application {
		t.Helper()
		current := readApp(t)
		condition := meta.FindStatusCondition(current.Status.Conditions, "Ready")
		if condition == nil {
			t.Fatal("stored Application lacks Ready condition")
		}
		if condition.Status != expected {
			t.Fatalf("stored Ready=%s; want %s", condition.Status, expected)
		}
		if current.Status.ObservedGeneration != current.Generation || condition.ObservedGeneration != current.Generation {
			t.Fatal("stored Status must identify the current Application generation")
		}
		readDeployment(t)
		return current
	}
	completeDeployment := func(t *testing.T) {
		t.Helper()
		d := readDeployment(t)
		// This represents a workload controller observation. It is not evidence
		// of actual Pod execution, rollout completion or a ten-second interval.
		d.Status = appsv1.DeploymentStatus{
			ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1,
			ReadyReplicas: 1, AvailableReplicas: 1,
			Conditions: []appsv1.DeploymentCondition{{Type: appsv1.DeploymentAvailable, Status: corev1.ConditionTrue}},
		}
		if err := admin.Status().Update(ctx, d); err != nil {
			t.Fatalf("controlled Deployment Status update failed (%T)", err)
		}
	}
	healthyExecution := func(t *testing.T, revision string) *corev1.Pod {
		t.Helper()
		d := readDeployment(t)
		template := d.Spec.Template.DeepCopy()
		template.Labels[appsv1.DefaultDeploymentUniqueLabelKey] = revision
		selector := d.Spec.Selector.DeepCopy()
		selector.MatchLabels[appsv1.DefaultDeploymentUniqueLabelKey] = revision
		replicas := int32(1)
		rs := &appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name: revision + "-rs", Namespace: namespace,
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(d, appsv1.SchemeGroupVersion.WithKind("Deployment"))},
			},
			Spec: appsv1.ReplicaSetSpec{Replicas: &replicas, Selector: selector, Template: *template},
		}
		if err := admin.Create(ctx, rs); err != nil {
			t.Fatalf("controlled ReplicaSet Create failed (%T)", err)
		}
		if rs.UID == "" {
			t.Fatal("API did not assign ReplicaSet UID")
		}
		pod := &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name: revision + "-pod", Namespace: namespace, Labels: template.Labels, Annotations: template.Annotations,
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(rs, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))},
			},
			Spec: *template.Spec.DeepCopy(),
		}
		if err := admin.Create(ctx, pod); err != nil {
			t.Fatalf("controlled Pod Create failed (%T)", err)
		}
		if pod.UID == "" {
			t.Fatal("API did not assign Pod UID")
		}
		pod.Status = corev1.PodStatus{
			Phase:      corev1.PodRunning,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}},
			ContainerStatuses: []corev1.ContainerStatus{{
				Name: "application", Image: pod.Spec.Containers[0].Image, ImageID: "synthetic://image",
				Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.Now()}},
			}},
		}
		if err := admin.Status().Update(ctx, pod); err != nil {
			t.Fatalf("controlled healthy Pod Status update failed (%T)", err)
		}
		return pod
	}

	var podA *corev1.Pod
	var deploymentA *appsv1.Deployment
	var generationA int64
	if !t.Run("complete A with current healthy UID chain is Ready", func(t *testing.T) {
		reconcile(t, reconciler)
		assertReady(t, metav1.ConditionFalse)
		deploymentA = readDeployment(t)
		generationA = readApp(t).Generation
		if deploymentA.Generation == generationA {
			t.Fatal("fixture must exercise independent, unequal API-assigned generations")
		}
		podA = healthyExecution(t, "execution-a")
		completeDeployment(t)
		reconcile(t, reconciler)
		assertReady(t, metav1.ConditionTrue)
	}) {
		return
	}
	if !t.Run("Spec B cannot inherit healthy available A", func(t *testing.T) {
		current := readApp(t)
		current.Spec.Image = "nginx:alpine"
		if err := admin.Update(ctx, current); err != nil {
			t.Fatalf("valid Spec B update failed (%T)", err)
		}
		if current.Generation != generationA+1 {
			t.Fatal("API did not independently advance Application generation for B")
		}
		reconcile(t, reconciler)
		d := readDeployment(t)
		if d.Generation != deploymentA.Generation+1 || d.Status.ObservedGeneration != deploymentA.Generation {
			t.Fatal("Spec B must advance Deployment generation while A remains observed")
		}
		if d.Spec.Template.Spec.Containers[0].Image != "nginx:alpine" || d.Status.AvailableReplicas != 1 {
			t.Fatal("fixture must retain A availability while reconciling desired B")
		}
		var oldPod corev1.Pod
		if err := admin.Get(ctx, client.ObjectKeyFromObject(podA), &oldPod); err != nil {
			t.Fatalf("old healthy Pod Get failed (%T)", err)
		}
		if !reflect.DeepEqual(oldPod.Status, podA.Status) {
			t.Fatal("A must remain healthy during the Spec B transition")
		}
		assertReady(t, metav1.ConditionFalse)
	}) {
		return
	}
	if !t.Run("observed complete B aggregate without a current B Pod stays unready", func(t *testing.T) {
		completeDeployment(t)
		d := readDeployment(t)
		if d.Status.ObservedGeneration != d.Generation || d.Generation == readApp(t).Generation {
			t.Fatal("fixture must observe Deployment's own generation, not Application's")
		}
		var pods corev1.PodList
		if err := admin.List(ctx, &pods, client.InNamespace(namespace)); err != nil {
			t.Fatalf("controlled Pod List failed (%T)", err)
		}
		if len(pods.Items) != 1 || pods.Items[0].UID != podA.UID {
			t.Fatal("fixture must contain only the old A execution")
		}
		reconcile(t, reconciler)
		assertReady(t, metav1.ConditionFalse)
	}) {
		return
	}
	if !t.Run("complete B with a current healthy UID chain becomes Ready", func(t *testing.T) {
		healthyExecution(t, "execution-b")
		reconcile(t, reconciler)
		assertReady(t, metav1.ConditionTrue)
	}) {
		return
	}
	if !t.Run("delayed A crash cannot contaminate Ready B", func(t *testing.T) {
		before := assertReady(t, metav1.ConditionTrue)
		if err := admin.Get(ctx, client.ObjectKeyFromObject(podA), podA); err != nil {
			t.Fatalf("old Pod Get failed (%T)", err)
		}
		podA.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse}}
		podA.Status.ContainerStatuses[0].Ready = false
		podA.Status.ContainerStatuses[0].RestartCount = 3
		podA.Status.ContainerStatuses[0].State = corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}
		if err := admin.Status().Update(ctx, podA); err != nil {
			t.Fatalf("controlled delayed A crash Status update failed (%T)", err)
		}
		reconcile(t, reconciler)
		after := assertReady(t, metav1.ConditionTrue)
		if before.ResourceVersion != after.ResourceVersion || !reflect.DeepEqual(before.Status, after.Status) {
			t.Fatal("old execution failure changed current Application Status or resourceVersion")
		}
	}) {
		return
	}
	if !t.Run("unchanged reconciliations preserve Status and Application resourceVersion", func(t *testing.T) {
		before := assertReady(t, metav1.ConditionTrue)
		for repetition := 0; repetition < 3; repetition++ {
			reconcile(t, reconciler)
			after := assertReady(t, metav1.ConditionTrue)
			if before.ResourceVersion != after.ResourceVersion || !reflect.DeepEqual(before.Status, after.Status) {
				t.Fatal("unchanged reconciliation rewrote Application Status or resourceVersion")
			}
		}
	}) {
		return
	}
	if !t.Run("main Application endpoint cannot persist Status", func(t *testing.T) {
		before := assertReady(t, metav1.ConditionTrue)
		attempt := before.DeepCopy()
		attempt.Status = paasv1alpha1.ApplicationStatus{}
		if err := admin.Update(ctx, attempt); err != nil {
			t.Fatalf("main Application endpoint Update failed (%T)", err)
		}
		after := readApp(t)
		if !reflect.DeepEqual(before.Status, after.Status) || !reflect.DeepEqual(before.Spec, after.Spec) || before.Generation != after.Generation {
			t.Fatal("delivered CRD did not isolate Status from main endpoint writes")
		}
	}) {
		return
	}

	t.Run("real Status RBAC denial is observable and only Status grant restores convergence", func(t *testing.T) {
		// This is an envtest certificate-backed user, not an installed Operator
		// ServiceAccount or evidence of its deployed permissions.
		user, err := environment.AddUser(envtest.User{Name: "status-reporter-example"}, config)
		if err != nil {
			t.Fatal("restricted certificate identity setup failed")
		}
		restrictedConfig := user.Config()
		restrictedConfig.Timeout = 10 * time.Second
		restricted, err := client.New(restrictedConfig, client.Options{Scheme: scheme})
		if err != nil {
			t.Fatal("restricted real API client setup failed")
		}
		role := &rbacv1.Role{
			ObjectMeta: metav1.ObjectMeta{Name: "status-reporter", Namespace: namespace},
			Rules: []rbacv1.PolicyRule{
				{APIGroups: []string{paasv1alpha1.GroupVersion.Group}, Resources: []string{"applications"}, ResourceNames: []string{app.Name}, Verbs: []string{"get"}},
				{APIGroups: []string{"apps"}, Resources: []string{"deployments"}, Verbs: []string{"get", "create", "patch"}},
				{APIGroups: []string{"apps"}, Resources: []string{"replicasets"}, Verbs: []string{"get"}},
				{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"list"}},
				{APIGroups: []string{""}, Resources: []string{"configmaps", "secrets", "services"}, Verbs: []string{"get", "list", "create", "patch", "delete"}},
				{APIGroups: []string{"networking.k8s.io"}, Resources: []string{"ingresses"}, Verbs: []string{"get", "create", "patch", "delete"}},
			},
		}
		if err := admin.Create(ctx, role); err != nil {
			t.Fatalf("restricted Role Create failed (%T)", err)
		}
		binding := &rbacv1.RoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: role.Name, Namespace: namespace},
			Subjects:   []rbacv1.Subject{{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "status-reporter-example"}},
			RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.Name},
		}
		if err := admin.Create(ctx, binding); err != nil {
			t.Fatalf("restricted RoleBinding Create failed (%T)", err)
		}
		// Wait only for local RBAC propagation; this is not a workload timer.
		waitPermission := func(resource, subresource, verb string, allowed bool) {
			t.Helper()
			err := wait.PollUntilContextTimeout(ctx, 20*time.Millisecond, 10*time.Second, true, func(ctx context.Context) (bool, error) {
				review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{
					ResourceAttributes: &authorizationv1.ResourceAttributes{
						Namespace: namespace, Group: paasv1alpha1.GroupVersion.Group,
						Resource: resource, Subresource: subresource, Name: app.Name, Verb: verb,
					},
				}}
				if err := restricted.Create(ctx, review); err != nil {
					return false, err
				}
				return review.Status.Allowed == allowed, nil
			})
			if err != nil {
				t.Fatalf("local RBAC permission did not converge for %s/%s %s (%T)", resource, subresource, verb, err)
			}
		}
		waitPermission("applications", "", "get", true)
		for _, verb := range []string{"patch", "update"} {
			waitPermission("applications", "status", verb, false)
		}
		before := assertReady(t, metav1.ConditionTrue)
		// Exercise actual denied update AND patch requests, not merely an access
		// review. Neither request is allowed to alter the stored Status.
		attempt := before.DeepCopy()
		attempt.Status = paasv1alpha1.ApplicationStatus{}
		if err := restricted.Status().Update(ctx, attempt); !apierrors.IsForbidden(err) {
			t.Fatalf("real applications/status Update error=%T; want Forbidden", err)
		}
		if err := restricted.Status().Patch(ctx, before.DeepCopy(), client.RawPatch(types.MergePatchType, []byte(`{"status":{"conditions":[]}}`))); !apierrors.IsForbidden(err) {
			t.Fatalf("real applications/status Patch error=%T; want Forbidden", err)
		}
		limitedReconciler := &Reconciler{Client: restricted, APIReader: restricted, Scheme: scheme, IngressClassName: "test-class"}
		// B is already Ready. Making B's current Pod unready requires a Status
		// change but no new Spec or rollout: all other operations remain allowed.
		var podB corev1.Pod
		if err := admin.Get(ctx, client.ObjectKey{Namespace: namespace, Name: "execution-b-pod"}, &podB); err != nil {
			t.Fatalf("current B Pod Get failed (%T)", err)
		}
		podB.Status.ContainerStatuses[0].Ready = false
		podB.Status.Conditions[0].Status = corev1.ConditionFalse
		if err := admin.Status().Update(ctx, &podB); err != nil {
			t.Fatalf("controlled current B non-readiness update failed (%T)", err)
		}
		_, reconcileErr := limitedReconciler.Reconcile(ctx, request)
		var statusErr apierrors.APIStatus
		if !apierrors.IsForbidden(reconcileErr) || !errors.As(reconcileErr, &statusErr) {
			t.Fatalf("production Reconcile error=%T; want observable wrapped Forbidden", reconcileErr)
		}
		details := statusErr.Status().Details
		if details == nil || details.Group != paasv1alpha1.GroupVersion.Group || details.Kind != "applications" || details.Name != app.Name {
			t.Fatal("Reconcile Forbidden must identify the Application Status target, not another resource")
		}
		afterDenial := readApp(t)
		if before.ResourceVersion != afterDenial.ResourceVersion || !reflect.DeepEqual(before.Status, afterDenial.Status) {
			t.Fatal("denied Status writes changed stored Application Status or resourceVersion")
		}
		readDeployment(t)
		originalRules := append([]rbacv1.PolicyRule(nil), role.Rules...)
		role.Rules = append(role.Rules, rbacv1.PolicyRule{
			APIGroups: []string{paasv1alpha1.GroupVersion.Group}, Resources: []string{"applications/status"},
			ResourceNames: []string{app.Name}, Verbs: []string{"get", "patch", "update"},
		})
		if err := admin.Update(ctx, role); err != nil {
			t.Fatalf("Status-only permission restoration failed (%T)", err)
		}
		if !reflect.DeepEqual(originalRules, role.Rules[:len(originalRules)]) || len(role.Rules) != len(originalRules)+1 {
			t.Fatal("permission restoration modified non-Status permissions")
		}
		for _, verb := range []string{"patch", "update"} {
			waitPermission("applications", "status", verb, true)
		}
		reconcile(t, limitedReconciler)
		recovered := assertReady(t, metav1.ConditionFalse)
		if recovered.ResourceVersion == before.ResourceVersion || !reflect.DeepEqual(before.Spec, recovered.Spec) || recovered.Generation != before.Generation {
			t.Fatal("restored Status permission must converge without changing the same Spec")
		}
		// Restore only the controlled observation; the same Spec can return to
		// Ready using the formerly denied identity.
		podB.Status.ContainerStatuses[0].Ready = true
		podB.Status.Conditions[0].Status = corev1.ConditionTrue
		if err := admin.Status().Update(ctx, &podB); err != nil {
			t.Fatalf("controlled B readiness restoration failed (%T)", err)
		}
		reconcile(t, limitedReconciler)
		final := assertReady(t, metav1.ConditionTrue)
		if !reflect.DeepEqual(before.Spec, final.Spec) || before.Generation != final.Generation {
			t.Fatal("permission recovery changed the Application Spec or its generation")
		}
	})
}
