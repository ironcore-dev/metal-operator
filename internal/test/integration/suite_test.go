// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/go-logr/logr"
	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	artifactpkg "github.com/ironcore-dev/metal-operator/internal/artifact"
	"github.com/ironcore-dev/metal-operator/internal/blob"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/bootlet/agent"
	agentserver "github.com/ironcore-dev/metal-operator/internal/bootlet/agent/server"
	agentstore "github.com/ironcore-dev/metal-operator/internal/bootlet/agent/store"
	"github.com/ironcore-dev/metal-operator/internal/configdrive"
	"github.com/ironcore-dev/metal-operator/internal/content/local"
	"github.com/ironcore-dev/metal-operator/internal/controller"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	"github.com/ironcore-dev/metal-operator/internal/drivers/redfish"
	"github.com/ironcore-dev/metal-operator/internal/httpserver"
	"github.com/ironcore-dev/metal-operator/internal/image"
	"github.com/ironcore-dev/metal-operator/internal/iso"
	"github.com/ironcore-dev/metal-operator/internal/test/hostalias"
	"github.com/ironcore-dev/metal-operator/internal/test/hypervisor/driver/qemu"
	"github.com/ironcore-dev/metal-operator/internal/test/integration"
	"github.com/ironcore-dev/metal-operator/internal/test/integration/load"
	redfishsvc "github.com/ironcore-dev/metal-operator/internal/test/redfish/service"
	"github.com/ironcore-dev/metal-operator/internal/test/registry"
	"github.com/ironcore-dev/metal-operator/internal/uki"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"go.uber.org/zap/zapcore"
	"golang.org/x/crypto/ed25519"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/utils/lru"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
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
	reg                *registry.Test
	cfg                *rest.Config
	intCfg             *integration.Config
	k8sClient          client.Client
	testEnv            *envtest.Environment
	redfishSrv         *redfishsvc.Server
	artifactSrvBaseURL *url.URL
)

func TestControllers(t *testing.T) {
	SetDefaultConsistentlyPollingInterval(pollingInterval)
	SetDefaultEventuallyPollingInterval(pollingInterval)
	SetDefaultEventuallyTimeout(eventuallyTimeout)
	SetDefaultConsistentlyDuration(consistentlyDuration)
	RegisterFailHandler(Fail)

	RunSpecs(t, "Controller Suite")
}

type testEndpointTranslator struct{}

func (testEndpointTranslator) TranslateURL(_ context.Context, _ *metalv1alpha1.Server, u *url.URL) (*url.URL, error) {
	aliased, err := hostalias.AliasLocalhost(u.String(), qemu.HostAlias)
	if err != nil {
		return nil, err
	}
	return url.Parse(aliased)
}

func (testEndpointTranslator) TranslateImageRef(_ context.Context, _ *metalv1alpha1.Server, ref string) (string, error) {
	aliased, err := hostalias.AliasLocalhost(ref, qemu.HostAlias)
	if err != nil {
		return "", err
	}
	return aliased, nil
}

var testLogger logr.Logger

var _ = BeforeSuite(func(ctx SpecContext) {
	var err error

	testLogger = zap.New(
		zap.WriteTo(GinkgoWriter),
		zap.UseDevMode(true),
		zap.Level(zapcore.Level(-5)),
	)
	// sbt components use the vendored log package with its own root logger.
	logf.SetLogger(testLogger)

	By("setting up the integration environment")
	intEnv := &integration.Environment{
		BinaryAssetsDirectory: filepath.Join("..", "..", "..", "bin", "metal-integration", load.ConfigName(load.DefaultConfig())),
	}
	intCfg, err = intEnv.Load(ctx)
	Expect(err).NotTo(HaveOccurred())

	By("setting up the registry")
	reg = registry.NewTest(GinkgoT().TempDir())
	reg.Start()
	DeferCleanup(reg.Stop)

	By("bootstrapping test environment")
	testEnv = &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "..", "config", "crd", "bases")},
		ErrorIfCRDPathMissing: true,

		// The BinaryAssetsDirectory is only required if you want to run the tests directly
		// without call the makefile target test. If not informed it will look for the
		// default path defined in controller-runtime which is /usr/local/kubebuilder/.
		// Note that you must have the required binaries setup under the bin directory to perform
		// the tests directly. When we run make test it will be setup and used automatically.
		BinaryAssetsDirectory: filepath.Join("..", "..", "..", "bin", "k8s",
			fmt.Sprintf("1.36.0-%s-%s", runtime.GOOS, runtime.GOARCH)),
	}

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

	k8sManager, err := ctrl.NewManager(cfg, ctrl.Options{
		Logger: testLogger,
		Scheme: scheme.Scheme,
		Metrics: metricsserver.Options{
			BindAddress: "0",
		},
	})
	Expect(err).ToNot(HaveOccurred())
	Expect(controller.RegisterIndexFields(mgrCtx, k8sManager.GetFieldIndexer())).To(Succeed())

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	Expect(err).NotTo(HaveOccurred())

	contentStore := local.NewStore(GinkgoT().TempDir())

	dialer := redfish.NewPool(redfish.WithLogger(k8sManager.GetLogger().WithName("redfish").WithName("pool")))
	drv := redfish.New(k8sManager.GetClient(), dialer)

	targetCtrl := boot.AsTargetControl(drv.Target)
	cfgDriveCtrl := boot.AsConfigDriveControl(drv.ConfigDrive)

	claimPowerCtrl := &controller.ServerPowerControl{Client: k8sManager.GetClient()}

	targetProviderResolver := boot.NewTargetProviderResolver(
		metalv1alpha1.BootModeISO,
		map[metalv1alpha1.BootMode]boot.TargetProvider{
			metalv1alpha1.BootModeISO:  deploy.NewArtifactISOTargetProvider(k8sManager.GetClient()),
			metalv1alpha1.BootModeEFI:  deploy.NewArtifactUKITargetProvider(k8sManager.GetClient()),
			metalv1alpha1.BootModeIPXE: deploy.NewArtifactIPXETargetProvider(k8sManager.GetClient()),
		},
	)

	agentStore := agentstore.NewMemory()

	agentServerLn, err := net.Listen("tcp", "")
	Expect(err).NotTo(HaveOccurred())

	agentServerBaseURL, err := url.Parse(fmt.Sprintf("http://%s", agentServerLn.Addr()))
	Expect(err).NotTo(HaveOccurred())

	agentServer, err := agentserver.New(agentserver.Options{
		Listener: agentServerLn,
		Logger:   k8sManager.GetLogger().WithName("agent").WithName("server"),
		Authenticator: httpserver.NewBearerTokenAuthenticator[*agentserver.AuthenticationResponse](
			agentserver.NewAgentTokenAuthenticator(agent.NewVerifier(pub)),
		),
		Store: agentStore,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sManager.Add(agentServer)).To(Succeed())

	repoProvider := image.NewRepositoryProvider(image.WithInsecureRegistries(reg.URL.Host))

	directDeployer := deploy.NewDirectDeployer(deploy.DirectDeployerOptions{
		NetworkProvider:        nil,
		TargetProviderResolver: targetProviderResolver,
		TargetControl:          targetCtrl,
		PowerControl:           claimPowerCtrl,
		ConfigDriveProvider: deploy.NewArtifactConfigDriveProvider(k8sManager.GetClient(),
			deploy.WithExtraLabels{"managed-by": "direct-deployer"},
		),
		ConfigDriveControl: cfgDriveCtrl,
	})

	bootletAgentProvider, err := agent.NewProvider(agent.ProviderOptions{
		Image:              reg.Image("bootlet", "latest"),
		ServerBaseURL:      hostalias.MustAliasLocalhost(agentServerBaseURL.String(), qemu.HostAlias),
		States:             agentStore,
		ImageResolver:      image.DefaultResolver,
		EndpointTranslator: testEndpointTranslator{},
		TokenIssuer:        agent.NewEdDSATokenIssuer(priv),
		RepositoryProvider: repoProvider,
		ConfigDriveProvider: deploy.NewArtifactConfigDriveProvider(k8sManager.GetClient(),
			deploy.WithExtraLabels{"managed-by": "agent-deployer"},
		),
	})
	Expect(err).NotTo(HaveOccurred())

	diskDeployer := deploy.NewDiskDeployer(deploy.DiskDeployerOptions{
		NetworkProvider: nil,
		TargetControl:   targetCtrl,
		PowerControl:    claimPowerCtrl,
		DirectDeployer:  directDeployer.WithCanEmbedConfigDrive(),
		AgentProvider:   bootletAgentProvider,
	})

	stub, err := blob.SizedFromFile(intCfg.Stub)
	Expect(err).NotTo(HaveOccurred())

	ukiBuilder := uki.NewBuilder(map[string]blob.Sized{
		runtime.GOARCH: stub,
	})

	limineBIOSSys := blob.FromFile(intCfg.LimineBIOSSys)
	limineBIOSCD := blob.FromFile(intCfg.LimineBIOSCD)

	isoBuilder, err := iso.NewBuilder(iso.BuilderOpts{
		BIOSSys:    limineBIOSSys,
		BIOSCD:     limineBIOSCD,
		UKIBuilder: ukiBuilder,
		WorkDir:    GinkgoT().TempDir(),
	})
	Expect(err).NotTo(HaveOccurred())

	configDriveBuilder, err := configdrive.NewBuilder()
	Expect(err).NotTo(HaveOccurred())

	artifactISOBuilder := &artifactpkg.ISOBuilder{
		ISOBuilder:         isoBuilder,
		RepositoryProvider: repoProvider,
	}

	artifactUKIBuilder := &artifactpkg.UKIBuilder{
		UKIBuilder:         ukiBuilder,
		RepositoryProvider: repoProvider,
	}

	artifactIPXEBuilder := &artifactpkg.IPXEBuilder{
		RepositoryProvider: repoProvider,
	}

	artifactConfigDriveBuilder := &artifactpkg.ConfigDriveBuilder{
		Client:             k8sManager.GetClient(),
		ConfigDriveBuilder: configDriveBuilder,
	}

	artifactBuilders := artifactpkg.NewBuilders().
		RegisterTyped(artifactpkg.ISOBuilderName, artifactISOBuilder).
		RegisterTyped(artifactpkg.IPXEBuilderName, artifactIPXEBuilder).
		RegisterTyped(artifactpkg.UKIBuilderName, artifactUKIBuilder).
		RegisterTyped(artifactpkg.ConfigDriveBuilderName, artifactConfigDriveBuilder)

	artifactSrvLn, err := net.Listen("tcp", "")
	Expect(err).NotTo(HaveOccurred())

	artifactSrv, err := artifactpkg.NewServer(artifactpkg.ServerOptions{
		Listener: artifactSrvLn,
		Client:   k8sManager.GetClient(),
		Store:    contentStore,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sManager.Add(artifactSrv)).To(Succeed())

	redfishSrv = redfishsvc.NewServer(qemu.NewDriver(qemu.Options{Logger: testLogger.WithName("qemu")}))
	DeferCleanup(redfishSrv.Close)

	Expect((&controller.ServerReconciler{
		Client:                  k8sManager.GetClient(),
		APIReader:               k8sManager.GetAPIReader(),
		Scheme:                  k8sManager.GetScheme(),
		Recorder:                k8sManager.GetEventRecorder("server-controller"),
		AbsenceCache:            lru.New(1024),
		MaxConcurrentReconciles: 5,
		PowerControl:            drv.Power,
		PowerInspector:          drv.Power,
		SystemInspector:         drv.SystemInspector,
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&controller.ArtifactReconciler{
		Client:   k8sManager.GetClient(),
		Content:  contentStore,
		Scheme:   k8sManager.GetScheme(),
		Builders: artifactBuilders,
	}).SetupWithManager(k8sManager)).To(Succeed())

	artifactSrvBaseURL, err = url.Parse("http://" + artifactSrvLn.Addr().String())
	Expect(err).NotTo(HaveOccurred())

	Expect((&controller.ExposureReconciler{
		Client:  k8sManager.GetClient(),
		Scheme:  k8sManager.GetScheme(),
		BaseURL: artifactSrvBaseURL,
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&controller.GlobalExposureReconciler{
		Client:  k8sManager.GetClient(),
		Scheme:  k8sManager.GetScheme(),
		BaseURL: artifactSrvBaseURL,
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&controller.ServerClaimReconciler{
		Client:                  k8sManager.GetClient(),
		Scheme:                  k8sManager.GetScheme(),
		MaxConcurrentReconciles: 5,
		RepositoryProvider:      repoProvider,
		ImageResolver:           image.DefaultResolver,
		PowerControl:            &controller.ServerPowerControl{Client: k8sManager.GetClient()},
		DirectDeployer:          directDeployer,
		DiskDeployer:            diskDeployer,
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&controller.ServerClaimSchedulerReconciler{
		Client:        k8sManager.GetClient(),
		APIReader:     k8sManager.GetAPIReader(),
		EventRecorder: k8sManager.GetEventRecorder("serverclaim-controller"),
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&controller.ServerReadinessRuleReconciler{
		Client: k8sManager.GetClient(),
	}).SetupWithManager(k8sManager)).To(Succeed())

	Expect((&controller.ServerReadinessRuleServerReconciler{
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
