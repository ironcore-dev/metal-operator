// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

// Package qemu implements a hypervisor.Hypervisor that drives a real QEMU
// virtual machine spawned as a child process and controlled over QMP. It is the
// reference south-side driver for the Redfish emulator.
//
// Because a UEFI boot target is a launch-time / firmware property (there is no
// QMP command to set the UEFI boot order at runtime), the driver spawns a fresh
// QEMU process on every power-on with the recorded boot override baked into a
// per-VM OVMF NVRAM vars file. Restart-style resets are therefore implemented as
// a stop-then-start so a freshly recorded one-shot override takes effect.
package qemu

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"iter"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/go-logr/logr"
	"github.com/ironcore-dev/metal-operator/internal/test/edk2/varstore"
	"github.com/ironcore-dev/metal-operator/internal/test/hypervisor"
	"github.com/ironcore-dev/metal-operator/internal/test/qemu"
	"github.com/ironcore-dev/metal-operator/internal/test/qemu/node"
	"github.com/ironcore-dev/metal-operator/internal/test/qemu/qmp"
	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

const (
	// HostAlias is the alias the host is available from inside a VM.
	HostAlias = "10.0.2.2"
	// DNSAlias is the alias the DNS will be made available inside a VM if
	// a DNSServer was specified when creating an instance.
	DNSAlias = "10.0.2.53"
)

const (
	qemuSCSIBusID = "scsi_bus"
	qemuUSBBusID  = "usb_bus"
	qemuNetID     = "net0"
)

// Driver is a QEMU-backed Hypervisor for a single machine.
type Driver struct {
	log logr.Logger
}

type Options struct {
	Logger logr.Logger
}

func NewDriver(opts Options) *Driver {
	if opts.Logger.GetSink() == nil {
		opts.Logger = logr.Discard()
	}
	return &Driver{
		log: opts.Logger,
	}
}

var _ hypervisor.Hypervisor = (*Driver)(nil)

func (d *Driver) setDefaults(cfg *hypervisor.MachineConfig) {
	if cfg.Architecture == "" {
		cfg.Architecture = runtime.GOARCH
	}
	if cfg.MemorySizeMB == 0 {
		cfg.MemorySizeMB = 2048
	}
}

func (d *Driver) getQemuConfig(cfg hypervisor.MachineConfig) *qemu.Config {
	return &qemu.Config{
		UUID:         cfg.UUID,
		Architecture: cfg.Architecture,
		Machine:      qemu.Machine{},
		Memory: qemu.Memory{
			Size: fmt.Sprintf("%dM", cfg.MemorySizeMB),
		},
		SMP: qemu.SMP{
			CPUs: 2,
		},
	}
}

func (d *Driver) createFirmware(dir string, architecture string) (*firmware, error) {
	fw, err := qemu.GetFirmware(architecture)
	if err != nil {
		return nil, err
	}

	varsFile := varsPath(dir)
	if err := qemu.CreateVars(fw, varsFile); err != nil {
		return nil, err
	}

	return &firmware{
		code: fw.Code,
		vars: varsFile,
	}, nil
}

func (d *Driver) createDisks(dir string, diskCfgs []hypervisor.DiskConfig) ([]disk, error) {
	disks := make([]disk, 0, len(diskCfgs))
	for _, diskCfg := range diskCfgs {
		if err := qemu.CreateQCOW2Disk(diskPath(dir, diskCfg.Name), qemu.WithSizeMB(diskCfg.SizeMB)); err != nil {
			return nil, fmt.Errorf("creating disk %q: %w", diskCfg.Name, err)
		}

		disks = append(disks, disk{
			name: diskCfg.Name,
			path: diskPath(dir, diskCfg.Name),
		})
	}
	return disks, nil
}

func (d *Driver) createUSBDrives(dir string, usbCfgs []hypervisor.USBDriveConfig) []usbDrive {
	usbDrives := make([]usbDrive, 0, len(usbCfgs))
	for _, usbDriveCfg := range usbCfgs {
		usbDrives = append(usbDrives, usbDrive{
			name:     usbDriveCfg.Name,
			snapshot: usbSnapshotPath(dir, usbDriveCfg.Name),
		})
	}
	return usbDrives
}

func (d *Driver) generateMAC() (net.HardwareAddr, error) {
	mac := [6]byte{52, 54, 00}
	if _, err := rand.Read(mac[3:]); err != nil {
		return nil, fmt.Errorf("reading random bytes: %w", err)
	}
	return mac[:], nil
}

func (d *Driver) Create(_ context.Context, cfg hypervisor.MachineConfig) (m hypervisor.Machine, retErr error) {
	d.setDefaults(&cfg)

	dir, err := os.MkdirTemp("", "vm-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if retErr != nil {
			_ = os.RemoveAll(dir)
		}
	}()

	fw, err := d.createFirmware(dir, cfg.Architecture)
	if err != nil {
		return nil, err
	}

	disks, err := d.createDisks(dir, cfg.Disks)
	if err != nil {
		return nil, err
	}

	discDrives := make([]discDrive, 0, len(cfg.DiscDrives))
	for _, discDriveCfg := range cfg.DiscDrives {
		discDrives = append(discDrives, discDrive{
			name: discDriveCfg.Name,
		})
	}

	usbDrives := d.createUSBDrives(dir, cfg.USBDrives)

	mac, err := d.generateMAC()
	if err != nil {
		return nil, err
	}

	qemuCfg := d.getQemuConfig(cfg)

	inst := &instance{
		log:        d.log,
		dir:        dir,
		tftpDir:    cfg.TFTPDir,
		bootFile:   cfg.BootFile,
		qemuCfg:    *qemuCfg,
		firmware:   *fw,
		mac:        mac,
		disks:      disks,
		discDrives: discDrives,
		usbDrives:  usbDrives,
	}
	inst.ctx, inst.cancel = context.WithCancel(context.Background())
	return inst, nil
}

func (d *Driver) Close() error {
	return nil
}

type disk struct {
	name string
	path string
}

type discDrive struct {
	name  string
	image string
}

type usbDrive struct {
	name  string
	image string
	// snapshot references a mutable overlay file.
	snapshot string
}

type firmware struct {
	code string
	vars string
}

// instance holds the resolved artifacts for one QEMU launch.
type instance struct {
	mu  sync.RWMutex
	log logr.Logger

	wg     sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc

	dir string

	tftpDir    string
	bootFile   string
	mac        net.HardwareAddr
	qemuCfg    qemu.Config
	firmware   firmware
	disks      []disk
	discDrives []discDrive
	usbDrives  []usbDrive

	qemu *qemu.QEMU

	boot api.Boot
}

func (i *instance) launchLocked(ctx context.Context) error {
	if err := i.bakeBootOverrideLocked(); err != nil {
		return err
	}

	var args []node.Cmdline

	args = append(args, &node.VirtIORNG{ID: "rng"})

	args = append(args,
		&node.NetdevUser{
			ID:       qemuNetID,
			TFTP:     i.tftpDir,
			Bootfile: i.bootFile,
		},
		&node.VirtIONet{
			ID:     qemuNetID,
			Netdev: qemuNetID,
			MAC:    i.mac.String(),
		},
	)

	args = append(args,
		&node.PFlash{
			File:     i.firmware.code,
			ReadOnly: true,
			Format:   "raw",
		},
		&node.PFlash{
			File:   i.firmware.vars,
			Format: "raw",
		},
	)

	for i, dsk := range i.disks {
		deviceID := fmt.Sprintf("d%d", i)
		nodeName := deviceID + "-blk"

		args = append(args,
			// Disks are created as qcow2 (see createDisks); attaching them as raw would expose
			// the (tiny) qcow2 container file to the guest instead of the virtual disk.
			&node.BlockdevQCOW2{
				NodeName: nodeName,
				File: &node.BlockdevFile{
					Filename: dsk.path,
				},
			},
			&node.VirtIOBlk{
				ID:    deviceID,
				Drive: nodeName,
			},
		)
	}

	if len(i.discDrives) > 0 {
		args = append(args, &node.VirtIOSCSIPCI{
			ID: qemuSCSIBusID,
		})
		for i, drive := range i.discDrives {
			deviceID := fmt.Sprintf("cd%d", i)
			cd := &node.SCSICD{}
			cd.ID = deviceID
			cd.Bus = qemuSCSIBusID + ".0"
			if drive.image != "" {
				nodeName := deviceID + "-blk"
				args = append(args, &node.BlockdevRaw{
					NodeName: nodeName,
					ReadOnly: true,
					File: &node.BlockdevCurlHTTP{
						URL: drive.image,
					},
				})
				cd.Drive = nodeName
			}
			// scsi-cd (unlike virtio-blk) has a removable medium, so the disc can be ejected / changed at runtime.
			args = append(args, cd)
		}
	}

	if len(i.usbDrives) > 0 {
		args = append(args, &node.XHCI{
			ID: qemuUSBBusID,
		})
		for i, drive := range i.usbDrives {
			if drive.image == "" {
				continue
			}

			blockdev, device := usbBlockdevAndDevice(&drive, fmt.Sprintf("usb%d", i))
			args = append(args, blockdev, device)
		}
	}

	q, err := qemu.Launch(ctx,
		qemu.WithConfig(i.qemuCfg),
		qemu.WithArgs(args...),
	)
	if err != nil {
		return fmt.Errorf("launching qemu: %w", err)
	}

	i.qemu = q
	return nil
}

func usbBlockdevAndDevice(drive *usbDrive, id string) (*node.BlockdevQCOW2, *node.USBStorage) {
	nodeName := id + "-blk"

	blockdev := &node.BlockdevQCOW2{
		NodeName: nodeName,
		File: &node.BlockdevFile{
			Filename: drive.snapshot,
		},
		Backing: &node.BlockdevRaw{
			File: &node.BlockdevCurlHTTP{
				URL: drive.image,
			},
		},
	}

	device := &node.USBStorage{
		ID:    id,
		Drive: nodeName,
	}

	return blockdev, device
}

func (i *instance) PowerOn(ctx context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.qemu == nil {
		return i.launchLocked(ctx)
	}
	return nil
}

func (i *instance) PowerOff(ctx context.Context, graceful bool) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.qemu == nil {
		return nil
	}

	err := errors.Join(
		i.qemu.PowerDown(ctx),
		i.qemu.Close(),
	)
	i.qemu = nil
	return err
}

func (i *instance) Reset(ctx context.Context, force bool) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.qemu == nil {
		return i.launchLocked(ctx)
	}
	return i.qemu.Reset(ctx)
}

func (i *instance) PowerState(ctx context.Context) (api.PowerState, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	if i.qemu == nil {
		return api.PowerOff, nil
	}

	status, err := i.qemu.Status(ctx)
	if err != nil {
		return "", err
	}

	switch status.Status {
	case qmp.RunStateRunning:
		return api.PowerOn, nil
	case qmp.RunStateShutdown, qmp.RunStatePrelaunch:
		return api.PowerOff, nil
	default:
		return "", fmt.Errorf("cannot translate status %q to power state", status.Status)
	}
}

func (i *instance) SetBoot(_ context.Context, boot api.Boot) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	if boot.OverrideEnabled == api.BootOverrideDisabled {
		i.boot = boot
		return nil
	}

	switch boot.OverrideTarget {
	case api.UefiHTTPBootSource:
		if boot.HTTPBootURI == "" {
			return errors.New("HttpBootUri is required for UefiHttp boot target")
		}
	case api.HddBootSource, api.CdBootSource, api.NoneBootSource, api.PxeBootSource, api.UefiShellBootSource:
	default:
		return fmt.Errorf("unsupported boot override target %q", boot.OverrideTarget)
	}

	i.boot = boot
	return nil
}

// bakeBootOverrideLocked writes the recorded boot override into the per-VM
// vars file. Caller must hold i.mu with the VM powered off.
func (i *instance) bakeBootOverrideLocked() error {
	// Nothing ever recorded: keep the pristine template.
	if i.boot.OverrideEnabled == "" && i.boot.OverrideTarget == "" {
		return nil
	}

	s, err := varstore.ParseFile(i.firmware.vars)
	if err != nil {
		return fmt.Errorf("parse vars file: %w", err)
	}

	vars := s.VarList()
	if err := applyBootOverride(vars, i.boot, HostAlias, i.mac); err != nil {
		return err
	}
	s.SetVarList(vars)

	if err := varstore.WriteFile(i.firmware.vars, s); err != nil {
		return fmt.Errorf("write vars file: %w", err)
	}
	return nil
}

func (i *instance) GetBoot(_ context.Context) (api.Boot, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.boot, nil
}

type media interface {
	id() string
	getImage() string
	setImage(image string)
	typ() hypervisor.MediaType
}

type discDriveMedia struct {
	idx   int
	drive *discDrive
}

func (d *discDriveMedia) id() string {
	return fmt.Sprintf("cd%d", d.idx)
}

func (d *discDriveMedia) getImage() string {
	return d.drive.image
}

func (d *discDriveMedia) setImage(image string) {
	d.drive.image = image
}

func (d *discDriveMedia) typ() hypervisor.MediaType {
	return hypervisor.MediaTypeCD
}

type usbDriveMedia struct {
	idx   int
	drive *usbDrive
}

func (d *usbDriveMedia) id() string {
	return fmt.Sprintf("usb%d", d.idx)
}

func (d *usbDriveMedia) getImage() string {
	return d.drive.image
}

func (d *usbDriveMedia) setImage(image string) {
	d.drive.image = image
}

func (d *usbDriveMedia) typ() hypervisor.MediaType {
	return hypervisor.MediaTypeUSB
}

func (i *instance) getMedia(id string) (media, error) {
	switch {
	case strings.HasPrefix(id, "cd"):
		for drv := range i.discDriveMedias() {
			if drv.id() == id {
				return drv, nil
			}
		}
	case strings.HasPrefix(id, "usb"):
		for usb := range i.usbDriveMedias() {
			if usb.id() == id {
				return usb, nil
			}
		}
	}
	return nil, fmt.Errorf("media %s %w", id, hypervisor.ErrNotFound)
}

func (i *instance) usbDriveMedias() iter.Seq[*usbDriveMedia] {
	return func(yield func(*usbDriveMedia) bool) {
		for idx := range i.usbDrives {
			drv := &i.usbDrives[idx]
			if !yield(&usbDriveMedia{idx: idx, drive: drv}) {
				return
			}
		}
	}
}

func (i *instance) discDriveMedias() iter.Seq[*discDriveMedia] {
	return func(yield func(*discDriveMedia) bool) {
		for idx := range i.discDrives {
			drv := &i.discDrives[idx]
			if !yield(&discDriveMedia{idx: idx, drive: drv}) {
				return
			}
		}
	}
}

func (i *instance) medias() iter.Seq[media] {
	return func(yield func(media) bool) {
		for drv := range i.discDriveMedias() {
			if !yield(drv) {
				return
			}
		}
		for usb := range i.usbDriveMedias() {
			if !yield(usb) {
				return
			}
		}
	}
}

func mediaStateFromMedia(m media) hypervisor.MediaState {
	via := "NotConnected"
	if m.getImage() != "" {
		via = "URI"
	}
	return hypervisor.MediaState{
		DeviceID:       m.id(),
		Image:          m.getImage(),
		Inserted:       m.getImage() != "",
		WriteProtected: false,
		Type:           m.typ(),
		ConnectedVia:   via,
	}
}

func (i *instance) insertMediaQEMULocked(ctx context.Context, m media, image string) error {
	switch m := m.(type) {
	case *discDriveMedia:
		if i.qemu == nil {
			return nil
		}
		if err := i.qemu.BlockdevChangeMedium(ctx, m.id(), image, "raw"); err != nil {
			return fmt.Errorf("changing blockdev medium: %w", err)
		}
		return nil
	case *usbDriveMedia:
		if err := qemu.CreateQCOW2Disk(m.drive.snapshot, qemu.WithSizeMB(1024)); err != nil {
			return fmt.Errorf("creating usb drive snapshot: %w", err)
		}

		if i.qemu == nil {
			return nil
		}

		blockdev, device := usbBlockdevAndDevice(m.drive, m.id())
		if err := i.qemu.AddBlockdev(ctx, blockdev); err != nil {
			return fmt.Errorf("adding blockdev: %w", err)
		}
		if err := i.qemu.AddDevice(ctx, device); err != nil {
			return fmt.Errorf("adding usb storage: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unsupported media type %T", m)
	}
}

func (i *instance) InsertMedia(ctx context.Context, spec hypervisor.MediaSpec) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	m, err := i.getMedia(spec.DeviceID)
	if err != nil {
		return err
	}

	if err := i.insertMediaQEMULocked(ctx, m, spec.Image); err != nil {
		return err
	}

	m.setImage(spec.Image)
	return nil
}

func (i *instance) ejectMediaQEMULocked(ctx context.Context, m media) error {
	if i.qemu == nil || m.getImage() == "" {
		// Nothing running or nothing inserted; ejecting is a no-op.
		return nil
	}

	switch m.(type) {
	case *discDriveMedia:
		if err := i.qemu.BlockdevRemoveMedium(ctx, m.id()); err != nil {
			return fmt.Errorf("removing blockdev medium: %w", err)
		}
		return nil
	case *usbDriveMedia:
		nodeName := m.id() + "-blk"
		if err := i.qemu.DeleteDevice(ctx, m.id()); err != nil {
			return fmt.Errorf("deleting usb storage: %w", err)
		}
		if err := i.qemu.DeleteBlockdev(ctx, nodeName); err != nil {
			return fmt.Errorf("deleting blockdev: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("unsupported media type %T", m)
	}
}

func (i *instance) EjectMedia(ctx context.Context, deviceID string) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	m, err := i.getMedia(deviceID)
	if err != nil {
		return err
	}

	if err := i.ejectMediaQEMULocked(ctx, m); err != nil {
		return err
	}

	m.setImage("")
	return nil
}

func (i *instance) ListMedia(_ context.Context) ([]hypervisor.MediaState, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	out := make([]hypervisor.MediaState, 0, len(i.discDrives)+len(i.usbDrives))

	for m := range i.medias() {
		out = append(out, mediaStateFromMedia(m))
	}
	return out, nil
}

func (i *instance) GetMedia(_ context.Context, deviceID string) (hypervisor.MediaState, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	m, err := i.getMedia(deviceID)
	if err != nil {
		return hypervisor.MediaState{}, err
	}
	return mediaStateFromMedia(m), nil
}

func (i *instance) SerialLog(_ context.Context) (string, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	if i.qemu == nil {
		return "", nil
	}

	rc, err := i.qemu.OpenSerialLog()
	if err != nil {
		return "", fmt.Errorf("opening serial log: %w", err)
	}
	defer func() { _ = rc.Close() }()

	data, err := io.ReadAll(rc)
	if err != nil {
		return "", fmt.Errorf("reading serial log: %w", err)
	}
	return string(data), nil
}

func (i *instance) Close() error {
	i.mu.Lock()
	defer i.mu.Unlock()

	i.cancel()

	defer func() {
		i.wg.Wait()
		_ = os.RemoveAll(i.dir)
	}()

	if i.qemu == nil {
		return nil
	}
	return i.qemu.Close()
}

// varsPath returns the conventional per-VM vars file path within workdir.
func varsPath(workdir string) string { return filepath.Join(workdir, "vars.fd") }

func diskPath(workDir, name string) string {
	return filepath.Join(workDir, fmt.Sprintf("disk-%s.qcow2", name))
}

func usbSnapshotPath(workDir, name string) string {
	return filepath.Join(workDir, fmt.Sprintf("usb-%s.qcow2", name))
}
