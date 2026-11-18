// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"

	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

const sessionTimeoutSeconds = 1800

type session struct {
	ID       string
	UserName string
	Token    string
}

type sessionStore struct {
	mu       sync.Mutex
	next     int
	sessions map[string]session
}

func newSessionStore() *sessionStore {
	return &sessionStore{sessions: make(map[string]session)}
}

func (s *sessionStore) create(userName string) session {
	token := make([]byte, 16)
	_, _ = rand.Read(token)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	sess := session{
		ID:       fmt.Sprint(s.next),
		UserName: userName,
		Token:    hex.EncodeToString(token),
	}
	s.sessions[sess.ID] = sess
	return sess
}

func (s *sessionStore) get(id string) (session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	return sess, ok
}

func (s *sessionStore) list() []api.Ref {
	s.mu.Lock()
	defer s.mu.Unlock()
	members := make([]api.Ref, 0, len(s.sessions))
	for id := range s.sessions {
		members = append(members, api.Ref{ODataID: "/redfish/v1/SessionService/Sessions/" + id})
	}
	return members
}

func (s *sessionStore) remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.sessions[id]
	delete(s.sessions, id)
	return ok
}
