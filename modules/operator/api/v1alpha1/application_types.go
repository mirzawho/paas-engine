package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Application describes a single workload. Zero replicas requests a stop.
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:subresource:status
// +kubebuilder:subresource:scale:specpath=.spec.replicas,statuspath=.status.replicas
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Image",type=string,JSONPath=`.spec.image`
// +kubebuilder:pruning:PreserveUnknownFields
type Application struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ApplicationSpec   `json:"spec"`
	Status            ApplicationStatus `json:"status,omitempty,omitzero"`
}

// +kubebuilder:object:root=true
type ApplicationList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Application `json:"items"`
}

// Preserve unknown fields and explicit nulls for strict admission on the raw request.
// +kubebuilder:pruning:PreserveUnknownFields
// +kubebuilder:validation:XValidation:rule="!has(self.probe) || has(self.port)",message="probe requires port"
type ApplicationSpec struct {
	// +kubebuilder:validation:MinLength=1
	Image     string    `json:"image"`
	Resources Resources `json:"resources"`
	// Replicas is the desired count. Omission selects one replica.
	// +optional
	// +nullable
	// +kubebuilder:default=1
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=2147483647
	Replicas *int32 `json:"replicas,omitempty"`
	// +optional
	// +nullable
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65535
	Port *int32 `json:"port,omitempty"`
	// +optional
	// +nullable
	Probe *ProbeSpec `json:"probe,omitempty"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type ProbeSpec struct {
	// +optional
	// +nullable
	Startup *HTTPPathProbe `json:"startup,omitempty"`
	// +optional
	// +nullable
	Readiness *HTTPPathProbe `json:"readiness,omitempty"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type HTTPPathProbe struct {
	// +kubebuilder:validation:MinLength=1
	Path string `json:"path"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type Resources struct {
	Requests Quantities `json:"requests"`
	Limits   Quantities `json:"limits"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type Quantities struct {
	// +kubebuilder:validation:MinLength=1
	CPU string `json:"cpu"`
	// +kubebuilder:validation:MinLength=1
	Memory string `json:"memory"`
}

type ApplicationStatus struct {
	// ObservedGeneration identifies the Application spec revision assessed by the Operator.
	// +kubebuilder:validation:Minimum=0
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Replicas counts observed non-terminating Pods across owned revisions.
	// It is absent when the workload inventory cannot be verified.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Replicas *int32 `json:"replicas,omitempty"`
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
