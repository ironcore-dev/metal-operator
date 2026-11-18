// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package testing

import (
	"context"
	"fmt"
	"strings"
	"sync"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/image"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/registry"
)

type RepositoryKey struct {
	Registry   string
	Repository string
}

type FakeRepositoryProvider struct {
	sync.Mutex

	Repositories map[RepositoryKey]*FakeRepository
}

func NewFakeRepositoryProvider() *FakeRepositoryProvider {
	return &FakeRepositoryProvider{
		Repositories: make(map[RepositoryKey]*FakeRepository),
	}
}

func (r *FakeRepositoryProvider) AddRepository(reg, repo string) {
	r.Lock()
	defer r.Unlock()

	r.Repositories[RepositoryKey{reg, repo}] = &FakeRepository{}
}

func (r *FakeRepositoryProvider) RepositoryFor(ref string) (oras.ReadOnlyTarget, error) {
	r.Lock()
	defer r.Unlock()

	parsed, err := registry.ParseReference(ref)
	if err != nil {
		return nil, err
	}

	_, ok := r.Repositories[RepositoryKey{parsed.Registry, parsed.Repository}]
	if !ok {
		return nil, fmt.Errorf("repository %q not found", parsed.Repository)
	}
	return &FakeRepository{}, nil
}

type FakeRepository struct {
	oras.ReadOnlyTarget
}

type FakeResolverImageKey struct {
	Image        string
	Architecture string
	Kind         metalv1alpha1.ImageKind
}

func FormatFakeImageRef(img, arch string, kind metalv1alpha1.ImageKind) string {
	return fmt.Sprintf("%s:%s:%s", img, arch, kind)
}

func ParseFakeImageRef(s string) (FakeResolverImageKey, error) {
	parts := strings.SplitN(s, ":", 4)
	if len(parts) != 3 {
		return FakeResolverImageKey{}, fmt.Errorf("invalid fake image ref: %s", s)
	}
	return FakeResolverImageKey{
		Image:        parts[0],
		Architecture: parts[1],
		Kind:         metalv1alpha1.ImageKind(parts[2]),
	}, nil
}

type FakeResolver struct {
	sync.Mutex

	Images map[FakeResolverImageKey]struct{}
}

func NewFakeResolver() *FakeResolver {
	return &FakeResolver{
		Images: make(map[FakeResolverImageKey]struct{}),
	}
}

func (r *FakeResolver) AddImage(img, arch string, kind metalv1alpha1.ImageKind) {
	r.Lock()
	defer r.Unlock()

	key := FakeResolverImageKey{
		Image:        img,
		Architecture: arch,
		Kind:         kind,
	}
	r.Images[key] = struct{}{}
}

func (r *FakeResolver) Resolve(
	ctx context.Context,
	src oras.ReadOnlyTarget,
	img, arch string,
	opts ...image.ResolveOption,
) (imageRef string, kind metalv1alpha1.ImageKind, err error) {
	r.Lock()
	defer r.Unlock()

	rOpts := &image.ResolveOptions{}
	for _, opt := range opts {
		opt(rOpts)
	}

	if rOpts.Kinds == nil {
		rOpts.Kinds = image.AllImageKinds
	}

	for _, k := range rOpts.Kinds {
		key := FakeResolverImageKey{
			Image:        img,
			Architecture: arch,
			Kind:         k,
		}
		if _, ok := r.Images[key]; ok {
			return FormatFakeImageRef(img, arch, k), k, nil
		}
	}
	return "", "", fmt.Errorf("image %q not found", img)
}

func (r *FakeResolver) ResolveRef(ctx context.Context, src oras.ReadOnlyTarget, imageRef string) (ocispec.Descriptor, error) {
	k, err := ParseFakeImageRef(imageRef)
	if err != nil {
		return ocispec.Descriptor{}, err
	}

	if _, ok := r.Images[k]; ok {
		return ocispec.Descriptor{}, fmt.Errorf("image %q not found", imageRef)
	}

	return ocispec.Descriptor{}, nil
}
