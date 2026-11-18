// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"github.com/opencontainers/go-digest"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

type BundleFile struct {
	// Path is the path to serve the file at.
	Path string `json:"path"`
	// ContentType is the content type of the file.
	ContentType string `json:"contentType"`
	// Digest is the digest to retrieve the file.
	Digest digest.Digest `json:"digest"`
	// Size is the size of the file.
	Size int64 `json:"size"`
}

const (
	ArtifactNameLabel = "metal.ironcore.dev/artifact-name"
)

// +kubebuilder:object:root=true
// +kubebuilder:resource:shortName=bdl
// +kubebuilder:subresource:status

// Bundle is the Schema for the bundles API
type Bundle struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// Entry is the file to serve if the bundle is accessed at its root.
	Entry string `json:"entry,omitempty"`

	// Files are the files of this bundle.
	// +listType=map
	// +listMapKey=path
	// +optional
	Files []BundleFile `json:"files,omitempty"`
}

// +kubebuilder:object:root=true

// BundleList contains a list of Bundle
type BundleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []Bundle `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &Bundle{}, &BundleList{})
		return nil
	})
}
