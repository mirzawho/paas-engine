package v1alpha1

import (
	"encoding/json"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ApplicationSpec describes an image and its execution inputs.
type ApplicationSpec struct {
	// +kubebuilder:validation:MinLength=1
	Image string `json:"image"`

	Resources Resources `json:"resources"`

	// +optional
	// +nullable
	Port *int32 `json:"port,omitempty"`

	// +optional
	// +nullable
	Domain *string `json:"domain,omitempty"`

	// +optional
	// +nullable
	// +listType=atomic
	Env []EnvVar `json:"env,omitempty"`

	// +optional
	// +nullable
	// +kubebuilder:pruning:PreserveUnknownFields
	BaseEnv *BaseEnvSource `json:"baseEnv,omitempty"`
}

// Resources specifies equal CPU and memory requests and limits.
type Resources struct {
	// +kubebuilder:validation:MinLength=1
	CPU string `json:"cpu"`
	// +kubebuilder:validation:MinLength=1
	Memory string `json:"memory"`
}

// EnvVar preserves raw fields for conditional validation and value selection.
type EnvVar struct {
	// +optional
	// +nullable
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:pruning:PreserveUnknownFields
	Name json.RawMessage `json:"name,omitempty"`

	// +optional
	// +nullable
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:pruning:PreserveUnknownFields
	Value json.RawMessage `json:"value,omitempty"`

	// +optional
	// +nullable
	// +kubebuilder:validation:Schemaless
	// +kubebuilder:pruning:PreserveUnknownFields
	Secret json.RawMessage `json:"secret,omitempty"`

	// +optional
	// +nullable
	// +kubebuilder:default=false
	Overwrite bool `json:"overwrite,omitempty"`
}

// BaseEnvSource identifies one unchanged source in the Application namespace.
type BaseEnvSource struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// ApplicationStatus reports evaluation of the current Spec.
type ApplicationStatus struct {
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:resource:path=applications,scope=Namespaced
// +kubebuilder:subresource:status

// Application declares one namespace-scoped application execution.
type Application struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ApplicationSpec   `json:"spec"`
	Status            ApplicationStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ApplicationList contains Application objects.
type ApplicationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Application `json:"items"`
}
