package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	environment "github.com/mirzawho/paas-engine/modules/operator/internal/env"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	envGenerationAnnotation    = "paas.mhmirzaei.ir/environment-generation"
	configMapVersionAnnotation = "paas.mhmirzaei.ir/configmap-version"
	secretVersionAnnotation    = "paas.mhmirzaei.ir/secret-version"
	baseVersionAnnotation      = "paas.mhmirzaei.ir/base-version"
)

type preparedEnvironment struct {
	Env         []corev1.EnvVar
	EnvFrom     []corev1.EnvFromSource
	Annotations map[string]string
}

func (r *Reconciler) prepareEnvironment(ctx context.Context, application *paasv1alpha1.Application, baseName string) (preparedEnvironment, error) {
	prepared := preparedEnvironment{}
	baseKeys := make(map[string]bool)
	if base := application.Spec.BaseEnv; base != nil {
		var source client.Object
		from := corev1.EnvFromSource{}
		switch base.Kind {
		case "ConfigMap":
			source = &corev1.ConfigMap{}
			from.ConfigMapRef = &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: base.Name}}
		case "Secret":
			source = &corev1.Secret{}
			from.SecretRef = &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: base.Name}}
		default:
			return preparedEnvironment{}, errors.New("unsupported base environment source kind")
		}
		reader := r.APIReader
		if reader == nil {
			reader = r.Client
		}
		if err := reader.Get(ctx, client.ObjectKey{Namespace: application.Namespace, Name: base.Name}, source); err != nil {
			return preparedEnvironment{}, fmt.Errorf("get required base environment source: %w", err)
		}
		if source.GetDeletionTimestamp() != nil {
			return preparedEnvironment{}, errors.New("required base environment source is terminating")
		}
		switch source := source.(type) {
		case *corev1.ConfigMap:
			for key := range source.Data {
				baseKeys[key] = true
			}
		case *corev1.Secret:
			for key := range source.Data {
				baseKeys[key] = true
			}
		}
		prepared.EnvFrom = []corev1.EnvFromSource{from}
		prepared.Annotations = map[string]string{baseVersionAnnotation: source.GetResourceVersion()}
	}
	var items []environment.Item
	for _, entry := range application.Spec.Env {
		if len(entry.Value) == 0 {
			continue
		}
		var name string
		if err := json.Unmarshal(entry.Name, &name); err != nil || name == "" {
			return preparedEnvironment{}, errors.New("environment item with a value requires a valid name")
		}
		items = append(items, environment.Item{Name: name, Value: entry.Value, Secret: entry.Secret, Overwrite: entry.Overwrite})
	}
	selected, err := environment.Select(items)
	if err != nil {
		return preparedEnvironment{}, err
	}
	if len(selected) == 0 {
		return prepared, nil
	}
	configMap := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name: fmt.Sprintf("%s-cm-%d", baseName, application.Generation), Namespace: application.Namespace,
		Labels: map[string]string{applicationLabel: baseName},
	}, Data: make(map[string]string)}
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{
		Name: fmt.Sprintf("%s-secret-%d", baseName, application.Generation), Namespace: application.Namespace,
		Labels: map[string]string{applicationLabel: baseName},
	}, Type: corev1.SecretTypeOpaque, Data: make(map[string][]byte)}
	for _, entry := range selected {
		if baseKeys[entry.Name] && !entry.Overwrite {
			continue
		}
		reference := corev1.EnvVar{Name: entry.Name, ValueFrom: &corev1.EnvVarSource{}}
		if entry.Secret {
			secret.Data[entry.Name] = []byte(entry.Value)
			reference.ValueFrom.SecretKeyRef = &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret.Name}, Key: entry.Name}
		} else {
			configMap.Data[entry.Name] = entry.Value
			reference.ValueFrom.ConfigMapKeyRef = &corev1.ConfigMapKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: configMap.Name}, Key: entry.Name}
		}
		prepared.Env = append(prepared.Env, reference)
	}
	if prepared.Annotations == nil {
		prepared.Annotations = make(map[string]string)
	}
	prepared.Annotations[envGenerationAnnotation] = fmt.Sprint(application.Generation)
	if len(configMap.Data) != 0 {
		source, err := r.prepareEnvironmentSource(ctx, application, configMap)
		if err != nil {
			return preparedEnvironment{}, err
		}
		prepared.Annotations[configMapVersionAnnotation] = source.GetResourceVersion()
	}
	if len(secret.Data) != 0 {
		source, err := r.prepareEnvironmentSource(ctx, application, secret)
		if err != nil {
			return preparedEnvironment{}, err
		}
		prepared.Annotations[secretVersionAnnotation] = source.GetResourceVersion()
	}
	return prepared, nil
}

func (r *Reconciler) prepareEnvironmentSource(ctx context.Context, application *paasv1alpha1.Application, desired client.Object) (client.Object, error) {
	if base := application.Spec.BaseEnv; base != nil && base.Kind == environmentSourceKind(desired) && base.Name == desired.GetName() {
		return nil, errors.New("dedicated environment source conflicts with the consumed base")
	}
	if err := controllerutil.SetControllerReference(application, desired, r.Scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		return nil, fmt.Errorf("set environment source owner: %w", err)
	}
	var existing client.Object
	switch desired.(type) {
	case *corev1.ConfigMap:
		existing = &corev1.ConfigMap{}
	case *corev1.Secret:
		existing = &corev1.Secret{}
	default:
		return nil, errors.New("unsupported managed environment source kind")
	}
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	key := client.ObjectKeyFromObject(desired)
	err := reader.Get(ctx, key, existing)
	if apierrors.IsNotFound(err) {
		if err := r.Create(ctx, desired); err == nil {
			return desired, nil
		} else if !apierrors.IsAlreadyExists(err) {
			return nil, fmt.Errorf("create environment source: %w", err)
		}
		if err := reader.Get(ctx, key, existing); err != nil {
			return nil, fmt.Errorf("reread environment source after create race: %w", err)
		}
	} else if err != nil {
		return nil, fmt.Errorf("get environment source: %w", err)
	}
	if err := checkOwnership(existing, application); err != nil {
		return nil, fmt.Errorf("environment source ownership conflict: %w", err)
	}
	if existing.GetDeletionTimestamp() != nil {
		return nil, errors.New("required environment source is terminating")
	}
	before := existing.DeepCopyObject().(client.Object)
	sameData := false
	switch target := existing.(type) {
	case *corev1.ConfigMap:
		data := desired.(*corev1.ConfigMap).Data
		sameData = apiequality.Semantic.DeepEqual(target.Data, data)
		target.Data = data
	case *corev1.Secret:
		data := desired.(*corev1.Secret).Data
		sameData = apiequality.Semantic.DeepEqual(target.Data, data)
		target.Data = data
	}
	if sameData && existing.GetLabels()[applicationLabel] == desired.GetLabels()[applicationLabel] {
		return existing, nil
	}
	labels := existing.GetLabels()
	if labels == nil {
		labels = make(map[string]string)
	}
	labels[applicationLabel] = desired.GetLabels()[applicationLabel]
	existing.SetLabels(labels)
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.Patch(ctx, existing, patch); err != nil {
		return nil, fmt.Errorf("patch environment source: %w", err)
	}
	return existing, nil
}

func environmentSourceKind(source client.Object) string {
	switch source.(type) {
	case *corev1.ConfigMap:
		return "ConfigMap"
	case *corev1.Secret:
		return "Secret"
	}
	return source.GetObjectKind().GroupVersionKind().Kind
}

func (r *Reconciler) mapEnvironmentSource(ctx context.Context, source client.Object, kind string) []ctrl.Request {
	if kind != "ConfigMap" && kind != "Secret" {
		return nil
	}
	var applications paasv1alpha1.ApplicationList
	if err := r.List(ctx, &applications, client.InNamespace(source.GetNamespace())); err != nil {
		ctrl.LoggerFrom(ctx).Error(errors.New("Application cache list unavailable"), "map environment source event")
		return nil
	}
	var requests []ctrl.Request
	for i := range applications.Items {
		application := &applications.Items[i]
		if application.UID == "" {
			continue
		}
		base := application.Spec.BaseEnv
		matchesBase := base != nil && base.Kind == kind && base.Name == source.GetName()
		name := applicationResourceName(application)
		expected := fmt.Sprintf("%s-cm-%d", name, application.Generation)
		if kind == "Secret" {
			expected = fmt.Sprintf("%s-secret-%d", name, application.Generation)
		}
		if matchesBase || checkOwnership(source, application) == nil || source.GetName() == expected {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(application)})
		}
	}
	return requests
}

func (r *Reconciler) retireEnvironmentSources(ctx context.Context, application *paasv1alpha1.Application, desired *appsv1.Deployment) error {
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	var deployment appsv1.Deployment
	if err := reader.Get(ctx, client.ObjectKeyFromObject(desired), &deployment); err != nil {
		return fmt.Errorf("get Deployment before environment retirement: %w", err)
	}
	if err := checkOwnership(&deployment, application); err != nil {
		return fmt.Errorf("Deployment ownership prevents environment retirement: %w", err)
	}
	if deployment.Spec.Replicas == nil {
		return nil
	}
	replicas := *deployment.Spec.Replicas
	status := deployment.Status
	if replicas != 1 || status.ObservedGeneration < deployment.Generation || status.Replicas != replicas || status.UpdatedReplicas != replicas || status.ReadyReplicas != replicas || status.AvailableReplicas != replicas || (status.TerminatingReplicas != nil && *status.TerminatingReplicas != 0) {
		return nil
	}
	type sourceID struct{ kind, name string }
	keep := make(map[sourceID]bool)
	for _, container := range deployment.Spec.Template.Spec.Containers {
		for _, entry := range container.Env {
			if entry.ValueFrom == nil {
				continue
			}
			if ref := entry.ValueFrom.ConfigMapKeyRef; ref != nil {
				keep[sourceID{"ConfigMap", ref.Name}] = true
			}
			if ref := entry.ValueFrom.SecretKeyRef; ref != nil {
				keep[sourceID{"Secret", ref.Name}] = true
			}
		}
		for _, from := range container.EnvFrom {
			if from.ConfigMapRef != nil {
				keep[sourceID{"ConfigMap", from.ConfigMapRef.Name}] = true
			}
			if from.SecretRef != nil {
				keep[sourceID{"Secret", from.SecretRef.Name}] = true
			}
		}
	}
	if base := application.Spec.BaseEnv; base != nil {
		keep[sourceID{base.Kind, base.Name}] = true
	}
	name := applicationResourceName(application)
	var configMaps corev1.ConfigMapList
	var secrets corev1.SecretList
	options := []client.ListOption{client.InNamespace(application.Namespace), client.MatchingLabels{applicationLabel: name}}
	if err := reader.List(ctx, &configMaps, options...); err != nil {
		return fmt.Errorf("list managed ConfigMaps for retirement: %w", err)
	}
	if err := reader.List(ctx, &secrets, options...); err != nil {
		return fmt.Errorf("list managed Secrets for retirement: %w", err)
	}
	var candidates []client.Object
	for i := range configMaps.Items {
		candidates = append(candidates, &configMaps.Items[i])
	}
	for i := range secrets.Items {
		candidates = append(candidates, &secrets.Items[i])
	}
	for _, candidate := range candidates {
		kind := environmentSourceKind(candidate)
		if keep[sourceID{kind, candidate.GetName()}] || checkOwnership(candidate, application) != nil {
			continue
		}
		prefix := name + "-cm-"
		if kind == "Secret" {
			prefix = name + "-secret-"
		}
		generation, err := strconv.ParseInt(strings.TrimPrefix(candidate.GetName(), prefix), 10, 64)
		if !strings.HasPrefix(candidate.GetName(), prefix) || err != nil || generation < 0 || generation > application.Generation {
			continue
		}
		var fresh client.Object
		if kind == "ConfigMap" {
			fresh = &corev1.ConfigMap{}
		} else {
			fresh = &corev1.Secret{}
		}
		if err := reader.Get(ctx, client.ObjectKeyFromObject(candidate), fresh); apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("reread environment source before retirement: %w", err)
		}
		if err := checkOwnership(fresh, application); err != nil {
			return fmt.Errorf("environment source replaced before retirement: %w", err)
		}
		if fresh.GetUID() != candidate.GetUID() || fresh.GetLabels()[applicationLabel] != name {
			return errors.New("environment source changed before retirement")
		}
		if err := r.deleteOwnedResource(ctx, application, fresh); err != nil {
			return fmt.Errorf("retire obsolete environment source: %w", err)
		}
	}
	return nil
}
