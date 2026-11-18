// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Power defines the possible power states for a device.
type Power string

const (
	// PowerOn indicates that the device is powered on.
	PowerOn Power = "On"

	// PowerOff indicates that the device is powered off.
	PowerOff Power = "Off"
)

const (

	// LabelLocation is the label key for the user-defined location identifier (e.g. FRA-DC5-3F).
	LabelLocation = MetadataKeyPrefix + "location"

	// LabelRack is the label key for the opaque rack identifier within a location.
	LabelRack = MetadataKeyPrefix + "rack"

	// LabelShelf is the label key for the position within the rack (bottom-up U number).
	LabelShelf = MetadataKeyPrefix + "shelf"

	// LabelHeight is the label key for the device height in rack units (U).
	LabelHeight = MetadataKeyPrefix + "height"
)

type BMCRedfish struct {
	Address string `json:"address"`
	// CredentialsRef references a secret containing username & password to connect to the BMC.
	CredentialsRef *ObjectReference `json:"credentialsRef,omitempty"`
}

// BMCAccess defines the access details for the BMC.
type BMCAccess struct {
	// Redfish establishes BMC access via redfish.
	Redfish *BMCRedfish `json:"redfish,omitempty"`
}

type ServerReclaimPolicy string

const (
	ServerReclaimPolicyReuse  ServerReclaimPolicy = "Reuse"
	ServerReclaimPolicyRetain ServerReclaimPolicy = "Retain"
)

type BootMode string

const (
	BootModeEFI  BootMode = "EFI"
	BootModeISO  BootMode = "ISO"
	BootModeIPXE BootMode = "IPXE"
)

// ServerSpec defines the desired state of a Server.
type ServerSpec struct {
	// SystemUUID is the unique identifier for the server.
	// +required
	SystemUUID string `json:"systemUUID"`

	// Architecture is the architecture of the server.
	// +required
	Architecture string `json:"architecture"`

	// Power is the desired power state of the server.
	// +kubebuilder:default=Off
	Power Power `json:"power"`

	// BootMode is a specific boot mode to use for the server.
	BootMode *BootMode `json:"bootMode,omitempty"`

	// SupportedBootModes specifies the boot modes supported by the server.
	SupportedBootModes []BootMode `json:"supportedBootModes,omitempty"`

	// ReclaimPolicy specifies how the server is reclaimed after use.
	// Can be
	// - Recycle (default), immediately transitioning the server to `Available` after use.
	// - Retain, transitioning the server to `Released` after use, leaving `spec.serverClaimRef` set,
	//   transitioning to `Available` once `spec.serverClaimRef` is removed.
	// +kubebuilder:default=Reuse
	// +kubebuilder:validation:Enum=Reuse;Retain
	ReclaimPolicy ServerReclaimPolicy `json:"reclaimPolicy,omitempty"`

	// ServerClaimRef is a reference to a ServerClaim object that claims this server.
	// +kubebuilder:validation:Optional
	// +optional
	ServerClaimRef *NamespacedUIDReference `json:"serverClaimRef,omitempty"`

	// BMC contains the access details for the BMC.
	// +optional
	BMC *BMCAccess `json:"bmc,omitempty"`

	// Taints control which ServerClaims can be bound to this server.
	// +optional
	Taints []Taint `json:"taints,omitempty"`

	// Unclaimable, when true, prevents new ServerClaims from being bound to
	// this Server. Already-bound claims are unaffected.
	// +kubebuilder:default=false
	// +optional
	Unclaimable bool `json:"unclaimable,omitempty"`
}

// ServerState defines the possible states of a server.
type ServerState string

const (
	// ServerStateAvailable indicates that the server is available for use.
	ServerStateAvailable ServerState = "Available"

	// ServerStateBound indicates that the server is bound to a specific claim.
	ServerStateBound ServerState = "Bound"

	// ServerStateReleased indicates that the server is released after use.
	ServerStateReleased ServerState = "Released"

	// ServerStateError indicates that there is an error with the server.
	ServerStateError ServerState = "Error"

	// ServerStateParked indicates that the server is parked out of the ServerClaim lifecycle so an
	// external component can run out-of-band day-2 operations. Parked is an overlay state: while
	// active, normal state-machine progression, boot, and power healing are suspended.
	ServerStateParked ServerState = "Parked"
)

// IndicatorLED represents LED indicator states
type IndicatorLED string

const (
	// UnknownIndicatorLED indicates the state of the Indicator LED cannot be
	// determined.
	UnknownIndicatorLED IndicatorLED = "Unknown"
	// LitIndicatorLED indicates the Indicator LED is lit.
	LitIndicatorLED IndicatorLED = "Lit"
	// BlinkingIndicatorLED indicates the Indicator LED is blinking.
	BlinkingIndicatorLED IndicatorLED = "Blinking"
	// OffIndicatorLED indicates the Indicator LED is off.
	OffIndicatorLED IndicatorLED = "Off"
)

// StorageState represents Storage states
type StorageState string

const (
	// StorageStateEnabled indicates that the storage device is enabled.
	StorageStateEnabled StorageState = "Enabled"
	// StorageStateDisabled indicates that the storage device is disabled.
	StorageStateDisabled StorageState = "Disabled"
	// StorageStateAbsent indicates that the storage device is absent.
	StorageStateAbsent StorageState = "Absent"
)

type ServerInfo struct {
	// Manufacturer is the name of the server manufacturer.
	// +optional
	Manufacturer string `json:"manufacturer,omitempty"`

	// BIOSVersion is the version of the server's BIOS.
	BIOSVersion string `json:"biosVersion,omitempty"`

	// Model is the model of the server.
	// +optional
	Model string `json:"model,omitempty"`

	// SKU is the stock keeping unit identifier for the server.
	// +optional
	SKU string `json:"sku,omitempty"`

	// SerialNumber is the serial number of the server.
	// +optional
	SerialNumber string `json:"serialNumber,omitempty"`
}

type ResourceList map[ResourceName]resource.Quantity

type ResourceName string

const (
	// ResourceCPU reports the number of CPU cores.
	ResourceCPU ResourceName = "cpu"
	// ResourceMemory reports the bytes of memory.
	ResourceMemory ResourceName = "memory"
	// ResourceStorage reports the storage size in bytes.
	ResourceStorage ResourceName = "storage"
)

// ServerStatus defines the observed state of Server.
type ServerStatus struct {
	// ObservedGeneration is the generation observed by the server.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Power represents the current power state of the server.
	Power PowerState `json:"power,omitempty"`

	// State represents the current state of the server.
	State ServerState `json:"state,omitempty"`

	// Capacity reports the capacity of the server.
	Capacity ResourceList `json:"capacity,omitempty"`

	// Info reports additional information about the server.
	Info ServerInfo `json:"info,omitempty"`

	// Conditions represents the latest available observations of the server's current state.
	// +patchStrategy=merge
	// +patchMergeKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty" patchStrategy:"merge" patchMergeKey:"type" protobuf:"bytes,1,rep,name=conditions"`
}

// Processor defines the details of a Processor.
type Processor struct {
	// ID is the name of the Processor.
	// +required
	ID string `json:"id"`

	// Type is the type of the Processor.
	// +optional
	Type string `json:"type,omitempty"`

	// Architecture is the architecture of the Processor.
	// +optional
	Architecture string `json:"architecture,omitempty"`

	// InstructionSet is the instruction set of the Processor.
	// +optional
	InstructionSet string `json:"instructionSet,omitempty"`

	// Manufacturer is the manufacturer of the Processor.
	// +optional
	Manufacturer string `json:"manufacturer,omitempty"`

	// Model is the model of the Processor.
	// +optional
	Model string `json:"model,omitempty"`

	// MaxSpeedMHz is the maximum speed of the Processor in MHz.
	// +optional
	MaxSpeedMHz int32 `json:"maxSpeedMHz,omitempty"`

	// TotalCores is the total number of cores in the Processor.
	// +optional
	TotalCores int32 `json:"totalCores,omitempty"`

	// TotalThreads is the total number of threads in the Processor.
	// +optional
	TotalThreads int32 `json:"totalThreads,omitempty"`
}

// StorageDrive defines the details of one storage drive.
type StorageDrive struct {
	// Name is the name of the storage drive.
	// +optional
	Name string `json:"name,omitempty"`

	// MediaType specifies the media type of the storage device.
	// +optional
	MediaType string `json:"mediaType,omitempty"`

	// Type specifies the type of the storage device.
	// +optional
	Type string `json:"type,omitempty"`

	// Capacity specifies the size of the storage device in bytes.
	// +optional
	Capacity *resource.Quantity `json:"capacity,omitempty"`

	// Vendor specifies the vendor of the storage device.
	// +optional
	Vendor string `json:"vendor,omitempty"`

	// Model specifies the model of the storage device.
	// +optional
	Model string `json:"model,omitempty"`

	// State specifies the state of the storage device.
	// +optional
	State StorageState `json:"state,omitempty"`
}

// StorageVolume defines the details of one storage volume.
type StorageVolume struct {
	// Name is the name of the storage volume.
	// +optional
	Name string `json:"name,omitempty"`

	// Capacity specifies the size of the storage device in bytes.
	// +optional
	Capacity *resource.Quantity `json:"capacity,omitempty"`

	// Status specifies the status of the volume.
	// +optional
	State StorageState `json:"state,omitempty"`

	// RAIDType specifies the RAID type of the associated Volume.
	// +optional
	RAIDType string `json:"raidType,omitempty"`

	// VolumeUsage specifies the volume usage type for the Volume.
	// +optional
	VolumeUsage string `json:"volumeUsage,omitempty"`
}

// Storage defines the details of one storage device.
type Storage struct {
	// Name is the name of the storage device.
	// +optional
	Name string `json:"name,omitempty"`

	// State specifies the state of the storage device.
	// +optional
	State StorageState `json:"state,omitempty"`

	// Volumes is a collection of volumes associated with this storage.
	// +optional
	Volumes []StorageVolume `json:"volumes,omitempty"`

	// Drives is a collection of drives associated with this storage.
	// +optional
	Drives []StorageDrive `json:"drives,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Cluster,shortName=srv
// +kubebuilder:printcolumn:name="SystemUUID",type=string,JSONPath=`.spec.systemUUID`
// +kubebuilder:printcolumn:name="Manufacturer",type=string,JSONPath=`.status.info.manufacturer`
// +kubebuilder:printcolumn:name="Model",type=string,JSONPath=`.status.info.model`
// +kubebuilder:printcolumn:name="Memory",type=string,JSONPath=`.status.capacity.memory`
// +kubebuilder:printcolumn:name="SKU",type=string,JSONPath=`.status.info.sku`,priority=100
// +kubebuilder:printcolumn:name="SerialNumber",type=string,JSONPath=`.status.info.serialNumber`,priority=100
// +kubebuilder:printcolumn:name="PowerState",type=string,JSONPath=`.status.powerState`
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=`.status.state`
// +kubebuilder:printcolumn:name="Unclaimable",type=boolean,JSONPath=`.spec.unclaimable`,priority=100
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// Server is the Schema for the servers API
type Server struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ServerSpec   `json:"spec,omitempty"`
	Status ServerStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ServerList contains a list of Server
type ServerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Server `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &Server{}, &ServerList{})
		return nil
	})
}
