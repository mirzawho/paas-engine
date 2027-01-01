package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiMeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func readyAssessmentInput() assessmentInput {
	return assessmentInput{
		applicationNamespace: "project", applicationName: "web", applicationUID: "app-uid", applicationGeneration: 4,
		replicas:        new(int32(2)),
		desiredReplicas: 2, deploymentName: "app-web-deployment", deploymentPresent: true, deploymentOwned: true,
		deploymentUID: "deployment-uid", deploymentGeneration: 12, deploymentObservedGeneration: 12,
		deploymentReplicas: 2, updatedReplicas: 2, readyReplicas: 2, availableReplicas: 2,
		deploymentSpecMatches: true, rolloutComplete: true, serviceRequired: true, serviceConverged: true,
		readinessProbeSet: true,
	}
}

func TestMissingDeploymentWithUnlabeledDescendants(t *testing.T) {
	s := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{api.AddToScheme, appsv1.AddToScheme, corev1.AddToScheme} {
		if err := register(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, count := range []int32{0, 1} {
		t.Run(fmt.Sprintf("replicas=%d", count), func(t *testing.T) {
			app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "current", Generation: 1},
				Spec: testWorkloadSpec()}
			app.Spec.Replicas = &count
			name, err := ResourceName(app.Name, "deployment")
			if err != nil {
				t.Fatal(err)
			}
			missing := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace, UID: "old"}}
			rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "old-revision", Namespace: app.Namespace, UID: "rs",
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(missing, appsv1.SchemeGroupVersion.WithKind("Deployment"))}}}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "old-pod", Namespace: app.Namespace, UID: "pod",
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(rs, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))}},
				Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			c := fake.NewClientBuilder().WithScheme(s).WithStatusSubresource(&api.Application{}).WithObjects(app, rs, pod).Build()
			r := ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
			key := client.ObjectKeyFromObject(app)
			_, _ = r.Reconcile(t.Context(), ctrl.Request{NamespacedName: key})
			var live api.Application
			if err := c.Get(t.Context(), key, &live); err != nil {
				t.Fatal(err)
			}
			if live.Status.Replicas != nil || apiMeta.IsStatusConditionTrue(live.Status.Conditions, "Stopped") ||
				!apiMeta.IsStatusConditionFalse(live.Status.Conditions, "Ready") {
				t.Fatal("unverified inventory was treated as complete", live.Status)
			}
			var deployments appsv1.DeploymentList
			if err := c.List(t.Context(), &deployments); err != nil || len(deployments.Items) != 0 {
				t.Fatal("workload created over unverified descendants", err)
			}
			for _, child := range []client.Object{rs, pod} {
				if err := c.Get(t.Context(), client.ObjectKeyFromObject(child), child); err != nil || len(child.GetOwnerReferences()) != 1 {
					t.Fatal("unverified descendant modified", err)
				}
			}
		})
	}
}

func TestReadinessRequiresExactWorkload(t *testing.T) {
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "app-uid"}, Spec: api.ApplicationSpec{
		Image: "nginx", Resources: api.Resources{Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "250m", Memory: "128Mi"}},
	}}
	desired, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	live := desired.DeepCopy()
	pod := &live.Spec.Template.Spec
	pod.RestartPolicy = corev1.RestartPolicyAlways
	pod.DNSPolicy = corev1.DNSClusterFirst
	pod.SchedulerName = corev1.DefaultSchedulerName
	pod.SecurityContext = &corev1.PodSecurityContext{}
	pod.Containers[0].TerminationMessagePath = corev1.TerminationMessagePathDefault
	pod.Containers[0].TerminationMessagePolicy = corev1.TerminationMessageReadFile
	if !matchesDeploymentTarget(live, desired) {
		t.Fatal("API defaults obscured the intended target")
	}
	for name, change := range map[string]func(*corev1.Container){
		"command":     func(c *corev1.Container) { c.Command = []string{"sleep", "3600"} },
		"args":        func(c *corev1.Container) { c.Args = []string{"changed"} },
		"environment": func(c *corev1.Container) { c.Env = []corev1.EnvVar{{Name: "OTHER"}} },
		"liveness":    func(c *corev1.Container) { c.LivenessProbe = &corev1.Probe{} },
	} {
		t.Run(name, func(t *testing.T) {
			drift := live.DeepCopy()
			change(&drift.Spec.Template.Spec.Containers[0])
			if matchesDeploymentTarget(drift, desired) {
				t.Fatal("unsupported execution change accepted as the target")
			}
		})
	}
}

func TestRolloutCountsOnlyActivePods(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := appsv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "app-uid"}}
	labels := SelectorLabels(app)
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: app.Namespace, UID: "deployment-uid"},
		Spec: appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "nginx"}}}}}}
	dep.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(app, api.GroupVersion.WithKind("Application"))}
	one, zero := int32(1), int32(0)
	target := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "target", Namespace: app.Namespace, UID: "target-uid", Generation: 3, Labels: labels,
		OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(dep, appsv1.SchemeGroupVersion.WithKind("Deployment"))}},
		Spec: appsv1.ReplicaSetSpec{Replicas: &one, Template: dep.Spec.Template}, Status: appsv1.ReplicaSetStatus{ObservedGeneration: 3, Replicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}}
	old := target.DeepCopy()
	old.Name, old.UID, old.Spec.Replicas = "old", "old-uid", &zero
	old.Spec.Template.Spec.Containers[0].Image = "nginx:old"
	old.Status = appsv1.ReplicaSetStatus{ObservedGeneration: 3}
	pod := func(name string, rs *appsv1.ReplicaSet, phase corev1.PodPhase) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace, UID: types.UID(name), Labels: labels,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(rs, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))}},
			Status: corev1.PodStatus{Phase: phase, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}}
	}
	active := pod("active", target, corev1.PodRunning)
	unready := pod("pending", target, corev1.PodPending)
	unready.Status.Conditions = nil
	historical := pod("historical", old, corev1.PodSucceeded)
	failed := pod("failed", target, corev1.PodFailed)
	for _, tc := range []struct {
		name  string
		pods  []client.Object
		want  bool
		count int32
	}{
		{"unready and old", []client.Object{unready, pod("previous", old, corev1.PodRunning)}, false, 2},
		{"retained terminal Pods", []client.Object{active, historical, failed}, true, 1},
		{"old Pod still active", []client.Object{active, pod("previous", old, corev1.PodRunning)}, false, 2},
		{"no live target", []client.Object{failed, historical}, false, 0},
		{"surplus active Pod", []client.Object{active, pod("surplus", target, corev1.PodRunning)}, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(target, old).WithObjects(tc.pods...).Build()
			r := &ApplicationReconciler{Reader: reader}
			in := assessmentInput{desiredReplicas: 1}
			got, _, err := r.observeDeploymentRollout(t.Context(), app, dep, &in)
			if in.replicas == nil || *in.replicas != tc.count {
				t.Fatalf("observed replicas %v, want %d", in.replicas, tc.count)
			}
			if err != nil || got != tc.want {
				t.Fatalf("complete=%v, error=%v, want %v", got, err, tc.want)
			}
		})
	}
	// A completed drain is stricter than rollout readiness. Even a Pod
	// whose selector labels were removed is visible through its owner UID.
	dep.Spec.Replicas = &zero
	dep.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(app, api.GroupVersion.WithKind("Application"))}
	target.Spec.Replicas = &zero
	target.Status = appsv1.ReplicaSetStatus{ObservedGeneration: target.Generation}
	terminating := active.DeepCopy()
	terminating.Labels = nil
	now := metav1.Now()
	terminating.DeletionTimestamp = &now
	terminating.Finalizers = []string{"fixture.test/hold"}
	for _, tc := range []struct {
		name string
		pods []client.Object
		want bool
	}{
		{"zero observed", nil, true},
		{"terminal", []client.Object{historical}, false},
		{"terminating with changed labels", []client.Object{terminating}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(target, old).WithObjects(tc.pods...).Build()
			r := ApplicationReconciler{Reader: reader}
			drain, err := r.observeDrain(t.Context(), app, dep)
			if err != nil || drain.complete != tc.want || !drain.targetObserved || drain.replicas == nil || *drain.replicas != 0 {
				t.Fatalf("drain=%+v error=%v", drain, err)
			}
		})
	}
}

func TestMissingReplicaSetWithUnlabeledPod(t *testing.T) {
	s := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{appsv1.AddToScheme, corev1.AddToScheme} {
		if err := register(s); err != nil {
			t.Fatal(err)
		}
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "app-uid"}, Spec: testWorkloadSpec()}
	app.Spec.Replicas = new(int32)
	dep, err := desiredDeployment(app)
	if err != nil {
		t.Fatal(err)
	}
	dep.UID, dep.Generation, dep.Status.ObservedGeneration = "dep", 1, 1
	dep.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(app, api.GroupVersion.WithKind("Application"))}
	missing := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: dep.Name + "-1234", Namespace: app.Namespace, UID: "old-rs"}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "surviving", Namespace: app.Namespace, UID: "pod",
		OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(missing, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))}}}
	for _, parent := range []*appsv1.Deployment{dep, nil} {
		reader := fake.NewClientBuilder().WithScheme(s).WithObjects(pod).Build()
		r := ApplicationReconciler{Reader: reader}
		drain, err := r.observeDrain(t.Context(), app, parent)
		var ownership *OwnershipConflict
		if !errors.As(err, &ownership) || drain.complete || drain.replicas != nil {
			t.Fatalf("unverified Pod yielded drain %+v, %v", drain, err)
		}
	}
	missing.Name = "unrelated-1234"
	pod.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(missing, appsv1.SchemeGroupVersion.WithKind("ReplicaSet"))}
	r := ApplicationReconciler{Reader: fake.NewClientBuilder().WithScheme(s).WithObjects(pod).Build()}
	drain, err := r.observeDrain(t.Context(), app, dep)
	if err != nil || !drain.complete {
		t.Fatal("unrelated Pod blocked drain", err)
	}
}

func TestUntrustedDescendantsWithholdCount(t *testing.T) {
	scheme := runtime.NewScheme()
	for _, register := range []func(*runtime.Scheme) error{appsv1.AddToScheme, corev1.AddToScheme} {
		if err := register(scheme); err != nil {
			t.Fatal(err)
		}
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "app-uid"}}
	metadata := metav1.ObjectMeta{Name: "orphan", Namespace: app.Namespace, UID: "orphan-uid", Labels: SelectorLabels(app)}
	for _, child := range []client.Object{&appsv1.ReplicaSet{ObjectMeta: metadata}, &corev1.Pod{ObjectMeta: metadata}} {
		reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(child).Build()
		r := ApplicationReconciler{Reader: reader}
		drain, err := r.observeDrain(t.Context(), app, nil)
		var ownership *OwnershipConflict
		if !errors.As(err, &ownership) || drain.complete || drain.replicas != nil {
			t.Fatalf("unverified descendant %T yielded drain %+v, %v", child, drain, err)
		}
	}
}

func TestAssessApplicationReady(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(*assessmentInput)
		wantStatus metav1.ConditionStatus
		wantReason string
	}{
		{name: "all current evidence", wantStatus: metav1.ConditionTrue, wantReason: readyReason},
		{name: "deployment generation is stale", mutate: func(in *assessmentInput) { in.deploymentObservedGeneration-- }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "deployment reports a stalled target", mutate: func(in *assessmentInput) {
			in.deploymentConditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
		}, wantStatus: metav1.ConditionFalse, wantReason: applyFailureReason},
		{name: "old replicas remain", mutate: func(in *assessmentInput) { in.rolloutComplete = false }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "replicas are unavailable", mutate: func(in *assessmentInput) { in.availableReplicas-- }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "ready count differs", mutate: func(in *assessmentInput) { in.readyReplicas-- }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "surplus replicas", mutate: func(in *assessmentInput) { in.deploymentReplicas++ }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "updated count differs", mutate: func(in *assessmentInput) { in.updatedReplicas-- }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "deployment spec differs", mutate: func(in *assessmentInput) { in.deploymentSpecMatches = false }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "deployment ownership conflict", mutate: func(in *assessmentInput) { in.deploymentOwned = false }, wantStatus: metav1.ConditionFalse, wantReason: ownershipReason},
		{name: "required service pending", mutate: func(in *assessmentInput) { in.serviceConverged = false }, wantStatus: metav1.ConditionFalse, wantReason: dependencyReason},
		{name: "worker needs no service", mutate: func(in *assessmentInput) {
			in.serviceRequired = false
			in.serviceConverged = false
			in.readinessProbeSet = false
		}, wantStatus: metav1.ConditionTrue, wantReason: readyReason},
		{name: "zero desired", mutate: func(in *assessmentInput) { in.desiredReplicas = 0 }, wantStatus: metav1.ConditionFalse, wantReason: progressingReason},
		{name: "apply failed", mutate: func(in *assessmentInput) { in.failureReason = applyFailureReason }, wantStatus: metav1.ConditionFalse, wantReason: applyFailureReason},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			in := readyAssessmentInput()
			if test.mutate != nil {
				test.mutate(&in)
			}
			got := assessApplicationReady(in)
			if got.condition.Status != test.wantStatus || got.condition.Reason != test.wantReason {
				t.Fatalf("condition = %s/%s, want %s/%s", got.condition.Status, got.condition.Reason, test.wantStatus, test.wantReason)
			}
			if got.condition.ObservedGeneration != in.applicationGeneration || got.input.applicationUID != in.applicationUID {
				t.Fatal("assessment was not tagged with the current Application identity")
			}
			if test.name == "worker needs no service" && !strings.Contains(got.condition.Message, "does not verify HTTP application health") {
				t.Fatal("worker readiness did not document the HTTP health limitation")
			}
		})
	}
}

func TestStatusDiagnostics(t *testing.T) {
	// Operation errors can include arbitrary provider data. Only the
	// fixed diagnostic category and object identity belong in status.
	providerErr := errors.New("untrusted detail")
	for _, tc := range []struct {
		name   string
		err    error
		reason string
	}{
		{"ownership", &OwnershipConflict{Kind: "Service", Reason: providerErr.Error()}, ownershipReason},
		{"dependency", serviceFailure("CreateFailed", providerErr), dependencyReason},
		{"apply", providerErr, applyFailureReason},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := readyAssessmentInput()
			in.failureReason = statusFailureReason(tc.err)
			cond := assessApplicationReady(in).condition
			if cond.Status != metav1.ConditionFalse || cond.Reason != tc.reason || strings.Contains(cond.Message, providerErr.Error()) {
				t.Fatalf("unexpected diagnostic: %#v", cond)
			}
		})
	}
	in := readyAssessmentInput()
	in.applicationName = strings.Repeat("x", 253)
	in.deploymentName = strings.Repeat("y", 253)
	cond := assessApplicationReady(in).condition
	if len([]rune(cond.Message)) != 512 {
		t.Fatal("overlong message was not bounded")
	}
}

func TestLifecycleAssessment(t *testing.T) {
	tests := []struct {
		name   string
		change func(*assessmentInput)
		want   metav1.ConditionStatus
		reason string
	}{
		{"running", func(in *assessmentInput) {}, metav1.ConditionFalse, "Running"},
		{"foreign capacity", func(in *assessmentInput) { in.deploymentOwned = false }, metav1.ConditionFalse, "Starting"},
		{"starting", func(in *assessmentInput) { in.availableReplicas = 0 }, metav1.ConditionFalse, "Starting"},
		{"inventory unavailable", func(in *assessmentInput) { in.desiredReplicas = 0; in.drainFailure = applyFailureReason }, metav1.ConditionUnknown, applyFailureReason},
		{"active", func(in *assessmentInput) { in.desiredReplicas = 0; in.drain.active = true }, metav1.ConditionFalse, "Stopping"},
		{"unconfirmed", func(in *assessmentInput) { in.desiredReplicas = 0 }, metav1.ConditionUnknown, "Stopping"},
		{"drained despite Service error", func(in *assessmentInput) {
			in.desiredReplicas = 0
			in.drain.complete = true
			in.failureReason = dependencyReason
		}, metav1.ConditionTrue, "Stopped"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := readyAssessmentInput()
			tc.change(&in)
			out := assessApplicationReady(in)
			if out.stopped.Status != tc.want || out.stopped.Reason != tc.reason || out.stopped.ObservedGeneration != in.applicationGeneration {
				t.Fatal("incorrect lifecycle condition", out.stopped)
			}
			if in.desiredReplicas == 0 && out.condition.Status != metav1.ConditionFalse {
				t.Fatal("stopped intent reported ready")
			}
			if in.failureReason != "" && out.condition.Reason != in.failureReason {
				t.Fatal("independent resource failure was lost")
			}
		})
	}
}

func TestUnreadableDeploymentInvalidatesStatus(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	app := &api.Application{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "app", Generation: 1},
		Spec:       api.ApplicationSpec{Replicas: new(int32)},
		Status: api.ApplicationStatus{ObservedGeneration: 1, Replicas: new(int32(1)),
			Conditions: []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue, Reason: "Ready"}}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&api.Application{}).WithObjects(app).Build()
	name, err := ResourceName(app.Name, "deployment")
	if err != nil {
		t.Fatal(err)
	}
	r := ApplicationReconciler{Client: c, Reader: failingReader{Reader: c, key: client.ObjectKey{Namespace: app.Namespace, Name: name}},
		Protected: func(context.Context) error { return nil }}
	if _, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(app)}); err == nil {
		t.Fatal("unexpected success on deployment read failure")
	}
	var live api.Application
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(app), &live); err != nil {
		t.Fatal(err)
	}
	if live.Status.Replicas != nil || !apiMeta.IsStatusConditionFalse(live.Status.Conditions, "Ready") ||
		!apiMeta.IsStatusConditionPresentAndEqual(live.Status.Conditions, "Stopped", metav1.ConditionUnknown) {
		t.Fatal("deployment failure preserved success evidence")
	}
}

func TestDeletingDeploymentInvalidatesCompletion(t *testing.T) {
	for _, replicas := range []int32{0, 2} {
		t.Run(fmt.Sprint(replicas), func(t *testing.T) {
			scheme := runtime.NewScheme()
			for _, register := range []func(*runtime.Scheme) error{api.AddToScheme, appsv1.AddToScheme} {
				if err := register(scheme); err != nil {
					t.Fatal(err)
				}
			}
			in := readyAssessmentInput()
			in.desiredReplicas = replicas
			in.drain.complete = true
			previous := assessApplicationReady(in)
			app := &api.Application{
				ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: in.applicationUID, Generation: in.applicationGeneration},
				Spec: api.ApplicationSpec{Image: "nginx", Replicas: &replicas, Resources: api.Resources{
					Requests: api.Quantities{CPU: "100m", Memory: "64Mi"}, Limits: api.Quantities{CPU: "250m", Memory: "128Mi"},
				}},
				Status: api.ApplicationStatus{ObservedGeneration: in.applicationGeneration,
					Replicas:   &replicas,
					Conditions: []metav1.Condition{previous.condition, previous.stopped}},
			}
			dep, err := desiredDeployment(app)
			if err != nil {
				t.Fatal(err)
			}
			now := metav1.Now()
			dep.UID = in.deploymentUID
			dep.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(app, api.GroupVersion.WithKind("Application"))}
			dep.DeletionTimestamp = &now
			dep.Finalizers = []string{"test.example/hold"}
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&api.Application{}).WithObjects(app, dep).Build()
			r := ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
			key := client.ObjectKeyFromObject(app)
			result, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: key})
			if err == nil && result.RequeueAfter == 0 {
				t.Fatal("deletion must be reassessed")
			}
			var live api.Application
			if err := c.Get(t.Context(), key, &live); err != nil {
				t.Fatal(err)
			}
			if !apiMeta.IsStatusConditionFalse(live.Status.Conditions, "Ready") || apiMeta.IsStatusConditionTrue(live.Status.Conditions, "Stopped") ||
				(replicas == 0 && !apiMeta.IsStatusConditionPresentAndEqual(live.Status.Conditions, "Stopped", metav1.ConditionUnknown)) {
				t.Fatal("deleting Deployment retained completion evidence", live.Status.Conditions)
			}
		})
	}
}

func TestStatusGenerationGuard(t *testing.T) {
	tests := []struct {
		name     string
		appUID   types.UID
		appGen   int64
		replicas int32
	}{
		{name: "application name reused", appUID: "replacement-uid", appGen: 4, replicas: 2},
		{name: "new Application generation", appUID: "app-uid", appGen: 5, replicas: 2},
		{name: "stale replica request", appUID: "app-uid", appGen: 4, replicas: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := api.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: test.appUID, Generation: test.appGen}}
			app.Spec.Replicas = &test.replicas
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&api.Application{}).WithObjects(app).Build()
			writer := &ApplicationReconciler{Client: c, Reader: c, Protected: func(context.Context) error { return nil }}
			result := assessApplicationReady(readyAssessmentInput())
			if err := writer.writeAssessment(t.Context(), result); !errors.Is(err, errTargetChanged) {
				t.Fatalf("stale assessment result = %v, want errTargetChanged", err)
			}
		})
	}
}

type statusPatchCounter struct {
	client.Client
	patches int
}

func (c *statusPatchCounter) Status() client.SubResourceWriter {
	return &countedStatusWriter{SubResourceWriter: c.Client.Status(), patches: &c.patches}
}

type countedStatusWriter struct {
	client.SubResourceWriter
	patches *int
}

func (w *countedStatusWriter) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	*w.patches++
	return w.SubResourceWriter.Patch(ctx, obj, patch, opts...)
}

func TestConditionTransitionTime(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	app := &api.Application{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "project", UID: "app-uid", Generation: 4}}
	base := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&api.Application{}).WithObjects(app).Build()
	c := &statusPatchCounter{Client: base}
	app.Spec.Replicas = new(int32(2))
	if err := base.Update(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	writer := &ApplicationReconciler{Client: c, Reader: base, Protected: func(context.Context) error { return nil }}
	in := readyAssessmentInput()
	in.failureReason = applyFailureReason
	if err := writer.writeAssessment(t.Context(), assessApplicationReady(in)); err != nil {
		t.Fatal(err)
	}
	var first api.Application
	if err := base.Get(t.Context(), client.ObjectKeyFromObject(app), &first); err != nil {
		t.Fatal(err)
	}
	firstCondition := apiMeta.FindStatusCondition(first.Status.Conditions, readyConditionType)
	if firstCondition == nil || firstCondition.LastTransitionTime.IsZero() {
		t.Fatal("initial Ready condition has no transition time")
	}
	if err := writer.writeAssessment(t.Context(), assessApplicationReady(in)); err != nil {
		t.Fatal(err)
	}
	var repeated api.Application
	if err := base.Get(t.Context(), client.ObjectKeyFromObject(app), &repeated); err != nil {
		t.Fatal(err)
	}
	repeatedCondition := apiMeta.FindStatusCondition(repeated.Status.Conditions, readyConditionType)
	if repeatedCondition == nil || !repeatedCondition.LastTransitionTime.Equal(&firstCondition.LastTransitionTime) || c.patches != 1 {
		t.Fatalf("no-op status changed transition time or performed an extra patch: patches=%d", c.patches)
	}

	changedReason := in
	changedReason.failureReason = dependencyReason
	if err := writer.writeAssessment(t.Context(), assessApplicationReady(changedReason)); err != nil {
		t.Fatal(err)
	}
	var transitioned api.Application
	if err := base.Get(t.Context(), client.ObjectKeyFromObject(app), &transitioned); err != nil {
		t.Fatal(err)
	}
	condition := apiMeta.FindStatusCondition(transitioned.Status.Conditions, readyConditionType)
	if condition == nil || condition.Status != metav1.ConditionFalse || !condition.LastTransitionTime.Equal(&firstCondition.LastTransitionTime) || c.patches != 2 {
		t.Fatalf("status transition was not patched: condition=%v patches=%d", condition, c.patches)
	}
}
