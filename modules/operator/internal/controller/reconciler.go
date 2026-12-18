package controller

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	"github.com/mirzawho/paas-engine/modules/operator/internal/networkconfig"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
)

const applicationLabel = "paas.mhmirzaei.ir/application"

// +kubebuilder:rbac:groups=paas.mhmirzaei.ir,resources=applications,verbs=get;list;watch,namespace=phase1-acceptance
// +kubebuilder:rbac:groups=paas.mhmirzaei.ir,resources=applications/status,verbs=get;patch;update,namespace=phase1-acceptance
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;patch,namespace=phase1-acceptance
// +kubebuilder:rbac:groups=apps,resources=replicasets,verbs=get;list;watch,namespace=phase1-acceptance
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch,namespace=phase1-acceptance
// +kubebuilder:rbac:groups="",resources=configmaps;secrets;services,verbs=get;list;watch;create;patch;delete,namespace=phase1-acceptance
// +kubebuilder:rbac:groups=networking.k8s.io,resources=ingresses,verbs=get;list;watch;create;patch;delete,namespace=phase1-acceptance
// +kubebuilder:rbac:groups=traefik.io,resources=middlewares,verbs=get;list;watch;create;patch;delete,namespace=phase1-acceptance

type Reconciler struct {
	client.Client
	APIReader                  client.Reader
	Scheme                     *runtime.Scheme
	IngressClassName           string
	NetworkMode                string
	TraefikHTTPEntrypoint      string
	TraefikHTTPSEntrypoint     string
	TraefikCertificateResolver string
	ControllerName             string
}

func (r *Reconciler) SetupWithManager(manager ctrl.Manager) error {
	controller := ctrl.NewControllerManagedBy(manager)
	if r.ControllerName != "" {
		controller = controller.Named(r.ControllerName)
	}
	if r.NetworkMode == networkconfig.HTTPS {
		middleware := &unstructured.Unstructured{}
		middleware.SetAPIVersion("traefik.io/v1alpha1")
		middleware.SetKind("Middleware")
		controller = controller.WatchesMetadata(middleware, handler.EnqueueRequestsFromMapFunc(r.mapNetworkResource))
	}
	return controller.
		For(&paasv1alpha1.Application{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Owns(&appsv1.Deployment{}).
		WatchesMetadata(&appsv1.ReplicaSet{}, handler.EnqueueRequestsFromMapFunc(r.mapReplicaSet)).
		WatchesMetadata(&corev1.Pod{}, handler.EnqueueRequestsFromMapFunc(r.mapPod)).
		WatchesMetadata(&corev1.Service{}, handler.EnqueueRequestsFromMapFunc(r.mapNetworkResource)).
		WatchesMetadata(&networkingv1.Ingress{}, handler.EnqueueRequestsFromMapFunc(r.mapNetworkResource)).
		WatchesMetadata(&corev1.ConfigMap{}, handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, source client.Object) []ctrl.Request {
			return r.mapEnvironmentSource(ctx, source, "ConfigMap")
		})).
		WatchesMetadata(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, source client.Object) []ctrl.Request {
			return r.mapEnvironmentSource(ctx, source, "Secret")
		})).
		Complete(r)
}

func (r *Reconciler) Reconcile(ctx context.Context, request ctrl.Request) (result ctrl.Result, reconcileErr error) {
	var application paasv1alpha1.Application
	if err := r.Get(ctx, request.NamespacedName, &application); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if application.DeletionTimestamp != nil {
		return ctrl.Result{}, nil
	}
	var desiredDeployment *appsv1.Deployment
	defer func() {
		if statusErr := r.recordStatus(ctx, &application, desiredDeployment, reconcileErr); statusErr != nil {
			reconcileErr = errors.Join(reconcileErr, statusErr)
		}
		if reconcileErr != nil {
			reconcileErr = &reconciliationError{cause: reconcileErr}
		}
	}()
	if application.UID == "" {
		return ctrl.Result{}, errors.New("cannot create an execution without an Application UID")
	}
	network, err := networkconfig.Normalize(networkconfig.Settings{Mode: r.NetworkMode, HTTPEntrypoint: r.TraefikHTTPEntrypoint, HTTPSEntrypoint: r.TraefikHTTPSEntrypoint, CertificateResolver: r.TraefikCertificateResolver})
	if err != nil {
		return ctrl.Result{}, err
	}
	if network.Mode == networkconfig.HTTPS && application.Spec.Port != nil && application.Spec.Domain != nil && *application.Spec.Domain != "" {
		reader := r.APIReader
		if reader == nil {
			reader = r.Client
		}
		var class networkingv1.IngressClass
		if err := reader.Get(ctx, client.ObjectKey{Name: r.IngressClassName}, &class); err != nil {
			return ctrl.Result{}, fmt.Errorf("get IngressClass: %w", err)
		}
		if class.Spec.Controller != "traefik.io/ingress-controller" {
			return ctrl.Result{}, errInvalidIngressController
		}
	}
	name := applicationResourceName(&application)
	cpu, err := resource.ParseQuantity(application.Spec.Resources.CPU)
	if err != nil {
		return ctrl.Result{}, errors.New("Application CPU Quantity is invalid")
	}
	memory, err := resource.ParseQuantity(application.Spec.Resources.Memory)
	if err != nil {
		return ctrl.Result{}, errors.New("Application memory Quantity is invalid")
	}
	labels := map[string]string{applicationLabel: name}
	quantities := corev1.ResourceList{corev1.ResourceCPU: cpu, corev1.ResourceMemory: memory}
	replicas := int32(1)
	deployment := appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: application.Namespace},
		Spec: appsv1.DeploymentSpec{
			Replicas:        &replicas,
			MinReadySeconds: 10,
			Selector:        &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyAlways,
					Containers: []corev1.Container{{
						Name: "application", Image: application.Spec.Image,
						Resources: corev1.ResourceRequirements{Requests: quantities, Limits: quantities.DeepCopy()},
					}},
				},
			},
		},
	}
	if application.Spec.Port != nil {
		deployment.Spec.Template.Spec.Containers[0].Ports = []corev1.ContainerPort{{ContainerPort: *application.Spec.Port, Protocol: corev1.ProtocolTCP}}
	}
	if err := controllerutil.SetControllerReference(&application, &deployment, r.Scheme, controllerutil.WithBlockOwnerDeletion(false)); err != nil {
		return ctrl.Result{}, fmt.Errorf("set Deployment controller owner: %w", err)
	}
	prepared, err := r.prepareEnvironment(ctx, &application, name)
	if err != nil {
		return ctrl.Result{}, err
	}
	deployment.Spec.Template.Spec.Containers[0].Env = prepared.Env
	deployment.Spec.Template.Spec.Containers[0].EnvFrom = prepared.EnvFrom
	deployment.Spec.Template.Annotations = prepared.Annotations
	desiredDeployment = &deployment
	if err := r.applyDeployment(ctx, &application, &deployment); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.reconcileService(ctx, &application, name, labels); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.reconcileIngress(ctx, &application, name); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.reconcileHTTPSExtras(ctx, &application, name, network); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, r.retireEnvironmentSources(ctx, &application, &deployment)
}

func applicationResourceName(application *paasv1alpha1.Application) string {
	digest := sha256.Sum256([]byte(application.UID))
	return fmt.Sprintf("app-%x", digest[:16])
}

func (r *Reconciler) applyDeployment(ctx context.Context, application *paasv1alpha1.Application, desired *appsv1.Deployment) error {
	reader := r.APIReader
	if reader == nil {
		reader = r.Client
	}
	var existing appsv1.Deployment
	key := client.ObjectKeyFromObject(desired)
	err := reader.Get(ctx, key, &existing)
	if apierrors.IsNotFound(err) {
		if err := r.Create(ctx, desired); err == nil {
			return nil
		} else if !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("create Deployment: %w", err)
		}
		if err := reader.Get(ctx, key, &existing); err != nil {
			return fmt.Errorf("reread Deployment after create race: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("get Deployment: %w", err)
	}
	if err := checkOwnership(&existing, application); err != nil {
		return fmt.Errorf("Deployment ownership conflict: %w", err)
	}
	if !apiequality.Semantic.DeepEqual(existing.Spec.Selector, desired.Spec.Selector) {
		return errors.New("owned Deployment has an unexpected immutable selector")
	}
	before := existing.DeepCopy()
	existing.Spec.Replicas = desired.Spec.Replicas
	existing.Spec.MinReadySeconds = desired.Spec.MinReadySeconds
	existing.Spec.Template.Spec.RestartPolicy = desired.Spec.Template.Spec.RestartPolicy
	if existing.Spec.Template.Labels == nil {
		existing.Spec.Template.Labels = make(map[string]string)
	}
	for key, value := range desired.Spec.Template.Labels {
		existing.Spec.Template.Labels[key] = value
	}
	for _, key := range []string{envGenerationAnnotation, configMapVersionAnnotation, secretVersionAnnotation, baseVersionAnnotation} {
		if value, exists := desired.Spec.Template.Annotations[key]; exists {
			if existing.Spec.Template.Annotations == nil {
				existing.Spec.Template.Annotations = make(map[string]string)
			}
			existing.Spec.Template.Annotations[key] = value
		} else {
			delete(existing.Spec.Template.Annotations, key)
		}
	}
	container := desired.Spec.Template.Spec.Containers[0].DeepCopy()
	for i := range existing.Spec.Template.Spec.Containers {
		if existing.Spec.Template.Spec.Containers[i].Name == container.Name {
			container = existing.Spec.Template.Spec.Containers[i].DeepCopy()
			break
		}
	}
	container.Image = desired.Spec.Template.Spec.Containers[0].Image
	container.Env = desired.Spec.Template.Spec.Containers[0].Env
	container.EnvFrom = desired.Spec.Template.Spec.Containers[0].EnvFrom
	container.Ports = desired.Spec.Template.Spec.Containers[0].Ports
	if container.Resources.Requests == nil {
		container.Resources.Requests = make(corev1.ResourceList)
	}
	if container.Resources.Limits == nil {
		container.Resources.Limits = make(corev1.ResourceList)
	}
	for name, quantity := range desired.Spec.Template.Spec.Containers[0].Resources.Requests {
		container.Resources.Requests[name] = quantity.DeepCopy()
		container.Resources.Limits[name] = quantity.DeepCopy()
	}
	existing.Spec.Template.Spec.Containers = []corev1.Container{*container}
	if apiequality.Semantic.DeepEqual(before.Spec, existing.Spec) {
		return nil
	}
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.Patch(ctx, &existing, patch); err != nil {
		return fmt.Errorf("patch Deployment: %w", err)
	}
	return nil
}
