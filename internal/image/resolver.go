// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package image

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/ironcore-dev/ironcore-image/v2/image"
	"github.com/ironcore-dev/ironcore-image/v2/image/direct"
	"github.com/ironcore-dev/ironcore-image/v2/image/disk"
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/registry"
)

var AllImageKinds = []metalv1alpha1.ImageKind{
	metalv1alpha1.ImageKindDirect,
	metalv1alpha1.ImageKindDisk,
}

var allArtifactTypes = []string{
	disk.ArtifactType,
	direct.ArtifactType,
}

func matchArtifactTypes(artifactTypes ...string) func(gotArtifactType string) bool {
	return func(gotArtifactType string) bool {
		return slices.Contains(artifactTypes, gotArtifactType)
	}
}

func compareDescriptors(d1, d2 ocispec.Descriptor) int {
	i1, i2 := slices.Index(allArtifactTypes, d1.ArtifactType), slices.Index(allArtifactTypes, d2.ArtifactType)
	return cmp.Compare(i1, i2)
}

func matchPlatform(architecture string) func(got *ocispec.Platform) bool {
	return func(got *ocispec.Platform) bool {
		if got == nil {
			return false
		}
		return architecture == got.Architecture
	}
}

type ResolveOptions struct {
	Kinds []metalv1alpha1.ImageKind
}

type ResolveOption func(*ResolveOptions)

func SelectKinds(kinds ...metalv1alpha1.ImageKind) ResolveOption {
	return func(o *ResolveOptions) {
		o.Kinds = kinds
	}
}

type Resolver interface {
	Resolve(
		ctx context.Context,
		src oras.ReadOnlyTarget,
		img, architecture string,
		opts ...ResolveOption,
	) (imageRef string, kind metalv1alpha1.ImageKind, err error)
	ResolveRef(ctx context.Context, src oras.ReadOnlyTarget, imageRef string) (ocispec.Descriptor, error)
}

type resolver struct {
}

var DefaultResolver Resolver = &resolver{}

func (r *resolver) Resolve(ctx context.Context, src oras.ReadOnlyTarget, img, architecture string, opts ...ResolveOption) (imageRef string, kind metalv1alpha1.ImageKind, err error) {
	rOpts := &ResolveOptions{}
	for _, opt := range opts {
		opt(rOpts)
	}

	if len(rOpts.Kinds) == 0 {
		rOpts.Kinds = AllImageKinds
	}

	artifactTypes := make([]string, 0, len(rOpts.Kinds))
	for _, k := range rOpts.Kinds {
		artifactType, err := imageKindToArtifactType(k)
		if err != nil {
			return "", "", err
		}

		artifactTypes = append(artifactTypes, artifactType)
	}

	desc, err := image.Resolve(ctx, src, img, image.ResolveOptions{
		MatchArtifactType:  matchArtifactTypes(artifactTypes...),
		MatchPlatform:      matchPlatform(architecture),
		CompareDescriptors: compareDescriptors,
		OnIterateError:     image.IgnoreImageOrIndexNotFound,
	})
	if err != nil {
		return "", "", fmt.Errorf("resolving %q: %w", img, err)
	}

	kind, err = artifactTypeToImageKind(desc.ArtifactType)
	if err != nil {
		return "", "", err
	}

	imageRef, err = toRef(img, desc.Digest)
	if err != nil {
		return "", "", err
	}

	return imageRef, kind, nil
}

func (r *resolver) ResolveRef(ctx context.Context, src oras.ReadOnlyTarget, imageRef string) (ocispec.Descriptor, error) {
	ref, err := registry.ParseReference(imageRef)
	if err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("parsing image ref %q: %w", imageRef, err)
	}

	dgst, err := ref.Digest()
	if err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("image ref %q digest error: %w", imageRef, err)
	}

	desc, err := src.Resolve(ctx, dgst.String())
	if err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("resolving image %s: %w", dgst, err)
	}

	return desc, nil
}

func toRef(img string, dgst digest.Digest) (string, error) {
	ref, err := registry.ParseReference(img)
	if err != nil {
		return "", fmt.Errorf("parsing %q: %w", img, err)
	}

	ref.Reference = dgst.String()
	return ref.String(), nil
}

func imageKindToArtifactType(kind metalv1alpha1.ImageKind) (string, error) {
	switch kind {
	case metalv1alpha1.ImageKindDirect:
		return direct.ArtifactType, nil
	case metalv1alpha1.ImageKindDisk:
		return disk.ArtifactType, nil
	default:
		return "", fmt.Errorf("unknown image kind %q", kind)
	}
}

func artifactTypeToImageKind(artifactType string) (metalv1alpha1.ImageKind, error) {
	switch artifactType {
	case direct.ArtifactType:
		return metalv1alpha1.ImageKindDirect, nil
	case disk.ArtifactType:
		return metalv1alpha1.ImageKindDisk, nil
	default:
		return "", fmt.Errorf("unknown artifact type %q", artifactType)
	}
}
