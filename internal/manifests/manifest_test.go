package manifests

import (
	"os"
	"path/filepath"
	"testing"
)

// writeTemp 写一个临时文件并返回其路径（测试结束时自动清理）。
func writeTemp(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

const sampleServiceManifest = `
manifest_version: 1
kind: service
project: hrpauth
display_name: Armorial Core
service_version: 1.4.2
facts:
  ports:
    - name: http
      port: 2778
      exposure: loopback
    - name: metrics
      port: 2779
      exposure: loopback
  depends_on:
    - project: mysql
      kind: external
  data_dirs:
    - /srv/armorial/core/data
  config:
    - path: config.yaml
      template_version: 3
  external:
    - project: mysql
      kind: database
      requirement: "MySQL 8.0，账号 hrpa，库 hrpa"
`

func TestParseServiceManifest(t *testing.T) {
	dir := t.TempDir()
	path := writeTemp(t, dir, "deploy-manifest.yaml", sampleServiceManifest)

	m, err := ParseServiceManifest(path)
	if err != nil {
		t.Fatalf("ParseServiceManifest: %v", err)
	}
	if m.Project != "hrpauth" {
		t.Errorf("project = %q, want hrpauth", m.Project)
	}
	if m.ServiceVersion != "1.4.2" {
		t.Errorf("service_version = %q, want 1.4.2", m.ServiceVersion)
	}
	if m.DisplayName != "Armorial Core" {
		t.Errorf("display_name = %q", m.DisplayName)
	}
	if len(m.Ports) != 2 || m.Ports[0].Name != "http" || m.Ports[0].Port != 2778 {
		t.Errorf("ports = %+v", m.Ports)
	}
	if len(m.DependsOn) != 1 || m.DependsOn[0].Project != "mysql" {
		t.Errorf("depends_on = %+v", m.DependsOn)
	}
	if len(m.DataDirs) != 1 || m.DataDirs[0] != "/srv/armorial/core/data" {
		t.Errorf("data_dirs = %+v", m.DataDirs)
	}
	if len(m.Config) != 1 || m.Config[0].Path != "config.yaml" {
		t.Errorf("config = %+v", m.Config)
	}
	if len(m.External) != 1 || m.External[0].Project != "mysql" {
		t.Errorf("external = %+v", m.External)
	}
	if m.Path != path {
		t.Errorf("path = %q, want %q", m.Path, path)
	}
}

// 规格 §Service selection：SDK 能力事实缺失即"未知"，必须由清单显式声明。
func TestParseServiceManifestSDKCapability(t *testing.T) {
	dir := t.TempDir()

	declared := writeTemp(t, dir, "declared/deploy-manifest.yaml", `
manifest_version: 1
kind: service
project: skin-service
service_version: 0.2.0
facts:
  webui_sdk:
    identity: "skin-sdk@0.2.0"
`)
	m, err := ParseServiceManifest(declared)
	if err != nil {
		t.Fatalf("ParseServiceManifest: %v", err)
	}
	if !m.SDKDeclared {
		t.Error("SDKDeclared = false, want true")
	}
	if m.SDKIdentity != "skin-sdk@0.2.0" {
		t.Errorf("SDKIdentity = %q", m.SDKIdentity)
	}

	legacy := writeTemp(t, dir, "legacy/deploy-manifest.yaml", `
manifest_version: 1
kind: service
project: plain-service
service_version: 1.0.0
facts: {}
`)
	m2, err := ParseServiceManifest(legacy)
	if err != nil {
		t.Fatalf("ParseServiceManifest: %v", err)
	}
	if m2.SDKDeclared {
		t.Error("legacy manifest: SDKDeclared = true, want false (capability unknown)")
	}
	if m2.SDKIdentity != "" {
		t.Errorf("legacy manifest: SDKIdentity = %q, want empty", m2.SDKIdentity)
	}
}

func TestParseServiceManifestErrors(t *testing.T) {
	dir := t.TempDir()

	if _, err := ParseServiceManifest(filepath.Join(dir, "nope.yaml")); err == nil {
		t.Error("missing file: want error")
	}

	bad := writeTemp(t, dir, "bad.yaml", "manifest_version: 1\nkind: service\n")
	if _, err := ParseServiceManifest(bad); err == nil {
		t.Error("missing project: want error")
	}
}

const sampleInstanceManifest = `
manifest_version: 1
kind: instance
supervisor: tinyvisor
services:
  - path: auth-service
    install_dir: /srv/armorial/core
    ports: {http: 2778}
    public_url: https://auth.example.org
    hosting: caddy
    mysql:
      - path: database/hrpa.sql
        database: hrpa
  - path: frontend
    public_url: https://armorial.example.org
    hosting: external
`

func TestParseInstanceManifest(t *testing.T) {
	dir := t.TempDir()
	path := writeTemp(t, dir, "instance-manifest.yaml", sampleInstanceManifest)

	m, err := ParseInstanceManifest(path)
	if err != nil {
		t.Fatalf("ParseInstanceManifest: %v", err)
	}
	if m.ManifestVersion != 1 || m.Kind != "instance" || m.Supervisor != "tinyvisor" {
		t.Errorf("manifest header = %+v", m)
	}
	if len(m.Services) != 2 {
		t.Fatalf("services = %d, want 2", len(m.Services))
	}

	core := m.Services[0]
	if core.InstallDir != "/srv/armorial/core" {
		t.Errorf("install_dir = %q", core.InstallDir)
	}
	if core.Ports["http"] != 2778 {
		t.Errorf("ports = %+v", core.Ports)
	}
	if core.PublicURL != "https://auth.example.org" || core.Hosting != "caddy" {
		t.Errorf("public_url/hosting = %q/%q", core.PublicURL, core.Hosting)
	}
	if len(core.MySQL) != 1 || core.MySQL[0].Database != "hrpa" {
		t.Errorf("mysql = %+v", core.MySQL)
	}
}

func TestParseInstanceManifestErrors(t *testing.T) {
	dir := t.TempDir()

	badVersion := writeTemp(t, dir, "v2.yaml", "manifest_version: 2\nkind: instance\nservices:\n  - path: a\n")
	if _, err := ParseInstanceManifest(badVersion); err == nil {
		t.Error("unsupported manifest_version: want error")
	}

	badKind := writeTemp(t, dir, "kind.yaml", "manifest_version: 1\nkind: service\nservices:\n  - path: a\n")
	if _, err := ParseInstanceManifest(badKind); err == nil {
		t.Error("unsupported kind: want error")
	}

	noServices := writeTemp(t, dir, "empty.yaml", "manifest_version: 1\nkind: instance\nservices: []\n")
	if _, err := ParseInstanceManifest(noServices); err == nil {
		t.Error("no services: want error")
	}

	if _, err := ParseInstanceManifest(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Error("missing file: want error")
	}
}

// 规格 §Import：归档内路径相对实例清单解析；绝对路径原样返回。
func TestResolveServicePathAndFindService(t *testing.T) {
	dir := t.TempDir()
	path := writeTemp(t, dir, "instance-manifest.yaml", sampleInstanceManifest)
	m, err := ParseInstanceManifest(path)
	if err != nil {
		t.Fatalf("ParseInstanceManifest: %v", err)
	}

	rel := m.ResolveServicePath("auth-service")
	want := filepath.Clean(filepath.Join(dir, "auth-service"))
	if rel != want {
		t.Errorf("ResolveServicePath(rel) = %q, want %q", rel, want)
	}

	abs := filepath.Join(dir, "frontend")
	if got := m.ResolveServicePath(abs); got != abs {
		t.Errorf("ResolveServicePath(abs) = %q, want %q", got, abs)
	}

	if svc, ok := m.FindService(rel); !ok {
		t.Error("FindService: want found")
	} else if svc.InstallDir != "/srv/armorial/core" {
		t.Errorf("FindService install_dir = %q", svc.InstallDir)
	}

	if _, ok := m.FindService(filepath.Join(dir, "nowhere")); ok {
		t.Error("FindService: want not found")
	}
}

func TestServiceManifestPathAndLooksLikeManifestPath(t *testing.T) {
	if got := ServiceManifestPath("/srv/app"); got != filepath.Join("/srv/app", "deploy-manifest.yaml") {
		t.Errorf("ServiceManifestPath = %q", got)
	}

	for _, name := range []string{"a.yaml", "a.YML", "instance-manifest.Yaml"} {
		if !LooksLikeManifestPath(name) {
			t.Errorf("LooksLikeManifestPath(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"a.zip", "a.tar.gz", "a.json"} {
		if LooksLikeManifestPath(name) {
			t.Errorf("LooksLikeManifestPath(%q) = true, want false", name)
		}
	}
}
