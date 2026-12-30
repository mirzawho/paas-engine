package controller

import (
	api "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func desiredService(app *api.Application) (*corev1.Service, error) {
	if app.Spec.Port == nil {
		return nil, nil
	}
	name, err := ResourceName(app.Name, "service")
	if err != nil {
		return nil, err
	}
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: SelectorLabels(app),
			Ports: []corev1.ServicePort{{
				Name:       ContainerPortName,
				Protocol:   corev1.ProtocolTCP,
				Port:       *app.Spec.Port,
				TargetPort: intstr.FromString(ContainerPortName),
			}},
		},
	}, nil
}

func projectService(current, desired *corev1.Service) {
	port := desired.Spec.Ports[0]
	for _, existing := range current.Spec.Ports {
		if existing.Name == port.Name {
			port.AppProtocol = existing.AppProtocol
			if current.Spec.Type == desired.Spec.Type {
				port.NodePort = existing.NodePort
			}
			break
		}
	}
	current.Spec.Type = desired.Spec.Type
	current.Spec.Selector = desired.Spec.Selector
	current.Spec.Ports = []corev1.ServicePort{port}
}
