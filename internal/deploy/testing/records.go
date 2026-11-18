// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package testing

import (
	"context"
	"fmt"
	"sync"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
)

var _ deploy.Records = (*FakeRecords)(nil)

type FakeRecords struct {
	sync.Mutex

	Values     map[metalv1alpha1.MarkerName]struct{}
	Token      string
	ImageValue *metalv1alpha1.Image
}

func NewFakeRecords() *FakeRecords {
	return &FakeRecords{
		Values: make(map[metalv1alpha1.MarkerName]struct{}),
	}
}

func (r *FakeRecords) MarkerExists(markerName metalv1alpha1.MarkerName) bool {
	r.Lock()
	defer r.Unlock()

	_, ok := r.Values[markerName]
	return ok
}

func (r *FakeRecords) UpdateMarkers(ctx context.Context, opts ...deploy.MarkersUpdateOption) error {
	r.Lock()
	defer r.Unlock()

	update := deploy.MarkersUpdate{}
	for _, opt := range opts {
		opt(&update)
	}
	for _, name := range update.Add {
		r.Values[name] = struct{}{}
	}
	for _, name := range update.Delete {
		delete(r.Values, name)
	}
	return nil
}

func (r *FakeRecords) AgentToken(ctx context.Context) (string, error) {
	r.Lock()
	defer r.Unlock()

	return r.Token, nil
}

func (r *FakeRecords) SetAgentToken(ctx context.Context, token string) error {
	r.Lock()
	defer r.Unlock()

	r.Token = token
	return nil
}

func (r *FakeRecords) Image() *metalv1alpha1.Image {
	r.Lock()
	defer r.Unlock()

	return r.ImageValue
}

func (r *FakeRecords) SetImage(ctx context.Context, image metalv1alpha1.Image) error {
	r.Lock()
	defer r.Unlock()

	if r.ImageValue != nil {
		return fmt.Errorf("cannot update image")
	}
	r.ImageValue = &image
	return nil
}
