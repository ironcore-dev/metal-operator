// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"encoding/json"
	"net/http"

	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

// Server is the Redfish north-side HTTP handler. It depends only on the
// hypervisor.Hypervisor abstraction via its configured Systems.
type Server struct {
	svc      Service
	sessions *sessionStore
	mux      *http.ServeMux
}

// NewServer builds a Server from cfg. It panics if no systems are configured,
// which is a programming error at wiring time.
func NewServer(svc Service) *Server {
	s := &Server{
		svc:      svc,
		sessions: newSessionStore(),
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /redfish/v1", s.handleServiceRoot)
	mux.HandleFunc("GET /redfish/v1/", s.handleServiceRoot)

	mux.HandleFunc("GET /redfish/v1/Systems", s.handleSystemsCollection)
	mux.HandleFunc("GET /redfish/v1/Systems/{id}", s.handleSystemGet)
	mux.HandleFunc("PATCH /redfish/v1/Systems/{id}", s.handleSystemPatch)
	mux.HandleFunc("POST /redfish/v1/Systems/{id}/Actions/ComputerSystem.Reset", s.handleReset)

	mux.HandleFunc("GET /redfish/v1/SessionService", s.handleSessionServiceGet)
	mux.HandleFunc("GET /redfish/v1/SessionService/Sessions", s.handleSessionsCollection)
	mux.HandleFunc("POST /redfish/v1/SessionService/Sessions", s.handleSessionCreate)
	mux.HandleFunc("GET /redfish/v1/SessionService/Sessions/{id}", s.handleSessionGet)
	mux.HandleFunc("DELETE /redfish/v1/SessionService/Sessions/{id}", s.handleSessionDelete)

	mux.HandleFunc("GET /redfish/v1/Managers", s.handleManagersCollection)
	mux.HandleFunc("GET /redfish/v1/Managers/{id}", s.handleManagerGet)
	mux.HandleFunc("GET /redfish/v1/Managers/{id}/VirtualMedia", s.handleVirtualMediaCollection)
	mux.HandleFunc("GET /redfish/v1/Managers/{id}/VirtualMedia/{mid}", s.handleVirtualMediaGet)
	mux.HandleFunc("POST /redfish/v1/Managers/{id}/VirtualMedia/{mid}/Actions/VirtualMedia.InsertMedia", s.handleInsertMedia)
	mux.HandleFunc("POST /redfish/v1/Managers/{id}/VirtualMedia/{mid}/Actions/VirtualMedia.EjectMedia", s.handleEjectMedia)

	s.mux = mux
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	env, ok := err.(APIErrorEnvelope)
	if !ok {
		env = NewInternalServerError(err)
	}

	writeJSON(w, env.StatusCode(), env.ErrorEnvelope())
}

func (s *Server) decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	return dec.Decode(v)
}

// writeJSON marshals v as the JSON response body with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("OData-Version", "4.0")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleServiceRoot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, api.ServiceRoot{
		ODataType:      "#ServiceRoot.v1_5_0.ServiceRoot",
		ODataID:        "/redfish/v1",
		ID:             "RootService",
		Name:           "Redfish Emulator Service Root",
		RedfishVer:     "1.6.0",
		UUID:           s.svc.UUID(),
		Systems:        api.Ref{ODataID: "/redfish/v1/Systems"},
		Managers:       api.Ref{ODataID: "/redfish/v1/Managers"},
		SessionService: api.Ref{ODataID: "/redfish/v1/SessionService"},
		Links: api.ServiceRootLink{
			Sessions: api.Ref{ODataID: "/redfish/v1/SessionService/Sessions"},
		},
	})
}

func (s *Server) handleSystemsCollection(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()

	systems, err := s.svc.ListSystems(ctx)
	if err != nil {
		s.writeError(w, err)
		return
	}

	members := make([]api.Ref, 0, len(systems))
	for _, sys := range systems {
		members = append(members, api.Ref{ODataID: "/redfish/v1/Systems/" + sys.ID()})
	}
	writeJSON(w, http.StatusOK, api.Collection{
		ODataType:    "#ComputerSystemCollection.ComputerSystemCollection",
		ODataID:      "/redfish/v1/Systems",
		Name:         "Computer System Collection",
		MembersCount: len(members),
		Members:      members,
	})
}

func (s *Server) handleSystemGet(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := req.PathValue("id")

	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	s.renderSystem(w, req, sys)
}

func (s *Server) handleSystemPatch(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := req.PathValue("id")

	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	var patch api.SystemPatch
	if err := s.decodeJSON(req, &patch); err != nil {
		s.writeError(w, NewMalformedJSONError(err))
		return
	}
	if patch.Boot == nil {
		// Nothing we honor changed; return the current representation.
		s.renderSystem(w, req, sys)
		return
	}

	status, err := sys.Status(ctx)
	if err != nil {
		s.writeError(w, err)
		return
	}

	cur := status.Boot
	if v := patch.Boot.BootSourceOverrideEnabled; v != nil {
		cur.OverrideEnabled = *v
	}
	if v := patch.Boot.BootSourceOverrideTarget; v != nil {
		cur.OverrideTarget = *v
	}
	if v := patch.Boot.BootSourceOverrideMode; v != nil {
		cur.OverrideMode = *v
	}
	if v := patch.Boot.HTTPBootURI; v != nil {
		cur.HTTPBootURI = *v
	}

	if err := sys.SetBoot(ctx, cur); err != nil {
		s.writeError(w, err)
		return
	}

	s.renderSystem(w, req, sys)
}

func (s *Server) handleReset(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	id := req.PathValue("id")

	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	var resetReq api.ResetRequest
	if err := s.decodeJSON(req, &resetReq); err != nil {
		s.writeError(w, NewMalformedJSONError(err))
		return
	}

	if err := sys.Reset(ctx, resetReq.ResetType); err != nil {
		s.writeError(w, err)
		return
	}

	// Redfish actions succeed with 204 No Content when there is no task/body.
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSessionServiceGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, api.SessionService{
		ODataType:      "#SessionService.v1_1_6.SessionService",
		ODataID:        "/redfish/v1/SessionService",
		ID:             "SessionService",
		Name:           "Session Service",
		ServiceEnabled: true,
		SessionTimeout: sessionTimeoutSeconds,
		Sessions:       api.Ref{ODataID: "/redfish/v1/SessionService/Sessions"},
	})
}

func (s *Server) handleSessionsCollection(w http.ResponseWriter, _ *http.Request) {
	members := s.sessions.list()
	writeJSON(w, http.StatusOK, api.Collection{
		ODataType:    "#SessionCollection.SessionCollection",
		ODataID:      "/redfish/v1/SessionService/Sessions",
		Name:         "Session Collection",
		MembersCount: len(members),
		Members:      members,
	})
}

func (s *Server) handleSessionCreate(w http.ResponseWriter, r *http.Request) {
	var createReq api.SessionCreateRequest
	if err := s.decodeJSON(r, &createReq); err != nil {
		s.writeError(w, NewMalformedJSONError(err))
		return
	}

	sess := s.sessions.create(createReq.UserName)
	w.Header().Set("X-Auth-Token", sess.Token)
	w.Header().Set("Location", "/redfish/v1/SessionService/Sessions/"+sess.ID)
	writeJSON(w, http.StatusCreated, sessionFor(sess))
}

func (s *Server) handleSessionGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := s.sessions.get(id)
	if !ok {
		s.writeError(w, NewResourceNotFoundError("Session", id))
		return
	}
	writeJSON(w, http.StatusOK, sessionFor(sess))
}

func (s *Server) handleSessionDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.sessions.remove(r.PathValue("id")) {
		s.writeError(w, NewResourceNotFoundError("Session", id))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func sessionFor(sess session) api.Session {
	return api.Session{
		ODataType: "#Session.v1_4_0.Session",
		ODataID:   "/redfish/v1/SessionService/Sessions/" + sess.ID,
		ID:        sess.ID,
		Name:      "Session " + sess.ID,
		UserName:  sess.UserName,
	}
}

func (s *Server) handleManagersCollection(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()

	systems, err := s.svc.ListSystems(ctx)
	if err != nil {
		s.writeError(w, err)
		return
	}

	members := make([]api.Ref, 0, len(systems))
	for _, sys := range systems {
		members = append(members, api.Ref{ODataID: "/redfish/v1/Managers/" + sys.ID()})
	}
	writeJSON(w, http.StatusOK, api.Collection{
		ODataType:    "#ManagerCollection.ManagerCollection",
		ODataID:      "/redfish/v1/Managers",
		Name:         "Manager Collection",
		MembersCount: len(members),
		Members:      members,
	})
}

func (s *Server) handleManagerGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, api.Manager{
		ODataType:    "#Manager.v1_10_0.Manager",
		ODataID:      "/redfish/v1/Managers/" + sys.ID(),
		ID:           sys.ID(),
		Name:         "BMC for " + sys.Name(),
		ManagerType:  "BMC",
		PowerState:   "On",
		VirtualMedia: api.Ref{ODataID: "/redfish/v1/Managers/" + sys.ID() + "/VirtualMedia"},
	})
}

// vmBasePath returns the collection path for a manager's virtual media.
func vmBasePath(managerID string) string {
	return "/redfish/v1/Managers/" + managerID + "/VirtualMedia"
}

func (s *Server) handleVirtualMediaCollection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	base := vmBasePath(sys.ID())
	ms, err := sys.ListMedia(ctx)
	if err != nil {
		s.writeError(w, err)
		return
	}

	refs := make([]api.Ref, 0, len(ms))
	for _, m := range ms {
		refs = append(refs, api.Ref{
			ODataID: base + "/" + m.ID(),
		})
	}

	writeJSON(w, http.StatusOK, api.Collection{
		ODataType:    "#VirtualMediaCollection.VirtualMediaCollection",
		ODataID:      base,
		Name:         "Virtual Media Collection",
		MembersCount: len(refs),
		Members:      refs,
	})
}

func (s *Server) renderSystem(w http.ResponseWriter, r *http.Request, sys System) {
	st, err := sys.Status(r.Context())
	if err != nil {
		s.writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, api.ComputerSystem{
		ODataType:  "#ComputerSystem.v1_13_0.ComputerSystem",
		ODataID:    "/redfish/v1/Systems/" + sys.ID(),
		ID:         sys.ID(),
		Name:       sys.Name(),
		PowerState: st.PowerState,
		Boot:       st.Boot,
		Actions: api.SysActions{Reset: api.ResetAction{
			Target:          "/redfish/v1/Systems/" + sys.ID() + "/Actions/ComputerSystem.Reset",
			ResetTypeValues: st.AllowedResetTypes,
		}},
		VirtualMedia: api.Ref{ODataID: "/redfish/v1/Managers/" + sys.ID() + "/VirtualMedia"},
	})
}

func (s *Server) renderMedia(w http.ResponseWriter, r *http.Request, sys System, media Media) {
	st, err := media.Status(r.Context())
	if err != nil {
		s.writeError(w, err)
		return
	}

	base := vmBasePath(sys.ID()) + "/" + media.ID()
	writeJSON(w, http.StatusOK, api.VirtualMedia{
		ODataType:      "#VirtualMedia.v1_5_0.VirtualMedia",
		ODataID:        base,
		ID:             media.ID(),
		Name:           media.Name(),
		MediaTypes:     st.MediaTypes,
		Image:          st.Image,
		Inserted:       st.Inserted,
		WriteProtected: st.WriteProtected,
		ConnectedVia:   st.ConnectedVia,
		Actions: api.VirtualMediaActions{
			Insert: api.VirtualMediaAction{Target: base + "/Actions/VirtualMedia.InsertMedia"},
			Eject:  api.VirtualMediaAction{Target: base + "/Actions/VirtualMedia.EjectMedia"},
		},
	})
}

func (s *Server) handleVirtualMediaGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	mid := r.PathValue("mid")
	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	media, err := sys.GetMedia(ctx, mid)
	if err != nil {
		s.writeError(w, err)
		return
	}

	s.renderMedia(w, r, sys, media)
}

func (s *Server) handleInsertMedia(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	mid := r.PathValue("mid")
	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	media, err := sys.GetMedia(ctx, mid)
	if err != nil {
		s.writeError(w, err)
		return
	}

	var req api.InsertMediaRequest
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, NewMalformedJSONError(err))
		return
	}

	if err := media.Insert(ctx, req); err != nil {
		s.writeError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleEjectMedia(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	mid := r.PathValue("mid")
	sys, err := s.svc.GetSystem(ctx, id)
	if err != nil {
		s.writeError(w, err)
		return
	}

	media, err := sys.GetMedia(ctx, mid)
	if err != nil {
		s.writeError(w, err)
		return
	}

	if err := media.Eject(ctx); err != nil {
		s.writeError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
