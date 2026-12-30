//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"k8s.io/apimachinery/pkg/api/equality"
	"testing"
	"time"

	operator "github.com/mirzawho/paas-engine/modules/operator/internal/controller"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

func TestCurrentGenerationReady(t *testing.T) {
	admin, writer, app, control := serviceFixture(t, "current-generation-ready", 80, fixtureNginx)
	ctx := t.Context()
	applications := writer.Resource(apps).Namespace(app.GetNamespace())
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	deployments := admin.AppsV1().Deployments(app.GetNamespace())
	if condition := waitReadyObservation(t, applications, app, control, "True"); condition == nil {
		t.Fatal("baseline Application did not report current Ready=True")
	}
	initial, err := deployments.Get(ctx, name, metav1.GetOptions{})
	if err != nil || initial.Status.ObservedGeneration < initial.Generation || initial.Status.AvailableReplicas != 1 || initial.Status.ReadyReplicas != 1 || initial.Status.UpdatedReplicas != 1 || initial.Status.Replicas != 1 {
		t.Fatal("baseline Deployment counters did not converge", err)
	}
	oldPodUID := readyDeploymentPod(t, admin, initial).UID

	t.Logf("initial Ready=True Application generation=%d control UID=%s generation=%d Deployment generation=%d", app.GetGeneration(), control.GetUID(), control.GetGeneration(), initial.Generation)
	failedImage := "nginx@sha256:0000000000000000000000000000000000000000000000000000000000000000"
	failed, err := applications.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"image":"`+failedImage+`"}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal("configuration writer could not request the failing image")
	}
	if failed.GetGeneration() <= app.GetGeneration() {
		t.Fatal("failing image did not create a new Application generation")
	}
	condition := waitReadyObservation(t, applications, failed, control, "False")
	if condition == nil {
		t.Fatal("current failed image generation did not report Ready=False")
	}
	var observedDeployment *appsv1.Deployment
	err = wait.PollUntilContextTimeout(ctx, time.Second, 4*time.Minute, true, func(ctx context.Context) (bool, error) {
		deployment, err := deployments.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		observedDeployment = deployment
		if deployment.UID != initial.UID || deployment.Generation <= initial.Generation || deployment.Spec.Template.Spec.Containers[0].Image != failedImage || deployment.Status.ObservedGeneration < deployment.Generation || deployment.Status.AvailableReplicas != 1 || deployment.Status.UpdatedReplicas != 1 || deployment.Status.Replicas != 2 || deployment.Status.ReadyReplicas != 1 {
			return false, nil
		}
		pods, err := admin.CoreV1().Pods(app.GetNamespace()).List(ctx, metav1.ListOptions{LabelSelector: labels.Set(deployment.Spec.Selector.MatchLabels).String()})
		if err != nil {
			return false, err
		}
		oldReady, failedPull := false, false
		for i := range pods.Items {
			pod := &pods.Items[i]
			if pod.UID == oldPodUID && pod.DeletionTimestamp == nil && podReadyCondition(pod) {
				oldReady = true
			}
			if pod.DeletionTimestamp == nil && pod.Spec.Containers[0].Image == failedImage && len(pod.Status.ContainerStatuses) == 1 {
				waiting := pod.Status.ContainerStatuses[0].State.Waiting
				failedPull = waiting != nil && (waiting.Reason == "ErrImagePull" || waiting.Reason == "ImagePullBackOff")
			}
		}
		return oldReady && failedPull, nil
	})
	if err != nil {
		t.Fatalf("failed target did not preserve old ready capacity and report image pull failure: %v", err)
	}
	currentCondition := waitReadyObservation(t, applications, failed, control, "False")
	if currentCondition == nil || observedDeployment.Status.AvailableReplicas < 1 || observedDeployment.Status.Replicas <= observedDeployment.Status.AvailableReplicas {
		t.Fatal("old Deployment availability was incorrectly accepted as current target readiness")
	}
	t.Logf("current failed image Application generation=%d Ready=False Deployment generation=%d observed=%d replicas=%d updated=%d ready=%d available=%d preservedPod=%s", failed.GetGeneration(), observedDeployment.Generation, observedDeployment.Status.ObservedGeneration, observedDeployment.Status.Replicas, observedDeployment.Status.UpdatedReplicas, observedDeployment.Status.ReadyReplicas, observedDeployment.Status.AvailableReplicas, oldPodUID)

	recovered, err := applications.Patch(ctx, app.GetName(), types.MergePatchType, []byte(`{"spec":{"image":"`+fixtureNginx+`"}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal("configuration writer could not restore the known image")
	}
	if recovered.GetUID() != app.GetUID() || recovered.GetGeneration() <= failed.GetGeneration() {
		t.Fatal("image recovery did not advance the original Application")
	}
	if condition := waitReadyObservation(t, applications, recovered, control, "True"); condition == nil {
		t.Fatal("recovered Application generation did not report current Ready=True")
	}
	stable, err := deployments.Get(ctx, name, metav1.GetOptions{})
	if err != nil || stable.UID != initial.UID || stable.Spec.Template.Spec.Containers[0].Image != fixtureNginx || stable.Status.ObservedGeneration < stable.Generation || stable.Status.Replicas != 1 || stable.Status.UpdatedReplicas != 1 || stable.Status.ReadyReplicas != 1 || stable.Status.AvailableReplicas != 1 {
		t.Fatal("recovered Deployment counters did not converge", err)
	}
	t.Logf("recovered Ready=True Application generation=%d Deployment generation=%d observed=%d", recovered.GetGeneration(), stable.Generation, stable.Status.ObservedGeneration)
}

func TestMinReadySeconds(t *testing.T) {
	admin, writer, app, control := serviceFixture(t, "min-ready-seconds", 80, fixtureNginx)
	applications := writer.Resource(apps).Namespace(app.GetNamespace())
	app, err := applications.Patch(t.Context(), app.GetName(), types.MergePatchType, []byte(`{"spec":{"image":"paas-engine/probe-fixture:v1","probe":{"startup":{"path":"/startup"},"readiness":{"path":"/ready"}}}}`), metav1.PatchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	waitReadyObservation(t, applications, app, control, "False")
	condition := waitReadyObservation(t, applications, app, control, "True")
	if condition == nil {
		t.Fatal("Application did not become ready")
	}
	name, err := operator.ResourceName(app.GetName(), "deployment")
	if err != nil {
		t.Fatal(err)
	}
	deployment, err := admin.AppsV1().Deployments(app.GetNamespace()).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil || deployment.Spec.Template.Spec.Containers[0].Image != "paas-engine/probe-fixture:v1" || deployment.Spec.MinReadySeconds != 10 || deployment.Status.ObservedGeneration < deployment.Generation || deployment.Status.AvailableReplicas != 1 {
		t.Fatal("Deployment did not expose actual minReadySeconds availability", err)
	}
	pod := readyDeploymentPod(t, admin, deployment)
	var podReadyAt time.Time
	for _, podCondition := range pod.Status.Conditions {
		if podCondition.Type == corev1.PodReady && podCondition.Status == corev1.ConditionTrue {
			podReadyAt = podCondition.LastTransitionTime.Time
			break
		}
	}
	applicationReadyAt, ok := condition["lastTransitionTime"].(string)
	if !ok || podReadyAt.IsZero() {
		t.Fatal("missing current Pod or Application Ready transition timestamp")
	}
	readyTime, err := time.Parse(time.RFC3339Nano, applicationReadyAt)
	if err != nil {
		t.Fatal("invalid Application Ready transition timestamp")
	}
	if readyTime.Before(podReadyAt.Add(10 * time.Second)) {
		t.Fatalf("Application reported Ready before Deployment availability interval: podReady=%s applicationReady=%s", podReadyAt, readyTime)
	}
	t.Logf("PodReady=%s DeploymentAvailable=%d ApplicationReady=%s minReadySeconds=%d", podReadyAt, deployment.Status.AvailableReplicas, readyTime, deployment.Spec.MinReadySeconds)
}

func waitReadyObservation(t *testing.T, applications dynamic.ResourceInterface, expectedApp, expectedControl *unstructured.Unstructured, wanted string) map[string]any {
	t.Helper()
	var found map[string]any
	err := wait.PollUntilContextTimeout(t.Context(), 250*time.Millisecond, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		live, err := applications.Get(ctx, expectedApp.GetName(), metav1.GetOptions{})
		if err != nil {
			return false, nil
		}
		if live.GetUID() != expectedApp.GetUID() || live.GetGeneration() != expectedApp.GetGeneration() {
			return false, nil
		}
		observedGeneration, ok, err := unstructured.NestedInt64(live.Object, "status", "observedGeneration")
		if err != nil || !ok || observedGeneration != expectedApp.GetGeneration() {
			return false, nil
		}
		controlUID, _, _ := unstructured.NestedString(live.Object, "status", "observedControl", "uid")
		controlGeneration, controlGenerationFound, _ := unstructured.NestedInt64(live.Object, "status", "observedControl", "generation")
		if controlUID != string(expectedControl.GetUID()) || !controlGenerationFound || controlGeneration != expectedControl.GetGeneration() {
			return false, nil
		}
		conditions, _, err := unstructured.NestedSlice(live.Object, "status", "conditions")
		if err != nil {
			return false, nil
		}
		for _, value := range conditions {
			condition, ok := value.(map[string]any)
			if !ok || condition["type"] != "Ready" {
				continue
			}
			conditionGeneration, ok := condition["observedGeneration"].(int64)
			if ok && conditionGeneration == expectedApp.GetGeneration() {
				if condition["status"] != wanted {
					if wanted == "False" && condition["status"] == "True" {
						return false, fmt.Errorf("unexpected current Ready=True for generation %d", conditionGeneration)
					}
					return false, nil
				}
				found = condition
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		t.Fatalf("Application did not report current Ready=%s for generation %d: %v", wanted, expectedApp.GetGeneration(), err)
	}
	return found
}

func readyDeploymentPod(t *testing.T, admin *kubernetes.Clientset, deployment *appsv1.Deployment) *corev1.Pod {
	t.Helper()
	pods, err := admin.CoreV1().Pods(deployment.Namespace).List(t.Context(), metav1.ListOptions{LabelSelector: labels.Set(deployment.Spec.Selector.MatchLabels).String()})
	if err != nil {
		t.Fatal("list current Deployment Pods")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.DeletionTimestamp != nil || !podReadyCondition(pod) {
			continue
		}
		replicaSetRef := metav1.GetControllerOf(pod)
		if replicaSetRef == nil || replicaSetRef.Kind != "ReplicaSet" || replicaSetRef.APIVersion != appsv1.SchemeGroupVersion.String() {
			continue
		}
		replicaSet, err := admin.AppsV1().ReplicaSets(pod.Namespace).Get(t.Context(), replicaSetRef.Name, metav1.GetOptions{})
		if err != nil || replicaSet.UID != replicaSetRef.UID {
			continue
		}
		deploymentRef := metav1.GetControllerOf(replicaSet)
		if deploymentRef == nil || deploymentRef.Kind != "Deployment" || deploymentRef.APIVersion != appsv1.SchemeGroupVersion.String() || deploymentRef.Name != deployment.Name || deploymentRef.UID != deployment.UID || replicaSet.DeletionTimestamp != nil {
			continue
		}
		// A Deployment can still own an older available ReplicaSet. The
		// stability interval starts with the current template's Pod.
		template := replicaSet.Spec.Template.DeepCopy()
		delete(template.Labels, appsv1.DefaultDeploymentUniqueLabelKey)
		if equality.Semantic.DeepEqual(*template, deployment.Spec.Template) {
			t.Logf("current Deployment=%s ReplicaSet=%s Pod=%s", deployment.UID, replicaSet.UID, pod.UID)
			return pod
		}
	}
	t.Fatal("no Ready Pod found through the current Deployment ownership chain")
	return nil
}

func podReadyCondition(pod *corev1.Pod) bool {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}
