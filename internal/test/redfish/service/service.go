// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/ironcore-dev/metal-operator/internal/ptrs"
	"github.com/ironcore-dev/metal-operator/internal/test/hypervisor"
	"github.com/ironcore-dev/metal-operator/internal/test/redfish"
	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

type Service struct {
	uuid       string
	hypervisor hypervisor.Hypervisor

	systemMu sync.RWMutex
	systems  map[string]*System
}

func New(hv hypervisor.Hypervisor) *Service {
	return &Service{
		uuid:       uuid.NewString(),
		hypervisor: hv,
		systems:    make(map[string]*System),
	}
}

type System struct {
	id      string
	name    string
	Machine hypervisor.Machine
}

func (s *System) ID() string {
	return s.id
}

func (s *System) Name() string {
	return s.name
}

var allowedResetTypes = []api.ResetType{
	api.OnResetType,
	api.ForceOnResetType,
	api.ForceOffResetType,
	api.GracefulShutdownResetType,
	api.GracefulRestartResetType,
	api.ForceRestartResetType,
	api.PowerCycleResetType,
}

func (s *System) Status(ctx context.Context) (redfish.SystemStatus, error) {
	powerState, err := s.Machine.PowerState(ctx)
	if err != nil {
		return redfish.SystemStatus{}, err
	}

	boot, err := s.Machine.GetBoot(ctx)
	if err != nil {
		return redfish.SystemStatus{}, err
	}

	return redfish.SystemStatus{
		AllowedResetTypes: allowedResetTypes,
		PowerState:        powerState,
		Boot:              boot,
	}, nil
}

func (s *System) SetBoot(ctx context.Context, boot api.Boot) error {
	return s.Machine.SetBoot(ctx, boot)
}

func (s *System) Reset(ctx context.Context, resetType api.ResetType) error {
	switch resetType {
	case api.GracefulRestartResetType, api.ForceRestartResetType, api.PowerCycleResetType:
		force := resetType == api.ForceRestartResetType
		return s.Machine.Reset(ctx, force)
	case api.OnResetType, api.ForceOnResetType:
		return s.Machine.PowerOn(ctx)
	case api.ForceOffResetType, api.GracefulShutdownResetType:
		force := resetType == api.ForceOffResetType
		return s.Machine.PowerOff(ctx, force)
	default:
		return fmt.Errorf("unknown reset type: %v", resetType)
	}
}

type Media struct {
	system *System
	media  hypervisor.MediaState
}

func (m *Media) ID() string {
	return m.media.DeviceID
}

func (m *Media) Name() string {
	return ""
}

func hypervisorMediaTypeToMediaTypes(typ hypervisor.MediaType) []api.VirtualMediaType {
	switch typ {
	case hypervisor.MediaTypeUSB:
		return []api.VirtualMediaType{
			api.USBStickVirtualMediaType,
		}
	case hypervisor.MediaTypeCD:
		return []api.VirtualMediaType{
			api.CDVirtualMediaType,
			api.DVDVirtualMediaType,
		}
	default:
		return nil
	}
}

func (m *Media) Status(ctx context.Context) (redfish.MediaStatus, error) {
	stat, err := m.system.Machine.GetMedia(ctx, m.media.DeviceID)
	if err != nil {
		return redfish.MediaStatus{}, err
	}

	return redfish.MediaStatus{
		MediaTypes:     hypervisorMediaTypeToMediaTypes(stat.Type),
		Image:          stat.Image,
		Inserted:       stat.Inserted,
		WriteProtected: stat.WriteProtected,
		ConnectedVia:   stat.ConnectedVia,
	}, nil
}

func (m *Media) Insert(ctx context.Context, req api.InsertMediaRequest) error {
	return m.system.Machine.InsertMedia(ctx, hypervisor.MediaSpec{
		DeviceID:       m.media.DeviceID,
		Image:          req.Image,
		Inserted:       ptrs.DerefOr(req.Inserted, true),
		WriteProtected: ptrs.DerefOr(req.WriteProtected, true),
	})
}

func (m *Media) Eject(ctx context.Context) error {
	return m.system.Machine.EjectMedia(ctx, m.media.DeviceID)
}

func (s *System) GetMedia(ctx context.Context, mid string) (redfish.Media, error) {
	media, err := s.Machine.GetMedia(ctx, mid)
	if err != nil {
		if !errors.Is(err, hypervisor.ErrNotFound) {
			return nil, err
		}
		return nil, redfish.NewResourceNotFoundError("VirtualMedia", mid)
	}

	return &Media{
		system: s,
		media:  media,
	}, nil
}

func (s *System) ListMedia(ctx context.Context) ([]redfish.Media, error) {
	ms, err := s.Machine.ListMedia(ctx)
	if err != nil {
		return nil, err
	}

	media := make([]redfish.Media, 0, len(ms))
	for _, m := range ms {
		media = append(media, &Media{
			system: s,
			media:  m,
		})
	}
	return media, nil
}

type SystemConfig struct {
	api.EntityMetadata
	hypervisor.MachineConfig
}

func (s *Service) CreateSystem(ctx context.Context, cfg SystemConfig) (*System, error) {
	cfg.ID = uuid.NewString()
	cfg.UUID = cfg.ID
	if cfg.Name == "" {
		cfg.Name = cfg.ID
	}

	machine, err := s.hypervisor.Create(ctx, cfg.MachineConfig)
	if err != nil {
		return nil, fmt.Errorf("creating machine: %w", err)
	}

	s.systemMu.Lock()
	defer s.systemMu.Unlock()

	system := &System{
		id:      cfg.ID,
		Machine: machine,
	}
	s.systems[cfg.ID] = system
	return system, nil
}

func (s *Service) DeleteSystem(ctx context.Context, id string) error {
	s.systemMu.Lock()
	defer s.systemMu.Unlock()

	system, ok := s.systems[id]
	if !ok {
		return fmt.Errorf("system %q not found", id)
	}

	err := system.Machine.Close()
	delete(s.systems, id)
	return err
}

func (s *Service) UUID() string {
	return s.uuid
}

func (s *Service) ListSystems(_ context.Context) ([]redfish.System, error) {
	s.systemMu.RLock()
	defer s.systemMu.RUnlock()

	systems := make([]redfish.System, 0, len(s.systems))
	for _, system := range s.systems {
		systems = append(systems, system)
	}
	return systems, nil
}

func (s *Service) GetSystem(_ context.Context, id string) (redfish.System, error) {
	s.systemMu.RLock()
	defer s.systemMu.RUnlock()
	system, ok := s.systems[id]
	if !ok {
		return nil, redfish.NewResourceNotFoundError("System", id)
	}
	return system, nil
}

func (s *Service) Close() error {
	s.systemMu.Lock()
	defer s.systemMu.Unlock()

	errs := make([]error, 0, len(s.systems))
	for _, system := range s.systems {
		if err := system.Machine.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
