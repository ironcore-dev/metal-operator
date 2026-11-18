// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	bootletconfig "github.com/ironcore-dev/metal-operator/internal/bootlet/config"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	"github.com/ironcore-dev/metal-operator/internal/image"
	"github.com/ironcore-dev/metal-operator/internal/task"
	"k8s.io/apimachinery/pkg/types"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

type Provider struct {
	image         string
	serverBaseURL string

	imageResolver image.Resolver

	tokenIssuer TokenIssuer
	states      StateReader

	repositoryProvider image.RepositoryProvider

	configDriveProvider boot.ConfigDriveProvider

	endpointTranslator EndpointTranslator

	pollInterval time.Duration
}

// EndpointTranslator translates endpoints as reachable by the operator into
// endpoints reachable from within the given server (e.g. by an in-band agent).
type EndpointTranslator interface {
	TranslateURL(ctx context.Context, server *metalv1alpha1.Server, u *url.URL) (*url.URL, error)
	TranslateImageRef(ctx context.Context, server *metalv1alpha1.Server, ref string) (string, error)
}

type ProviderOptions struct {
	Image         string
	ServerBaseURL string

	States StateReader

	ImageResolver image.Resolver

	TokenIssuer *EdDSATokenIssuer

	RepositoryProvider  image.RepositoryProvider
	ConfigDriveProvider boot.ConfigDriveProvider

	EndpointTranslator EndpointTranslator
}

func NewProvider(opts ProviderOptions) (*Provider, error) {
	if opts.Image == "" {
		return nil, fmt.Errorf("must specify Image")
	}
	if opts.ImageResolver == nil {
		return nil, fmt.Errorf("must specify ImageResolver")
	}
	if opts.ServerBaseURL == "" {
		return nil, fmt.Errorf("must specify ServerBaseURL")
	}
	if opts.States == nil {
		return nil, fmt.Errorf("must specify States")
	}
	if opts.RepositoryProvider == nil {
		opts.RepositoryProvider = image.DefaultRepositoryProvider
	}
	if opts.ConfigDriveProvider == nil {
		return nil, fmt.Errorf("must specify ConfigDriveBuilder")
	}
	return &Provider{
		image:               opts.Image,
		serverBaseURL:       opts.ServerBaseURL,
		imageResolver:       opts.ImageResolver,
		tokenIssuer:         opts.TokenIssuer,
		states:              opts.States,
		repositoryProvider:  opts.RepositoryProvider,
		configDriveProvider: opts.ConfigDriveProvider,
		endpointTranslator:  opts.EndpointTranslator,
		pollInterval:        1 * time.Second,
	}, nil
}

func (p *Provider) getToken(ctx context.Context, records deploy.Records, claimMeta boot.ServerClaimMetadata) (string, error) {
	log := logf.FromContext(ctx)

	tok, err := records.AgentToken(ctx)
	if err != nil {
		return "", fmt.Errorf("getting current token: %w", err)
	}
	if tok != "" {
		ok, err := p.tokenIssuer.Validate(string(claimMeta.UID), tok)
		if err != nil {
			return "", fmt.Errorf("validating token: %w", err)
		}
		if ok {
			return tok, nil
		}
	}

	log.V(1).Info("Issuing new token")
	tok, err = p.tokenIssuer.Issue(string(claimMeta.UID))
	if err != nil {
		return "", fmt.Errorf("issuing new token: %w", err)
	}
	if err := records.SetAgentToken(ctx, tok); err != nil {
		return "", fmt.Errorf("setting new token: %w", err)
	}
	return tok, nil
}

func (p *Provider) Provision(ctx context.Context, server *metalv1alpha1.Server, records deploy.Records, cfg deploy.AgentConfig) (*deploy.AgentSpec, task.Result, error) {
	tok, err := p.getToken(ctx, records, cfg.Metadata)
	if err != nil {
		return nil, task.Result{}, fmt.Errorf("getting token: %w", err)
	}

	cfgDrive, res, err := p.configDriveProvider.ProvisionConfigDrive(ctx, server, boot.ConfigDriveConfig{
		Metadata: cfg.Metadata,
		Hostname: cfg.ConfigDrive.Hostname,
		UserData: cfg.ConfigDrive.UserData,
		Network:  cfg.ConfigDrive.Network,
	})
	if err != nil {
		return nil, task.Result{}, fmt.Errorf("provisioning config drive: %w", err)
	}
	if !res.Done() {
		return nil, res, nil
	}

	cfgDriveImage, ok := cfgDrive.(*boot.ConfigDriveImage)
	if !ok {
		return nil, task.Result{}, fmt.Errorf("unsupported config drive: expected %T, got %T", cfgDriveImage, cfgDrive)
	}

	var (
		configDriveURI = cfgDriveImage.URI
		imageRef       = cfg.ImageRef
	)

	if p.endpointTranslator != nil {
		newConfigDriveURI, err := p.endpointTranslator.TranslateURL(ctx, server, configDriveURI)
		if err != nil {
			return nil, task.Result{}, fmt.Errorf("translating config drive URI: %w", err)
		}

		configDriveURI = newConfigDriveURI

		newImageRef, err := p.endpointTranslator.TranslateImageRef(ctx, server, imageRef)
		if err != nil {
			return nil, task.Result{}, fmt.Errorf("translating image ref: %w", err)
		}

		imageRef = newImageRef
	}

	bootletCfg := bootletconfig.Config{
		BaseURL:        p.serverBaseURL,
		Token:          tok,
		ConfigDriveURL: configDriveURI.String(),
		ImageRef:       imageRef,
	}
	bootletCfgData, err := json.Marshal(bootletCfg)
	if err != nil {
		return nil, task.Result{}, fmt.Errorf("marshalling bootlet config: %w", err)
	}

	src, err := p.repositoryProvider.RepositoryFor(p.image)
	if err != nil {
		return nil, task.Result{}, fmt.Errorf("getting repository for %s: %w", p.image, err)
	}

	agentImageRef, _, err := p.imageResolver.Resolve(ctx, src, p.image, server.Spec.Architecture, image.SelectKinds(metalv1alpha1.ImageKindDirect))
	if err != nil {
		return nil, task.Result{}, fmt.Errorf("resolving agent image %s: %w", p.image, err)
	}

	return &deploy.AgentSpec{
		Handle:   string(cfg.Metadata.UID),
		ImageRef: agentImageRef,
		UserData: bootletCfgData,
	}, task.Result{}, nil
}

func (p *Provider) CheckCompleted(ctx context.Context, handle any) (task.Result, error) {
	claimUID, ok := handle.(string)
	if !ok {
		return task.Result{}, fmt.Errorf("expected handle to be of type string, got %T", handle)
	}

	state, err := p.states.Get(ctx, claimUID)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return task.Result{}, fmt.Errorf("getting state for %s: %w", claimUID, err)
		}

		return task.Result{RetryAfter: p.pollInterval}, nil
	}

	if state.Phase != PhaseFinal {
		return task.Result{RetryAfter: p.pollInterval}, nil
	}

	if state.Status != StatusSuccess {
		return task.Result{}, fmt.Errorf("failure in phase %s: %s", state.Phase, state.Message)
	}
	return task.Result{}, nil
}

func (p *Provider) Cleanup(
	ctx context.Context,
	server *metalv1alpha1.Server,
	namespacedName types.NamespacedName,
) (task.Result, error) {
	return p.configDriveProvider.CleanupConfigDrive(ctx, server, namespacedName)
}
