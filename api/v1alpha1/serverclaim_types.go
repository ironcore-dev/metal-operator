// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

const (
	// DefaultUserDataKey is the default user data key
	DefaultUserDataKey    = "userdata"
	DefaultNetworkDataKey = "networkdata"
)

// ServerClaimSpec defines the desired state of ServerClaim.
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.serverRef) || has(self.serverRef)", message="serverRef is required once set"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.serverSelector) || has(self.serverSelector)", message="serverSelector is required once set"
type ServerClaimSpec struct {
	// Power specifies the desired power state of the server.
	// +required
	Power Power `json:"power"`

	// ServerRef is a reference to a specific server to be claimed.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverRef is immutable"
	// +optional
	ServerRef *LocalObjectReference `json:"serverRef,omitempty"`

	// ServerSelector specifies a label selector to identify the server to be claimed.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="serverSelector is immutable"
	// +optional
	ServerSelector *metav1.LabelSelector `json:"serverSelector,omitempty"`

	// IgnitionSecretRef is a reference to the Secret object that contains
	// the ignition configuration for the server.
	// +optional
	IgnitionSecretRef *LocalObjectReference `json:"ignitionSecretRef,omitempty"`

	// UserDataRef references a Secret in the same namespace as this ServerClaim
	// containing user-data exposed to the claimed server via the metaldata
	// service. The referenced Secret must be of type metal.ironcore.dev/user-data.
	// +optional
	UserDataRef *LocalObjectKeyReference `json:"userDataRef,omitempty"`

	// Image specifies the boot image to be used for the server.
	// +required
	Image string `json:"image"`

	// Cmdline overrides the kernel command line of the image.
	// Only applicable for direct images.
	Cmdline string `json:"cmdline,omitempty"`

	// Args overrides the args of the image.
	// Only applicable for direct images.
	Args string `json:"args,omitempty"`

	// Tolerations allow a ServerClaim to bind to a Server with matching taints.
	// +optional
	Tolerations []Toleration `json:"tolerations,omitempty"`
}

// Phase defines the possible phases of a ServerClaim.
type Phase string

const (
	// PhaseBound indicates that the server claim is bound to a server.
	PhaseBound Phase = "Bound"
	// PhaseUnbound indicates that the server claim is not bound to any server.
	PhaseUnbound Phase = "Unbound"
	// PhasePending indicates that the server claim is pending.
	PhasePending Phase = "Pending"
	// PhaseBooted indicates that the server claim was booted.
	PhaseBooted Phase = "Booted"
	// PhaseTerminating indicates that the server claim is terminating.
	PhaseTerminating Phase = "Terminating"
)

// PowerState defines the possible power states for a server.
type PowerState string

const (
	// PowerStateOn indicates that the system is powered on.
	PowerStateOn PowerState = "On"

	// PowerStateOff indicates that the system is powered off, although some components may
	// continue to have auxiliary power such as the management controller.
	PowerStateOff PowerState = "Off"

	// PowerStatePaused indicates that the system is paused.
	PowerStatePaused PowerState = "Paused"

	// PowerStateUnknown indicates that the power state is unknown.
	PowerStateUnknown PowerState = "Unknown"

	// PowerStatePoweringOn indicates a temporary state between Off and On.
	// This temporary state can be very short.
	PowerStatePoweringOn PowerState = "PoweringOn"

	// PowerStatePoweringOff indicates a temporary state between On and Off.
	// The power off action can take time while the OS is in the shutdown process.
	PowerStatePoweringOff PowerState = "PoweringOff"
)

// ServerClaimStatus defines the observed state of ServerClaim.
type ServerClaimStatus struct {
	// Phase represents the current phase of the server claim.
	// +optional
	Phase Phase `json:"phase,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=scl
// +kubebuilder:printcolumn:name="Server",type="string",JSONPath=".spec.serverRef.name"
// +kubebuilder:printcolumn:name="Ignition",type="string",JSONPath=".spec.ignitionSecretRef.name"
// +kubebuilder:printcolumn:name="Image",type="string",JSONPath=".spec.image"
// +kubebuilder:printcolumn:name="Phase",type="string",JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// ServerClaim is the Schema for the serverclaims API
type ServerClaim struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ServerClaimSpec   `json:"spec,omitempty"`
	Status ServerClaimStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ServerClaimList contains a list of ServerClaim
type ServerClaimList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ServerClaim `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &ServerClaim{}, &ServerClaimList{})
		return nil
	})
}
