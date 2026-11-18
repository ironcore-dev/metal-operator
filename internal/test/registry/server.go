// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"

	"github.com/ironcore-dev/metal-operator/internal/httpserver"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/errdef"
)

type Server struct {
	Addr     string
	Listener net.Listener
	registry *Registry
	handler  http.Handler
}

func NewServer(registry *Registry) *Server {
	s := &Server{
		registry: registry,
	}
	s.routes()
	return s
}

func (h *Server) routes() {
	mux := http.NewServeMux()

	mux.HandleFunc("HEAD /v2/{name}/manifests/{tagOrDigest}", h.handleHeadManifest)
	mux.HandleFunc("GET /v2/{name}/manifests/{tagOrDigest}", h.handleGetManifest)

	mux.HandleFunc("HEAD /v2/{name}/blobs/{tagOrDigest}", h.handleHeadBlob)
	mux.HandleFunc("GET /v2/{name}/blobs/{tagOrDigest}", h.handleGetBlob)

	h.handler = mux
}

func (h *Server) Start(ctx context.Context) error {
	srv := &http.Server{
		Addr:    h.Addr,
		Handler: h.handler,
	}
	return httpserver.Serve(ctx, srv, httpserver.WithListener(h.Listener))
}

func (h *Server) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errdef.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *Server) handleHeadItem(w http.ResponseWriter, req *http.Request, pred func(ocispec.Descriptor) bool) {
	ctx := req.Context()
	name := req.PathValue("name")
	tagOrDigest := req.PathValue("tagOrDigest")

	repo := h.registry.Repository(name)

	desc, err := repo.Resolve(ctx, tagOrDigest)
	if err != nil {
		h.handleError(w, err)
		return
	}
	if !pred(desc) {
		h.handleError(w, fmt.Errorf("%s: %w", tagOrDigest, err))
		return
	}

	w.Header().Set("Docker-Content-Digest", desc.Digest.String())
	w.Header().Set("Content-Length", strconv.FormatInt(desc.Size, 10))
	w.Header().Set("Content-Type", desc.MediaType)
	w.WriteHeader(http.StatusOK)
}

func (h *Server) handleHeadManifest(w http.ResponseWriter, req *http.Request) {
	h.handleHeadItem(w, req, isManifest)
}

func (h *Server) handleHeadBlob(w http.ResponseWriter, req *http.Request) {
	h.handleHeadItem(w, req, isBlob)
}

func (h *Server) handleGetBlob(w http.ResponseWriter, req *http.Request) {
	h.handleGetItem(w, req, isBlob)
}

func (h *Server) handleGetManifest(w http.ResponseWriter, req *http.Request) {
	h.handleGetItem(w, req, isManifest)
}

func (h *Server) handleGetItem(w http.ResponseWriter, req *http.Request, pred func(ocispec.Descriptor) bool) {
	ctx := req.Context()
	name := req.PathValue("name")
	tagOrDigest := req.PathValue("tagOrDigest")

	repo := h.registry.Repository(name)

	desc, err := repo.Resolve(ctx, tagOrDigest)
	if err != nil {
		h.handleError(w, err)
		return
	}
	if !pred(desc) {
		h.handleError(w, fmt.Errorf("%s: %w", tagOrDigest, err))
		return
	}

	rc, err := repo.Fetch(ctx, desc)
	if err != nil {
		h.handleError(w, err)
		return
	}

	w.Header().Set("Docker-Content-Digest", desc.Digest.String())
	w.Header().Set("Content-Length", strconv.FormatInt(desc.Size, 10))
	w.Header().Set("Content-Type", desc.MediaType)
	defer func() { _ = rc.Close() }()
	_, _ = io.Copy(w, rc)
}
