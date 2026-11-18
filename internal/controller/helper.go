// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
)

func isServerParked(server *metalv1alpha1.Server) bool {
	_, ok := server.GetAnnotations()[metalv1alpha1.ParkedAnnotation]
	return ok
}
