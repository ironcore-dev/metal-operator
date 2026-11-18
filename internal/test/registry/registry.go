// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"sync"

	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"k8s.io/utils/set"
	"oras.land/oras-go/v2/content/oci"
	"oras.land/oras-go/v2/errdef"
)

type Registry struct {
	root    string
	storage *oci.Storage

	repositoryMu sync.Mutex
	repositories map[string]*Repository
}

const (
	reposDir = "repos"
)

func New(root string) (*Registry, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("getting absolute path for %s: %w", root, err)
	}

	storage, err := oci.NewStorage(rootAbs)
	if err != nil {
		return nil, fmt.Errorf("creating storage: %w", err)
	}

	if err := os.MkdirAll(filepath.Join(rootAbs, ocispec.ImageBlobsDir), os.ModePerm); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(rootAbs, reposDir), os.ModePerm); err != nil {
		return nil, err
	}

	return &Registry{
		root:         root,
		storage:      storage,
		repositories: make(map[string]*Repository),
	}, nil
}

func (r *Registry) Repository(name string) *Repository {
	r.repositoryMu.Lock()
	defer r.repositoryMu.Unlock()

	repo, ok := r.repositories[name]
	if !ok {
		repo = &Repository{
			root:        r.root,
			name:        name,
			storage:     r.storage,
			tagResolver: NewTagResolver(),
		}
		r.repositories[name] = repo
	}
	return repo
}

type Repository struct {
	initOnce sync.Once
	initErr  error

	root        string
	name        string
	storage     *oci.Storage
	tagResolver *TagResolver
	indexMu     sync.RWMutex
}

func (r *Repository) initLayout() error {
	layoutFilePath := filepath.Join(r.root, reposDir, r.name, ocispec.ImageLayoutFile)
	layoutFile, err := os.Open(layoutFilePath)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("opening layout: %w", err)
		}

		layout := ocispec.ImageLayout{
			Version: ocispec.ImageLayoutVersion,
		}
		layoutJSON, err := json.Marshal(layout)
		if err != nil {
			return fmt.Errorf("marshalling layout: %w", err)
		}
		return os.WriteFile(layoutFilePath, layoutJSON, 0666)
	}
	defer func() { _ = layoutFile.Close() }()

	var layout ocispec.ImageLayout
	err = json.NewDecoder(layoutFile).Decode(&layout)
	if err != nil {
		return fmt.Errorf("decoding layout: %w", err)
	}
	return nil
}

func (r *Repository) writeIndex(index *ocispec.Index) error {
	indexPath := filepath.Join(r.root, reposDir, r.name, ocispec.ImageIndexFile)
	indexJSON, err := json.Marshal(index)
	if err != nil {
		return fmt.Errorf("failed to marshal index file: %w", err)
	}
	return os.WriteFile(indexPath, indexJSON, 0666)
}

func newIndex(manifests []ocispec.Descriptor) *ocispec.Index {
	return &ocispec.Index{
		Versioned: specs.Versioned{
			SchemaVersion: 2, // historical value
		},
		MediaType: ocispec.MediaTypeImageIndex,
		Manifests: manifests,
	}
}

func (r *Repository) initIndex() error {
	indexPath := filepath.Join(r.root, reposDir, r.name, ocispec.ImageIndexFile)
	indexFile, err := os.Open(indexPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return fmt.Errorf("failed to open index file: %w", err)
		}

		index := newIndex([]ocispec.Descriptor{})
		return r.writeIndex(index)
	}
	defer func() { _ = indexFile.Close() }()

	var index ocispec.Index
	if err := json.NewDecoder(indexFile).Decode(&index); err != nil {
		return fmt.Errorf("failed to decode index file: %w", err)
	}
	loadIndex(&index, r.tagResolver)
	return nil
}

// loadIndex loads index into memory.
func loadIndex(index *ocispec.Index, tagger *TagResolver) {
	for _, desc := range index.Manifests {
		tagger.Tag(deleteAnnotationRefName(desc), desc.Digest.String())
		if ref := desc.Annotations[ocispec.AnnotationRefName]; ref != "" {
			tagger.Tag(desc, ref)
		}
	}
}

func (r *Repository) init() error {
	r.initOnce.Do(func() {
		r.initErr = func() error {
			repoDir := filepath.Join(r.root, reposDir, r.name)

			if err := os.MkdirAll(repoDir, os.ModePerm); err != nil {
				return err
			}

			if err := os.MkdirAll(filepath.Join(repoDir, ocispec.ImageBlobsDir), os.ModePerm); err != nil {
				return err
			}

			if err := r.initLayout(); err != nil {
				return err
			}

			if err := r.initIndex(); err != nil {
				return err
			}

			return nil
		}()
	})
	return r.initErr
}

// Push pushes the content, matching the expected descriptor.
func (r *Repository) Push(ctx context.Context, expected ocispec.Descriptor, reader io.Reader) error {
	if err := r.init(); err != nil {
		return err
	}

	bPath, err := blobPath(expected.Digest)
	if err != nil {
		return fmt.Errorf("%s: %s: %w", expected.Digest, expected.MediaType, errdef.ErrInvalidDigest)
	}

	target := filepath.Join(r.root, reposDir, r.name, bPath)

	// check if the target content already exists in the blob directory.
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("%s: %s: %w", expected.Digest, expected.MediaType, errdef.ErrAlreadyExists)
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := r.storage.Push(ctx, expected, reader); err != nil && !errors.Is(err, errdef.ErrAlreadyExists) {
		return err
	}

	source := filepath.Join(r.root, bPath)

	if err := os.MkdirAll(filepath.Join(r.root, reposDir, r.name, ocispec.ImageBlobsDir), os.ModePerm); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(target), os.ModePerm); err != nil {
		return err
	}
	if err := os.Symlink(source, target); err != nil {
		return fmt.Errorf("creating symlink: %w", err)
	}

	if isManifest(expected) {
		// tag by digest
		return r.tag(expected, expected.Digest.String())
	}
	return nil
}

func (r *Repository) Fetch(ctx context.Context, expected ocispec.Descriptor) (io.ReadCloser, error) {
	if err := r.init(); err != nil {
		return nil, err
	}

	bPath, err := blobPath(expected.Digest)
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", expected.Digest, expected.MediaType, errdef.ErrInvalidDigest)
	}

	target := filepath.Join(r.root, reposDir, r.name, bPath)

	// check if the target content already exists in the blob directory.
	if _, err := os.Stat(target); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("%s: %s: %w", expected.Digest, expected.MediaType, errdef.ErrNotFound)
	}

	return r.storage.Fetch(ctx, expected)
}

func (r *Repository) Resolve(ctx context.Context, reference string) (ocispec.Descriptor, error) {
	if err := r.init(); err != nil {
		return ocispec.Descriptor{}, err
	}
	if reference == "" {
		return ocispec.Descriptor{}, errdef.ErrMissingReference
	}

	// attempt resolving manifest
	desc, err := r.tagResolver.Resolve(reference)
	if err != nil {
		if errors.Is(err, errdef.ErrNotFound) {
			// attempt resolving blob
			return r.resolveBlob(reference)
		}
		return ocispec.Descriptor{}, err
	}

	if reference == desc.Digest.String() {
		return ocispec.Descriptor{
			Digest:    desc.Digest,
			MediaType: desc.MediaType,
			Size:      desc.Size,
		}, nil
	}

	return desc, nil
}

func (r *Repository) Tag(_ context.Context, desc ocispec.Descriptor, tag string) error {
	if err := r.init(); err != nil {
		return err
	}

	r.tagResolver.Tag(desc, tag)
	return r.saveIndex()
}

func (r *Repository) Exists(_ context.Context, desc ocispec.Descriptor) (bool, error) {
	if err := r.init(); err != nil {
		return false, err
	}

	bPath, err := blobPath(desc.Digest)
	if err != nil {
		return false, fmt.Errorf("%s: %s: %w", desc.Digest, desc.MediaType, errdef.ErrInvalidDigest)
	}

	target := filepath.Join(r.root, reposDir, r.name, bPath)

	// check if the target content already exists in the blob directory.
	if _, err := os.Stat(target); err == nil {
		return true, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	return false, nil
}

func (r *Repository) saveIndex() error {
	r.indexMu.Lock()
	defer r.indexMu.Unlock()

	var manifests []ocispec.Descriptor
	tagged := set.New[digest.Digest]()
	refMap := r.tagResolver.Map()

	// 1. Add descriptors that are associated with tags
	// Note: One descriptor can be associated with multiple tags.
	for ref, desc := range refMap {
		if ref != desc.Digest.String() {
			annotations := make(map[string]string, len(desc.Annotations)+1)
			maps.Copy(annotations, desc.Annotations)
			annotations[ocispec.AnnotationRefName] = ref
			desc.Annotations = annotations
			manifests = append(manifests, desc)
			// mark the digest as tagged for deduplication in step 2
			tagged.Insert(desc.Digest)
		}
	}
	// 2. Add descriptors that are not associated with any tag
	for ref, desc := range refMap {
		if ref == desc.Digest.String() && !tagged.Has(desc.Digest) {
			// skip tagged ones since they have been added in step 1
			manifests = append(manifests, deleteAnnotationRefName(desc))
		}
	}

	index := newIndex(manifests)
	return r.writeIndex(index)
}

func (r *Repository) tag(desc ocispec.Descriptor, reference string) error {
	dgst := desc.Digest.String()
	if reference != dgst {
		// also tag desc by its digest
		r.tagResolver.Tag(desc, dgst)
	}
	r.tagResolver.Tag(desc, reference)
	return r.saveIndex()
}

// resolveBlob returns a descriptor describing the blob identified by dgst.
func (r *Repository) resolveBlob(dgst string) (ocispec.Descriptor, error) {
	bPath, err := blobPath(digest.Digest(dgst))
	if err != nil {
		if errors.Is(err, errdef.ErrInvalidDigest) {
			return ocispec.Descriptor{}, errdef.ErrNotFound
		}
		return ocispec.Descriptor{}, err
	}

	fi, err := os.Stat(filepath.Join(r.root, reposDir, r.name, bPath))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ocispec.Descriptor{}, errdef.ErrNotFound
		}
		return ocispec.Descriptor{}, err
	}

	return ocispec.Descriptor{
		MediaType: "application/octet-stream",
		Size:      fi.Size(),
		Digest:    digest.Digest(dgst),
	}, nil
}

// blobPath calculates blob path from the given digest.
func blobPath(dgst digest.Digest) (string, error) {
	if err := dgst.Validate(); err != nil {
		return "", fmt.Errorf("cannot calculate blob path from invalid digest %s: %w: %v",
			dgst.String(), errdef.ErrInvalidDigest, err)
	}
	return path.Join(ocispec.ImageBlobsDir, dgst.Algorithm().String(), dgst.Encoded()), nil
}

func isBlob(desc ocispec.Descriptor) bool {
	return desc.MediaType == "application/octet-stream"
}

// isManifest checks if a descriptor describes a manifest.
func isManifest(desc ocispec.Descriptor) bool {
	switch desc.MediaType {
	case ocispec.MediaTypeImageManifest, ocispec.MediaTypeImageIndex:
		return true
	default:
		return false
	}
}

// deleteAnnotationRefName deletes the AnnotationRefName from the annotation map
// of desc.
func deleteAnnotationRefName(desc ocispec.Descriptor) ocispec.Descriptor {
	if _, ok := desc.Annotations[ocispec.AnnotationRefName]; !ok {
		// no ops
		return desc
	}

	size := len(desc.Annotations) - 1
	if size == 0 {
		desc.Annotations = nil
		return desc
	}

	annotations := make(map[string]string, size)
	for k, v := range desc.Annotations {
		if k != ocispec.AnnotationRefName {
			annotations[k] = v
		}
	}
	desc.Annotations = annotations
	return desc
}
