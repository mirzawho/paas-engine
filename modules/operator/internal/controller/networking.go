package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/networkconfig"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const traefikPrefix = "traefik.ingress.kubernetes.io/"
const serviceScheme = traefikPrefix + "service.serversscheme"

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
	if r.NetworkMode == networkconfig.HTTPS {
		service.Annotations = map[string]string{serviceScheme: "http"}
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
	if r.NetworkMode == networkconfig.HTTPS {
		if existing.Annotations == nil {
			existing.Annotations = map[string]string{}
		}
		existing.Annotations[serviceScheme] = "http"
	} else {
		delete(existing.Annotations, serviceScheme)
	}
	port := corev1.ServicePort{}
	if len(existing.Spec.Ports) > 0 {
		port = *existing.Spec.Ports[0].DeepCopy()
	}
	port.Port, port.TargetPort, port.Protocol, port.NodePort = *application.Spec.Port, intstr.FromInt32(*application.Spec.Port), corev1.ProtocolTCP, 0
	existing.Spec.Type = corev1.ServiceTypeClusterIP
	existing.Spec.Selector = selector
	existing.Spec.Ports = []corev1.ServicePort{port}
	if apiequality.Semantic.DeepEqual(before.Spec, existing.Spec) && apiequality.Semantic.DeepEqual(before.Annotations, existing.Annotations) {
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
	settings, normErr := networkconfig.Normalize(networkconfig.Settings{Mode: r.NetworkMode, HTTPEntrypoint: r.TraefikHTTPEntrypoint, HTTPSEntrypoint: r.TraefikHTTPSEntrypoint, CertificateResolver: r.TraefikCertificateResolver})
	if normErr != nil {
		return normErr
	}
	if settings.Mode == networkconfig.HTTPS {
		ingress.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{*application.Spec.Domain}}}
		ingress.Annotations = map[string]string{traefikPrefix + "router.entrypoints": settings.HTTPSEntrypoint, traefikPrefix + "router.tls": "true", traefikPrefix + "router.tls.certresolver": settings.CertificateResolver}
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
	existing.Spec.TLS = ingress.Spec.TLS
	existing.Spec.DefaultBackend = nil
	manageRouterAnnotations(&existing, ingress.Annotations)
	if apiequality.Semantic.DeepEqual(before.Spec, existing.Spec) && apiequality.Semantic.DeepEqual(before.Annotations, existing.Annotations) {
		return nil
	}
	if err := r.Patch(ctx, &existing, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return fmt.Errorf("patch owned Ingress: %w", err)
	}
	return nil
}

func manageRouterAnnotations(ingress *networkingv1.Ingress, desired map[string]string) {
	for key := range ingress.Annotations {
		if strings.HasPrefix(key, traefikPrefix+"router.tls.domains.") {
			delete(ingress.Annotations, key)
		}
	}
	for _, key := range []string{"router.entrypoints", "router.tls", "router.tls.certresolver", "router.middlewares", "router.priority", "router.tls.domains", "router.tls.options"} {
		delete(ingress.Annotations, traefikPrefix+key)
	}
	if len(desired) > 0 && ingress.Annotations == nil {
		ingress.Annotations = map[string]string{}
	}
	for key, value := range desired {
		ingress.Annotations[key] = value
	}
}

func (r *Reconciler) reconcileHTTPSExtras(ctx context.Context, app *paasv1alpha1.Application, base string, settings networkconfig.Settings) error {
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	active := settings.Mode == networkconfig.HTTPS && app.Spec.Port != nil && app.Spec.Domain != nil && *app.Spec.Domain != ""
	mw := &unstructured.Unstructured{}
	mw.SetAPIVersion("traefik.io/v1alpha1")
	mw.SetKind("Middleware")
	mw.SetNamespace(app.Namespace)
	mw.SetName(base + "-redirect")
	redirect := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Name: base + "-http", Namespace: app.Namespace}}
	if !active {
		var existing networkingv1.Ingress
		if err := reader.Get(ctx, client.ObjectKeyFromObject(redirect), &existing); err == nil {
			if err := r.deleteOwnedResource(ctx, app, &existing); err != nil {
				return err
			}
		} else if !apierrors.IsNotFound(err) {
			return fmt.Errorf("get redirect Ingress: %w", err)
		}
		if err := reader.Get(ctx, client.ObjectKeyFromObject(mw), mw); err == nil {
			if err := r.deleteOwnedResource(ctx, app, mw); err != nil {
				return err
			}
		} else if !apierrors.IsNotFound(err) && !meta.IsNoMatchError(err) {
			return fmt.Errorf("get Middleware for cleanup: %w", err)
		}
		return nil
	}
	mw.Object["spec"] = map[string]any{"redirectScheme": map[string]any{"scheme": "https", "permanent": true, "port": "443"}}
	if err := controllerutil.SetControllerReference(app, mw, r.Scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		return err
	}
	existingMW := &unstructured.Unstructured{}
	existingMW.SetAPIVersion("traefik.io/v1alpha1")
	existingMW.SetKind("Middleware")
	existingMW.SetName(mw.GetName())
	existingMW.SetNamespace(mw.GetNamespace())
	created := false
	err := reader.Get(ctx, client.ObjectKeyFromObject(mw), existingMW)
	if apierrors.IsNotFound(err) {
		if err = r.Create(ctx, mw); err == nil {
			created = true
		} else if apierrors.IsAlreadyExists(err) {
			err = reader.Get(ctx, client.ObjectKeyFromObject(mw), existingMW)
		} else {
			return fmt.Errorf("create Middleware: %w", err)
		}
	}
	if err != nil {
		return fmt.Errorf("get Middleware: %w", err)
	}
	if !created {
		if err := checkOwnership(existingMW, app); err != nil {
			return err
		}
		if existingMW.GetDeletionTimestamp() != nil {
			return errors.New("required Middleware is terminating")
		}
		beforeMW := existingMW.DeepCopy()
		existingMW.Object["spec"] = mw.Object["spec"]
		if !apiequality.Semantic.DeepEqual(beforeMW.Object["spec"], existingMW.Object["spec"]) {
			if err := r.Patch(ctx, existingMW, client.MergeFromWithOptions(beforeMW, client.MergeFromWithOptimisticLock{})); err != nil {
				return fmt.Errorf("patch Middleware: %w", err)
			}
		}
	}
	pathType, class := networkingv1.PathTypePrefix, r.IngressClassName
	redirect.Spec = networkingv1.IngressSpec{IngressClassName: &class, Rules: []networkingv1.IngressRule{{Host: *app.Spec.Domain, IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{{Path: "/", PathType: &pathType, Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: base, Port: networkingv1.ServiceBackendPort{Number: *app.Spec.Port}}}}}}}}}}
	redirect.Annotations = map[string]string{traefikPrefix + "router.entrypoints": settings.HTTPEntrypoint, traefikPrefix + "router.priority": "1", traefikPrefix + "router.middlewares": app.Namespace + "-" + base + "-redirect@kubernetescrd"}
	if err := controllerutil.SetControllerReference(app, redirect, r.Scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		return err
	}
	var existing networkingv1.Ingress
	existing.Name, existing.Namespace = redirect.Name, redirect.Namespace
	err = reader.Get(ctx, client.ObjectKeyFromObject(redirect), &existing)
	if apierrors.IsNotFound(err) {
		if err = r.Create(ctx, redirect); err == nil {
			return nil
		} else if !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("create redirect Ingress: %w", err)
		}
		err = reader.Get(ctx, client.ObjectKeyFromObject(redirect), &existing)
	}
	if err != nil {
		return fmt.Errorf("get redirect Ingress: %w", err)
	}
	if err := checkOwnership(&existing, app); err != nil {
		return err
	}
	if existing.DeletionTimestamp != nil {
		return errors.New("required redirect Ingress is terminating")
	}
	before := existing.DeepCopy()
	existing.Spec = redirect.Spec
	manageRouterAnnotations(&existing, redirect.Annotations)
	if apiequality.Semantic.DeepEqual(before.Spec, existing.Spec) && apiequality.Semantic.DeepEqual(before.Annotations, existing.Annotations) {
		return nil
	}
	return r.Patch(ctx, &existing, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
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
		base := applicationResourceName(application)
		if application.UID != "" && (object.GetName() == base || object.GetName() == base+"-http" || object.GetName() == base+"-redirect" || checkOwnership(object, application) == nil) {
			requests = append(requests, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(application)})
		}
	}
	return requests
}
