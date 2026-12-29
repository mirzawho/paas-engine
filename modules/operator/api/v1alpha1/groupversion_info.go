// Package v1alpha1 defines the PaaS Engine Kubernetes APIs.
// +kubebuilder:object:generate=true
// +groupName=paas.mhmirzaei.ir
package v1alpha1

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

var (
	GroupVersion  = schema.GroupVersion{Group: "paas.mhmirzaei.ir", Version: "v1alpha1"}
	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}
	AddToScheme   = SchemeBuilder.AddToScheme
)

func init() {
	SchemeBuilder.Register(&Application{}, &ApplicationList{}, &ApplicationControl{}, &ApplicationControlList{})
}
