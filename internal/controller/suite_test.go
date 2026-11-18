// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	artifactpkg "github.com/ironcore-dev/metal-operator/internal/artifact"
	artifactpkgtesting "github.com/ironcore-dev/metal-operator/internal/artifact/testing"
	"github.com/ironcore-dev/metal-operator/internal/content/local"
	deploytesting "github.com/ironcore-dev/metal-operator/internal/deploy/testing"
	drivertesting "github.com/ironcore-dev/metal-operator/internal/drivers/testing"
	imagetesting "github.com/ironcore-dev/metal-operator/internal/image/testing"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/utils/lru"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	. "sigs.k8s.io/controller-runtime/pkg/envtest/komega"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	// +kubebuilder:scaffold:imports
)

const (
	pollingInterval      = 50 * time.Millisecond
	eventuallyTimeout    = 5 * time.Second
	consistentlyDuration = 300 * time.Millisecond
)

var (
	cfg       *rest.Config
	k8sClient client.Client
	testEnv   *envtest.Environment

	fakeRepoProvider    *imagetesting.FakeRepositoryProvider
	fakeImageResolver   *imagetesting.FakeResolver
	fakeDirectDeployer  *deploytesting.FakeDirectDeployer
	fakeDiskDeployer    *deploytesting.FakeDiskDeployer
	fakePowerControl    *drivertesting.FakePowerControl
	fakeSystemInspector *drivertesting.FakeSystemInspector
)

func TestControllers(t *testing.T) {
	SetDefaultConsistentlyPollingInterval(pollingInterval)
	SetDefaultEventuallyPollingInterval(pollingInterval)
	SetDefaultEventuallyTimeout(eventuallyTimeout)
	SetDefaultConsistentlyDuration(consistentlyDuration)
	RegisterFailHandler(Fail)

	RunSpecs(t, "Controller Suite")
}

var _ = BeforeSuite(func(ctx context.Context) {
	logf.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))

	By("bootstrapping test environment")
	testEnv = &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,

		// The BinaryAssetsDirectory is only required if you want to run the tests directly
		// without call the makefile target test. If not informed it will look for the
		// default path defined in controller-runtime which is /usr/local/kubebuilder/.
		// Note that you must have the required binaries setup under the bin directory to perform
		// the tests directly. When we run make test it will be setup and used automatically.
		BinaryAssetsDirectory: filepath.Join("..", "..", "bin", "k8s",
			fmt.Sprintf("1.36.0-%s-%s", runtime.GOOS, runtime.GOARCH)),
	}

	var err error
	// cfg is defined in this file globally.
	cfg, err = testEnv.Start()
	Expect(err).NotTo(HaveOccurred())
	Expect(cfg).NotTo(BeNil())

	DeferCleanup(testEnv.Stop)

	Expect(metalv1alpha1.AddToScheme(scheme.Scheme)).NotTo(HaveOccurred())

	err = metalv1alpha1.AddToScheme(scheme.Scheme)
	Expect(err).NotTo(HaveOccurred())

	// +kubebuilder:scaffold:scheme

	k8sClient, err = client.New(cfg, client.Options{Scheme: scheme.Scheme})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient).NotTo(BeNil())

	// set komega client
	SetClient(k8sClient)

	var mgrCtx context.Context
	mgrCtx, cancel := context.WithCancel(context.Background())
	DeferCleanup(cancel)

	contentStore := local.NewStore(GinkgoT().TempDir())

	fakeRepoProvider = imagetesting.NewFakeRepositoryProvider()
	fakeImageResolver = imagetesting.NewFakeResolver()
	fakeDirectDeployer = deploytesting.NewFakeDirectDeployer()
	fakeDiskDeployer = deploytesting.NewFakeDiskDeployer()
	fakePowerControl = drivertesting.NewFakePowerControl()
	fakeSystemInspector = drivertesting.NewFakeSystemInspector()

	k8sManager, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: scheme.Scheme,
		Controller: config.Controller{
			// need to skip unique controller name validation
			// since all tests need a dedicated controller
			SkipNameValidation: new(true),
		},
		Metrics: metricsserver.Options{
			BindAddress: "0",
		},
	})
	Expect(err).ToNot(HaveOccurred())
	Expect(RegisterIndexFields(mgrCtx, k8sManager.GetFieldIndexer())).To(Succeed())

	Expect((&ServerReconciler{
		Client:                  k8sManager.GetClient(),
		APIReader:               k8sManager.GetAPIReader(),
		Scheme:                  k8sManager.GetScheme(),
		Recorder:                k8sManager.GetEventRecorder("server-controller"),
		AbsenceCache:            lru.New(128),
		MaxConcurrentReconciles: 5,
		PowerControl:            fakePowerControl,
		PowerInspector:          fakePowerControl,
		SystemInspector:         fakeSystemInspector,
	}).SetupWithManager(k8sManager)).To(Succeed())

	artifactBuilders := artifactpkg.NewBuilders().
		RegisterTyped(artifactpkg.UKIBuilderName,
			artifactpkgtesting.NewFakeArtifactBuilder[*metalv1alpha1.DirectArtifactConfig]().
				WithFile("uki.efi", []byte("uki"), "application/efi",
					artifactpkgtesting.Entry),
		).
		RegisterTyped(artifactpkg.ISOBuilderName,
			artifactpkgtesting.NewFakeArtifactBuilder[*metalv1alpha1.DirectArtifactConfig]().
				WithFile("boot.iso", []byte("iso"), "application/vnd.efi-iso",
					artifactpkgtesting.Entry),
		).
		RegisterTyped(artifactpkg.IPXEBuilderName,
			artifactpkgtesting.NewFakeArtifactBuilder[*metalv1alpha1.DirectArtifactConfig]().
				WithFile("ipxe.script", []byte("ipxe"), "text/plain",
					artifactpkgtesting.Entry),
		).
		RegisterTyped(artifactpkg.ConfigDriveBuilderName,
			artifactpkgtesting.NewFakeArtifactBuilder[*metalv1alpha1.ConfigDriveArtifactConfig]().
				WithFile("configdrive", []byte("configdrive"), "application/octet-stream",
					artifactpkgtesting.Entry),
		)

	Expect((&ArtifactReconciler{
		Client:   k8sManager.GetClient(),
		Content:  contentStore,
		Scheme:   k8sManager.GetScheme(),
		Builders: artifactBuilders,
	}).SetupWithManager(k8sManager)).To(Succeed())

	artifactSrvBaseURL, err := url.Parse("http://example.org")
	Expect(err).NotTo(HaveOccurred())
	Expect((&GlobalExposureReconciler{
		Client:  k8sManager.GetClient(),
		Scheme:  k8sManager.GetScheme(),
		BaseURL: artifactSrvBaseURL,
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&ServerClaimReconciler{
		Client:                  k8sManager.GetClient(),
		Scheme:                  k8sManager.GetScheme(),
		MaxConcurrentReconciles: 5,
		RepositoryProvider:      fakeRepoProvider,
		ImageResolver:           fakeImageResolver,
		PowerControl:            &ServerPowerControl{Client: k8sManager.GetClient()},
		DirectDeployer:          fakeDirectDeployer,
		DiskDeployer:            fakeDiskDeployer,
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&ServerClaimSchedulerReconciler{
		Client:        k8sManager.GetClient(),
		APIReader:     k8sManager.GetAPIReader(),
		EventRecorder: k8sManager.GetEventRecorder("serverclaim-controller"),
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&ServerReadinessRuleReconciler{
		Client: k8sManager.GetClient(),
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&ServerReadinessRuleServerReconciler{
		Client: k8sManager.GetClient(),
	}).SetupWithManager(k8sManager)).To(Succeed())

	go func() {
		defer GinkgoRecover()
		Expect(k8sManager.Start(mgrCtx)).To(Succeed(), "failed to start manager")
	}()
})

func SetupNamespace(ctx context.Context, ns *corev1.Namespace) {
	*ns = corev1.Namespace{
		GenerateName: "test-",
	}
	Expect(k8sClient.Create(ctx, ns)).To(Succeed())
	DeferCleanup(DeleteObject(ns))
}

func DeleteObject(obj client.Object) func(ctx context.Context) {
	return func(ctx context.Context) {
		GinkgoHelper()
		Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
	}
}

func DeleteObjectIfExists(obj client.Object) func(ctx context.Context) {
	return func(ctx context.Context) {
		GinkgoHelper()
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, obj))).To(Succeed())
	}
}
