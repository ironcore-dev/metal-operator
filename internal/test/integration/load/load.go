// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package load

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"golang.org/x/sync/errgroup"
)

func UserDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		dir := os.Getenv("LocalAppData")
		if dir == "" {
			return "", fmt.Errorf("%%LocalAppData%% is not defined")
		}
		return dir, nil

	case "darwin":
		home := os.Getenv("HOME")
		if home == "" {
			return "", fmt.Errorf("$HOME is not defined")
		}
		return filepath.Join(home, "Library", "Application Support"), nil

	default:
		dir := os.Getenv("XDG_DATA_HOME")
		if dir != "" {
			return dir, nil
		}

		home := os.Getenv("HOME")
		if home == "" {
			return "", fmt.Errorf("neither $XDG_DATA_HOME nor $HOME are defined")
		}
		return filepath.Join(home, ".local", "share"), nil
	}
}

type Config struct {
	IPXEVersion   string `json:"ipxeVersion"`
	AlpineVersion string `json:"alpineVersion"`
	LimineVersion string `json:"limineVersion"`
	CirrOSVersion string `json:"cirrOSVersion"`
}

func ConfigName(cfg Config) string {
	h := sha256.New()

	for i, part := range []string{
		cfg.IPXEVersion,
		cfg.AlpineVersion,
		cfg.LimineVersion,
		cfg.CirrOSVersion,
	} {
		if i > 0 {
			h.Write([]byte("::"))
		}
		h.Write([]byte(part))
	}

	return fmt.Sprintf("%x", h.Sum(nil))
}

func SetConfigDefaults(cfg *Config) {
	cfg.IPXEVersion = cmp.Or(cfg.IPXEVersion, IPXEVersion)
	cfg.AlpineVersion = cmp.Or(cfg.AlpineVersion, AlpineVersion)
	cfg.LimineVersion = cmp.Or(cfg.LimineVersion, LimineVersion)
	cfg.CirrOSVersion = cmp.Or(cfg.CirrOSVersion, CirrOSVersion)
}

func DefaultConfig() Config {
	var cfg Config
	SetConfigDefaults(&cfg)
	return cfg
}

func Load(ctx context.Context, binDir string, cfg Config) (string, error) {
	SetConfigDefaults(&cfg)

	if binDir == "" {
		dataDir, err := UserDataDir()
		if err != nil {
			return "", fmt.Errorf("getting user data dir: %w", err)
		}

		binDir = filepath.Join(dataDir, "metal-integration")
	}

	dir := filepath.Join(binDir, "metal-integration", ConfigName(cfg))
	configPath := filepath.Join(dir, "config.json")
	data, err := os.ReadFile(configPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("reading config: %w", err)
	}
	if err == nil {
		existing := Config{}
		if err := json.Unmarshal(data, &existing); err != nil {
			return "", fmt.Errorf("parsing existing config: %w", err)
		}
		if cfg != existing {
			return "", fmt.Errorf("collision: invalid config at %s: expected %v, got %v", configPath, cfg, existing)
		}
		return dir, nil
	}

	tmpDir, err := os.MkdirTemp("", "metal-integration-")
	if err != nil {
		return "", fmt.Errorf("creating temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if err := loadInto(ctx, tmpDir, cfg); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dir), os.ModePerm); err != nil {
		return "", fmt.Errorf("creating parent dir: %w", err)
	}
	if err := os.Rename(tmpDir, dir); err != nil {
		return "", fmt.Errorf("renaming temp dir: %w", err)
	}
	return dir, nil
}

func loadInto(ctx context.Context, dir string, cfg Config) error {
	grp, grpCtx := errgroup.WithContext(ctx)
	grp.Go(func() error {
		return loadIPXEEFI(grpCtx, dir, cfg.IPXEVersion)
	})
	grp.Go(func() error {
		return loadStub(grpCtx, dir, cfg.AlpineVersion)
	})
	grp.Go(func() error {
		return loadLimine(grpCtx, dir, cfg.LimineVersion)
	})
	grp.Go(func() error {
		return loadCirrOS(grpCtx, dir, cfg.CirrOSVersion)
	})
	if err := grp.Wait(); err != nil {
		return err
	}

	data, err := json.Marshal(&cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "config.json"), data, os.ModePerm)
}

const (
	IPXEVersion   = "2.0.0"
	AlpineVersion = "3.23"
	LimineVersion = "12.12.0"
	CirrOSVersion = "0.6.3"
)

func loadIPXEEFI(ctx context.Context, dir string, ipxeVersion string) error {
	arch := map[string]string{"amd64": "x86_64", "arm64": "arm64"}[runtime.GOARCH]
	if arch == "" {
		return fmt.Errorf("unsupported architecture %s", runtime.GOARCH)
	}

	target := fmt.Sprintf("https://github.com/ipxe/ipxe/releases/download/v%s/ipxeboot.tar.gz", ipxeVersion)
	return loadArchive(ctx, dir, target, map[string]string{
		fmt.Sprintf("ipxeboot/%s/ipxe.efi", arch): "ipxe.efi",
	})
}

func loadStub(ctx context.Context, dir string, alpineVersion string) error {
	var apkArch, efiArch string
	switch runtime.GOARCH {
	case "amd64":
		apkArch, efiArch = "x86_64", "x64"
	case "arm64":
		apkArch, efiArch = "aarch64", "aa64"
	default:
		return fmt.Errorf("unsupported architecture %s", runtime.GOARCH)
	}

	baseURL := fmt.Sprintf("https://dl-cdn.alpinelinux.org/alpine/v%s/main/%s", alpineVersion, apkArch)
	return loadArchive(ctx, dir, baseURL+"/systemd-efistub-258.3-r0.apk", map[string]string{
		fmt.Sprintf("usr/lib/systemd/boot/efi/linux%s.efi.stub", efiArch): "stub",
	})
}

func loadLimine(ctx context.Context, dir string, limineVersion string) error {
	target := fmt.Sprintf("https://github.com/limine-bootloader/limine/releases/download/v%s/limine-binary.tar.gz", limineVersion)
	return loadArchive(ctx, dir, target, map[string]string{
		"limine-binary/limine-bios.sys":    "limine-bios.sys",
		"limine-binary/limine-bios-cd.bin": "limine-bios-cd.bin",
	})
}

func loadCirrOS(ctx context.Context, dir string, cirrOSVersion string) error {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if arch == "" {
		return fmt.Errorf("unsupported architecture %s", runtime.GOARCH)
	}

	url := fmt.Sprintf("https://download.cirros-cloud.net/%[1]s/cirros-%[1]s-%[2]s-disk.img", cirrOSVersion, arch)
	return loadFile(ctx, dir, url, "cirros.qcow2")
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request for %s: %w", url, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("downloading %s: %s", url, resp.Status)
	}
	return resp, nil
}

func writeFile(path string, r io.Reader) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	_, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("writing %s: %w", path, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("closing %s: %w", path, closeErr)
	}
	return nil
}

func loadFile(ctx context.Context, dir, url, name string) error {
	resp, err := get(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	return writeFile(filepath.Join(dir, name), resp.Body)
}

func readArchive(ctx context.Context, url string, read func(*tar.Reader) error) error {
	resp, err := get(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return fmt.Errorf("decompressing %s: %w", url, err)
	}
	defer func() { _ = gz.Close() }()
	return read(tar.NewReader(gz))
}

func loadArchive(ctx context.Context, dir, url string, files map[string]string) error {
	return readArchive(ctx, url, func(tr *tar.Reader) error {
		for len(files) > 0 {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			dst, ok := files[hdr.Name]
			if !ok {
				continue
			}
			if err := writeFile(filepath.Join(dir, dst), tr); err != nil {
				return err
			}
			delete(files, hdr.Name)
		}
		for name := range files {
			return fmt.Errorf("%s not found in %s", name, url)
		}
		return nil
	})
}
