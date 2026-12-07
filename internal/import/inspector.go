// Package importer 实现开荒导入的"四来源 → 统一检视器 → 预览"后端检视部分。
//
// 规格依据 knowledge/0009-armorial-first-run.md §Import, adoption and restore：
//   - 四种显式输入（服务器端清单路径 / 上传清单 / 服务器端归档路径 / 上传归档）
//     喂同一个检视器，相同内容必须得到相同清单（摘要相同、清单相同）；
//   - 服务器端路径必须落在配置的导入根内（cfg.Server.ImportRoots）；
//   - 归档按数据检视：拒绝穿越、绝对路径、逃逸符号链接、超限展开、条目数超限、
//     校验和不符；
//   - 预览期零副作用：不写库、不启动服务、不生成凭据、不写目标目录；
//     除上传暂存外不在磁盘产生任何文件；
//   - 服务身份来自源路径下的 deploy-manifest.yaml，目录名不携带身份。
//
// 说明：目录名 internal/import 的包名取 importer（import 是 Go 关键字，不能作包名）。
package importer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"Cupbearer-WebUI/internal/manifests"
	"Cupbearer-WebUI/internal/models"
	"github.com/goccy/go-yaml"
)

const (
	// DefaultMaxBytes 是单次导入允许展开的最大字节数（cfg.Server.ImportMaxBytes 为 0 时）。
	DefaultMaxBytes int64 = 512 << 20
	// DefaultMaxEntries 是归档条目数上限。
	DefaultMaxEntries = 10000
	// DefaultStagingDir 是上传暂存默认目录（cfg.State.ImportStagingDir 为空时）。
	DefaultStagingDir = "./data/import-staging"
)

const (
	// statusBadRequest / statusForbidden 是检视拒绝时建议的 HTTP 状态码。
	statusBadRequest = 400
	statusForbidden  = 403
)

// RejectError 表示输入被拒绝（非法/越权/不安全）。
// 调用方按 Status 决定 HTTP 状态码，并把 Errors 原样回给操作员。
type RejectError struct {
	// Status 是建议的 HTTP 状态码。
	Status int
	// Reason 是拒绝原因。
	Reason string
}

func (e *RejectError) Error() string { return e.Reason }

// Options 是检视器配置（来自 models.Config）。
type Options struct {
	// ImportRoots 是服务器端来源允许的导入根；为空 = 禁止服务器端来源。
	ImportRoots []string
	// MaxBytes 是单次导入允许展开的最大字节数；0 = DefaultMaxBytes。
	MaxBytes int64
	// MaxEntries 是归档条目数上限；0 = DefaultMaxEntries。
	MaxEntries int
	// StagingDir 是上传暂存目录；空 = DefaultStagingDir。
	StagingDir string
}

func (o Options) maxBytes() int64 {
	if o.MaxBytes > 0 {
		return o.MaxBytes
	}
	return DefaultMaxBytes
}

func (o Options) maxEntries() int {
	if o.MaxEntries > 0 {
		return o.MaxEntries
	}
	return DefaultMaxEntries
}

func (o Options) stagingDir() string {
	if strings.TrimSpace(o.StagingDir) == "" {
		return DefaultStagingDir
	}
	return o.StagingDir
}

// Inspector 是统一检视器：四种来源都走这里，保证相同内容得到相同清单。
type Inspector struct {
	opts  Options
	roots []string
}

// NewInspector 构造检视器。
func NewInspector(opts Options) *Inspector {
	return &Inspector{opts: opts, roots: resolveRoots(opts.ImportRoots)}
}

// newInventory 构造空清单（切片非空，序列化成 [] 而不是 null）。
func newInventory(kind models.ImportSourceKind) *models.ImportInventory {
	return &models.ImportInventory{
		SourceKind: kind,
		Services:   []models.ImportService{},
		Backups:    []models.ImportBackup{},
	}
}

// Inspect 检视一个导入来源，返回统一清单。
// 拒绝时返回的清单仍然带有 Errors（列出具体被拒原因），err 为 *RejectError。
func (ins *Inspector) Inspect(src models.ImportSource) (*models.ImportInventory, error) {
	inv := newInventory(src.Kind)
	switch src.Kind {
	case models.SourceServerManifest:
		return ins.inspectServerManifest(inv, src)
	case models.SourceServerArchive:
		return ins.inspectServerArchive(inv, src)
	case models.SourceUploadedManifest:
		return ins.inspectUploadedManifest(inv, src)
	case models.SourceUploadedArchive:
		return ins.inspectUploadedArchive(inv, src)
	default:
		return ins.reject(inv, fmt.Errorf("unsupported import source kind %q", src.Kind))
	}
}

// inspectServerManifest 处理"服务器端清单路径"。
func (ins *Inspector) inspectServerManifest(inv *models.ImportInventory, src models.ImportSource) (*models.ImportInventory, error) {
	resolved, err := resolveServerPath(ins.opts.ImportRoots, src.Path)
	if err != nil {
		return ins.reject(inv, err)
	}
	b := newDirBundle(filepath.Dir(resolved), ins.roots)
	return ins.inspect(inv, b, filepath.Base(resolved), "")
}

// inspectServerArchive 处理"服务器端归档路径"。
func (ins *Inspector) inspectServerArchive(inv *models.ImportInventory, src models.ImportSource) (*models.ImportInventory, error) {
	resolved, err := resolveServerPath(ins.opts.ImportRoots, src.Path)
	if err != nil {
		return ins.reject(inv, err)
	}
	archive, err := openZipBundle(resolved, ins.opts.maxBytes(), ins.opts.maxEntries())
	if err != nil {
		return ins.reject(inv, err)
	}
	defer archive.Close()
	manifestRel, baseDir, err := findArchiveManifest(archive)
	if err != nil {
		return ins.reject(inv, err)
	}
	return ins.inspect(inv, archive, manifestRel, baseDir)
}

// inspectUploadedManifest 处理"上传清单"。
func (ins *Inspector) inspectUploadedManifest(inv *models.ImportInventory, src models.ImportSource) (*models.ImportInventory, error) {
	upload, err := NewStaging(ins.opts.stagingDir()).Resolve(src.UploadID)
	if err != nil {
		return ins.reject(inv, err)
	}
	if upload.Kind != uploadKindManifest {
		return ins.reject(inv, fmt.Errorf("upload %s is a %s, not an uploaded manifest", src.UploadID, upload.Kind))
	}
	b := newFileBundle(upload.Path, upload.Name)
	return ins.inspect(inv, b, upload.Name, "")
}

// inspectUploadedArchive 处理"上传归档"。
func (ins *Inspector) inspectUploadedArchive(inv *models.ImportInventory, src models.ImportSource) (*models.ImportInventory, error) {
	upload, err := NewStaging(ins.opts.stagingDir()).Resolve(src.UploadID)
	if err != nil {
		return ins.reject(inv, err)
	}
	if upload.Kind != uploadKindArchive {
		return ins.reject(inv, fmt.Errorf("upload %s is a %s, not an uploaded archive", src.UploadID, upload.Kind))
	}
	archive, err := openZipBundle(upload.Path, ins.opts.maxBytes(), ins.opts.maxEntries())
	if err != nil {
		return ins.reject(inv, err)
	}
	defer archive.Close()
	manifestRel, baseDir, err := findArchiveManifest(archive)
	if err != nil {
		return ins.reject(inv, err)
	}
	return ins.inspect(inv, archive, manifestRel, baseDir)
}

// bundle 是被检视内容的只读抽象。
// 目录包、归档包、单文件包实现同一套语义：两种传输因此喂同一个检视器，
// 相同内容得到相同清单。
type bundle interface {
	// Kind 返回包种类描述。
	Kind() string
	// Root 返回包根描述。
	Root() string
	// PhysicalPath 返回条目在磁盘上的真实路径（归档包返回空串）。
	PhysicalPath(rel string) string
	// Resolve 把清单声明的路径解析为包内相对路径；越界返回 false。
	Resolve(baseDir, declared string) (string, bool)
	// Read 读取包内文件内容。
	Read(rel string) ([]byte, error)
	// Stat 返回条目信息。
	Stat(rel string) bundleStat
	// List 返回目录下直接子项。
	List(prefix string) []bundleEntry
}

// bundleEntry 是包内的一个直接子项。
type bundleEntry struct {
	Name  string
	IsDir bool
}

// bundleStat 是包内条目的状态。
type bundleStat struct {
	Exists bool
	IsDir  bool
	Size   int64
}

// serviceSource 是一个服务条目在包内的定位结果。
type serviceSource struct {
	// Declared 是清单声明的源路径。
	Declared string
	// Resolved 是包内解析后的服务目录。
	Resolved string
	// ManifestRel 是开发者清单在包内的相对路径。
	ManifestRel string
}

// contentRecord 是参与摘要计算的一条内容记录。
type contentRecord struct {
	Label  string
	Digest string
	Size   int64
}

// inspect 执行只读检视：解析清单、收集服务与备份项、校验内容摘要。
// 全程不写库、不启动服务、不生成凭据、不写目标目录。
func (ins *Inspector) inspect(inv *models.ImportInventory, b bundle, manifestRel, baseDir string) (*models.ImportInventory, error) {
	records := []contentRecord{}

	data, err := b.Read(manifestRel)
	if err != nil {
		return ins.reject(inv, fmt.Errorf("read manifest %s: %w", manifestRel, err))
	}
	records = append(records, contentRecord{Label: "manifest:" + manifestRel, Digest: sha256hex(data), Size: int64(len(data))})

	instance, service, err := readManifest(b, manifestRel, data)
	if err != nil {
		return ins.reject(inv, err)
	}

	projects := map[string]string{}
	destinations := map[string]string{}
	switch {
	case instance != nil:
		inv.ManifestVersion = instance.ManifestVersion
		inv.Kind = instance.Kind
		inv.Supervisor = instance.Supervisor
		for i := range instance.Services {
			svc := &instance.Services[i]
			resolved, ok := b.Resolve(baseDir, svc.Path)
			if !ok {
				inv.Errors = append(inv.Errors, fmt.Sprintf("service %q: source path %q is not addressable inside the import package", svc.Path, svc.Path))
				continue
			}
			if resolved == "" {
				resolved = "."
			}
			ins.collectService(inv, b, svc, serviceSource{
				Declared:    svc.Path,
				Resolved:    resolved,
				ManifestRel: slashJoin(resolved, "deploy-manifest.yaml"),
			}, baseDir, &records, projects, destinations)
		}
	case service != nil:
		inv.ManifestVersion = service.ManifestVersion
		inv.Kind = service.Kind
		// 单独的开发者清单同样可以进入同一流程（规格：lone service manifest）。
		serviceDir := dirOf(manifestRel)
		resolved := serviceDir
		if resolved == "" {
			resolved = "."
		}
		ins.collectService(inv, b, &manifests.InstanceService{Path: serviceDir}, serviceSource{
			Declared:    serviceDir,
			Resolved:    resolved,
			ManifestRel: manifestRel,
		}, baseDir, &records, projects, destinations)
	}

	ins.verifyChecksums(inv, b, baseDir, &records)

	inv.Digest = digestOf(records)
	if len(inv.Errors) > 0 {
		return inv, &RejectError{
			Status: statusBadRequest,
			Reason: "import source rejected: " + strings.Join(inv.Errors, "; "),
		}
	}
	return inv, nil
}

// collectService 检视一个服务条目：身份取自源路径下的 deploy-manifest.yaml。
//
// 规则 E：目录名不携带身份；清单缺失 → Errors 并指出具体路径；
// 两个路径解析出同一 project → Errors 指出冲突路径。
func (ins *Inspector) collectService(
	inv *models.ImportInventory,
	b bundle,
	svc *manifests.InstanceService,
	source serviceSource,
	baseDir string,
	records *[]contentRecord,
	projects map[string]string,
	destinations map[string]string,
) {
	// 服务目录既是清单声明的源路径，也是产物路径的解析基准。
	serviceDir := source.Resolved
	manifestRel := source.ManifestRel

	if st := b.Stat(manifestRel); !st.Exists {
		inv.Errors = append(inv.Errors, fmt.Sprintf("service %q: missing developer manifest %s", svc.Path, manifestRel))
		return
	}
	data, err := b.Read(manifestRel)
	if err != nil {
		inv.Errors = append(inv.Errors, fmt.Sprintf("service %q: read developer manifest %s: %v", svc.Path, manifestRel, err))
		return
	}
	var sm *manifests.ServiceManifest
	if physical := b.PhysicalPath(manifestRel); physical != "" {
		sm, err = manifests.ParseServiceManifest(physical)
	} else {
		sm, err = parseServiceManifestBytes(data, manifestRel)
	}
	if err != nil {
		inv.Errors = append(inv.Errors, fmt.Sprintf("service %q: %v", svc.Path, err))
		return
	}
	*records = append(*records, contentRecord{Label: "service:" + manifestRel, Digest: sha256hex(data), Size: int64(len(data))})

	// 身份唯一性：两个路径解析出同一 project 即冲突（规则 E）。
	if prev, dup := projects[sm.Project]; dup {
		inv.Errors = append(inv.Errors, fmt.Sprintf("duplicate project %q resolved from %s and %s", sm.Project, prev, manifestRel))
	} else {
		projects[sm.Project] = manifestRel
	}

	// 目标目录唯一性（规格：duplicate destinations 必须拒绝）。
	if strings.TrimSpace(svc.InstallDir) != "" {
		if prev, dup := destinations[svc.InstallDir]; dup {
			inv.Errors = append(inv.Errors, fmt.Sprintf("duplicate destination install_dir %q declared by %s and %s", svc.InstallDir, prev, svc.Path))
		} else {
			destinations[svc.InstallDir] = svc.Path
		}
	}

	hosting, hostingErr := parseHosting(svc.Hosting)
	if hostingErr != nil {
		inv.Unsupported = append(inv.Unsupported, fmt.Sprintf("service %q: %v", sm.Project, hostingErr))
	}

	out := models.ImportService{
		Path:          serviceDir,
		Project:       sm.Project,
		Version:       sm.ServiceVersion,
		DependsOn:     dependencyProjects(sm.DependsOn),
		Listeners:     mergeListeners(sm, svc, hosting),
		DataDirs:      append([]string{}, sm.DataDirs...),
		SDKCapability: sdkCapability(sm),
		SDK:           sm.SDKIdentity,
		ManifestPath:  manifestRel,
		Hosting:       hosting,
		InstallDir:    svc.InstallDir,
		PublicURL:     svc.PublicURL,
	}

	// 随附的服务配置文件（若有）。
	for _, cfg := range sm.Config {
		if strings.TrimSpace(cfg.Path) == "" {
			continue
		}
		rel, ok := b.Resolve(serviceDir, cfg.Path)
		if !ok {
			if singleFileBundle(b) {
				inv.Missing = append(inv.Missing, fmt.Sprintf("service %q: config %s is not included in the uploaded package", sm.Project, cfg.Path))
				continue
			}
			inv.Errors = append(inv.Errors, fmt.Sprintf("service %q: config %q escapes the import package", sm.Project, cfg.Path))
			continue
		}
		st := b.Stat(rel)
		if !st.Exists || st.IsDir {
			inv.Missing = append(inv.Missing, fmt.Sprintf("service %q: config %s not found", sm.Project, rel))
			continue
		}
		if out.ConfigPath == "" {
			out.ConfigPath = rel
			if content, err := b.Read(rel); err == nil {
				*records = append(*records, contentRecord{Label: "config:" + rel, Digest: sha256hex(content), Size: int64(len(content))})
			}
		}
	}

	// 声明的持久目录：相对源服务目录解析。
	for _, dir := range sm.DataDirs {
		rel, ok := b.Resolve(serviceDir, dir)
		if !ok {
			if singleFileBundle(b) {
				inv.Missing = append(inv.Missing, fmt.Sprintf("service %q: data dir %s is not included in the uploaded package", sm.Project, dir))
				continue
			}
			inv.Errors = append(inv.Errors, fmt.Sprintf("service %q: data dir %q escapes the import package", sm.Project, dir))
			continue
		}
		st := b.Stat(rel)
		if !st.Exists || !st.IsDir {
			inv.Missing = append(inv.Missing, fmt.Sprintf("service %q: data dir %s not found", sm.Project, rel))
			continue
		}
		digest, size, err := treeDigest(b, rel)
		if err != nil {
			inv.Missing = append(inv.Missing, fmt.Sprintf("service %q: data dir %s is unreadable: %v", sm.Project, rel, err))
			continue
		}
		*records = append(*records, contentRecord{Label: "datadir:" + rel, Digest: digest, Size: size})
	}

	// 外部依赖（MySQL / Redis 等）：给出连接或供应要求。
	for _, ext := range sm.External {
		switch strings.ToLower(strings.TrimSpace(ext.Kind)) {
		case "mysql", "redis", "postgres", "postgresql":
			inv.RequiredCredentials = append(inv.RequiredCredentials, fmt.Sprintf("external:%s (%s): %s", ext.Project, ext.Kind, ext.Requirement))
		default:
			inv.Unsupported = append(inv.Unsupported, fmt.Sprintf("service %q: unsupported external dependency kind %q (project %s)", sm.Project, ext.Kind, ext.Project))
		}
	}

	// 凭据指派：只记名字，绝不落明文。
	for _, key := range sortedMapKeys(svc.Credentials) {
		inv.RequiredCredentials = append(inv.RequiredCredentials, fmt.Sprintf("%s:%s", sm.Project, key))
	}

	// 能力未知必须在应用前解决（规格 §Service selection）。
	if out.SDKCapability == models.SDKCapabilityUnknown {
		inv.Unsupported = append(inv.Unsupported, fmt.Sprintf("service %q: SDK capability is unknown (manifest declares no facts.webui_sdk)", sm.Project))
	}

	// MySQL 备份声明：目标库只取清单声明，绝不从文件名推断。
	for _, dump := range svc.MySQL {
		dumpRel, ok := b.Resolve(baseDir, dump.Path)
		if !ok {
			inv.Errors = append(inv.Errors, fmt.Sprintf("service %q: mysql dump %q escapes the import package", sm.Project, dump.Path))
			continue
		}
		if strings.TrimSpace(dump.Database) == "" {
			inv.Unsupported = append(inv.Unsupported, fmt.Sprintf("service %q: mysql dump %s declares no target database", sm.Project, dumpRel))
		}
		if st := b.Stat(dumpRel); !st.Exists {
			inv.Missing = append(inv.Missing, fmt.Sprintf("service %q: mysql dump %s not found", sm.Project, dumpRel))
			continue
		}
		inv.Backups = append(inv.Backups, models.ImportBackup{Service: sm.Project, Path: dumpRel, Database: dump.Database})
		if content, err := b.Read(dumpRel); err == nil {
			*records = append(*records, contentRecord{Label: "backup:" + dumpRel, Digest: sha256hex(content), Size: int64(len(content))})
		}
	}

	inv.Services = append(inv.Services, out)
}

// readManifest 解析根清单。
// 磁盘来源走共享解析器（manifests.ParseInstanceManifest / ParseServiceManifest）；
// 归档来源按同一结构契约在内存中解析。
func readManifest(b bundle, rel string, data []byte) (*manifests.InstanceManifest, *manifests.ServiceManifest, error) {
	version, kind, err := probeManifest(data, rel)
	if err != nil {
		return nil, nil, err
	}
	switch kind {
	case "instance":
		if physical := b.PhysicalPath(rel); physical != "" {
			instance, err := manifests.ParseInstanceManifest(physical)
			if err != nil {
				return nil, nil, err
			}
			return instance, nil, nil
		}
		var instance manifests.InstanceManifest
		if err := yaml.Unmarshal(data, &instance); err != nil {
			return nil, nil, fmt.Errorf("parse instance manifest %s: %w", rel, err)
		}
		instance.Path = rel
		if err := validateInstanceManifest(&instance, rel); err != nil {
			return nil, nil, err
		}
		return &instance, nil, nil
	case "service":
		if physical := b.PhysicalPath(rel); physical != "" {
			service, err := manifests.ParseServiceManifest(physical)
			if err != nil {
				return nil, nil, err
			}
			return nil, service, nil
		}
		service, err := parseServiceManifestBytes(data, rel)
		if err != nil {
			return nil, nil, err
		}
		return nil, service, nil
	default:
		return nil, nil, fmt.Errorf("manifest %s: unsupported kind %q (manifest_version %d)", rel, kind, version)
	}
}

// probeManifest 读出清单的 kind 与版本。
func probeManifest(data []byte, rel string) (int, string, error) {
	var probe manifests.InstanceManifest
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return 0, "", fmt.Errorf("parse manifest %s: %w", rel, err)
	}
	return probe.ManifestVersion, probe.Kind, nil
}

// validateInstanceManifest 复刻共享解析器的实例清单校验（版本/种类/服务条目）。
func validateInstanceManifest(m *manifests.InstanceManifest, rel string) error {
	if m.ManifestVersion != 1 {
		return fmt.Errorf("instance manifest %s: unsupported manifest_version %d", rel, m.ManifestVersion)
	}
	if m.Kind != "instance" {
		return fmt.Errorf("instance manifest %s: unsupported kind %q", rel, m.Kind)
	}
	if len(m.Services) == 0 {
		return fmt.Errorf("instance manifest %s: no services", rel)
	}
	return nil
}

// parseServiceManifestBytes 在内存中解析 deploy-manifest v1。
// 归档内的清单没有磁盘路径，只能走内存解析；语义与
// manifests.ParseServiceManifest 保持一致（facts.* 布局 + 顶层字段）。
func parseServiceManifestBytes(data []byte, rel string) (*manifests.ServiceManifest, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse service manifest %s: %w", rel, err)
	}
	var out manifests.ServiceManifest
	if err := yaml.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parse service manifest %s: %w", rel, err)
	}
	// facts.* 才是声明的来源；顶层同名键不在契约内，一律忽略。
	out.Ports = nil
	out.DependsOn = nil
	out.DataDirs = nil
	out.Config = nil
	out.External = nil
	if facts, ok := doc["facts"].(map[string]any); ok {
		encoded, err := yaml.Marshal(facts)
		if err != nil {
			return nil, fmt.Errorf("parse service manifest %s: %w", rel, err)
		}
		var factsView manifests.ServiceManifest
		if err := yaml.Unmarshal(encoded, &factsView); err != nil {
			return nil, fmt.Errorf("parse service manifest %s: %w", rel, err)
		}
		out.Ports = factsView.Ports
		out.DependsOn = factsView.DependsOn
		out.DataDirs = factsView.DataDirs
		out.Config = factsView.Config
		out.External = factsView.External
		if sdk, ok := facts["webui_sdk"]; ok && sdk != nil {
			out.SDKDeclared = true
			if sdkMap, ok := sdk.(map[string]any); ok {
				if identity, ok := sdkMap["identity"].(string); ok {
					out.SDKIdentity = identity
				}
			}
		}
	}
	out.Path = rel
	if out.Project == "" {
		return nil, fmt.Errorf("service manifest %s: missing project", rel)
	}
	return &out, nil
}

// findArchiveManifest 在归档内定位根清单（实例清单优先，其次单个服务清单）。
func findArchiveManifest(b bundle) (string, string, error) {
	candidates := []string{"instance-manifest.yaml", "instance_manifest.yaml", "instance.yaml", "manifest.yaml"}
	for _, name := range candidates {
		if st := b.Stat(name); st.Exists && !st.IsDir {
			return name, "", nil
		}
	}
	for _, entry := range b.List("") {
		if entry.IsDir || !manifests.LooksLikeManifestPath(entry.Name) {
			continue
		}
		data, err := b.Read(entry.Name)
		if err != nil {
			continue
		}
		if _, kind, err := probeManifest(data, entry.Name); err == nil && kind != "" {
			return entry.Name, "", nil
		}
	}
	// 回退：根级子目录里的清单（baseDir = 该目录）。
	for _, entry := range b.List("") {
		if !entry.IsDir {
			continue
		}
		for _, name := range candidates {
			rel := slashJoin(entry.Name, name)
			if st := b.Stat(rel); st.Exists && !st.IsDir {
				return rel, entry.Name, nil
			}
		}
	}
	return "", "", fmt.Errorf("archive does not contain an instance or service manifest at the package root")
}

// verifyChecksums 校验包内校验和文件（存在即校验，不符即拒绝）。
func (ins *Inspector) verifyChecksums(inv *models.ImportInventory, b bundle, baseDir string, records *[]contentRecord) {
	names := []string{"SHA256SUMS", "sha256sums.txt", "SHA256SUMS.txt", "checksums.txt", "checksums.sha256"}
	for _, name := range names {
		rel, ok := b.Resolve(baseDir, name)
		if !ok {
			continue
		}
		st := b.Stat(rel)
		if !st.Exists || st.IsDir {
			continue
		}
		data, err := b.Read(rel)
		if err != nil {
			continue
		}
		*records = append(*records, contentRecord{Label: "checksums:" + rel, Digest: sha256hex(data), Size: int64(len(data))})
		ins.checkChecksumList(inv, b, dirOf(rel), data)
		return
	}
}

// checkChecksumList 逐条比对 SHA256SUMS 风格校验和清单。
func (ins *Inspector) checkChecksumList(inv *models.ImportInventory, b bundle, baseDir string, data []byte) {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		expected := strings.ToLower(strings.TrimPrefix(fields[0], "sha256:"))
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		rel, ok := b.Resolve(baseDir, name)
		if !ok {
			inv.Errors = append(inv.Errors, fmt.Sprintf("checksum entry %s is not addressable inside the package", name))
			continue
		}
		if st := b.Stat(rel); !st.Exists {
			inv.Errors = append(inv.Errors, fmt.Sprintf("checksum entry %s is missing from the package", name))
			continue
		}
		content, err := b.Read(rel)
		if err != nil {
			inv.Errors = append(inv.Errors, fmt.Sprintf("checksum entry %s is unreadable: %v", name, err))
			continue
		}
		if actual := sha256hex(content); actual != expected {
			inv.Errors = append(inv.Errors, fmt.Sprintf("checksum mismatch for %s: expected %s, got %s", name, expected, actual))
		}
	}
}

// reject 记录拒绝原因并返回建议状态码。
func (ins *Inspector) reject(inv *models.ImportInventory, err error) (*models.ImportInventory, error) {
	status := statusBadRequest
	reason := err.Error()
	if errors.Is(err, ErrImportRootsNotConfigured) {
		status = statusForbidden
		reason = "server-side import roots are not configured: set server.import_roots to enable server-side import sources"
	}
	inv.Errors = append(inv.Errors, reason)
	return inv, &RejectError{Status: status, Reason: reason}
}

// parseHosting 解析托管归属；未知取值判为不受支持的声明。
func parseHosting(value string) (models.HostingOwner, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "none":
		return models.HostingNone, nil
	case "caddy":
		return models.HostingCaddy, nil
	case "external":
		return models.HostingExternal, nil
	case "panel", "baota", "aapanel":
		return models.HostingPanel, nil
	default:
		return models.HostingNone, fmt.Errorf("unsupported hosting %q", value)
	}
}

// sdkCapability 映射 SDK 能力事实：未声明 = 未知，显式无身份 = 已验证的 SDK-free。
func sdkCapability(sm *manifests.ServiceManifest) models.SDKCapability {
	if !sm.SDKDeclared {
		return models.SDKCapabilityUnknown
	}
	if strings.TrimSpace(sm.SDKIdentity) == "" {
		return models.SDKCapabilityFree
	}
	return models.SDKCapabilityDeclared
}

// dependencyProjects 提取声明的依赖项目 ID。
func dependencyProjects(deps []manifests.DependOn) []string {
	if len(deps) == 0 {
		return nil
	}
	out := make([]string, 0, len(deps))
	for _, dep := range deps {
		if strings.TrimSpace(dep.Project) == "" {
			continue
		}
		out = append(out, dep.Project)
	}
	return out
}

// mergeListeners 合并开发者清单声明的监听器与实例清单的端口覆盖。
func mergeListeners(sm *manifests.ServiceManifest, svc *manifests.InstanceService, hosting models.HostingOwner) []models.Listener {
	ports := map[string]int{}
	order := []string{}
	for _, p := range sm.Ports {
		if _, seen := ports[p.Name]; !seen {
			order = append(order, p.Name)
		}
		ports[p.Name] = p.Port
	}
	extra := []string{}
	for name := range svc.Ports {
		if _, seen := ports[name]; !seen {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)

	static := strings.TrimSpace(sm.StaticAssets) != ""
	listeners := make([]models.Listener, 0, len(order))
	for _, name := range order {
		port := ports[name]
		if override, ok := svc.Ports[name]; ok {
			port = override
		}
		listeners = append(listeners, models.Listener{
			Name:         name,
			Port:         port,
			HostingOwner: hosting,
			Static:       static,
		})
	}
	return listeners
}

// treeDigest 计算目录树摘要（排序后的相对路径 + 文件摘要）。
func treeDigest(b bundle, root string) (string, int64, error) {
	lines := []string{}
	var total int64
	var walk func(dir string) error
	walk = func(dir string) error {
		entries := b.List(dir)
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
		for _, entry := range entries {
			child := slashJoin(dir, entry.Name)
			if entry.IsDir {
				if err := walk(child); err != nil {
					return err
				}
				continue
			}
			content, err := b.Read(child)
			if err != nil {
				return err
			}
			lines = append(lines, child+"\x00"+sha256hex(content))
			total += int64(len(content))
		}
		return nil
	}
	if err := walk(root); err != nil {
		return "", 0, err
	}
	sort.Strings(lines)
	hasher := sha256.New()
	for _, line := range lines {
		hasher.Write([]byte(line))
		hasher.Write([]byte{'\n'})
	}
	return hex.EncodeToString(hasher.Sum(nil)), total, nil
}

// digestOf 汇总内容记录得到稳定摘要（相同内容 → 相同摘要）。
func digestOf(records []contentRecord) string {
	hasher := sha256.New()
	for _, record := range records {
		fmt.Fprintf(hasher, "%s\x00%d\x00%s\n", record.Label, record.Size, record.Digest)
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil))
}

// sha256hex 计算内容摘要。
func sha256hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// singleFileBundle 判断包是否只含一个文件（上传的独立清单）：
// 这类包里的引用属于"没有随包提供"，而不是"越界"。
func singleFileBundle(b bundle) bool {
	_, single := b.(*fileBundle)
	return single
}

// dirOf 返回路径所在目录（包根用空串表示）。
func dirOf(p string) string {
	dir := path.Dir(strings.ReplaceAll(p, "\\", "/"))
	if dir == "." || dir == "/" {
		return ""
	}
	return dir
}

// sortedMapKeys 返回 map 的键（按字典序，保证结果稳定）。
func sortedMapKeys(m map[string]any) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
