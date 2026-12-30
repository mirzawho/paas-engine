// Package rbac contains the system-namespace permission generation markers.
// +kubebuilder:rbac:groups=paas.mhmirzaei.ir,resources=applicationcontrols,verbs=get;list;watch;delete
// +kubebuilder:rbac:groups=coordination.k8s.io,resources=leases,verbs=get;create;update
package rbac
