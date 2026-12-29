package v1alpha1

import (
	"crypto/sha256"
	"fmt"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// ApplicationControl holds protected intent for one Application instance.
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Intent",type=string,JSONPath=`.spec.intent`
// +kubebuilder:pruning:PreserveUnknownFields
type ApplicationControl struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ApplicationControlSpec `json:"spec"`
}

// +kubebuilder:object:root=true
type ApplicationControlList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ApplicationControl `json:"items"`
}

// +kubebuilder:pruning:PreserveUnknownFields
type ApplicationControlSpec struct {
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="applicationRef is immutable"
	ApplicationRef ApplicationReference `json:"applicationRef"`
	// +kubebuilder:validation:Enum=running;stopped
	Intent Intent `json:"intent"`
}

type Intent string

const (
	IntentRunning Intent = "running"
	IntentStopped Intent = "stopped"
)

// +kubebuilder:pruning:PreserveUnknownFields
type ApplicationReference struct {
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MinLength=1
	UID types.UID `json:"uid"`
}

// SystemNamespace holds the installation's protected controls.
const SystemNamespace = "paas-engine-system"

// ControlName encodes the complete UID digest as two DNS labels.
func ControlName(uid types.UID) string {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(uid)))
	return "app-" + digest[:32] + "." + digest[32:]
}
