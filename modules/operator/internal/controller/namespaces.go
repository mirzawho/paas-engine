package controller

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PrepareNamespaces creates missing namespaces without adopting existing ones.
func PrepareNamespaces(ctx context.Context, kube client.Client, names []string) error {
	return prepareNamespaces(ctx, kube, names)
}

func prepareNamespaces(ctx context.Context, kube client.Client, names []string) error {
	for _, name := range names {
		var namespace corev1.Namespace
		key := client.ObjectKey{Name: name}
		err := kube.Get(ctx, key, &namespace)
		if apierrors.IsNotFound(err) {
			namespace = corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
			err = kube.Create(ctx, &namespace)
			if apierrors.IsAlreadyExists(err) {
				err = kube.Get(ctx, key, &namespace)
				if err != nil {
					return fmt.Errorf("reread namespace during bootstrap: %w", err)
				}
			} else if err != nil {
				return fmt.Errorf("create namespace during bootstrap: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("get namespace during bootstrap: %w", err)
		}
		if namespace.Status.Phase == corev1.NamespaceTerminating || namespace.DeletionTimestamp != nil {
			return errors.New("cannot prepare a terminating namespace")
		}
	}
	return nil
}
