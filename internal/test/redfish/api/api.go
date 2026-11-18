// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package api

// This file holds the JSON DTOs the server emits and accepts. They cover only
// the subset of Redfish the emulator implements today; OData annotations are
// hand-authored. Fields use pointers or omitempty where Redfish distinguishes
// "absent" from "zero".

type ODataMetadata struct {
	ODataContext string `json:"@odata.context,omitempty"`
	ODataType    string `json:"@odata.type,omitempty"`
	ODataID      string `json:"@odata.id,omitempty"`
	ODataEtag    string `json:"@odata.etag,omitempty"`
}

type EntityMetadata struct {
	// ID uniquely identifies the resource
	ID string `json:"Id"`
	// Name is the name of the resource or array element
	Name string `json:"Name"`
	// Description is a description of the resource
	Description string `json:"Description"`
}

// ServiceRoot is GET /redfish/v1.
type ServiceRoot struct {
	ODataMetadata
	EntityMetadata
	RedfishVer     string          `json:"RedfishVersion"`
	UUID           string          `json:"UUID,omitempty"`
	Systems        Ref             `json:"Systems"`
	Managers       Ref             `json:"Managers"`
	SessionService Ref             `json:"SessionService"`
	Links          ServiceRootLink `json:"Links"`
}

// ServiceRootLink is the Links object of the service root. gofish locates the
// session collection via Links.Sessions.
type ServiceRootLink struct {
	Sessions Ref `json:"Sessions"`
}

// SessionService is GET /redfish/v1/SessionService.
type SessionService struct {
	ODataMetadata
	EntityMetadata
	ServiceEnabled bool `json:"ServiceEnabled"`
	SessionTimeout int  `json:"SessionTimeout"`
	Sessions       Ref  `json:"Sessions"`
}

// Session is GET /redfish/v1/SessionService/Sessions/{id}.
type Session struct {
	ODataMetadata
	EntityMetadata
	UserName string `json:"UserName"`
}

// SessionCreateRequest is the body of POST /redfish/v1/SessionService/Sessions.
type SessionCreateRequest struct {
	UserName string `json:"UserName"`
	Password string `json:"Password"`
}

// Ref is an OData reference ({"@odata.id": "..."}).
type Ref struct {
	ODataID string `json:"@odata.id"`
}

// Collection is a generic Redfish Collection resource.
type Collection struct {
	ODataMetadata
	Name         string `json:"Name"`
	MembersCount int    `json:"Members@odata.count"`
	Members      []Ref  `json:"Members"`
}

// Boot is the Boot object embedded in a ComputerSystem.
type Boot struct {
	OverrideEnabled         BootSourceOverrideEnabled `json:"BootSourceOverrideEnabled"`
	OverrideTarget          BootSource                `json:"BootSourceOverrideTarget"`
	OverrideTargetAllowable []BootSource              `json:"BootSourceOverrideTarget@Redfish.AllowableValues"`
	OverrideMode            BootSourceOverrideMode    `json:"BootSourceOverrideMode,omitempty"`
	HTTPBootURI             string                    `json:"HttpBootUri,omitempty"`
}

type PowerState string

const (
	// PowerOn The resource is powered on.
	PowerOn PowerState = "On"
	// PowerOff The resource is powered off. The components within the
	// resource might continue to have AUX power.
	PowerOff PowerState = "Off"
	// PoweringOn is a temporary state between off and on. The components
	// within the resource can take time to process the power on action.
	PoweringOn PowerState = "PoweringOn"
	// PoweringOff is a temporary state between on and off. The
	// components within the resource can take time to process the power off
	// action.
	PoweringOff PowerState = "PoweringOff"
	// Paused The resource is paused.
	Paused PowerState = "Paused"
)

// ComputerSystem is GET /redfish/v1/Systems/{id}.
type ComputerSystem struct {
	ODataMetadata
	EntityMetadata
	PowerState   PowerState `json:"PowerState"`
	Boot         Boot       `json:"Boot"`
	Actions      SysActions `json:"Actions"`
	VirtualMedia Ref        `json:"VirtualMedia"`
}

type SysActions struct {
	Reset ResetAction `json:"#ComputerSystem.Reset"`
}

type ResetAction struct {
	Target          string      `json:"target"`
	ResetTypeValues []ResetType `json:"ResetType@Redfish.AllowableValues"`
}

// SystemPatch is the accepted body of PATCH /redfish/v1/Systems/{id}. Only the
// Boot object is honored; pointers distinguish "field omitted" from "set to
// empty".
type SystemPatch struct {
	Boot *BootPatch `json:"Boot"`
}

type BootSourceOverrideEnabled string

const (
	// BootOverrideDisabled The system boots normally.
	BootOverrideDisabled BootSourceOverrideEnabled = "Disabled"
	// OnceBootSourceOverrideEnabled On its next boot cycle, the system boots one
	// time to the boot source override target. Then, the
	// 'BootSourceOverrideEnabled' value is reset to 'Disabled'.
	OnceBootSourceOverrideEnabled BootSourceOverrideEnabled = "Once"
	// ContinuousBootSourceOverrideEnabled The system boots to the target specified
	// in the 'BootSourceOverrideTarget' property until this property is
	// 'Disabled'.
	ContinuousBootSourceOverrideEnabled BootSourceOverrideEnabled = "Continuous"
)

type BootSourceOverrideMode string

const (
	// LegacyBootSourceOverrideMode The system boots in non-UEFI boot mode to the
	// boot source override target.
	LegacyBootSourceOverrideMode BootSourceOverrideMode = "Legacy"
	// UEFIBootSourceOverrideMode The system boots in UEFI boot mode to the boot
	// source override target.
	UEFIBootSourceOverrideMode BootSourceOverrideMode = "UEFI"
)

type BootPatch struct {
	BootSourceOverrideEnabled *BootSourceOverrideEnabled `json:"BootSourceOverrideEnabled"`
	BootSourceOverrideTarget  *BootSource                `json:"BootSourceOverrideTarget"`
	BootSourceOverrideMode    *BootSourceOverrideMode    `json:"BootSourceOverrideMode"`
	HTTPBootURI               *string                    `json:"HttpBootUri"`
}

type BootSource string

const (
	// NoneBootSource Boot from the normal boot device.
	NoneBootSource BootSource = "None"
	// PxeBootSource Boot from the Pre-boot eXecution Environment (PXE).
	PxeBootSource BootSource = "Pxe"
	// FloppyBootSource Boot from the floppy disk drive.
	FloppyBootSource BootSource = "Floppy"
	// CdBootSource Boot from the CD or DVD.
	CdBootSource BootSource = "Cd"
	// UsbBootSource Boot from a system BIOS-specified USB device.
	UsbBootSource BootSource = "Usb"
	// HddBootSource Boot from a hard drive.
	HddBootSource BootSource = "Hdd"
	// BiosSetupBootSource Boot to the BIOS setup utility.
	BiosSetupBootSource BootSource = "BiosSetup"
	// UtilitiesBootSource Boot to the manufacturer's utilities program or
	// programs.
	UtilitiesBootSource BootSource = "Utilities"
	// DiagsBootSource Boot to the manufacturer's diagnostics program.
	DiagsBootSource BootSource = "Diags"
	// UefiShellBootSource Boot to the UEFI Shell.
	UefiShellBootSource BootSource = "UefiShell"
	// UefiTargetBootSource Boot to the UEFI device specified in the
	// 'UefiTargetBootSourceOverride' property.
	UefiTargetBootSource BootSource = "UefiTarget"
	// SDCardBootSource Boot from an SD card.
	SDCardBootSource BootSource = "SDCard"
	// UefiHTTPBootSource Boot from a UEFI HTTP network location.
	UefiHTTPBootSource BootSource = "UefiHttp"
	// RemoteDriveBootSource Boot from a remote drive, such as an iSCSI target.
	RemoteDriveBootSource BootSource = "RemoteDrive"
	// UefiBootNextBootSource Boot to the UEFI device that the 'BootNext' property
	// specifies.
	UefiBootNextBootSource BootSource = "UefiBootNext"
	// RecoveryBootSource Boot to a system-designated recovery process or image.
	RecoveryBootSource BootSource = "Recovery"
)

type ResetType string

const (
	// OnResetType shall indicate the resource will transition to a power on state.
	// Upon successful completion, the 'PowerState' property, if supported, shall
	// contain the value 'On'.
	OnResetType ResetType = "On"
	// ForceOffResetType shall indicate the resource will transition to a power off
	// state. The transition will start immediately. Upon successful completion,
	// the 'PowerState' property, if supported, shall contain the value 'Off'.
	ForceOffResetType ResetType = "ForceOff"
	// GracefulShutdownResetType shall indicate the resource will transition to a
	// power off state. The transition will start after first performing tasks to
	// safely shut down the resource. For example, when shutting down a computer
	// system, the host operating system is allowed to safely shut down processes
	// and close connections. Upon successful completion, the 'PowerState'
	// property, if supported, shall contain the value 'Off'.
	GracefulShutdownResetType ResetType = "GracefulShutdown"
	// GracefulRestartResetType shall indicate the resource will transition to a
	// power on state, after transiting through a restart. The transition will
	// start after first performing tasks to safely shut down the resource. For
	// example, when shutting down a computer system, the host operating system is
	// allowed to safely shut down processes and close connections. Upon successful
	// completion, the 'PowerState' property, if supported, shall contain the value
	// 'On'.
	GracefulRestartResetType ResetType = "GracefulRestart"
	// ForceRestartResetType shall indicate the resource will transition to a power
	// on state, after transiting through a restart. The transition will start
	// immediately. Upon successful completion, the 'PowerState' property, if
	// supported, shall contain the value 'On'.
	ForceRestartResetType ResetType = "ForceRestart"
	// NmiResetType shall indicate the resource will generate a diagnostic
	// interrupt.
	NmiResetType ResetType = "Nmi"
	// ForceOnResetType shall indicate the resource will transition to a power on
	// state. The transition will start immediately. Upon successful completion,
	// the 'PowerState' property shall contain the value 'On'.
	ForceOnResetType ResetType = "ForceOn"
	// PushPowerButtonResetType shall indicate the resource will behave as if the
	// physical power button is pressed. The behavior of pressing the physical
	// power button may be dependent on the state of the unit and the behavior may
	// be configurable.
	PushPowerButtonResetType ResetType = "PushPowerButton"
	// PowerCycleResetType shall indicate the resource will perform a power cycle.
	// The transition will start immediately. This is different from
	// 'FullPowerCycle' in that it typically performs localized power sequencing of
	// the resource while external power is still present. For example, turning DC
	// voltage regulators off and then turning DC voltage regulators back on. If
	// currently in the power on state, the resource will transition to a power off
	// state, then transition to a power on state. If currently in the power off
	// state, the resource will transition to a power on state. Upon successful
	// completion, the 'PowerState' property, if supported, shall contain the value
	// 'On'.
	PowerCycleResetType ResetType = "PowerCycle"
	// SuspendResetType shall indicate the resource will have any state information
	// written to persistent memory and then transition to a power off state. Upon
	// successful completion, the 'PowerState' property, if supported, shall
	// contain the value 'Off'.
	SuspendResetType ResetType = "Suspend"
	// PauseResetType shall indicate the resource will transition to a paused
	// state. Upon successful completion, the 'PowerState' property, if supported,
	// shall contain the value 'Paused'.
	PauseResetType ResetType = "Pause"
	// ResumeResetType shall indicate the resource will transition to a power on
	// state. Upon successful completion, the 'PowerState' property, if supported,
	// shall contain the value 'On'.
	ResumeResetType ResetType = "Resume"
	// FullPowerCycleResetType shall indicate the resource will perform a full
	// power cycle as if utility lines to the resource are removed and restored.
	// The transition will start immediately. This is different from 'PowerCycle'
	// in that it's as close to a true power cycle as possible. For example,
	// removing AC power cables from an enclosure and then restoring the AC power
	// cables. If currently in the power on state, the resource will transition to
	// a power off state, then transition to a power on state. If currently in the
	// power off state, the resource will transition to a power on state. Upon
	// successful completion, the 'PowerState' property, if supported, shall
	// contain the value 'On'. If a service supports this value but there are no
	// other distinct power cycle flows, the service shall support 'PowerCycle' as
	// an alias to 'FullPowerCycle'. This type of reset may cause the manager
	// providing the Redfish service to power cycle. If the manager providing the
	// Redfish service is affected by this type of reset, the service shall send
	// the action response before resetting to prevent client timeouts.
	FullPowerCycleResetType ResetType = "FullPowerCycle"
)

// ResetRequest is the body of ComputerSystem.Reset.
type ResetRequest struct {
	ResetType ResetType `json:"ResetType"`
}

// Manager is GET /redfish/v1/Managers/{id} (the BMC).
type Manager struct {
	ODataMetadata
	EntityMetadata
	ManagerType  string `json:"ManagerType"`
	PowerState   string `json:"PowerState"`
	VirtualMedia Ref    `json:"VirtualMedia"`
}

type VirtualMediaType string

const (
	// CDVirtualMediaType is a CD-ROM format (ISO) image.
	CDVirtualMediaType VirtualMediaType = "CD"
	// FloppyVirtualMediaType is a floppy disk image.
	FloppyVirtualMediaType VirtualMediaType = "Floppy"
	// USBStickVirtualMediaType is an emulation of a USB storage device.
	USBStickVirtualMediaType VirtualMediaType = "USBStick"
	// DVDVirtualMediaType is a DVD-ROM format image.
	DVDVirtualMediaType VirtualMediaType = "DVD"
)

// VirtualMedia is GET /redfish/v1/Managers/{id}/VirtualMedia/{mid}.
type VirtualMedia struct {
	ODataMetadata
	EntityMetadata
	MediaTypes     []VirtualMediaType  `json:"MediaTypes"`
	Image          string              `json:"Image"`
	Inserted       bool                `json:"Inserted"`
	WriteProtected bool                `json:"WriteProtected"`
	ConnectedVia   string              `json:"ConnectedVia"`
	Actions        VirtualMediaActions `json:"Actions"`
}

type VirtualMediaActions struct {
	Insert VirtualMediaAction `json:"#VirtualMedia.InsertMedia"`
	Eject  VirtualMediaAction `json:"#VirtualMedia.EjectMedia"`
}

type VirtualMediaAction struct {
	Target string `json:"target"`
}

// InsertMediaRequest is the body of VirtualMedia.InsertMedia.
type InsertMediaRequest struct {
	Image          string `json:"Image"`
	Inserted       *bool  `json:"Inserted"`
	WriteProtected *bool  `json:"WriteProtected"`
}

// ErrorEnvelope is the DMTF Redfish error envelope returned on failures.
type ErrorEnvelope struct {
	Error Status `json:"error"`
}

type Status struct {
	Code         string         `json:"code"`
	Message      string         `json:"message"`
	ExtendedInfo []ExtendedInfo `json:"@Message.ExtendedInfo,omitempty"`
}

type ExtendedInfo struct {
	MessageID  string `json:"MessageId"`
	Message    string `json:"Message"`
	Severity   string `json:"Severity"`
	Resolution string `json:"Resolution"`
}
