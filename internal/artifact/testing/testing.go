// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package testing

import (
	"context"
	"fmt"

	artifactpkg "github.com/ironcore-dev/metal-operator/internal/artifact"
	"github.com/ironcore-dev/metal-operator/internal/content"
)

type FakeArtifactFile struct {
	Data        []byte
	ContentType string
}

type FakeArtifactBuilder[config any] struct {
	Entry string
	Files map[string]FakeArtifactFile
}

func NewFakeArtifactBuilder[config any]() *FakeArtifactBuilder[config] {
	return &FakeArtifactBuilder[config]{
		Files: make(map[string]FakeArtifactFile),
	}
}

type WithFileOptions struct {
	Entry bool
}

type WithFileOption = func(*WithFileOptions)

var Entry = func(o *WithFileOptions) {
	o.Entry = true
}

func (b *FakeArtifactBuilder[config]) WithFile(path string, data []byte, contentType string, opts ...WithFileOption) *FakeArtifactBuilder[config] {
	fOpts := &WithFileOptions{}
	for _, opt := range opts {
		opt(fOpts)
	}

	if b.Files == nil {
		b.Files = make(map[string]FakeArtifactFile)
	}
	b.Files[path] = FakeArtifactFile{
		Data:        data,
		ContentType: contentType,
	}
	if fOpts.Entry {
		b.Entry = path
	}
	return b
}

func (b *FakeArtifactBuilder[config]) Build(
	ctx context.Context,
	ingester content.Ingester,
	cfg artifactpkg.BuilderConfig[config],
) (*artifactpkg.Bundle, error) {
	artifactFiles := make(map[string]*artifactpkg.File)
	for p, f := range b.Files {
		dgst, err := content.IngestBytes(ctx, ingester, f.Data)
		if err != nil {
			return nil, fmt.Errorf("ingesting %s: %w", p, err)
		}

		artifactFiles[p] = &artifactpkg.File{
			Digest:      dgst,
			Size:        int64(len(f.Data)),
			ContentType: f.ContentType,
		}
	}

	return &artifactpkg.Bundle{
		Entry: b.Entry,
		Files: artifactFiles,
	}, nil
}
