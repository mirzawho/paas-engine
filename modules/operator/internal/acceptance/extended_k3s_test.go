//go:build integration && k3s

package acceptance

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestConsumeASecretBaseAndConvergeEnvironmentRemovalAndDestinationChanges(t *testing.T) {
	h := newLiveHarness(t)
	base := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "phase1-auto-secret-base-" + h.runID, Namespace: liveNamespace}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{"PHASE1_BASE": []byte("old-secret-base")}}
	if err := h.kube.Create(h.ctx, base); err != nil {
		t.Fatal("synthetic Secret base could not be created")
	}
	baseUID := base.UID
	t.Cleanup(func() {
		var current corev1.Secret
		if h.kube.Get(h.ctx, client.ObjectKeyFromObject(base), &current) == nil && current.UID == baseUID {
			if err := h.kube.Delete(h.ctx, &current, client.Preconditions{UID: &baseUID}); err != nil && !apierrors.IsNotFound(err) {
				t.Error("created Secret base cleanup failed")
			}
		}
	})
	if h.kube.Get(h.ctx, client.ObjectKeyFromObject(base), base) != nil {
		t.Fatal("Secret base snapshot could not be read")
	}
	beforeBase := base.DeepCopy()
	entries := []byte(`[{"name":"PHASE1_BASE","value":"new-secret-base","secret":true,"overwrite":false},{"name":"PHASE1_PUBLIC","value":"public-before"},{"name":"PHASE1_SECRET","value":"secret-before","secret":true},{"name":"PHASE1_FLAG","value":false}]`)
	source := &paasv1alpha1.BaseEnvSource{Kind: "Secret", Name: base.Name}
	appA := h.runtimeApplication(t, "secret-a", entries, source)
	appB := h.runtimeApplication(t, "secret-b", nil, source)
	configureRuntimeHTTP(t, h, appA)
	configureRuntimeHTTP(t, h, appB)
	executionA := h.ready(t, appA, 2*time.Minute)
	executionB := h.ready(t, appB, 2*time.Minute)
	domainA, domainB := "http://"+appA.Name+".local/", "http://"+appB.Name+".local/"
	first := h.runtimeValues(t, domainA)
	otherBefore := h.runtimeValues(t, domainB)
	if first["PHASE1_BASE"].Value != "old-secret-base" || otherBefore["PHASE1_BASE"].Value != "old-secret-base" {
		t.Error("false/default overwrite did not preserve the consumed Secret base")
	}
	assertRuntimeDestinations(t, executionA, map[string]string{"PHASE1_PUBLIC": "ConfigMap", "PHASE1_SECRET": "Secret", "PHASE1_FLAG": "ConfigMap"})
	from := executionA.deployment.Spec.Template.Spec.Containers[0].EnvFrom
	if len(from) != 1 || from[0].SecretRef == nil || from[0].SecretRef.Name != base.Name || from[0].ConfigMapRef != nil {
		t.Error("existing Secret base was not attached through its own reference")
	}
	h.update(t, appA, func(app *paasv1alpha1.Application) {
		for i := range app.Spec.Env {
			var name string
			_ = json.Unmarshal(app.Spec.Env[i].Name, &name)
			if name == "PHASE1_BASE" {
				app.Spec.Env[i].Overwrite = true
			}
		}
	})
	beforeTransition := h.ready(t, appA, 2*time.Minute)
	overlay := h.runtimeValues(t, domainA)
	if overlay["PHASE1_BASE"].Value != "new-secret-base" {
		t.Error("true overwrite did not reach only the selected consumer")
	}
	assertRuntimeDestinations(t, beforeTransition, map[string]string{"PHASE1_BASE": "Secret", "PHASE1_PUBLIC": "ConfigMap", "PHASE1_SECRET": "Secret", "PHASE1_FLAG": "ConfigMap"})
	oldSources := runtimeEnvironmentSources(beforeTransition)
	h.update(t, appA, func(app *paasv1alpha1.Application) {
		app.Spec.Env = nil
		if err := json.Unmarshal([]byte(`[{"name":"PHASE1_BASE","value":"new-secret-base","secret":true,"overwrite":true},{"name":"PHASE1_SECRET","value":"now-public","secret":false},{"name":"PHASE1_FLAG","value":"now-secret","secret":true}]`), &app.Spec.Env); err != nil {
			t.Fatal("replacement env fixture could not be decoded")
		}
	})
	final := h.ready(t, appA, 2*time.Minute)
	values := h.runtimeValues(t, domainA)
	if values["PHASE1_PUBLIC"].Present || values["PHASE1_SECRET"].Value != "now-public" || values["PHASE1_FLAG"].Value != "now-secret" || values["PHASE1_BASE"].Value != "new-secret-base" {
		t.Error("removal or destination transitions did not reach the new process")
	}
	assertRuntimeDestinations(t, final, map[string]string{"PHASE1_BASE": "Secret", "PHASE1_SECRET": "ConfigMap", "PHASE1_FLAG": "Secret"})
	if final.pod.UID == beforeTransition.pod.UID {
		t.Error("valid environment change did not create a fresh process")
	}
	currentSources := runtimeEnvironmentSources(final)
	h.poll(t, "obsolete owned environment source retirement", 20*time.Second, func() bool {
		for id, source := range oldSources {
			if _, current := currentSources[id]; current {
				continue
			}
			if err := h.kube.Get(h.ctx, client.ObjectKeyFromObject(source), source); !apierrors.IsNotFound(err) {
				return false
			}
		}
		return true
	})
	var afterBase corev1.Secret
	if h.kube.Get(h.ctx, client.ObjectKeyFromObject(base), &afterBase) != nil || !reflect.DeepEqual(beforeBase, &afterBase) {
		t.Error("Secret base data, metadata or ownership changed")
	}
	if !reflect.DeepEqual(otherBefore, h.runtimeValues(t, domainB)) {
		t.Error("another Secret-base consumer's process changed")
	}
	otherAfter := h.ready(t, appB, 2*time.Minute)
	if !apiequality.Semantic.DeepEqual(executionB.deployment.Spec.Template, otherAfter.deployment.Spec.Template) {
		t.Error("another Secret-base consumer's execution template changed")
	}
	t.Log("Secret-base isolation, env removal and both destination transitions passed through actual processes")
}

func TestConvergeChangedDomainAndMatchingImagePortOverHTTP(t *testing.T) {
	h := newLiveHarness(t)
	app := h.runtimeApplication(t, "changed-network", nil, nil)
	configureRuntimeHTTP(t, h, app)
	first := h.ready(t, app, 2*time.Minute)
	originalUID := first.deployment.UID
	beforeValues := h.runtimeValues(t, "http://"+app.Name+".local/")
	domainB := "next-" + app.Name + ".local"
	h.update(t, app, func(current *paasv1alpha1.Application) { current.Spec.Domain = &domainB })
	changed := h.ready(t, app, 2*time.Minute)
	if !reflect.DeepEqual(beforeValues, h.runtimeValues(t, "http://"+domainB+"/")) {
		t.Error("domain-only update changed the runtime process response")
	}
	if changed.deployment.UID != originalUID {
		t.Error("domain change replaced Deployment identity")
	}
	h.update(t, app, func(current *paasv1alpha1.Application) {
		port := int32(80)
		current.Spec.Port = &port
		current.Spec.Image = "nginx:latest"
	})
	final := h.ready(t, app, 3*time.Minute)
	lastStatus := 0
	category := "request unavailable"
	converged := false
	defer func() {
		if !converged {
			t.Logf("nginx HTTP convergence: last status=%d, category=%s", lastStatus, category)
		}
	}()
	h.poll(t, "HTTP 200 and the nginx page through the changed domain", 45*time.Second, func() bool {
		body, status, err := h.fetch(t, "http://"+domainB+"/")
		lastStatus = status
		category = "request unavailable"
		if err != nil {
			return false
		}
		category = "HTTP status or nginx page mismatch"
		converged = status == http.StatusOK && bytes.Contains(body, []byte("Welcome to nginx!"))
		return converged
	})
	if final.deployment.UID != originalUID {
		t.Error("valid image/port change replaced Deployment identity")
	}
	t.Logf("domain and matching image/port changes passed over HTTP with stable Deployment UID; image %s", final.imageDigest)
}

func TestKeepSyntheticEnvironmentSentinelsOutOfObservableMetadataAndLogs(t *testing.T) {
	h := newLiveHarness(t)
	since := metav1.Now()
	publicSentinel := "PHASE1_SYNTHETIC_PUBLIC_" + h.runID
	secretSentinel := "PHASE1_SYNTHETIC_SECRET_" + h.runID
	entries, _ := json.Marshal([]map[string]any{{"name": "PHASE1_PUBLIC", "value": publicSentinel}, {"name": "PHASE1_SECRET", "value": secretSentinel, "secret": true}})
	app := h.runtimeApplication(t, "sentinels", entries, nil)
	configureRuntimeHTTP(t, h, app)
	execution := h.ready(t, app, 2*time.Minute)
	values := h.runtimeValues(t, "http://"+app.Name+".local/")
	if values["PHASE1_PUBLIC"].Value != publicSentinel || values["PHASE1_SECRET"].Value != secretSentinel {
		t.Fatal("synthetic process did not receive the sentinel values")
	}
	assertRuntimeDestinations(t, execution, map[string]string{"PHASE1_PUBLIC": "ConfigMap", "PHASE1_SECRET": "Secret"})
	scan := func(category string, raw []byte) {
		t.Helper()
		if bytes.Contains(raw, []byte(publicSentinel)) || bytes.Contains(raw, []byte(secretSentinel)) {
			t.Errorf("synthetic sentinel leaked in %s", category)
		}
	}
	status, _ := json.Marshal(execution.app.Status)
	scan("Application Status", status)
	template, _ := json.Marshal(execution.deployment.Spec.Template)
	scan("Pod template", template)
	annotations, _ := json.Marshal(execution.deployment.Annotations)
	scan("Deployment annotations", annotations)
	var events corev1.EventList
	if h.kube.List(h.ctx, &events, client.InNamespace(liveNamespace)) != nil {
		t.Fatal("relevant Events could not be inspected")
	}
	for _, event := range events.Items {
		if event.LastTimestamp.Time.Before(since.Time) && event.EventTime.Time.Before(since.Time) && (event.Series == nil || event.Series.LastObservedTime.Time.Before(since.Time)) {
			continue
		}
		raw, _ := json.Marshal(event)
		scan("Events", raw)
	}
	var operator appsv1.Deployment
	if h.kube.Get(h.ctx, client.ObjectKey{Namespace: "paas-system", Name: "operator"}, &operator) != nil {
		t.Fatal("Operator identity could not be checked before logs")
	}
	var pods corev1.PodList
	if h.kube.List(h.ctx, &pods, client.InNamespace("paas-system"), client.MatchingLabels(operator.Spec.Selector.MatchLabels)) != nil {
		t.Fatal("Operator Pods could not be inspected")
	}
	api, err := kubernetes.NewForConfig(h.config)
	if err != nil {
		t.Fatal("Operator log client setup failed")
	}
	inspected := 0
	for _, pod := range pods.Items {
		rsOwner := metav1.GetControllerOf(&pod)
		if pod.DeletionTimestamp != nil || rsOwner == nil || rsOwner.Kind != "ReplicaSet" || pod.Spec.ServiceAccountName != "operator" {
			continue
		}
		var rs appsv1.ReplicaSet
		if h.kube.Get(h.ctx, client.ObjectKey{Namespace: pod.Namespace, Name: rsOwner.Name}, &rs) != nil || rs.UID != rsOwner.UID || !controlledBy(&rs, "Deployment", &operator) {
			continue
		}
		for _, container := range pod.Spec.Containers {
			const bound int64 = 1 << 20
			stream, err := api.CoreV1().Pods(pod.Namespace).GetLogs(pod.Name, &corev1.PodLogOptions{Container: container.Name, SinceTime: &since, LimitBytes: func() *int64 { v := bound; return &v }()}).Stream(h.ctx)
			if err != nil {
				t.Fatal("current Operator log window could not be read")
			}
			raw, readErr := io.ReadAll(io.LimitReader(stream, bound+1))
			stream.Close()
			if readErr != nil || int64(len(raw)) >= bound {
				t.Fatal("Operator log window exceeded the bounded scan or could not be read")
			}
			scan("Operator logs", raw)
			inspected++
		}
	}
	if inspected == 0 {
		t.Fatal("no verified current Operator log stream was inspected")
	}
	t.Log("synthetic sentinel scan passed for Status, templates, annotations, relevant Events and bounded current Operator logs; raw data was not emitted")
}

func configureRuntimeHTTP(t *testing.T, h *liveHarness, app *paasv1alpha1.Application) {
	t.Helper()
	h.update(t, app, func(current *paasv1alpha1.Application) {
		port := int32(8080)
		domain := app.Name + ".local"
		current.Spec.Port = &port
		current.Spec.Domain = &domain
	})
}
func assertRuntimeDestinations(t *testing.T, execution liveExecution, expected map[string]string) {
	t.Helper()
	entries := execution.deployment.Spec.Template.Spec.Containers[0].Env
	if len(entries) != len(expected) {
		t.Error("unexpected explicit environment references after selection/removal")
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		if seen[entry.Name] {
			t.Error("duplicate explicit environment name after selection")
		}
		seen[entry.Name] = true
		kind, exists := expected[entry.Name]
		if !exists {
			t.Error("removed or unexpected environment key is still supplied")
			continue
		}
		if entry.Value != "" || entry.ValueFrom == nil {
			t.Error("managed environment value is literal rather than source-backed")
			continue
		}
		if kind == "ConfigMap" && (entry.ValueFrom.ConfigMapKeyRef == nil || entry.ValueFrom.SecretKeyRef != nil) {
			t.Error("ordinary value did not move to ConfigMap")
		}
		if kind == "Secret" && (entry.ValueFrom.SecretKeyRef == nil || entry.ValueFrom.ConfigMapKeyRef != nil) {
			t.Error("confidential value did not move to Secret")
		}
	}
	for name := range expected {
		if !seen[name] {
			t.Error("expected selected environment reference is absent")
		}
	}
}
func runtimeEnvironmentSources(execution liveExecution) map[string]client.Object {
	sources := map[string]client.Object{}
	for _, entry := range execution.deployment.Spec.Template.Spec.Containers[0].Env {
		if entry.ValueFrom == nil {
			continue
		}
		if ref := entry.ValueFrom.ConfigMapKeyRef; ref != nil {
			sources["ConfigMap/"+ref.Name] = &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: ref.Name, Namespace: execution.app.Namespace}}
		}
		if ref := entry.ValueFrom.SecretKeyRef; ref != nil {
			sources["Secret/"+ref.Name] = &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: ref.Name, Namespace: execution.app.Namespace}}
		}
	}
	return sources
}
