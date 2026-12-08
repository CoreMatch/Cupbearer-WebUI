package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"Cupbearer-WebUI/internal/manifests"
	"Cupbearer-WebUI/internal/models"
	"github.com/goccy/go-yaml"
)

// serviceEntry 是目录里发现的一个服务（身份只来自开发者清单）。
type serviceEntry struct {
	// Project 是项目 ID，来自 deploy-manifest.yaml；目录名不携带身份。
	Project string
	// Version 是服务版本。
	Version string
	// DisplayName 是清单给出的展示名。
	DisplayName string
	// SourceDir 是服务源目录（清单所在目录）。
	SourceDir string
	// ManifestPath 是开发者清单的实际路径。
	ManifestPath string
	// rootManifestPath 是根实例清单路径（可能为空）。
	rootManifestPath string
	// Manifest 是解析后的部署清单。
	Manifest *manifests.ServiceManifest
	// Defaults 是清单里可选的 facts.defaults（声明的默认值）。
	Defaults map[string]any
	// Digest 是清单内容摘要（sha256）。
	Digest string
	// RootEntry 是根实例清单里对应的条目（可能为空）。
	RootEntry *manifests.InstanceService
	// SDKCapability 是能力事实。
	SDKCapability models.SDKCapability
	// SDKIdentity 是声明的 SDK 身份。
	SDKIdentity string
}

// catalog 是本次输入能发现的服务集合。
type catalog struct {
	// entries 按项目 ID 索引。
	entries map[string]*serviceEntry
	// root 是根实例清单（可能为空）。
	root *manifests.InstanceManifest
	// rootPath 是根实例清单路径。
	rootPath string
	// rootDigest 是根实例清单的内容摘要（进入预览修订号）。
	rootDigest string
	// sourceRoot 是导入根目录。
	sourceRoot string
	// blockers 是发现期的问题（缺失清单、重复路径等），结构化文案。
	blockers []models.Message
}

// rawManifest 是 deploy-manifest 的补充视图。
// manifests 包已解析身份/版本/依赖/端口/SDK 事实；这里额外读 facts.defaults
// （声明的默认值），用于第四级优先级。只读，不修改 manifests 包。
type rawManifest struct {
	Facts struct {
		Defaults map[string]any `yaml:"defaults"`
	} `yaml:"facts"`
}

// SelectionResult 是服务选择解析的结果。
type SelectionResult struct {
	// Selections 是生效的服务集合快照。
	Selections []models.ServiceSelection `json:"selections"`
	// Blockers 是阻断项（空表示可以继续）。
	Blockers []models.Message `json:"blockers"`
	// Gaps 是采纳分支登记的接管缺口（非 adopt 时为空）。
	Gaps []models.MissingComponent `json:"gaps,omitempty"`
}

// selectionOutcome 是内部的选择结果（额外带上服务条目）。
type selectionOutcome struct {
	selections []models.ServiceSelection
	entries    []*serviceEntry
	blockers   []models.Message
	gaps       []models.MissingComponent
}

// buildCatalog 发现输入里可见的服务。
func buildCatalog(req Request) (*catalog, error) {
	cat := &catalog{entries: map[string]*serviceEntry{}}

	sourceRoot := strings.TrimSpace(req.SourceRoot)
	if sourceRoot != "" {
		abs, err := filepath.Abs(sourceRoot)
		if err != nil {
			return nil, &InvalidInputError{
				Code:    "settings_source_root_invalid",
				Params:  map[string]any{"path": sourceRoot},
				Message: fmt.Sprintf("source_root 无效: %s", sourceRoot), Err: err}
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return nil, &InvalidInputError{
				Code:    "settings_source_root_not_readable_dir",
				Params:  map[string]any{"path": sourceRoot},
				Message: fmt.Sprintf("source_root 不是可读目录: %s", sourceRoot)}
		}
		cat.sourceRoot = filepath.Clean(abs)
	}

	rootPath := strings.TrimSpace(req.RootManifestPath)
	if rootPath == "" && cat.sourceRoot == "" {
		return nil, &InvalidInputError{
			Code:    "settings_input_root_required",
			Message: "必须提供 root_manifest_path 或 source_root"}
	}

	if rootPath != "" {
		abs, err := filepath.Abs(rootPath)
		if err != nil {
			return nil, &InvalidInputError{
				Code:    "settings_root_manifest_path_invalid",
				Params:  map[string]any{"path": rootPath},
				Message: fmt.Sprintf("root_manifest_path 无效: %s", rootPath), Err: err}
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			return nil, &InvalidInputError{
				Code:    "settings_root_manifest_not_readable_file",
				Params:  map[string]any{"path": rootPath},
				Message: fmt.Sprintf("root_manifest_path 不是可读文件: %s", rootPath)}
		}
		cat.rootPath = filepath.Clean(abs)
		if data, err := os.ReadFile(abs); err == nil {
			sum := sha256.Sum256(data)
			cat.rootDigest = hex.EncodeToString(sum[:])
		}

		kind, err := manifestKind(abs)
		if err != nil {
			return nil, err
		}
		switch kind {
		case "service":
			// 单个服务清单也可以直接进入同一流程。
			entry, err := loadServiceEntry(filepath.Dir(abs), cat.rootPath, nil)
			if err != nil {
				return nil, err
			}
			if entry == nil {
				cat.blockers = append(cat.blockers, models.Msg(
					"settings_service_manifest_invalid",
					fmt.Sprintf("服务清单无效: %s", abs),
					map[string]any{"path": abs}))
				break
			}
			cat.addService(entry, true)
		default:
			instance, err := manifests.ParseInstanceManifest(abs)
			if err != nil {
				return nil, &InvalidInputError{
					Code:    "settings_root_manifest_invalid",
					Params:  map[string]any{"path": rootPath},
					Message: fmt.Sprintf("根实例清单无效: %s", rootPath), Err: err}
			}
			cat.root = instance
			seenPaths := map[string]string{}
			for index := range instance.Services {
				svc := instance.Services[index]
				dir := instance.ResolveServicePath(svc.Path)
				info, err := os.Stat(dir)
				if err == nil && !info.IsDir() {
					// 允许直接指向清单文件。
					dir = filepath.Dir(dir)
				}
				clean := filepath.Clean(dir)
				if previous, ok := seenPaths[clean]; ok {
					cat.blockers = append(cat.blockers, models.Msg(
						"settings_duplicate_normalized_path",
						fmt.Sprintf("重复的规范化路径: %s（清单条目 %s 与 %s）", clean, previous, svc.Path),
						map[string]any{"path": clean, "entry_a": previous, "entry_b": svc.Path}))
					continue
				}
				seenPaths[clean] = svc.Path
				if cat.sourceRoot != "" && !isWithinRoot(clean, cat.sourceRoot) {
					cat.blockers = append(cat.blockers, models.Msg(
						"settings_source_path_out_of_root",
						fmt.Sprintf("服务源路径越界: %s 不在导入根 %s 之下", clean, cat.sourceRoot),
						map[string]any{"path": clean, "root": cat.sourceRoot}))
					continue
				}
				entry, err := loadServiceEntry(clean, cat.rootPath, &svc)
				if err != nil {
					return nil, err
				}
				if entry == nil {
					cat.blockers = append(cat.blockers, models.Msg(
						"settings_service_manifest_missing",
						fmt.Sprintf("服务清单缺失: %s", manifests.ServiceManifestPath(clean)),
						map[string]any{"path": manifests.ServiceManifestPath(clean)}))
					continue
				}
				cat.addService(entry, true)
			}
		}
	}

	if cat.sourceRoot != "" {
		cat.scanSourceRoot()
	}

	if len(cat.entries) == 0 {
		if len(cat.blockers) == 0 {
			return nil, &InvalidInputError{
				Code:    "settings_no_services_found",
				Message: "没有发现任何服务：请检查 root_manifest_path 与 source_root"}
		}
	}
	return cat, nil
}

// manifestKind 读取清单的 kind（区分实例清单与单服务清单）。
func manifestKind(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", &InvalidInputError{
			Code:    "settings_manifest_read_failed",
			Params:  map[string]any{"path": path},
			Message: fmt.Sprintf("读取清单 %s 失败", path), Err: err}
	}
	var raw struct {
		Kind string `yaml:"kind"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return "", &InvalidInputError{
			Code:    "settings_manifest_parse_failed",
			Params:  map[string]any{"path": path},
			Message: fmt.Sprintf("解析清单 %s 失败", path), Err: err}
	}
	return strings.TrimSpace(raw.Kind), nil
}

// scanSourceRoot 扫描导入根下的服务目录（深度一层）。
func (cat *catalog) scanSourceRoot() {
	root := cat.sourceRoot
	if path := manifests.ServiceManifestPath(root); fileExists(path) {
		entry, err := loadServiceEntry(root, cat.rootPath, nil)
		if err == nil && entry != nil {
			cat.addService(entry, false)
		}
		return
	}
	items, err := os.ReadDir(root)
	if err != nil {
		cat.blockers = append(cat.blockers, models.Msg(
			"settings_import_root_read_failed",
			fmt.Sprintf("读取导入根 %s 失败: %v", root, err),
			map[string]any{"path": root, "error": err.Error()}))
		return
	}
	for _, item := range items {
		if !item.IsDir() {
			continue
		}
		dir := filepath.Join(root, item.Name())
		path := manifests.ServiceManifestPath(dir)
		if !fileExists(path) {
			continue
		}
		entry, err := loadServiceEntry(dir, cat.rootPath, nil)
		if err != nil {
			cat.blockers = append(cat.blockers, errMessage(err))
			continue
		}
		if entry == nil {
			cat.blockers = append(cat.blockers, models.Msg(
				"settings_service_manifest_invalid",
				fmt.Sprintf("服务清单无效: %s", path),
				map[string]any{"path": path}))
			continue
		}
		cat.addService(entry, false)
	}
}

// addService 登记一个服务；重复项目 ID / 重复路径必须指出冲突路径。
func (cat *catalog) addService(entry *serviceEntry, strict bool) {
	if existing, ok := cat.entries[entry.Project]; ok {
		if existing.SourceDir == entry.SourceDir {
			// 同一服务经两条路径被发现，不是冲突。
			return
		}
		cat.blockers = append(cat.blockers, models.Msg(
			"settings_duplicate_project",
			fmt.Sprintf("重复的项目 ID %s：冲突路径 %s 与 %s", entry.Project, existing.SourceDir, entry.SourceDir),
			map[string]any{"project": entry.Project, "path_a": existing.SourceDir, "path_b": entry.SourceDir}))
		return
	}
	cat.entries[entry.Project] = entry
}

// loadServiceEntry 解析一个服务目录下的开发者清单。
// 清单缺失时返回 nil（调用方记录带路径的阻断项）。
func loadServiceEntry(dir, rootManifestPath string, rootEntry *manifests.InstanceService) (*serviceEntry, error) {
	manifestPath := manifests.ServiceManifestPath(dir)
	if !fileExists(manifestPath) {
		return nil, nil
	}
	manifest, err := manifests.ParseServiceManifest(manifestPath)
	if err != nil {
		return nil, &InvalidInputError{
			Code:    "settings_service_manifest_invalid",
			Params:  map[string]any{"path": manifestPath},
			Message: fmt.Sprintf("服务清单无效: %s", manifestPath), Err: err}
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, &InvalidInputError{
			Code:    "settings_service_manifest_read_failed",
			Params:  map[string]any{"path": manifestPath},
			Message: fmt.Sprintf("读取服务清单 %s 失败", manifestPath), Err: err}
	}
	sum := sha256.Sum256(data)
	entry := &serviceEntry{
		Project:          manifest.Project,
		Version:          manifest.ServiceVersion,
		DisplayName:      manifest.DisplayName,
		SourceDir:        filepath.Clean(dir),
		ManifestPath:     filepath.Clean(manifestPath),
		rootManifestPath: rootManifestPath,
		Manifest:         manifest,
		Digest:           "sha256:" + hex.EncodeToString(sum[:]),
		RootEntry:        rootEntry,
	}
	var raw rawManifest
	if err := yaml.Unmarshal(data, &raw); err == nil {
		entry.Defaults = raw.Facts.Defaults
	}
	entry.SDKCapability, entry.SDKIdentity = sdkCapabilityOf(manifest)
	return entry, nil
}

// sdkCapabilityOf 读取清单声明的 SDK 能力事实。
// 规格 §Service selection：能力必须由清单随版本声明，缺失即"未知"，
// 必须区分"清单没声明能力信息"与"已验证的 SDK-free 发布"。
func sdkCapabilityOf(manifest *manifests.ServiceManifest) (models.SDKCapability, string) {
	if manifest == nil {
		return models.SDKCapabilityUnknown, ""
	}
	if !manifest.SDKDeclared {
		return models.SDKCapabilityUnknown, ""
	}
	if strings.TrimSpace(manifest.SDKIdentity) == "" {
		return models.SDKCapabilityFree, ""
	}
	return models.SDKCapabilityDeclared, strings.TrimSpace(manifest.SDKIdentity)
}

// ResolveSelection 解析服务选择：依赖闭包、锁定项、SDK 事实与外部依赖。
func ResolveSelection(req Request) (*SelectionResult, error) {
	cat, err := buildCatalog(req)
	if err != nil {
		return nil, err
	}
	mode, err := req.NormalizedMode()
	if err != nil {
		return nil, err
	}
	outcome := resolveSelection(cat, req.SelectedProjects, mode)
	return &SelectionResult{
		Selections: outcome.selections,
		Blockers:   outcome.blockers,
		Gaps:       outcome.gaps,
	}, nil
}

// resolveSelection 解析依赖闭包与锁定规则。mode 为 adopt 时，缺失的必需
// 依赖与缺失的 SDK Handler 不再阻断，而是登记为接管缺口
// （规格 §Adoption gaps and external handoffs）。
func resolveSelection(cat *catalog, requested []string, mode string) *selectionOutcome {
	out := &selectionOutcome{}
	blockers := []models.Message{}
	for _, blocker := range cat.blockers {
		blockers = append(blockers, blocker)
	}
	gaps := []models.MissingComponent{}
	adopt := mode == ModeAdopt
	gapProjects := map[string]bool{}
	addGap := func(project string, reason models.Message) {
		if gapProjects[project] {
			return
		}
		gapProjects[project] = true
		gaps = append(gaps, models.MissingComponent{Project: project, Reason: reason})
	}

	selected := map[string]*serviceEntry{}
	lockReasons := map[string]models.Message{}
	required := map[string]bool{}

	// ① 操作员显式勾选。
	for _, id := range requested {
		project := strings.TrimSpace(id)
		if project == "" {
			continue
		}
		entry, ok := cat.entries[project]
		if !ok {
			blockers = append(blockers, models.Msg(
				"selection_unknown_project",
				fmt.Sprintf("未知的服务项目 ID: %s（导入根内没有该项目的 deploy-manifest.yaml）", project),
				map[string]any{"project": project}))
			continue
		}
		selected[project] = entry
		required[project] = true
	}

	// ② 规格锁定：Armorial Core 与 Armorial WebUI。
	for _, project := range lockedCoreProjects(cat) {
		entry := cat.entries[project]
		selected[project] = entry
		required[project] = true
		if project == CoreProjectID {
			lockReasons[project] = models.Msg("selection_lock_core",
				"规格锁定：Armorial Core（hrpauth）在新部署与整实例恢复中被勾选并锁定", nil)
			continue
		}
		lockReasons[project] = models.Msg("selection_lock_webui",
			"规格锁定：Armorial WebUI 在新部署与整实例恢复中被勾选并锁定", nil)
	}

	// ③ 必需依赖的传递闭包；可选依赖必须显式选择。
	queue := sortedStringKeys(projectSet(selected))
	for len(queue) > 0 {
		project := queue[0]
		queue = queue[1:]
		entry := selected[project]
		if entry == nil || entry.Manifest == nil {
			continue
		}
		for _, dep := range entry.Manifest.DependsOn {
			depProject := strings.TrimSpace(dep.Project)
			if depProject == "" {
				continue
			}
			kind := strings.ToLower(strings.TrimSpace(dep.Kind))
			if kind == "optional" {
				if _, ok := selected[depProject]; !ok {
					blockers = append(blockers, models.Msg(
						"selection_optional_dependency_unselected",
						fmt.Sprintf("服务 %s 声明的可选依赖 %s 需要显式选择", project, depProject),
						map[string]any{"project": project, "dependency": depProject}))
				}
				continue
			}
			if _, ok := selected[depProject]; ok {
				continue
			}
			depEntry, ok := cat.entries[depProject]
			if !ok {
				if adopt {
					addGap(depProject, models.Msg(
						"selection_gap_missing_dependency",
						fmt.Sprintf("服务 %s 的必需依赖 %s 在观察到的安装中缺失（缺少 deploy-manifest.yaml）", project, depProject),
						map[string]any{"project": project, "dependency": depProject}))
					continue
				}
				blockers = append(blockers, models.Msg(
					"selection_required_dependency_unresolved",
					fmt.Sprintf("服务 %s 的必需依赖 %s 无法解析（缺少 deploy-manifest.yaml）", project, depProject),
					map[string]any{"project": project, "dependency": depProject}))
				continue
			}
			selected[depProject] = depEntry
			required[depProject] = true
			queue = append(queue, depProject)
		}
	}

	// ④ SDK 能力事实：未知必须在应用前解决；声明 SDK 的服务自动纳入 SDK Handler。
	sdkProviders := []string{}
	for _, project := range sortedStringKeys(projectSet(selected)) {
		entry := selected[project]
		if project == SDKHandlerProjectID {
			continue
		}
		switch entry.SDKCapability {
		case models.SDKCapabilityDeclared:
			sdkProviders = append(sdkProviders, project)
		case models.SDKCapabilityFree:
		default:
			blockers = append(blockers, models.Msg(
				"selection_sdk_capability_unknown",
				fmt.Sprintf("服务 %s 的 WebUI SDK 能力未知（清单未声明 facts.webui_sdk），必须在应用前解决", project),
				map[string]any{"project": project}))
		}
	}
	if len(sdkProviders) > 0 {
		_, inCatalog := cat.entries[SDKHandlerProjectID]
		if !inCatalog && selected[SDKHandlerProjectID] == nil {
			if adopt {
				// 采纳一个 SDK 提供方但 Handler 缺席：确认接管登记观察到的
				// 安装，Handler 记为缺口而非合成一个无法落盘的条目注入集合
				// （规格 §Adoption gaps：已接管 · 缺少 SDK Handler）。
				addGap(SDKHandlerProjectID, models.Msg(
					"selection_gap_missing_sdk_handler",
					fmt.Sprintf("服务 %s 声明 WebUI SDK 能力，但观察到的安装中缺少 SDK Handler（前端贡献不可用，可走补齐部署）",
						strings.Join(sdkProviders, "、")),
					map[string]any{"projects": append([]string{}, sdkProviders...)}))
			} else {
				selected[SDKHandlerProjectID] = &serviceEntry{
					Project:       SDKHandlerProjectID,
					SDKCapability: models.SDKCapabilityDeclared,
					SDKIdentity:   SDKPackageIdentity,
				}
			}
		}
		if selected[SDKHandlerProjectID] != nil {
			required[SDKHandlerProjectID] = true
			lockReasons[SDKHandlerProjectID] = models.Msg(
				"selection_lock_sdk_handler",
				fmt.Sprintf("因服务 %s 声明 WebUI SDK 能力，自动纳入并锁定 SDK Handler", strings.Join(sdkProviders, "、")),
				map[string]any{"projects": append([]string{}, sdkProviders...)})
		}
	}

	// ⑤ 集合快照。
	projects := sortedStringKeys(projectSet(selected))
	for _, project := range projects {
		entry := selected[project]
		out.selections = append(out.selections, buildSelection(entry, required[project], lockReasons[project]))
		out.entries = append(out.entries, entry)
	}

	// ⑥ 外部依赖（MySQL / Redis 等）单列，说明连接或供应要求。
	externals := map[string]*models.ServiceSelection{}
	for _, project := range projects {
		entry := selected[project]
		if entry.Manifest == nil {
			continue
		}
		for _, ext := range entry.Manifest.External {
			name := strings.TrimSpace(ext.Project)
			if name == "" {
				continue
			}
			existing, ok := externals[name]
			if !ok {
				externals[name] = &models.ServiceSelection{
					Project:             name,
					Required:            true,
					External:            true,
					ExternalRequirement: strings.TrimSpace(ext.Requirement),
					SDKCapability:       models.SDKCapabilityFree,
				}
				continue
			}
			if requirement := strings.TrimSpace(ext.Requirement); requirement != "" {
				existing.ExternalRequirement = requirement
			}
		}
	}
	for _, name := range sortedStringKeys(externals) {
		out.selections = append(out.selections, *externals[name])
	}

	out.blockers = blockers
	out.gaps = gaps
	return out
}

// lockedCoreProjects 返回目录里存在且必须锁定的项目。
func lockedCoreProjects(cat *catalog) []string {
	out := []string{}
	if _, ok := cat.entries[CoreProjectID]; ok {
		out = append(out, CoreProjectID)
	}
	for _, project := range sortedStringKeys(cat.entries) {
		if armorialWebUIProjectIDs[project] {
			out = append(out, project)
		}
	}
	return out
}

// buildSelection 组装一个服务的快照条目。
func buildSelection(entry *serviceEntry, required bool, lockReason models.Message) models.ServiceSelection {
	selection := models.ServiceSelection{
		Project:       entry.Project,
		Version:       entry.Version,
		Required:      required,
		Locked:        lockReason.Code != "" || lockReason.Text != "",
		LockReason:    lockReason.Ref(),
		SDK:           entry.SDKIdentity,
		SDKCapability: entry.SDKCapability,
		Digest:        entry.Digest,
	}
	if entry.Manifest == nil {
		if selection.SDKCapability == "" {
			selection.SDKCapability = models.SDKCapabilityUnknown
		}
		return selection
	}
	for _, dep := range entry.Manifest.DependsOn {
		if project := strings.TrimSpace(dep.Project); project != "" {
			selection.DependsOn = append(selection.DependsOn, project)
		}
	}
	sort.Strings(selection.DependsOn)
	selection.DataDirs = append(selection.DataDirs, entry.Manifest.DataDirs...)
	hosting := entry.hostingOf()
	documentRoot := ""
	if entry.isStatic() {
		root := strings.TrimSpace(entry.Manifest.StaticAssets)
		if filepath.IsAbs(root) {
			documentRoot = filepath.Clean(root)
		} else {
			documentRoot = filepath.Join(entry.SourceDir, filepath.FromSlash(root))
		}
	}
	for _, port := range entry.Manifest.Ports {
		name := strings.TrimSpace(port.Name)
		if name == "" {
			continue
		}
		effective := port.Port
		if entry.RootEntry != nil {
			if override, ok := entry.RootEntry.Ports[name]; ok && override > 0 {
				effective = override
			}
		}
		listener := models.Listener{
			Name:         name,
			Port:         effective,
			HostingOwner: hosting,
			Static:       entry.isStatic(),
		}
		if documentRoot != "" {
			listener.DocumentRoot = documentRoot
		}
		selection.Listeners = append(selection.Listeners, listener)
	}
	return selection
}

func projectSet(entries map[string]*serviceEntry) map[string]string {
	out := make(map[string]string, len(entries))
	for project := range entries {
		out[project] = project
	}
	return out
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// CompleteDraft 计算 补齐部署 草稿（规格 §Adoption gaps：独立草稿，预选
// 缺失组件与其必需依赖）。返回新项目集合、依赖闭包补充与仍缺失的清单条目。
func CompleteDraft(req Request, missingProjects []string) (*CompleteDraftResult, error) {
	mode, err := req.NormalizedMode()
	if err != nil {
		return nil, err
	}
	cat, err := buildCatalog(req)
	if err != nil {
		return nil, err
	}
	base := map[string]bool{}
	add := func(project string) {
		project = strings.TrimSpace(project)
		if project != "" {
			base[project] = true
		}
	}
	for _, project := range req.SelectedProjects {
		add(project)
	}
	missing := []string{}
	stillMissing := []string{}
	for _, project := range missingProjects {
		project = strings.TrimSpace(project)
		if project == "" || base[project] {
			continue
		}
		missing = append(missing, project)
		if cat.entries[project] == nil {
			stillMissing = append(stillMissing, project)
		}
		add(project)
	}

	// 必需依赖的传递闭包（补齐草稿按 baremetal 语义必须满足闭包）。
	queue := make([]string, 0, len(base))
	for project := range base {
		queue = append(queue, project)
	}
	sort.Strings(queue)
	for len(queue) > 0 {
		project := queue[0]
		queue = queue[1:]
		entry := cat.entries[project]
		if entry == nil || entry.Manifest == nil {
			continue
		}
		for _, dep := range entry.Manifest.DependsOn {
			depProject := strings.TrimSpace(dep.Project)
			if depProject == "" || strings.EqualFold(strings.TrimSpace(dep.Kind), "optional") {
				continue
			}
			if base[depProject] {
				continue
			}
			base[depProject] = true
			if cat.entries[depProject] == nil {
				stillMissing = append(stillMissing, depProject)
			}
			queue = append(queue, depProject)
		}
	}

	projects := make([]string, 0, len(base))
	for project := range base {
		projects = append(projects, project)
	}
	sort.Strings(projects)
	added := []string{}
	for _, project := range projects {
		if !containsString(req.SelectedProjects, project) {
			added = append(added, project)
		}
	}
	outcome := resolveSelection(cat, projects, mode)
	return &CompleteDraftResult{
		Projects:     projects,
		Added:        added,
		StillMissing: dedupeStrings(stillMissing),
		Selections:   outcome.selections,
		Blockers:     outcome.blockers,
	}, nil
}

// CompleteDraftResult 是补齐部署草稿的计算结果。
type CompleteDraftResult struct {
	// Projects 是预选后的完整服务集合。
	Projects []string `json:"projects"`
	// Added 是相对原操作新增的项目。
	Added []string `json:"added"`
	// StillMissing 是目录里仍解析不到的项目（上游产物未就绪时如实列出）。
	StillMissing []string `json:"still_missing"`
	// Selections 是新集合的依赖闭包快照。
	Selections []models.ServiceSelection `json:"selections"`
	// Blockers 是新集合的阻断项。
	Blockers []models.Message `json:"blockers"`
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if strings.TrimSpace(item) == want {
			return true
		}
	}
	return false
}

func dedupeStrings(list []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, item := range list {
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}
