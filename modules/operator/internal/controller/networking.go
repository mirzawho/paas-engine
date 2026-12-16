package controller

import (
	"context"
	"errors"
	"fmt"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (r *Reconciler) reconcileService(ctx context.Context, application *paasv1alpha1.Application, name string, selector map[string]string) error {
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	var existing corev1.Service
	key := client.ObjectKey{Namespace: application.Namespace, Name: name}
	err := reader.Get(ctx, key, &existing)
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("get Service: %w", err)
	}
	if application.Spec.Port == nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err := checkOwnership(&existing, application); err != nil {
			return fmt.Errorf("extraneous Service ownership conflict: %w", err)
		}
		return r.deleteOwnedResource(ctx, application, &existing)
	}
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: application.Namespace},
		Spec: corev1.ServiceSpec{
			Type: corev1.ServiceTypeClusterIP, Selector: selector,
			Ports: []corev1.ServicePort{{Protocol: corev1.ProtocolTCP, Port: *application.Spec.Port, TargetPort: intstr.FromInt32(*application.Spec.Port)}},
		},
	}
	if err := controllerutil.SetControllerReference(application, service, r.Scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		return fmt.Errorf("set Service controller owner: %w", err)
	}
	if apierrors.IsNotFound(err) {
		if err := r.Create(ctx, service); err == nil {
			return nil
		} else if !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("create Service: %w", err)
		}
		if err := reader.Get(ctx, key, &existing); err != nil {
			return fmt.Errorf("reread Service after create race: %w", err)
		}
	}
	if err := checkOwnership(&existing, application); err != nil {
		return fmt.Errorf("Service ownership conflict: %w", err)
	}
	if existing.DeletionTimestamp != nil {
		return errors.New("required Service is terminating")
	}
	before := existing.DeepCopy()
	port := corev1.ServicePort{}
	if len(existing.Spec.Ports) > 0 {
		port = *existing.Spec.Ports[0].DeepCopy()
	}
	port.Port, port.TargetPort, port.Protocol, port.NodePort = *application.Spec.Port, intstr.FromInt32(*application.Spec.Port), corev1.ProtocolTCP, 0
	existing.Spec.Type = corev1.ServiceTypeClusterIP
	existing.Spec.Selector = selector
	existing.Spec.Ports = []corev1.ServicePort{port}
	if apiequality.Semantic.DeepEqual(before.Spec, existing.Spec) {
		return nil
	}
	if err := r.Patch(ctx, &existing, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("patch owned Service: %w", err)
	}
	return nil
}

func (r *Reconciler) reconcileIngress(ctx context.Context, application *paasv1alpha1.Application, name string) error {
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	var existing networkingv1.Ingress
	key := client.ObjectKey{Namespace: application.Namespace, Name: name}
	err := reader.Get(ctx, key, &existing)
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("get Ingress: %w", err)
	}
	if application.Spec.Port == nil || application.Spec.Domain == nil || *application.Spec.Domain == "" {
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err := checkOwnership(&existing, application); err != nil {
			return fmt.Errorf("extraneous Ingress ownership conflict: %w", err)
		}
		return r.deleteOwnedResource(ctx, application, &existing)
	}
	pathType, className := networkingv1.PathTypePrefix, r.IngressClassName
	ingress := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: application.Namespace},
		Spec: networkingv1.IngressSpec{IngressClassName: &className, Rules: []networkingv1.IngressRule{{
			Host: *application.Spec.Domain,
			IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{{
				Path: "/", PathType: &pathType,
				Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: name, Port: networkingv1.ServiceBackendPort{Number: *application.Spec.Port}}},
			}}}},
		}}},
	}
	if err := controllerutil.SetControllerReference(application, ingress, r.Scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		return fmt.Errorf("set Ingress controller owner: %w", err)
	}
	if apierrors.IsNotFound(err) {
		if err := r.Create(ctx, ingress); err == nil {
			return nil
		} else if !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("create Ingress: %w", err)
		}
		if err := reader.Get(ctx, key, &existing); err != nil {
			return fmt.Errorf("reread Ingress after create race: %w", err)
		}
	}
	if err := checkOwnership(&existing, application); err != nil {
		return fmt.Errorf("Ingress ownership conflict: %w", err)
	}
	if existing.DeletionTimestamp != nil {
		return errors.New("required Ingress is terminating")
	}
	before := existing.DeepCopy()
	existing.Spec.IngressClassName = ingress.Spec.IngressClassName
	existing.Spec.Rules = ingress.Spec.Rules
	existing.Spec.TLS = nil
	existing.Spec.DefaultBackend = nil
	if apiequality.Semantic.DeepEqual(before.Spec, existing.Spec) {
		return nil
	}
	if err := r.Patch(ctx, &existing, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("patch owned Ingress: %w", err)
	}
	return nil
}

func (r *Reconciler) mapNetworkResource(ctx context.Context, object client.Object) []ctrl.Request {
	var applications paasv1alpha1.ApplicationList
	if err := r.List(ctx, &applications, client.InNamespace(object.GetNamespace())); err != nil {
		ctrl.LoggerFrom(ctx).Error(errors.New("Application cache list unavailable"), "map network resource event")
		return nil
	}
	var requests []ctrl.Request
	for i := range applications.Items {
		application := &applications.Items[i]
		if application.UID != "" && (object.GetName() == applicationResourceName(application) || checkOwnership(object, application) == nil) {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(application)})
		}
	}
	return requests
}
