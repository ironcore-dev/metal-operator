// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package service

import (
	"net/http/httptest"

	"github.com/ironcore-dev/metal-operator/internal/test/hypervisor"
	"github.com/ironcore-dev/metal-operator/internal/test/redfish"
)

type Server struct {
	*Service
	Server         *redfish.Server
	HTTPTestServer *httptest.Server
}

func NewServer(hv hypervisor.Hypervisor) *Server {
	svc := New(hv)
	srv := redfish.NewServer(svc)

	hSrv := httptest.NewServer(srv)

	return &Server{
		Service:        svc,
		Server:         srv,
		HTTPTestServer: hSrv,
	}
}

func (s *Server) Close() error {
	err := s.Service.Close()
	s.HTTPTestServer.Close()
	return err
}
