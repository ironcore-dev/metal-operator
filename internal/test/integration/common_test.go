// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package integration_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/ironcore-dev/metal-operator/api/v1alpha1"
	"github.com/ironcore-dev/metal-operator/internal/test/hypervisor"
	"github.com/ironcore-dev/metal-operator/internal/test/hypervisor/driver/qemu"
	redfishsvc "github.com/ironcore-dev/metal-operator/internal/test/redfish/service"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func SysDescription(sys *redfishsvc.System, message string) func() string {
	return func() string {
		ctx := GinkgoT().Context()

		var sb strings.Builder
		sb.WriteString(message)

		serialLog, err := sys.Machine.SerialLog(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(&sb, "\nError getting serial logs:\n\t%v", err)
		} else {
			_, _ = fmt.Fprintf(&sb, "\nSerial Logs:\n\t%s", serialLog)
		}

		state, err := sys.Status(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(&sb, "\nError getting machine status:\n\t%v", err)
		} else {
			_, _ = fmt.Fprintf(&sb, "\nMachine status:\n\t%#v", state)
		}

		return sb.String()
	}
}

func DefaultSystemConfig() redfishsvc.SystemConfig {
	return redfishsvc.SystemConfig{
		Disks: []hypervisor.DiskConfig{
			{Name: "Disk 1", SizeMB: 20 * 1024},
		},
		DiscDrives: []hypervisor.DiscDriveConfig{
			{Name: "CD 1"},
		},
		USBDrives: []hypervisor.USBDriveConfig{
			{Name: "USB 1"},
		},
	}
}

func SetIPXEScript(cfg *redfishsvc.SystemConfig, ipxeScript []byte) {
	GinkgoHelper()

	tftpDir := GinkgoT().TempDir()
	Expect(copyFile(intCfg.IPXEEFI, filepath.Join(tftpDir, "ipxe.efi"))).To(Succeed())
	Expect(os.WriteFile(filepath.Join(tftpDir, "autoexec.ipxe"), ipxeScript, os.ModePerm)).To(Succeed())

	cfg.TFTPDir = tftpDir
	cfg.BootFile = "ipxe.efi"
}

const autoExecIPXEScript = `#!ipxe

set ipxe-svc %s

set base-url ${ipxe-svc}/gl
chain --replace --autofree ${base-url}/${uuid}/
`

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return nil
}

func DefaultServerSpec() v1alpha1.ServerSpec {
	return v1alpha1.ServerSpec{
		Architecture: runtime.GOARCH,
		SupportedBootModes: []v1alpha1.BootMode{
			v1alpha1.BootModeISO,
			v1alpha1.BootModeEFI,
		},
		BMC: &v1alpha1.BMCAccess{
			Redfish: &v1alpha1.BMCRedfish{
				Address: redfishSrv.HTTPTestServer.URL,
			},
		},
	}
}

func CreateSystemAndServer(
	ctx SpecContext,
	systemConfig redfishsvc.SystemConfig,
	serverSpec v1alpha1.ServerSpec,
) (*redfishsvc.System, *v1alpha1.Server) {
	GinkgoHelper()

	By("creating a redfish system")
	var err error
	system, err := redfishSrv.CreateSystem(ctx, systemConfig)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(redfishSrv.DeleteSystem, system.ID())

	By("creating a server")
	serverSpec.SystemUUID = system.ID()
	server := &v1alpha1.Server{
		GenerateName: "server-",
		Spec:         serverSpec,
	}
	Expect(k8sClient.Create(ctx, server)).To(Succeed())
	DeferCleanup(DeleteObject(server))
	return system, server
}

type bootCallbackServer struct {
	bootedOnce sync.Once
	booted     chan struct{}
	srv        *httptest.Server
}

func (s *bootCallbackServer) Booted() <-chan struct{} {
	return s.booted
}

func (s *bootCallbackServer) URL() string {
	_, port, _ := net.SplitHostPort(s.srv.Listener.Addr().String())
	return fmt.Sprintf("http://%s:%s", qemu.HostAlias, port)
}

func startBootCallbackServer() *bootCallbackServer {
	GinkgoHelper()
	s := &bootCallbackServer{
		booted: make(chan struct{}),
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		s.bootedOnce.Do(func() { close(s.booted) })
	})

	s.srv = httptest.NewServer(handler)
	DeferCleanup(s.srv.Close)
	return s
}
