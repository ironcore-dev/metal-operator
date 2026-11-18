// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"crypto/ed25519"
	"crypto/tls"
	goflag "flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"text/template"
	"time"

	migrationutils "github.com/ironcore-dev/controller-utils/migration"
	artifactpkg "github.com/ironcore-dev/metal-operator/internal/artifact"
	"github.com/ironcore-dev/metal-operator/internal/boot"
	"github.com/ironcore-dev/metal-operator/internal/bootlet/agent"
	bootletagentserver "github.com/ironcore-dev/metal-operator/internal/bootlet/agent/server"
	"github.com/ironcore-dev/metal-operator/internal/bootlet/agent/store"
	"github.com/ironcore-dev/metal-operator/internal/cli"
	"github.com/ironcore-dev/metal-operator/internal/configdrive"
	"github.com/ironcore-dev/metal-operator/internal/content/local"
	"github.com/ironcore-dev/metal-operator/internal/deploy"
	"github.com/ironcore-dev/metal-operator/internal/drivers/redfish"
	"github.com/ironcore-dev/metal-operator/internal/image"
	"golang.org/x/crypto/ssh"
	"k8s.io/utils/lru"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	flag "github.com/spf13/pflag"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/certwatcher"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	ctrlmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	metalv1alpha1 "github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/controller"
	metalmetrics "github.com/ironcore-dev/metal-operator/internal/metrics"
	// +kubebuilder:scaffold:imports
)

var (
	scheme       = runtime.NewScheme()
	setupLog     = ctrl.Log.WithName("setup")
	allBootModes = []metalv1alpha1.BootMode{
		metalv1alpha1.BootModeISO,
		metalv1alpha1.BootModeEFI,
		metalv1alpha1.BootModeIPXE,
	}
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(metalv1alpha1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

func main() { // nolint: gocyclo
	var (
		metricsAddr                        string
		metricsCertPath                    string
		metricsCertName                    string
		metricsCertKey                     string
		webhookCertPath                    string
		webhookCertName                    string
		webhookCertKey                     string
		enableLeaderElection               bool
		probeAddr                          string
		secureMetrics                      bool
		enableHTTP2                        bool
		insecure                           bool
		protocol                           string
		skipCertValidation                 bool
		webhookPort                        int
		watchFilter                        string
		insecureRegistries                 []string
		bootletImage                       string
		agentTokenPrivateKey               string
		contentDir                         string
		baseURLString                      string
		artifactServerAddress              string
		bootletAgentServerAddress          string
		ipxeScriptTemplatePath             string
		defaultBootMode                    metalv1alpha1.BootMode
		isoBuilderOptions                  cli.ISOBuilderOptions
		ukiBuilderOptions                  cli.UKIBuilderOptions
		serverResyncInterval               time.Duration
		powerPollingInterval               time.Duration
		powerPollingTimeout                time.Duration
		resourcePollingInterval            time.Duration
		resourcePollingTimeout             time.Duration
		bmcFailureResetDelay               time.Duration
		bmcResetResyncInterval             time.Duration
		bmcResetWaitingInterval            time.Duration
		serverMaxConcurrentReconciles      int
		serverClaimMaxConcurrentReconciles int
		skipMigrations                     bool
	)
	flag.IntVar(&serverMaxConcurrentReconciles, "server-max-concurrent-reconciles", 5,
		"The maximum number of concurrent Server reconciles.")
	flag.IntVar(&serverClaimMaxConcurrentReconciles, "server-claim-max-concurrent-reconciles", 5,
		"The maximum number of concurrent ServerClaim reconciles.")
	flag.DurationVar(&resourcePollingInterval, "resource-polling-interval", 5*time.Second,
		"Interval between polling resources")
	flag.DurationVar(&resourcePollingTimeout, "resource-polling-timeout", 2*time.Minute, "Timeout for polling resources")
	flag.DurationVar(&powerPollingInterval, "power-polling-interval", 5*time.Second,
		"Interval between polling power state")
	flag.DurationVar(&powerPollingTimeout, "power-polling-timeout", 2*time.Minute, "Timeout for polling power state")
	flag.DurationVar(&serverResyncInterval, "server-resync-interval", 2*time.Minute,
		"Defines the interval at which the server is polled.")
	flag.DurationVar(&bmcFailureResetDelay, "bmc-failure-reset-delay", 0,
		"Reset the BMC after this duration of consecutive failures. 0 to disable.")
	flag.DurationVar(&bmcResetResyncInterval, "bmc-reset-resync-interval", 2*time.Minute,
		"Defines the interval at which the bmc is polled when bmc reset is in-progress.")
	flag.DurationVar(&bmcResetWaitingInterval, "bmc-reset-waiting-interval", 2*time.Minute,
		"Defines the duration which the bmc waits before reconciling again when bmc has been reset.")
	flag.BoolVar(&insecure, "insecure", true, "Deprecated: Use --protocol and --skip-cert-validation instead")
	flag.StringVar(&protocol, "protocol", "",
		"Protocol to use for BMC connections: 'http' or 'https'. "+
			"If not set, defaults based on --insecure flag for compatibility")
	flag.BoolVar(&skipCertValidation, "skip-cert-validation", false, "Skip TLS certificate validation when using HTTPS")
	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8080", "The address the metric endpoint binds to.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.StringVar(&watchFilter, "watch-filter", "",
		"Watch filter value selecting the resources this instance owns. Only resources labeled "+
			""+metalv1alpha1.WatchFilterLabel+"=<value> are watched and reconciled. If empty, only resources without "+
			"the label are handled.")
	flag.StringSliceVar(&insecureRegistries, "insecure-registry", insecureRegistries, "List of insecure registries.")
	flag.StringVar((*string)(&defaultBootMode), "default-boot-mode", string(metalv1alpha1.BootModeISO),
		fmt.Sprintf("Default boot mode to use for boot-mode. Available: %v", allBootModes))
	flag.StringVar(&bootletImage, "bootlet-image", "bootlet:latest", "Image to use for bootlet.")
	flag.StringVar(&agentTokenPrivateKey, "agent-token-private-key", "",
		"Path to a file containing an OpenSSH formatted ed25519 private key.")
	flag.StringVar(&contentDir, "content-dir", "", "Directory where built content is stored at.")
	flag.StringVar(&baseURLString, "base-url", "http://localhost:8080", "Base URL to use.")
	flag.StringVar(&artifactServerAddress, "artifact-server-address", ":8082", "Artifact server address to use.")
	flag.StringVar(&bootletAgentServerAddress, "bootlet-agent-server-address", ":8083",
		"Bootlet agent server address to use.")
	flag.StringVar(&ipxeScriptTemplatePath, "ipxe-script-template", "", "Optional path to an ipxe script template to use.")
	flag.IntVar(&webhookPort, "webhook-port", 9443, "The port to use for webhook server.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	flag.StringVar(&webhookCertPath, "webhook-cert-path", "", "The directory that contains the webhook certificate.")
	flag.StringVar(&webhookCertName, "webhook-cert-name", "tls.crt", "The name of the webhook certificate file.")
	flag.StringVar(&webhookCertKey, "webhook-cert-key", "tls.key", "The name of the webhook key file.")
	flag.StringVar(&metricsCertPath, "metrics-cert-path", "",
		"The directory that contains the metrics server certificate.")
	flag.StringVar(&metricsCertName, "metrics-cert-name", "tls.crt", "The name of the metrics server certificate file.")
	flag.StringVar(&metricsCertKey, "metrics-cert-key", "tls.key", "The name of the metrics server key file.")
	flag.BoolVar(&secureMetrics, "metrics-secure", true,
		"If set the metrics endpoint is served securely")
	flag.BoolVar(&enableHTTP2, "enable-http2", false,
		"If set, HTTP/2 will be enabled for the metrics and webhook servers")
	flag.BoolVar(&skipMigrations, "skip-migrations", false, "Whether to skip any migration before start or not.")

	goFlags := goflag.NewFlagSet("", goflag.ExitOnError)
	opts := zap.Options{
		Development: true,
	}
	opts.BindFlags(goFlags)
	flag.CommandLine.AddGoFlagSet(goFlags)
	isoBuilderOptions.AddFlags(flag.CommandLine)
	ukiBuilderOptions.AddFlags(flag.CommandLine)
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	baseURL, err := url.Parse(baseURLString)
	if err != nil {
		setupLog.Error(err, "Invalid base URL")
		os.Exit(1)
	}

	// if the enable-http2 flag is false (the default), http/2 should be disabled
	// due to its vulnerabilities. More specifically, disabling http/2 will
	// prevent from being vulnerable to the HTTP/2 Stream Cancelation and
	// Rapid Reset CVEs. For more information see:
	// - https://github.com/advisories/GHSA-qppj-fm5r-hxr3
	// - https://github.com/advisories/GHSA-4374-p667-p6c8
	disableHTTP2 := func(c *tls.Config) {
		setupLog.Info("Disabling HTTP/2")
		c.NextProtos = []string{"http/1.1"}
	}

	var tlsOpts []func(*tls.Config)

	// Create watchers for metrics and webhooks certificates
	var metricsCertWatcher, webhookCertWatcher *certwatcher.CertWatcher

	if !enableHTTP2 {
		tlsOpts = append(tlsOpts, disableHTTP2)
	}

	// Initial webhook TLS options
	webhookTLSOpts := tlsOpts

	if len(webhookCertPath) > 0 {
		setupLog.Info("Initializing webhook certificate watcher using provided certificates",
			"webhook-cert-path", webhookCertPath, "webhook-cert-name", webhookCertName, "webhook-cert-key", webhookCertKey)

		var err error
		webhookCertWatcher, err = certwatcher.New(
			filepath.Join(webhookCertPath, webhookCertName),
			filepath.Join(webhookCertPath, webhookCertKey),
		)
		if err != nil {
			setupLog.Error(err, "Failed to initialize webhook certificate watcher")
			os.Exit(1)
		}

		webhookTLSOpts = append(webhookTLSOpts, func(config *tls.Config) {
			config.GetCertificate = webhookCertWatcher.GetCertificate
		})
	}

	webhookServer := webhook.NewServer(webhook.Options{
		Port:    webhookPort,
		TLSOpts: webhookTLSOpts,
	})

	// Metrics endpoint is enabled in 'config/default/kustomization.yaml'. The Metrics options configure the server.
	// More info:
	// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.24.1/pkg/metrics/server
	// - https://book.kubebuilder.io/reference/metrics.html
	metricsServerOptions := metricsserver.Options{
		BindAddress:   metricsAddr,
		SecureServing: secureMetrics,
		TLSOpts:       tlsOpts,
	}

	if secureMetrics {
		// FilterProvider is used to protect the metrics endpoint with authn/authz.
		// These configurations ensure that only authorized users and service accounts
		// can access the metrics endpoint. The RBAC are configured in 'config/rbac/kustomization.yaml'. More info:
		// https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.24.1/pkg/metrics/filters#WithAuthenticationAndAuthorization
		metricsServerOptions.FilterProvider = filters.WithAuthenticationAndAuthorization
	}

	// If the certificate is not specified, controller-runtime will automatically
	// generate self-signed certificates for the metrics server. While convenient for development and testing,
	// this setup is not recommended for production.
	//
	// TODO(user): If you enable certManager, uncomment the following lines:
	// - [METRICS-WITH-CERTS] at config/default/kustomization.yaml to generate and use certificates
	// managed by cert-manager for the metrics server.
	// - [PROMETHEUS-WITH-CERTS] at config/prometheus/kustomization.yaml for TLS certification.
	if len(metricsCertPath) > 0 {
		setupLog.Info("Initializing metrics certificate watcher using provided certificates",
			"metrics-cert-path", metricsCertPath, "metrics-cert-name", metricsCertName, "metrics-cert-key", metricsCertKey)

		var err error
		metricsCertWatcher, err = certwatcher.New(
			filepath.Join(metricsCertPath, metricsCertName),
			filepath.Join(metricsCertPath, metricsCertKey),
		)
		if err != nil {
			setupLog.Error(err, "to initialize metrics certificate watcher", "error", err)
			os.Exit(1)
		}

		metricsServerOptions.TLSOpts = append(metricsServerOptions.TLSOpts, func(config *tls.Config) {
			config.GetCertificate = metricsCertWatcher.GetCertificate
		})
	}

	watchFilterSelector, err := metalv1alpha1.WatchFilterSelector(watchFilter)
	if err != nil {
		setupLog.Error(err, "Invalid watch filter value", "watchFilter", watchFilter)
		os.Exit(1)
	}
	leaderElectionID := "f26702e4.ironcore.dev"
	if watchFilter != "" {
		setupLog.Info("Running with watch filter", "watchFilter", watchFilter)
		leaderElectionID = fmt.Sprintf("%s-%s", watchFilter, leaderElectionID)
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Cache:                  cache.Options{DefaultLabelSelector: watchFilterSelector},
		Metrics:                metricsServerOptions,
		WebhookServer:          webhookServer,
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		// The election ID is prefixed with the watch filter value so that
		// instances owning different filters do not compete for the same lease.
		LeaderElectionID: leaderElectionID,
		// LeaderElectionReleaseOnCancel defines if the leader should step down voluntarily
		// when the Manager ends. This requires the binary to immediately end when the
		// Manager is stopped, otherwise, this setting is unsafe. Setting this significantly
		// speeds up voluntary leader transitions as the new leader don't have to wait
		// LeaseDuration time first.
		//
		// In the default scaffold provided, the program ends immediately after
		// the manager stops, so would be fine to enable this option. However,
		// if you are doing or is intended to do any operation such as perform cleanups
		// after the manager stops then its usage might be unsafe.
		// LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		setupLog.Error(err, "Failed to start manager")
		os.Exit(1)
	}

	// Register custom Prometheus metrics collector for server states
	serverCollector := metalmetrics.NewServerStateCollector(mgr.GetClient())
	ctrlmetrics.Registry.MustRegister(serverCollector)
	setupLog.Info("Registered custom server metrics collector")

	if agentTokenPrivateKey == "" {
		setupLog.Error(nil, "Must specify agent token private key")
		os.Exit(1)
	}

	pemBytes, err := os.ReadFile(agentTokenPrivateKey)
	if err != nil {
		setupLog.Error(err, "Failed to read agent token private key")
		os.Exit(1)
	}

	anyPrivateKey, err := ssh.ParseRawPrivateKey(pemBytes)
	if err != nil {
		setupLog.Error(err, "Failed to parse agent token private key")
		os.Exit(1)
	}

	privateKey, ok := anyPrivateKey.(ed25519.PrivateKey)
	if !ok {
		setupLog.Error(nil, "Key is not an ed25519 private key")
		os.Exit(1)
	}

	cs := local.NewStore(contentDir)

	dialer := redfish.NewPool(redfish.WithLogger(mgr.GetLogger().WithName("redfish").WithName("pool")))
	drv := redfish.New(mgr.GetClient(), dialer)

	targetCtrl := boot.AsTargetControl(drv.Target)
	cfgDriveCtrl := boot.AsConfigDriveControl(drv.ConfigDrive)

	claimPowerCtrl := &controller.ServerPowerControl{Client: mgr.GetClient()}

	targetProviderResolver := boot.NewTargetProviderResolver(
		defaultBootMode,
		map[metalv1alpha1.BootMode]boot.TargetProvider{
			metalv1alpha1.BootModeISO:  deploy.NewArtifactISOTargetProvider(mgr.GetClient()),
			metalv1alpha1.BootModeEFI:  deploy.NewArtifactUKITargetProvider(mgr.GetClient()),
			metalv1alpha1.BootModeIPXE: deploy.NewArtifactIPXETargetProvider(mgr.GetClient()),
		},
	)

	repoProvider := image.NewRepositoryProvider(image.WithInsecureRegistries(insecureRegistries...))

	directDeployer := deploy.NewDirectDeployer(deploy.DirectDeployerOptions{
		NetworkProvider:        nil,
		TargetProviderResolver: targetProviderResolver,
		TargetControl:          targetCtrl,
		PowerControl:           claimPowerCtrl,
		ConfigDriveProvider: deploy.NewArtifactConfigDriveProvider(mgr.GetClient(),
			deploy.WithExtraLabels{"managed-by": "direct-deployer"},
		),
		ConfigDriveControl: cfgDriveCtrl,
	})

	bootletAgentProvider, err := agent.NewProvider(agent.ProviderOptions{
		Image:              bootletImage,
		ServerBaseURL:      baseURL.String(),
		ImageResolver:      image.DefaultResolver,
		TokenIssuer:        agent.NewEdDSATokenIssuer(privateKey),
		RepositoryProvider: repoProvider,
		ConfigDriveProvider: deploy.NewArtifactConfigDriveProvider(mgr.GetClient(),
			deploy.WithExtraLabels{"managed-by": "agent-deployer"},
		),
	})
	if err != nil {
		setupLog.Error(err, "Failed to initialize agent provider")
		os.Exit(1)
	}

	diskDeployer := deploy.NewDiskDeployer(deploy.DiskDeployerOptions{
		TargetControl:  targetCtrl,
		PowerControl:   claimPowerCtrl,
		DirectDeployer: directDeployer.WithCanEmbedConfigDrive(),
		AgentProvider:  bootletAgentProvider,
	})

	ukiBuilder, err := ukiBuilderOptions.Build()
	if err != nil {
		setupLog.Error(err, "Failed to create uki builder")
		os.Exit(1)
	}

	isoBuilder, err := isoBuilderOptions.Build(ukiBuilder)
	if err != nil {
		setupLog.Error(err, "Failed to initialize ISO builder")
		os.Exit(1)
	}

	configDriveBuilder, err := configdrive.NewBuilder()
	if err != nil {
		setupLog.Error(err, "Failed to initialize config drive builder")
		os.Exit(1)
	}

	artifactISOBuilder := &artifactpkg.ISOBuilder{
		ISOBuilder:         isoBuilder,
		RepositoryProvider: repoProvider,
	}

	artifactUKIBuilder := &artifactpkg.UKIBuilder{
		UKIBuilder:         ukiBuilder,
		RepositoryProvider: repoProvider,
	}

	var ipxeScriptTemplate *template.Template
	if ipxeScriptTemplatePath != "" {
		t, err := template.New("ipxe-script").ParseFiles(ipxeScriptTemplatePath)
		if err != nil {
			setupLog.Error(err, "Failed to parse IPXE script template")
			os.Exit(1)
		}

		ipxeScriptTemplate = t
	}

	artifactIPXEBuilder := &artifactpkg.IPXEBuilder{
		ScriptTemplate:     ipxeScriptTemplate,
		RepositoryProvider: repoProvider,
	}

	artifactConfigDriveBuilder := &artifactpkg.ConfigDriveBuilder{
		Client:             mgr.GetClient(),
		ConfigDriveBuilder: configDriveBuilder,
	}

	artifactBuilders := artifactpkg.NewBuilders().
		RegisterTyped(artifactpkg.ISOBuilderName, artifactISOBuilder).
		RegisterTyped(artifactpkg.IPXEBuilderName, artifactIPXEBuilder).
		RegisterTyped(artifactpkg.UKIBuilderName, artifactUKIBuilder).
		RegisterTyped(artifactpkg.ConfigDriveBuilderName, artifactConfigDriveBuilder)

	artifactSrv, err := artifactpkg.NewServer(artifactpkg.ServerOptions{
		Addr:   artifactServerAddress,
		Client: mgr.GetClient(),
		Store:  cs,
	})
	if err != nil {
		setupLog.Error(err, "Failed to create artifact server")
		os.Exit(1)
	}
	if err := mgr.Add(artifactSrv); err != nil {
		setupLog.Error(err, "Failed to add artifact server")
		os.Exit(1)
	}

	agentSrv, err := bootletagentserver.New(bootletagentserver.Options{
		Listener:      nil,
		Addr:          bootletAgentServerAddress,
		Authenticator: bootletagentserver.DefaultAuthenticator(agent.NewVerifier(privateKey.Public().(ed25519.PublicKey))),
		Logger:        mgr.GetLogger().WithName("bootlet").WithName("server"),
		Store:         store.NewMemory(),
	})
	if err != nil {
		setupLog.Error(err, "Failed to create agent server")
		os.Exit(1)
	}
	if err := mgr.Add(agentSrv); err != nil {
		setupLog.Error(err, "Failed to add agent server")
		os.Exit(1)
	}

	if !skipMigrations {
		migrator := migrationutils.NewMigrator()
		if err := mgr.Add(migrator); err != nil {
			setupLog.Error(err, "Failed to add migrator to manager")
			os.Exit(1)
		}
		mgr = migrationutils.WrapManager(migrator, mgr)
	}

	if err = (&controller.ServerReconciler{
		Client:                  mgr.GetClient(),
		APIReader:               mgr.GetAPIReader(),
		Scheme:                  mgr.GetScheme(),
		Recorder:                mgr.GetEventRecorder("server-controller"),
		AbsenceCache:            lru.New(1024),
		MaxConcurrentReconciles: serverMaxConcurrentReconciles,
		PowerControl:            drv.Power,
		PowerInspector:          drv.Power,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "server")
		os.Exit(1)
	}
	if err = (&controller.ServerClaimReconciler{
		Client:                  mgr.GetClient(),
		Scheme:                  mgr.GetScheme(),
		MaxConcurrentReconciles: serverClaimMaxConcurrentReconciles,
		RepositoryProvider:      repoProvider,
		ImageResolver:           image.DefaultResolver,
		PowerControl:            claimPowerCtrl,
		DirectDeployer:          directDeployer,
		DiskDeployer:            diskDeployer,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "serverclaim")
		os.Exit(1)
	}
	if err = (&controller.ServerClaimSchedulerReconciler{
		Client:        mgr.GetClient(),
		EventRecorder: mgr.GetEventRecorder("server-claim-scheduler"),
		APIReader:     mgr.GetAPIReader(),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "serverclaimscheduler")
		os.Exit(1)
	}
	if err := (&controller.ServerReadinessRuleReconciler{
		Client: mgr.GetClient(),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "serverreadinessrule")
		os.Exit(1)
	}
	if err := (&controller.ServerReadinessRuleServerReconciler{
		Client: mgr.GetClient(),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "serverreadinessruleserver")
		os.Exit(1)
	}
	if err := (&controller.ArtifactReconciler{
		Client:   mgr.GetClient(),
		Content:  cs,
		Scheme:   mgr.GetScheme(),
		Builders: artifactBuilders,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "artifact")
		os.Exit(1)
	}
	if err := (&controller.GlobalExposureReconciler{
		Client:  mgr.GetClient(),
		Scheme:  mgr.GetScheme(),
		BaseURL: baseURL,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "Failed to create controller", "controller", "globalexposure")
		os.Exit(1)
	}
	// +kubebuilder:scaffold:builder

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "Failed to set up ready check")
		os.Exit(1)
	}
	if os.Getenv("ENABLE_WEBHOOKS") != "false" {
		if err := mgr.AddReadyzCheck("webhook", mgr.GetWebhookServer().StartedChecker()); err != nil {
			setupLog.Error(err, "Failed to set up webhook ready check")
			os.Exit(1)
		}
	}

	ctx := ctrl.SetupSignalHandler()
	if err := controller.RegisterIndexFields(ctx, mgr.GetFieldIndexer()); err != nil {
		setupLog.Error(err, "unable to register field indexers")
		os.Exit(1)
	}

	setupLog.Info("Starting manager")
	if err := mgr.Start(ctx); err != nil {
		setupLog.Error(err, "Failed to run manager")
		os.Exit(1)
	}
}
