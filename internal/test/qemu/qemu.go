// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package qemu

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	rawqmp "github.com/digitalocean/go-qemu/qmp"
	"github.com/go-logr/logr"
	"github.com/google/uuid"
	"github.com/ironcore-dev/metal-operator/internal/test/qemu/cmdline"
	"github.com/ironcore-dev/metal-operator/internal/test/qemu/node"
	"github.com/ironcore-dev/metal-operator/internal/test/qemu/qmp"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

type loggerWriter struct {
	logger logr.Logger
}

func (w *loggerWriter) Write(p []byte) (n int, err error) {
	p = bytes.TrimSuffix(p, []byte{'\n'})
	w.logger.Info(string(p))
	return len(p), nil
}

type Machine struct {
	// Type is the machine type to use.
	Type string

	// Accelerator is the accelerator to use.
	Accelerator string
}

// SMP stands for symmetric multiprocessing.
// It allows to simulate or pass through multiple processor cores.
type SMP struct {
	CPUs    int
	MaxCPUs int
	Cores   int
}

type Memory struct {
	// Size is the size in megabytes if specified without suffix. A 'G' or 'M' suffix can indicate
	// a gigabyte or megabyte value.
	Size string // TODO: Replace by fail-safe type.
}

type Config struct {
	UUID         string
	Architecture string
	Machine      Machine
	CPUModel     string
	Memory       Memory
	SMP          SMP
}

func consoleFile(dir string) string {
	return filepath.Join(dir, "console.log")
}

type QEMU struct {
	dir  string
	cmd  *exec.Cmd
	done <-chan struct{}

	mon         *rawqmp.SocketMonitor
	qmpExecutor qmp.Executor
}

func tryConnect(ctx context.Context, addr string) (*rawqmp.SocketMonitor, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}

	connect := func() (*rawqmp.SocketMonitor, error) {
		mon, err := rawqmp.NewSocketMonitor("unix", addr, 2*time.Second)
		if err != nil {
			return nil, err
		}

		if err := mon.Connect(); err != nil {
			_ = mon.Disconnect()
			return nil, err
		}
		return mon, nil
	}

	delay := 50 * time.Millisecond
	const maxDelay = 500 * time.Millisecond

	for {
		mon, err := connect()
		if err == nil {
			return mon, nil
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("connecting to qmp at %s: %w (last error: %v)", addr, ctx.Err(), err)
		case <-time.After(delay):
			delay = min(delay*2, maxDelay)
		}
	}
}

// archPreset bundles the per-architecture QEMU defaults.
type archPreset struct {
	binary            string // qemu-system-<binary>
	machine           string
	emulatedCPU       string // CPU model when not using a hardware accelerator
	firmwareCodeNames []string
	firmwareVarsNames []string
}

var archPresetByArch = map[string]archPreset{ // keyed by GOARCH
	"amd64": {
		binary:            "x86_64",
		machine:           "q35",
		emulatedCPU:       "qemu64",
		firmwareCodeNames: []string{"edk2-x86_64-code.fd", "OVMF_CODE.fd", "OVMF_CODE_4M.fd"},
		firmwareVarsNames: []string{"edk2-x86_64-vars.fd", "edk2-i386-vars.fd", "OVMF_VARS.fd", "OVMF_VARS_4M.fd"},
	},
	"arm64": {
		binary:            "aarch64",
		machine:           "virt",
		emulatedCPU:       "cortex-a72",
		firmwareCodeNames: []string{"edk2-aarch64-code.fd", "AAVMF_CODE.fd", "QEMU_EFI.fd"},
		firmwareVarsNames: []string{"edk2-aarch64-vars.fd", "edk2-arm-vars.fd", "AAVMF_VARS.fd"},
	},
}

// DefaultConfig returns a Config with host-sensible defaults. Adjust fields
// as needed before passing it on to Launch.
func DefaultConfig() (Config, error) {
	return defaultConfig(runtime.GOARCH)
}

func defaultConfig(goarch string) (Config, error) {
	preset, ok := archPresetByArch[goarch]
	if !ok {
		return Config{}, fmt.Errorf("unknown architecture %q", goarch)
	}

	accel := hostAccelerator(true)
	return Config{
		Architecture: goarch,
		Machine: Machine{
			Type:        preset.machine,
			Accelerator: accel,
		},
		CPUModel: defaultCPUModel(preset, true, accel),
		Memory:   Memory{Size: "2048M"},
		SMP:      SMP{Cores: 2},
	}, nil
}

// setDefaults fills unset fields of cfg with defaults, deriving coherent
// combinations (e.g. CPU model depends on the resolved accelerator).
func (cfg *Config) setDefaults() error {
	if cfg.UUID == "" {
		cfg.UUID = uuid.NewString()
	}

	if cfg.Architecture == "" {
		cfg.Architecture = runtime.GOARCH
	}

	preset, ok := archPresetByArch[cfg.Architecture]
	if !ok {
		return fmt.Errorf("unknown architecture %q", cfg.Architecture)
	}

	sameArch := cfg.Architecture == runtime.GOARCH

	if cfg.Machine.Type == "" {
		cfg.Machine.Type = preset.machine
	}

	if cfg.Machine.Accelerator == "" {
		cfg.Machine.Accelerator = hostAccelerator(sameArch)
	}

	if cfg.CPUModel == "" {
		cfg.CPUModel = defaultCPUModel(preset, sameArch, cfg.Machine.Accelerator)
	}

	if cfg.Memory.Size == "" {
		cfg.Memory.Size = "2048M"
	}

	if cfg.SMP.Cores == 0 {
		cfg.SMP.Cores = 2
	}

	return nil
}

// hostAccelerator returns the accelerator preference list for
// "-machine accel=", best first. Hardware acceleration is only an option
// when host and guest architectures match.
func hostAccelerator(sameArch bool) string {
	if !sameArch {
		return "tcg"
	}
	switch runtime.GOOS {
	case "darwin":
		return "hvf:tcg"
	case "linux":
		if _, err := os.Stat("/dev/kvm"); err == nil {
			return "kvm:tcg"
		}
	}
	return "tcg"
}

// defaultCPUModel derives the CPU model from the resolved accelerator: "host"
// requires hardware acceleration and is invalid under pure TCG.
func defaultCPUModel(preset archPreset, sameArch bool, accel string) string {
	if sameArch && accels(accel)[0] != "tcg" {
		return "host"
	}
	return preset.emulatedCPU
}

// accels splits the comma-separated accelerator preference list.
func accels(accel string) []string {
	return strings.Split(accel, ":")
}

// validate checks the config for combinations QEMU would reject.
func (cfg *Config) validate() error {
	if _, ok := archPresetByArch[cfg.Architecture]; !ok {
		return fmt.Errorf("unknown architecture %q", cfg.Architecture)
	}

	if cfg.Architecture != runtime.GOARCH && !slices.Equal(accels(cfg.Machine.Accelerator), []string{"tcg"}) {
		return fmt.Errorf("accelerator %q cannot accelerate foreign architecture %q", cfg.Machine.Accelerator, cfg.Architecture)
	}

	if cfg.CPUModel == "host" && slices.Equal(accels(cfg.Machine.Accelerator), []string{"tcg"}) {
		return fmt.Errorf("cpu model %q requires a hardware accelerator (configured: %q)", cfg.CPUModel, cfg.Machine.Accelerator)
	}
	return nil
}

type LaunchOptions struct {
	Config Config
	Frozen bool

	// Args are additional command line arguments at launch.
	Args []node.Cmdline
}

type LaunchOption func(*LaunchOptions)

func WithConfig(config Config) LaunchOption {
	return func(o *LaunchOptions) {
		o.Config = config
	}
}

func WithFrozen() LaunchOption {
	return func(o *LaunchOptions) {
		o.Frozen = true
	}
}

func WithArgs(args ...node.Cmdline) LaunchOption {
	return func(o *LaunchOptions) {
		o.Args = append(o.Args, args...)
	}
}

func Launch(ctx context.Context, opts ...LaunchOption) (res *QEMU, retErr error) {
	lOpts := &LaunchOptions{}
	for _, opt := range opts {
		opt(lOpts)
	}

	log := logf.FromContext(ctx).WithName("qemu")

	cfg := lOpts.Config

	if err := cfg.setDefaults(); err != nil {
		return nil, err
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}

	preset := archPresetByArch[cfg.Architecture]

	dir, err := os.MkdirTemp("", "qemu-instance-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if retErr != nil {
			_ = os.RemoveAll(dir)
		}
	}()

	qmpSock := filepath.Join(dir, "control.qmp")

	args := []string{
		"-uuid", cfg.UUID,
		"-machine", cfg.Machine.Type + ",accel=" + cfg.Machine.Accelerator,
		"-cpu", cfg.CPUModel,
		"-m", cfg.Memory.Size,
		"-smp", strconv.Itoa(cfg.SMP.Cores),
		"-nodefaults",
		"-display", "none",
		"-serial", "file:" + consoleFile(dir),
		"-qmp", "unix:" + qmpSock + ",server=on,wait=off",
	}

	for _, n := range lOpts.Args {
		encoded, err := cmdline.Encode(n)
		if err != nil {
			return nil, err
		}

		args = append(args, encoded...)
	}

	if lOpts.Frozen {
		args = append(args, "-S")
	}

	binary := "qemu-system-" + preset.binary
	log.V(1).Info("Executing", "binary", binary, "args", args)
	cmd := exec.Command(binary, args...)
	if !log.IsZero() {
		cmd.Stdout = &loggerWriter{log.WithName("stdout")}
		cmd.Stderr = &loggerWriter{log.WithName("stderr")}
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("launching qemu process: %w", err)
	}

	done := make(chan struct{})
	q := &QEMU{
		dir:  dir,
		cmd:  cmd,
		done: done,
	}
	go func() {
		defer close(done)
		_ = cmd.Wait()
	}()

	connectCtx, connectCancel := context.WithCancelCause(ctx)
	go func() {
		select {
		case <-connectCtx.Done():
		case <-done:
			connectCancel(fmt.Errorf("qemu process exited early"))
		}
	}()
	defer connectCancel(nil)

	mon, err := tryConnect(connectCtx, qmpSock)
	if err != nil {
		_ = cmd.Process.Kill()
		<-done
		return nil, fmt.Errorf("connecting to control socket: %w", err)
	}

	q.mon = mon
	q.qmpExecutor = qmp.NewExecutor(mon)
	return q, nil
}

func (q *QEMU) AddDevice(ctx context.Context, dev node.Device) error {
	dev.SetDriver(dev.DriverName())
	if err := q.qmpExecutor.Execute(ctx, &qmp.DeviceAdd{Device: dev}); err != nil {
		return fmt.Errorf("adding device %T: %w", dev, err)
	}
	return nil
}

func (q *QEMU) AddBlockdev(ctx context.Context, dev node.Blockdev) error {
	dev.SetDriver(dev.DriverName())
	if err := q.qmpExecutor.Execute(ctx, &qmp.BlockdevAdd{Blockdev: dev}); err != nil {
		return fmt.Errorf("adding blockdev %T: %w", dev, err)
	}
	return nil
}

func (q *QEMU) DeleteDevice(ctx context.Context, id string) error {
	return q.qmpExecutor.Execute(ctx, &qmp.DeviceDel{ID: id})
}

func (q *QEMU) DeleteBlockdev(ctx context.Context, nodeName string) error {
	return q.qmpExecutor.Execute(ctx, &qmp.BlockdevDel{NodeName: nodeName})
}

func (q *QEMU) Continue(ctx context.Context) error {
	return q.qmpExecutor.Execute(ctx, &qmp.Continue{})
}

func (q *QEMU) PowerDown(ctx context.Context) error {
	return q.qmpExecutor.Execute(ctx, &qmp.SystemPowerdown{})
}

func (q *QEMU) Reset(ctx context.Context) error {
	return q.qmpExecutor.Execute(ctx, &qmp.SystemReset{})
}

func (q *QEMU) Status(ctx context.Context) (qmp.StatusInfo, error) {
	statusInfo := qmp.StatusInfo{}
	if err := q.qmpExecutor.Query(ctx, &qmp.QueryStatus{}, &statusInfo); err != nil {
		return qmp.StatusInfo{}, err
	}
	return statusInfo, nil
}

func (q *QEMU) BlockdevChangeMedium(ctx context.Context, id, filename, format string) error {
	return q.qmpExecutor.Execute(ctx, &qmp.BlockdevChangeMedium{
		ID:       id,
		Filename: filename,
		Format:   format,
	})
}

func (q *QEMU) BlockdevRemoveMedium(ctx context.Context, id string) error {
	if err := q.qmpExecutor.Execute(ctx, &qmp.BlockdevOpenTray{ID: id, Force: true}); err != nil {
		return fmt.Errorf("opening tray: %w", err)
	}
	return q.qmpExecutor.Execute(ctx, &qmp.BlockdevRemoveMedium{
		ID: id,
	})
}

func (q *QEMU) OpenSerialLog() (io.ReadCloser, error) {
	return os.Open(consoleFile(q.dir))
}

func (q *QEMU) Done() <-chan struct{} {
	return q.done
}

func (q *QEMU) Close() error {
	if q.mon != nil {
		_ = q.mon.Disconnect()
		q.mon = nil
	}
	select {
	case <-q.done:
	default:
		_ = q.cmd.Process.Kill()
	}
	<-q.done
	_ = os.RemoveAll(q.dir)
	return nil
}
