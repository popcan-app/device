package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"

	"go.yaml.in/yaml/v3"
)

type perArch struct {
	AMD64 string `yaml:"amd64"`
	ARM64 string `yaml:"arm64"`
}

type pins struct {
	Redroid struct {
		Image string `yaml:"image"`
	} `yaml:"redroid"`
	SystemImage struct {
		Release string  `yaml:"release"`
		SHA256  perArch `yaml:"sha256"`
	} `yaml:"system-image"`
	Chromium struct {
		Release       string  `yaml:"release"`
		Version       string  `yaml:"version"`
		SHA256        perArch `yaml:"sha256"`
		WebViewSHA256 perArch `yaml:"webview-sha256"`
	} `yaml:"chromium"`
	Services struct {
		Version       string  `yaml:"version"`
		Commit        string  `yaml:"commit"`
		Cert          string  `yaml:"cert-sha256"`
		GMSSHA256     perArch `yaml:"gms-sha256"`
		VendingSHA256 perArch `yaml:"vending-sha256"`
	} `yaml:"services"`
	Store struct {
		Version      string `yaml:"version"`
		Commit       string `yaml:"commit"`
		Cert         string `yaml:"cert-sha256"`
		SHA256       string `yaml:"sha256"`
		SourceSHA256 string `yaml:"source-sha256"`
	} `yaml:"store"`
	Mesa struct {
		Version string `yaml:"version"`
		SHA256  string `yaml:"sha256"`
	} `yaml:"mesa"`
}

var (
	sha256Re   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitRe   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	versionRe  = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]*$`)
	chromiumRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+){3}$`)
	releaseRe  = regexp.MustCompile(`^(v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)|[0-9]+(\.[0-9]+){3})$`)
	imageRe    = regexp.MustCompile(`^[a-z0-9.-]+(/[a-z0-9._-]+)+:[A-Za-z0-9._-]+@sha256:[0-9a-f]{64}$`)
)

func parse(data []byte) (*pins, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	var p pins
	if err := d.Decode(&p); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one YAML document")
	}
	return &p, nil
}

func (p *pins) args() ([][2]string, error) {
	sys := p.SystemImage
	out := [][2]string{
		{"REDROID_IMAGE", p.Redroid.Image},
		{"SYSTEM_IMAGE_ZIP", "x86_64-" + sys.Release + ".zip"},
		{"SYSTEM_IMAGE_SHA256", sys.SHA256.AMD64},
		{"SYSTEM_IMAGE_ZIP_ARM64", "arm64-v8a-" + sys.Release + ".zip"},
		{"SYSTEM_IMAGE_SHA256_ARM64", sys.SHA256.ARM64},
		{"CHROMIUM_RELEASE", p.Chromium.Release},
		{"CHROMIUM_VERSION", p.Chromium.Version},
		{"CHROMIUM_SHA256_AMD64", p.Chromium.SHA256.AMD64},
		{"CHROMIUM_SHA256_ARM64", p.Chromium.SHA256.ARM64},
		{"WEBVIEW_SHA256_AMD64", p.Chromium.WebViewSHA256.AMD64},
		{"WEBVIEW_SHA256_ARM64", p.Chromium.WebViewSHA256.ARM64},
		{"SERVICES_VERSION", p.Services.Version},
		{"SERVICES_CERT_SHA256", p.Services.Cert},
		{"GMS_SHA256_AMD64", p.Services.GMSSHA256.AMD64},
		{"GMS_SHA256_ARM64", p.Services.GMSSHA256.ARM64},
		{"VENDING_SHA256_AMD64", p.Services.VendingSHA256.AMD64},
		{"VENDING_SHA256_ARM64", p.Services.VendingSHA256.ARM64},
		{"STORE_VERSION", p.Store.Version},
		{"STORE_CERT_SHA256", p.Store.Cert},
		{"STORE_SHA256", p.Store.SHA256},
		{"STORE_SOURCE_SHA256", p.Store.SourceSHA256},
		{"MESA_VERSION", p.Mesa.Version},
		{"MESA_SHA256", p.Mesa.SHA256},
	}
	checks := []struct {
		field, value string
		re           *regexp.Regexp
	}{
		{"redroid.image", p.Redroid.Image, imageRe},
		{"system-image.release", sys.Release, versionRe},
		{"system-image.sha256.amd64", sys.SHA256.AMD64, sha256Re},
		{"system-image.sha256.arm64", sys.SHA256.ARM64, sha256Re},
		{"chromium.release", p.Chromium.Release, releaseRe},
		{"chromium.version", p.Chromium.Version, chromiumRe},
		{"chromium.sha256.amd64", p.Chromium.SHA256.AMD64, sha256Re},
		{"chromium.sha256.arm64", p.Chromium.SHA256.ARM64, sha256Re},
		{"chromium.webview-sha256.amd64", p.Chromium.WebViewSHA256.AMD64, sha256Re},
		{"chromium.webview-sha256.arm64", p.Chromium.WebViewSHA256.ARM64, sha256Re},
		{"services.version", p.Services.Version, versionRe},
		{"services.commit", p.Services.Commit, commitRe},
		{"services.cert-sha256", p.Services.Cert, sha256Re},
		{"services.gms-sha256.amd64", p.Services.GMSSHA256.AMD64, sha256Re},
		{"services.gms-sha256.arm64", p.Services.GMSSHA256.ARM64, sha256Re},
		{"services.vending-sha256.amd64", p.Services.VendingSHA256.AMD64, sha256Re},
		{"services.vending-sha256.arm64", p.Services.VendingSHA256.ARM64, sha256Re},
		{"store.version", p.Store.Version, versionRe},
		{"store.commit", p.Store.Commit, commitRe},
		{"store.cert-sha256", p.Store.Cert, sha256Re},
		{"store.sha256", p.Store.SHA256, sha256Re},
		{"store.source-sha256", p.Store.SourceSHA256, sha256Re},
		{"mesa.version", p.Mesa.Version, versionRe},
		{"mesa.sha256", p.Mesa.SHA256, sha256Re},
	}
	var errs []error
	for _, c := range checks {
		if !c.re.MatchString(c.value) {
			errs = append(errs, fmt.Errorf("%s: %q does not match %s", c.field, c.value, c.re))
		}
	}
	if chromiumRe.MatchString(p.Chromium.Release) && p.Chromium.Release != p.Chromium.Version {
		errs = append(errs, fmt.Errorf("chromium.release: legacy tag %q differs from chromium.version %q", p.Chromium.Release, p.Chromium.Version))
	}
	return out, errors.Join(errs...)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: pins versions/<android>.yaml")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1])
	if err == nil {
		var p *pins
		if p, err = parse(data); err == nil {
			var args [][2]string
			if args, err = p.args(); err == nil {
				for _, a := range args {
					fmt.Printf("%s=%s\n", a[0], a[1])
				}
				return
			}
		}
	}
	fmt.Fprintf(os.Stderr, "pins: %s: %v\n", os.Args[1], err)
	os.Exit(1)
}
