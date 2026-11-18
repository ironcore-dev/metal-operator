// SPDX-FileCopyrightText: 2025 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	serverRefField = "spec.serverRef.name"
)

func RegisterIndexFields(ctx context.Context, indexer client.FieldIndexer) error {
	if err := indexer.IndexField(ctx, &metalv1alpha1.ServerClaim{}, serverRefField, func(rawObj client.Object) []string {
		claim, ok := rawObj.(*metalv1alpha1.ServerClaim)
		if !ok {
			return nil
		}
		if ref := claim.Spec.ServerRef; ref != nil {
			return []string{ref.Name}
		}
		return []string{""}
	}); err != nil {
		return err
	}

	return nil
}
