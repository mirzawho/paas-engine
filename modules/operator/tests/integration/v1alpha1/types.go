// Package v1alpha1 defines the disposable Application API used by integration tests.
// +kubebuilder:object:generate=true
// +groupName=paas.mhmirzaei.ir
package v1alpha1

import (
	ext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// +kubebuilder:object:root=true
// +kubebuilder:pruning:PreserveUnknownFields
// +kubebuilder:resource:scope=Namespaced
type Application struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              Spec `json:"spec"`
}

// +kubebuilder:pruning:PreserveUnknownFields
// +kubebuilder:validation:XValidation:rule="!has(self.domain) || size(self.domain) == 0 || has(self.port)",message="domain requires port"
// +kubebuilder:validation:XValidation:rule="!has(self.probe) || has(self.port)",message="probe requires port"
type Spec struct {
	// +kubebuilder:validation:MinLength=1
	Image     string    `json:"image"`
	Resources Resources `json:"resources"`
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	// +nullable
	Port *int32 `json:"port,omitempty"`
	// +optional
	// +nullable
	Domain *string `json:"domain,omitempty"`
	// +optional
	// +kubebuilder:validation:Minimum=0
	// +nullable
	Replicas *int32 `json:"replicas,omitempty"`
	// +optional
	// +nullable
	Probe *Probe `json:"probe,omitempty"`
	// +optional
	// +listType=atomic
	// +nullable
	Env []EnvEntry `json:"env,omitempty"`
	// +optional
	// +listType=atomic
	// +nullable
	EnvFrom []Source `json:"envFrom,omitempty"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type Resources struct {
	Requests Quantities `json:"requests"`
	Limits   Quantities `json:"limits"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type Quantities struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type Probe struct {
	// +nullable
	Startup *HTTPPath `json:"startup,omitempty"`
	// +nullable
	Readiness *HTTPPath `json:"readiness,omitempty"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type HTTPPath struct {
	// +kubebuilder:validation:Pattern=^/
	Path string `json:"path"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type EnvEntry struct {
	Name string `json:"name"`
	// +optional
	// +nullable
	Value ext.JSON `json:"value,omitzero"`
	// +optional
	// +nullable
	Overwrite *bool `json:"overwrite,omitempty"`
}

// +kubebuilder:validation:XValidation:rule="has(self.configMapRef) != has(self.secretRef)",message="exactly one source is required"
// +kubebuilder:pruning:PreserveUnknownFields
type Source struct {
	// +nullable
	ConfigMapRef *Reference `json:"configMapRef,omitempty"`
	// +nullable
	SecretRef *Reference `json:"secretRef,omitempty"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type Reference struct {
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
}
