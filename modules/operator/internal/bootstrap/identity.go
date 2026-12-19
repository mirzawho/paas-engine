package bootstrap

import (
	"context"
	"errors"
	"regexp"

	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	installationIDLabel      = "paas.mhmirzaei.ir/installation-id"
	packageSchemaAnnotation  = "paas.mhmirzaei.ir/package-schema"
	releaseVersionAnnotation = "paas.mhmirzaei.ir/release-version"
)

var (
	installationIDPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	releaseVersionPattern = regexp.MustCompile(`^operator-v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
)

type Identity struct {
	InstallationID string
	PackageSchema  string
	ReleaseVersion string
}

func IdentityFromEnvironment(lookup func(string) (string, bool)) (Identity, error) {
	if lookup == nil {
		return Identity{}, errors.New("bootstrap identity lookup is unavailable")
	}
	id, hasID := lookup("PAAS_INSTALLATION_ID")
	schema, hasSchema := lookup("PAAS_PACKAGE_SCHEMA")
	release, hasRelease := lookup("PAAS_RELEASE_VERSION")
	if !hasID && !hasSchema && !hasRelease {
		return Identity{}, nil
	}
	if !hasID || !hasSchema || !hasRelease {
		return Identity{}, errors.New("bootstrap identity requires all three identity environment variables")
	}
	identity := Identity{InstallationID: id, PackageSchema: schema, ReleaseVersion: release}
	if err := identity.validate(); err != nil {
		return Identity{}, err
	}
	return identity, nil
}

func RunWithIdentity(ctx context.Context, kube client.Client, namespaces []string, identity Identity) error {
	if identity == (Identity{}) {
		return Run(ctx, kube, namespaces)
	}
	if err := identity.validate(); err != nil {
		return err
	}
	return run(ctx, kube, namespaces, identity)
}

func (identity Identity) validate() error {
	if len(identity.InstallationID) > 63 || !installationIDPattern.MatchString(identity.InstallationID) {
		return errors.New("bootstrap installation identity must be a DNS1123 label of 1..63 characters")
	}
	if identity.PackageSchema != "1" {
		return errors.New("bootstrap package identity requires schema 1")
	}
	if !releaseVersionPattern.MatchString(identity.ReleaseVersion) {
		return errors.New("bootstrap release identity must be operator-vMAJOR.MINOR.PATCH")
	}
	return nil
}

// A valid source release is attribution, not authorization for an upgrade pair.
// Lifecycle compatibility and source-revision verification belong to the caller.
func (identity Identity) validateResource(object client.Object) error {
	if identity == (Identity{}) {
		return nil
	}
	if object.GetDeletionTimestamp() != nil ||
		object.GetLabels()[managedByLabel] != managedByValue ||
		object.GetLabels()[installationIDLabel] != identity.InstallationID ||
		object.GetAnnotations()[packageSchemaAnnotation] != identity.PackageSchema ||
		!releaseVersionPattern.MatchString(object.GetAnnotations()[releaseVersionAnnotation]) {
		return errors.New("bootstrap admission resource identity conflicts or resource is terminating")
	}
	return nil
}

func (identity Identity) apply(object client.Object) {
	if identity == (Identity{}) {
		return
	}
	labels := object.GetLabels()
	if labels == nil {
		labels = make(map[string]string)
	}
	labels[installationIDLabel] = identity.InstallationID
	object.SetLabels(labels)
	annotations := object.GetAnnotations()
	if annotations == nil {
		annotations = make(map[string]string)
	}
	annotations[packageSchemaAnnotation] = identity.PackageSchema
	annotations[releaseVersionAnnotation] = identity.ReleaseVersion
	object.SetAnnotations(annotations)
}
