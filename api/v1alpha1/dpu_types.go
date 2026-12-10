// SPDX-FileCopyrightText: 2024 Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// DPUSpec defines the desired state of DPU.
type DPUSpec struct {
	// BMCRef references the BMC CR managing this DPU.
	// +required
	BMCRef v1.LocalObjectReference `json:"bmcRef"`

	// ServerRef references the host Server CR this DPU is installed in.
	// +required
	ServerRef v1.LocalObjectReference `json:"serverRef"`
}

// DPUStatus defines the observed state of DPU.
type DPUStatus struct {
	// Manufacturer is the DPU system manufacturer reported by Redfish.
	// +optional
	Manufacturer string `json:"manufacturer,omitempty"`

	// Model is the DPU system model reported by Redfish.
	// +optional
	Model string `json:"model,omitempty"`

	// SerialNumber is the DPU system serial number reported by Redfish.
	// +optional
	SerialNumber string `json:"serialNumber,omitempty"`

	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster
// +kubebuilder:printcolumn:name="BMC",type=string,JSONPath=".spec.bmcRef.name"
// +kubebuilder:printcolumn:name="Server",type=string,JSONPath=".spec.serverRef.name"
// +kubebuilder:printcolumn:name="Manufacturer",type=string,JSONPath=".status.manufacturer"
// +kubebuilder:printcolumn:name="Model",type=string,JSONPath=".status.model"
// +kubebuilder:printcolumn:name="Serial",type=string,JSONPath=".status.serialNumber"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// DPU represents an NVIDIA BlueField-3 Data Processing Unit installed in a
// host server. It is managed via its own BMC and links back to the host Server.
type DPU struct {
	metav1.TypeMeta `json:",inline"`

	// +optional
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +optional
	Spec DPUSpec `json:"spec,omitempty"`

	// +optional
	Status DPUStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// DPUList contains a list of DPU.
type DPUList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DPU `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &DPU{}, &DPUList{})
		return nil
	})
}
