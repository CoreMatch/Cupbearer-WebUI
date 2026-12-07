// Package manifests 解析服务部署清单（deploy-manifest v1）与实例清单
// （instance manifest v1，结构契约见 MC-Contract 的 cupbearer-instance-v1.schema.json）。
//
// 规格依据 knowledge/0009-armorial-first-run.md：
//   - §Service selection：目录名不携带身份，身份/版本/依赖/命名监听器/SDK 事实
//     一律来自服务生产者的部署清单；
//   - §Import, adoption and restore：根清单为每个服务只需一个 path，服务身份
//     从该 path 下的 deploy-manifest.yaml 读取；
//   - §Ports, domains and serving the WebUI：端口以命名监听器呈现。
package manifests

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"
)

// ServiceManifest 是服务部署清单（deploy-manifest v1）的解析结果。
type ServiceManifest struct {
	ManifestVersion int    `yaml:"manifest_version"`
	Kind            string `yaml:"kind"`
	Project         string `yaml:"project"`
	DisplayName     string `yaml:"display_name"`
	ServiceVersion  string `yaml:"service_version"`

	Ports     []Port     `yaml:"ports"`
	DependsOn []DependOn `yaml:"depends_on"`
	DataDirs  []string   `yaml:"data_dirs"`
	Config    []Config   `yaml:"config"`
	External  []External `yaml:"external"`

	// StaticAssets 是声明的静态资源目录（静态站点）。
	StaticAssets string `yaml:"static_assets"`

	// SDKIdentity 是 facts.webui_sdk 声明的 SDK 身份（若存在）。
	SDKIdentity string
	// SDKDeclared 标记清单是否显式声明了 SDK 能力事实。
	SDKDeclared bool

	// Path 是该清单所在路径。
	Path string
}

// Port 是命名监听器声明。
type Port struct {
	Name string `yaml:"name"`
	Port int    `yaml:"port"`
	// Exposure 是暴露面（loopback / public 等）。
	Exposure string `yaml:"exposure"`
}

// DependOn 是依赖声明。
type DependOn struct {
	Project string `yaml:"project"`
	Kind    string `yaml:"kind"`
}

// Config 是配置项声明。
type Config struct {
	Path            string `yaml:"path"`
	TemplateVersion string `yaml:"template_version"`
}

// External 是外部依赖声明（MySQL / Redis 等）。
type External struct {
	Project string `yaml:"project"`
	Kind    string `yaml:"kind"`
	// Requirement 描述连接或供应要求。
	Requirement string `yaml:"requirement"`
}

// rawServiceManifest 是 deploy-manifest v1 的线形视图。
type rawServiceManifest struct {
	ManifestVersion int    `yaml:"manifest_version"`
	Kind            string `yaml:"kind"`
	Project         string `yaml:"project"`
	DisplayName     string `yaml:"display_name"`
	ServiceVersion  string `yaml:"service_version"`
	StaticAssets    string `yaml:"static_assets"`

	Facts struct {
		Ports     []Port     `yaml:"ports"`
		DependsOn []DependOn `yaml:"depends_on"`
		DataDirs  []string   `yaml:"data_dirs"`
		Config    []Config   `yaml:"config"`
		External  []External `yaml:"external"`
		// WebuiSDK 是提议中的 SDK 能力事实（facts.webui_sdk）。
		// 上游 deploy-manifest v1 尚未提供该字段，缺失即"能力未知"，
		// 按规格必须在应用前解决，不得由浏览器端推断。
		WebuiSDK *struct {
			Identity string `yaml:"identity"`
		} `yaml:"webui_sdk"`
	} `yaml:"facts"`
}

// ParseServiceManifest 读取并解析服务部署清单。
// path 必须是开发者提供的 deploy-manifest.yaml；缺失或格式非法都返回错误。
func ParseServiceManifest(path string) (*ServiceManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read service manifest %s: %w", path, err)
	}
	var raw rawServiceManifest
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse service manifest %s: %w", path, err)
	}
	if raw.Project == "" {
		return nil, fmt.Errorf("service manifest %s: missing project", path)
	}

	out := &ServiceManifest{
		ManifestVersion: raw.ManifestVersion,
		Kind:            raw.Kind,
		Project:         raw.Project,
		DisplayName:     raw.DisplayName,
		ServiceVersion:  raw.ServiceVersion,
		Ports:           raw.Facts.Ports,
		DependsOn:       raw.Facts.DependsOn,
		DataDirs:        raw.Facts.DataDirs,
		Config:          raw.Facts.Config,
		External:        raw.Facts.External,
		StaticAssets:    raw.StaticAssets,
		Path:            path,
	}
	if raw.Facts.WebuiSDK != nil {
		out.SDKDeclared = true
		out.SDKIdentity = raw.Facts.WebuiSDK.Identity
	}
	return out, nil
}

// InstanceManifest 是实例清单（instance manifest v1）的解析结果。
type InstanceManifest struct {
	ManifestVersion int               `yaml:"manifest_version"`
	Kind            string            `yaml:"kind"`
	Supervisor      string            `yaml:"supervisor"`
	Services        []InstanceService `yaml:"services"`
	Path            string
}

// InstanceService 是实例清单中的一个服务条目。
type InstanceService struct {
	// Path 是源路径（相对实例清单解析；目录名不携带身份）。
	Path string `yaml:"path"`
	// InstallDir 是部署目标目录。
	InstallDir string `yaml:"install_dir"`
	// Ports 是命名监听器端口（name → port）。
	Ports map[string]int `yaml:"ports"`
	// PublicURL 是公开地址。
	PublicURL string `yaml:"public_url"`
	// Hosting 是托管选择（caddy / external）。
	Hosting string `yaml:"hosting"`
	// Credentials 是凭据指派。
	Credentials map[string]any `yaml:"credentials"`
	// MySQL 是该服务的数据库备份声明。
	MySQL []InstanceMySQL `yaml:"mysql"`
}

// InstanceMySQL 是一条数据库备份声明。
type InstanceMySQL struct {
	Path     string `yaml:"path"`
	Database string `yaml:"database"`
}

// ParseInstanceManifest 读取并解析实例清单。
func ParseInstanceManifest(path string) (*InstanceManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read instance manifest %s: %w", path, err)
	}
	var out InstanceManifest
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse instance manifest %s: %w", path, err)
	}
	out.Path = path
	if out.ManifestVersion != 1 {
		return nil, fmt.Errorf("instance manifest %s: unsupported manifest_version %d", path, out.ManifestVersion)
	}
	if out.Kind != "instance" {
		return nil, fmt.Errorf("instance manifest %s: unsupported kind %q", path, out.Kind)
	}
	if len(out.Services) == 0 {
		return nil, fmt.Errorf("instance manifest %s: no services", path)
	}
	return &out, nil
}

// ResolveServicePath 解析实例清单中某个服务的源路径。
// 相对路径相对实例清单所在目录解析；绝对路径原样返回（调用方负责限定在导入根内）。
func (m *InstanceManifest) ResolveServicePath(rel string) string {
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	return filepath.Clean(filepath.Join(filepath.Dir(m.Path), rel))
}

// FindService 按源路径查找实例清单中的服务条目。
func (m *InstanceManifest) FindService(path string) (InstanceService, bool) {
	want := filepath.Clean(path)
	for _, svc := range m.Services {
		if filepath.Clean(m.ResolveServicePath(svc.Path)) == want {
			return svc, true
		}
	}
	return InstanceService{}, false
}

// ServiceManifestPath 返回某服务源路径下的开发者清单位置。
func ServiceManifestPath(serviceDir string) string {
	return filepath.Join(serviceDir, "deploy-manifest.yaml")
}

// LooksLikeManifestPath 判断路径是否像清单文件（用于上传来源的判定）。
func LooksLikeManifestPath(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml")
}
