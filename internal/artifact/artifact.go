// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package artifact

import (
	"cmp"
	"context"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/labels"
	"github.com/ironcore-dev/metal-operator/internal/xclient"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func SelectBundle(
	ctx context.Context,
	c client.Client,
	artifact *metalv1alpha1.Artifact,
) (*metalv1alpha1.Bundle, error) {
	bundle := &metalv1alpha1.Bundle{}
	if err := xclient.Select(ctx, c, bundle,
		xclient.InNamespace(artifact.Namespace),
		xclient.MatchingLabels{metalv1alpha1.ArtifactNameLabel: labels.FormatValue(artifact.Name)},
		xclient.WithOwner{Object: artifact},
	); err != nil {
		return nil, err
	}
	return bundle, nil
}

func BundleFile(path string, bundle *metalv1alpha1.Bundle) *metalv1alpha1.BundleFile {
	path = cmp.Or(path, bundle.Entry)
	for _, file := range bundle.Files {
		if file.Path == path {
			return &file
		}
	}
	return nil
}
