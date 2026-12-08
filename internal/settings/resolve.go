// Package settings 实现 Armorial 开荒（first-run）后端的设置面：
//
//   - 统一设置表单的字段优先级引擎（四级优先级 + 掩码密字段）；
//   - 服务选择：依赖传递闭包、Core/WebUI 锁定、SDK 事实与 SDK Handler 自动纳入；
//   - 预览（models.PreviewPlan）与应用（models.ApplyResult）。
//
// 规格依据 knowledge/0009-armorial-first-run.md：
//   - §One settings form：逐字段独立解析，四级优先级、掩码密字段、保留无关键、
//     预览修订号；
//   - §Service selection：依赖闭包、锁定项可解释、SDK 能力事实、集合快照；
//   - §Import, adoption and restore / §Adopt：预览期间不写盘，应用前重算校验，
//     零变更计划只写清单、不动运行中的进程。
//
// 本包只读 internal/models（共享契约）与 internal/manifests（清单解析），
// 不重复定义这些类型。
package settings

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"Cupbearer-WebUI/internal/manifests"
	"Cupbearer-WebUI/internal/models"
	"github.com/goccy/go-yaml"
)

const (
	// SecretMask 是密字段在预览与响应中的固定掩码；明文永不外泄。
	SecretMask = "••••"

	// CoreProjectID 是 Armorial Core 的项目 ID（规格 §Service selection）。
	CoreProjectID = "hrpauth"

	// ArmorialWebUIProjectID 是 Armorial WebUI（面向用户的静态应用）的项目 ID。
	ArmorialWebUIProjectID = "armorial-webui"

	// SDKHandlerProjectID 是 WebUI SDK Handler 的项目 ID。
	SDKHandlerProjectID = "ha-webui-sdkhandler"

	// SDKPackageIdentity 是 SDK Handler 运行时提供的 SDK 包身份。
	SDKPackageIdentity = "ha-webui-sdk"
)

// 开荒分支。规格 §Entry and navigation：导入分支分采纳与恢复，
// 全新裸金属部署是另一个分支。
const (
	ModeAdopt     = "adopt"
	ModeRestore   = "restore"
	ModeBareMetal = "baremetal"
)

// armorialWebUIProjectIDs 是 Armorial WebUI 的可接受项目 ID。
// 身份只认清单声明的项目 ID；别名只是同一产品在不同清单里的写法。
var armorialWebUIProjectIDs = map[string]bool{
	ArmorialWebUIProjectID: true,
	"ha-armorial-webui":    true,
	"ha-webui":             true,
}

// Request 是预览 / 应用 / 服务选择共用的输入。
type Request struct {
	// Mode 是开荒分支：adopt（采纳）/ restore（恢复）/ baremetal（全新部署）。
	Mode string `json:"mode"`
	// RootManifestPath 是服务器侧根实例清单路径（可选，给出则为它下面的服务定根）。
	RootManifestPath string `json:"root_manifest_path"`
	// SourceRoot 是服务器侧导入根目录；服务源目录必须位于其下。
	SourceRoot string `json:"source_root"`
	// SelectedProjects 是操作员勾选的服务项目 ID 集合。
	SelectedProjects []string `json:"selected_projects"`
	// Edits 是操作员本次的显式编辑（形状见 parseEdits）。
	Edits json.RawMessage `json:"edits"`
	// OperationID 是开荒操作 ID（回执用）。
	OperationID string `json:"operation_id"`
	// PreviewRevision 是应用请求必须回带的预览修订号。
	PreviewRevision string `json:"preview_revision"`
}

// InvalidInputError 表示请求参数非法（HTTP 400）。
// Code/Params 是面向用户的结构化文案键（Message 键空间，snake_case）；
// Message 保留中文原文作为回退。
type InvalidInputError struct {
	Code    string
	Params  map[string]any
	Message string
	Err     error
}

func (e *InvalidInputError) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Msg 返回该错误的结构化文案。
func (e *InvalidInputError) Msg() models.Message {
	return models.Msg(e.Code, e.Message, e.Params)
}

func (e *InvalidInputError) Unwrap() error { return e.Err }

// errMessage 把内部 error 折叠为结构化文案（InvalidInputError 自带键，
// 其余错误按原文回退）。
func errMessage(err error) models.Message {
	var invalid *InvalidInputError
	if errors.As(err, &invalid) {
		return invalid.Msg()
	}
	return models.Plain(err.Error())
}

// StalePreviewError 表示预览修订号与重新计算结果不一致（HTTP 409）。
type StalePreviewError struct {
	Message  string
	Expected string
	Actual   string
}

func (e *StalePreviewError) Error() string { return e.Message }

// BlockedError 表示预览仍有未解决的阻断项，不能应用（HTTP 409）。
type BlockedError struct {
	Message  string
	Blockers []models.Message
}

func (e *BlockedError) Error() string {
	if len(e.Blockers) == 0 {
		return e.Message
	}
	texts := make([]string, 0, len(e.Blockers))
	for _, blocker := range e.Blockers {
		texts = append(texts, blocker.Text)
	}
	return e.Message + "：" + strings.Join(texts, "；")
}

// mode 归一化并校验。
// NormalizedMode 返回规范的开荒分支名（adopt / restore / baremetal）。
func (r Request) NormalizedMode() (string, error) {
	switch strings.ToLower(strings.TrimSpace(r.Mode)) {
	case ModeAdopt:
		return ModeAdopt, nil
	case ModeRestore:
		return ModeRestore, nil
	case ModeBareMetal:
		return ModeBareMetal, nil
	}
	return "", &InvalidInputError{
		Code:    "settings_mode_invalid",
		Message: "mode 必须是 adopt（采纳）、restore（恢复）或 baremetal（全新部署）",
	}
}

// editSet 是操作员显式编辑的内部表示。
type editSet struct {
	// perProject[project][fieldPath] 是按项目分组的编辑。
	perProject map[string]map[string]string
	// bare[fieldPath] 是扁平编辑：键是字段路径或 "<项目>.<字段路径>"。
	bare map[string]string
}

// parseEdits 解析操作员编辑，支持两种形状：
//
//  1. 按项目分组：{"<project>": {"<field.path>": "<value>"}}；
//  2. 扁平：{"<project>.<field.path>": "<value>"} 或 {"<field.path>": "<value>"}
//     （裸字段路径作用于所有暴露该字段的已选服务）。
//
// 两种形状都在同一个请求里出现时，按项目分组的形状优先。
func parseEdits(raw json.RawMessage) (editSet, error) {
	set := editSet{
		perProject: map[string]map[string]string{},
		bare:       map[string]string{},
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return set, nil
	}
	var outer map[string]json.RawMessage
	if err := json.Unmarshal(raw, &outer); err != nil {
		return set, &InvalidInputError{Code: "settings_edits_not_object", Message: "edits 必须是 JSON 对象", Err: err}
	}
	for key, value := range outer {
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(value, &nested); err == nil {
			fields := map[string]string{}
			for field, rawValue := range nested {
				text, err := scalarToString(rawValue)
				if err != nil {
					return set, &InvalidInputError{
						Code:    "settings_edits_field_not_scalar",
						Params:  map[string]any{"project": key, "field": field},
						Message: fmt.Sprintf("edits.%s.%s 必须是标量值", key, field), Err: err}
				}
				fields[field] = text
			}
			set.perProject[key] = fields
			continue
		}
		text, err := scalarToString(value)
		if err != nil {
			return set, &InvalidInputError{
				Code:    "settings_edits_key_not_scalar_or_object",
				Params:  map[string]any{"key": key},
				Message: fmt.Sprintf("edits.%s 必须是标量值或对象", key), Err: err}
		}
		set.bare[key] = text
	}
	return set, nil
}

// scalarToString 把 JSON 标量转成字符串；null 视为显式清空（空串）。
func scalarToString(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "", nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	switch typed := value.(type) {
	case string:
		return typed, nil
	case bool:
		return strconv.FormatBool(typed), nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case nil:
		return "", nil
	}
	return "", fmt.Errorf("不是标量")
}

// lookup 取出某个服务某个字段的显式编辑。
func (e editSet) lookup(project, fieldPath string) (string, bool) {
	if fields, ok := e.perProject[project]; ok {
		if value, ok := fields[fieldPath]; ok {
			return value, true
		}
		if value, ok := fields[project+"."+fieldPath]; ok {
			return value, true
		}
	}
	if value, ok := e.bare[project+"."+fieldPath]; ok {
		return value, true
	}
	if value, ok := e.bare[fieldPath]; ok {
		return value, true
	}
	return "", false
}

// isSecretField 判断字段路径是否是凭据类字段。
// 规格 §Credentials and configuration：password / secret / token / api_key / key。
func isSecretField(path string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(path, "-", "_"))
	parts := strings.FieldsFunc(normalized, func(r rune) bool {
		return r == '.' || r == '_' || r == '/' || r == ' ' || r == ':'
	})
	for _, part := range parts {
		switch part {
		case "password", "passwd", "pwd", "secret", "token", "apikey", "key", "privatekey", "accesskey", "credential", "credentials":
			return true
		}
	}
	return false
}

// configDoc 是服务配置文件的解析视图。
type configDoc struct {
	path   string
	doc    map[string]any
	digest string
	exists bool
}

// loadConfigDoc 读取并解析一个服务配置文件；文件不存在时返回空文档。
func loadConfigDoc(path string) (configDoc, error) {
	out := configDoc{path: path}
	if path == "" {
		return out, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return out, &InvalidInputError{
			Code:    "settings_service_config_read_failed",
			Params:  map[string]any{"path": path},
			Message: fmt.Sprintf("读取服务配置 %s 失败", path), Err: err}
	}
	sum := sha256.Sum256(data)
	out.digest = hex.EncodeToString(sum[:])
	out.exists = true
	if len(bytes.TrimSpace(data)) == 0 {
		out.doc = map[string]any{}
		return out, nil
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return out, &InvalidInputError{
			Code:    "settings_service_config_parse_failed",
			Params:  map[string]any{"path": path},
			Message: fmt.Sprintf("解析服务配置 %s 失败", path), Err: err}
	}
	if doc == nil {
		doc = map[string]any{}
	}
	out.doc = doc
	return out, nil
}

// lookup 按点分路径读取配置里的标量值。
func (c configDoc) lookup(path string) (any, bool) {
	if c.doc == nil || path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var current any = c.doc
	for _, part := range parts {
		holder, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = holder[part]
		if !ok {
			return nil, false
		}
	}
	switch typed := current.(type) {
	case map[string]any, []any, nil:
		return nil, false
	default:
		return typed, true
	}
}

// leaves 列出配置里所有标量叶子的点分路径。
func (c configDoc) leaves() []string {
	out := []string{}
	var walk func(prefix string, node map[string]any)
	walk = func(prefix string, node map[string]any) {
		for _, key := range sortedMapKeys(node) {
			path := key
			if prefix != "" {
				path = prefix + "." + key
			}
			switch typed := node[key].(type) {
			case map[string]any:
				walk(path, typed)
			default:
				out = append(out, path)
			}
		}
	}
	walk("", c.doc)
	sort.Strings(out)
	return out
}

// configValueToString 把配置里的标量转成展示用字符串。
func configValueToString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case uint:
		return strconv.FormatUint(uint64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", typed)
	}
}

func sortedMapKeys(node map[string]any) []string {
	keys := make([]string, 0, len(node))
	for key := range node {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedStringKeys[V any](node map[string]V) []string {
	keys := make([]string, 0, len(node))
	for key := range node {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// fieldKind 区分"表单固定字段"与"配置文件里的叶子字段"。
type fieldKind int

const (
	fieldWellKnown fieldKind = iota
	fieldConfigLeaf
)

// fieldDef 是一个可编辑字段的静态描述。
type fieldDef struct {
	// Path 是服务内的字段路径，例如 install_dir / ports.http / config.database.password。
	Path string
	// Label 是界面展示名（中文回退文本）。
	Label string
	// LabelCode 是展示名的字典键（snake_case）；空表示未登记，按原文回退。
	LabelCode string
	// LabelParams 是展示名字典的插值参数。
	LabelParams map[string]any
	// Kind 区分固定字段与配置叶子字段。
	Kind fieldKind
	// Secret 标记凭据类字段（只输出掩码）。
	Secret bool
	// Required 标记必填字段：未解析出取值即进入 Blockers。
	Required bool
	// Overridable 标记操作员是否可编辑。
	Overridable bool
	// ConfigKey 是该字段落在服务配置文件里的键路径；空表示不落配置文件。
	ConfigKey string
	// LookupPaths 是从配置文件读值时依次尝试的键路径。
	LookupPaths []string
}

// resolvedField 是字段解析的内部结果。
// 明文只留在 Effective 里，不进 models.ResolvedField。
type resolvedField struct {
	models.ResolvedField
	// Project 是所属服务项目 ID。
	Project string
	// FieldPath 是服务内字段路径。
	FieldPath string
	// ConfigKey 是落盘时的键路径。
	ConfigKey string
	// Required 标记必填字段（未解析出取值即进入 Blockers）。
	Required bool
	// Inherited 是忽略操作员编辑时的生效值（用于 old_value 与变更判定）。
	Inherited string
	// HasInherited 标记继承值是否存在。
	HasInherited bool
	// Effective 是生效值（含密字段明文，只在包内流转）。
	Effective string
	// HasEffective 标记生效值是否存在。
	HasEffective bool
	// Changed 标记操作员编辑改变了继承值。
	Changed bool
}

// serviceContext 是解析单个服务表单所需的上下文。
type serviceContext struct {
	entry     *serviceEntry
	rootEntry *manifests.InstanceService
	// config 是生效读值来源（采纳=现装配置，恢复/全新=源配置）。
	config configDoc
	// sourceConfig 是服务源目录下的声明配置文件。
	sourceConfig configDoc
	// targetPath 是目标写入的配置文件（空表示没有可写目标）。
	targetPath string
	// allowedRoots 是允许写入的根。
	allowedRoots []string
	// fields 是解析结果。
	fields []resolvedField
	// consumed 是已被固定字段占用的配置键路径（避免重复列出）。
	consumed map[string]bool
}

// declaredConfigPath 返回服务清单声明的配置文件相对路径。
func (e *serviceEntry) declaredConfigPath() string {
	if e.Manifest == nil || len(e.Manifest.Config) == 0 {
		return ""
	}
	return strings.TrimSpace(e.Manifest.Config[0].Path)
}

// isStatic 判断服务是否声明了静态资源（静态站点）。
func (e *serviceEntry) isStatic() bool {
	return e.Manifest != nil && strings.TrimSpace(e.Manifest.StaticAssets) != ""
}

// hostingOf 返回该服务的托管归属（根实例清单显式给出，否则 none）。
func (e *serviceEntry) hostingOf() models.HostingOwner {
	if e.RootEntry == nil {
		return models.HostingNone
	}
	switch strings.ToLower(strings.TrimSpace(e.RootEntry.Hosting)) {
	case string(models.HostingCaddy):
		return models.HostingCaddy
	case string(models.HostingExternal):
		return models.HostingExternal
	case string(models.HostingPanel):
		return models.HostingPanel
	}
	return models.HostingNone
}

// installDirOf 返回根实例清单给出的部署目标目录。
func (e *serviceEntry) installDirOf() string {
	if e.RootEntry == nil {
		return ""
	}
	return strings.TrimSpace(e.RootEntry.InstallDir)
}

// newServiceContext 装配单个服务的解析上下文。
func newServiceContext(entry *serviceEntry, root *manifests.InstanceManifest, mode string, sourceRoot string) (*serviceContext, error) {
	ctx := &serviceContext{
		entry:     entry,
		rootEntry: entry.RootEntry,
		consumed:  map[string]bool{},
	}
	declared := entry.declaredConfigPath()
	sourceConfigPath := ""
	if declared != "" {
		sourceConfigPath = filepath.Join(entry.SourceDir, filepath.FromSlash(declared))
	}
	sourceDoc, err := loadConfigDoc(sourceConfigPath)
	if err != nil {
		return nil, err
	}
	ctx.sourceConfig = sourceDoc

	installDir := entry.installDirOf()
	liveConfigPath := sourceConfigPath
	if installDir != "" && declared != "" {
		liveConfigPath = filepath.Join(installDir, filepath.FromSlash(declared))
	}

	// 采纳读现装配置；恢复/全新读源（备份）配置。缺失时回退到另一侧。
	primary := sourceDoc
	if mode == ModeAdopt {
		liveDoc, err := loadConfigDoc(liveConfigPath)
		if err != nil {
			return nil, err
		}
		primary = liveDoc
		if !liveDoc.exists && sourceDoc.exists {
			primary = sourceDoc
		}
	} else if !sourceDoc.exists {
		liveDoc, err := loadConfigDoc(liveConfigPath)
		if err != nil {
			return nil, err
		}
		if liveDoc.exists {
			primary = liveDoc
		}
	}
	ctx.config = primary

	// 写入目标：优先根实例清单的 install_dir，其次导入根下的服务目录。
	switch {
	case installDir != "" && declared != "":
		ctx.targetPath = filepath.Join(installDir, filepath.FromSlash(declared))
	case sourceRoot != "" && declared != "" && entry.SourceDir != "":
		if rel, err := filepath.Rel(sourceRoot, entry.SourceDir); err == nil && !strings.HasPrefix(rel, "..") {
			ctx.targetPath = filepath.Join(sourceRoot, rel, filepath.FromSlash(declared))
		}
	}
	if installDir != "" {
		ctx.allowedRoots = append(ctx.allowedRoots, filepath.Clean(installDir))
	}
	if sourceRoot != "" {
		ctx.allowedRoots = append(ctx.allowedRoots, filepath.Clean(sourceRoot))
	}
	return ctx, nil
}

// buildFieldDefs 组装该服务的字段清单。
func buildFieldDefs(ctx *serviceContext, mode string) []fieldDef {
	defs := []fieldDef{}
	entry := ctx.entry

	// 安装目录（部署目标）。
	defs = append(defs, fieldDef{
		Path:        "install_dir",
		Label:       "安装目录",
		LabelCode:   "settings_field_label_install_dir",
		Kind:        fieldWellKnown,
		Required:    mode != ModeAdopt, // 采纳只是登记既有安装，目录未知不阻断。
		Overridable: true,
		ConfigKey:   ctx.configKey("install_dir", "deploy_dir"),
		LookupPaths: []string{"install_dir", "deploy_dir"},
	})
	// 公开地址。
	defs = append(defs, fieldDef{
		Path:        "public_url",
		Label:       "公开地址",
		LabelCode:   "settings_field_label_public_url",
		Kind:        fieldWellKnown,
		Overridable: true,
		ConfigKey:   ctx.configKey("public_url", "server.public_url"),
		LookupPaths: []string{"public_url", "server.public_url"},
	})
	// 托管归属。
	defs = append(defs, fieldDef{
		Path:        "hosting",
		Label:       "托管归属",
		LabelCode:   "settings_field_label_hosting",
		Kind:        fieldWellKnown,
		Overridable: true,
		ConfigKey:   ctx.configKey("hosting"),
		LookupPaths: []string{"hosting"},
	})
	// 静态站点的文档根。
	if entry.isStatic() {
		defs = append(defs, fieldDef{
			Path:        "document_root",
			Label:       "文档根",
			LabelCode:   "settings_field_label_document_root",
			Kind:        fieldWellKnown,
			Overridable: true,
			ConfigKey:   ctx.configKey("document_root"),
			LookupPaths: []string{"document_root"},
		})
	}
	// 命名监听器：端口是必填项（规格 §Ports, domains and serving the WebUI）。
	if entry.Manifest != nil {
		for _, port := range entry.Manifest.Ports {
			name := strings.TrimSpace(port.Name)
			if name == "" {
				continue
			}
			candidates := []string{
				"server." + name + ".port",
				"ports." + name,
			}
			if name == "http" {
				candidates = append(candidates, "server.port", "port", "http.port")
			}
			defs = append(defs, fieldDef{
				Path:        "ports." + name,
				Label:       "监听端口 " + name,
				LabelCode:   "settings_field_label_port",
				LabelParams: map[string]any{"name": name},
				Kind:        fieldWellKnown,
				Required:    true,
				Overridable: true,
				ConfigKey:   ctx.configKey(candidates...),
				LookupPaths: candidates,
			})
		}
	}

	// 配置文件里的其余叶子（凭据、连接串等）在解析完固定字段后逐个成字段，
	// 见 resolveFields：已被固定字段读走的键不会再重复出现。
	return defs
}

// configKey 选出字段落盘时使用的键路径：
// 优先沿用配置里已经存在的键（保留服务自己的形状），否则用第一个候选。
func (ctx *serviceContext) configKey(candidates ...string) string {
	if len(candidates) == 0 {
		return ""
	}
	for _, candidate := range candidates {
		if _, ok := ctx.config.lookup(candidate); ok {
			return candidate
		}
	}
	return candidates[0]
}

// leafLabel 由叶子路径推导展示名。
func leafLabel(leaf string) string {
	parts := strings.Split(leaf, ".")
	return parts[len(parts)-1]
}

// resolveFields 解析该服务的全部字段。
// 顺序：先固定字段（它们会占用配置里的键），再补配置文件里的其余叶子，
// 避免同一个配置键在表单里出现两次。
func resolveFields(ctx *serviceContext, mode string, edits editSet) {
	for _, def := range buildFieldDefs(ctx, mode) {
		ctx.fields = append(ctx.fields, resolveField(ctx, def, edits))
	}
	for _, leaf := range ctx.config.leaves() {
		if ctx.consumed[leaf] {
			continue
		}
		def := fieldDef{
			Path:        "config." + leaf,
			Label:       leafLabel(leaf),
			LabelCode:   "settings_field_label_config_leaf",
			LabelParams: map[string]any{"leaf": leaf},
			Kind:        fieldConfigLeaf,
			Secret:      isSecretField(leaf),
			Overridable: true,
			ConfigKey:   leaf,
			LookupPaths: []string{leaf},
		}
		ctx.fields = append(ctx.fields, resolveField(ctx, def, edits))
	}
}

// resolveField 按四级优先级解析单个字段。
func resolveField(ctx *serviceContext, def fieldDef, edits editSet) resolvedField {
	out := resolvedField{
		ResolvedField: models.ResolvedField{
			Path:        qualifiedPath(ctx.entry.Project, def.Path),
			Label:       models.Msg(def.LabelCode, def.Label, def.LabelParams),
			Secret:      def.Secret,
			Overridable: def.Overridable,
		},
		Project:   ctx.entry.Project,
		FieldPath: def.Path,
		ConfigKey: def.ConfigKey,
		Required:  def.Required,
	}

	inherited, source, origin, ok := resolveInherited(ctx, def)
	out.Inherited, out.HasInherited = inherited, ok
	out.Effective, out.HasEffective = inherited, ok
	out.Source, out.Origin = source, origin
	if !ok {
		out.Source = models.SourceUnresolved
		out.Origin = ""
	}

	// ① 操作员本次的显式编辑（最高优先级）。
	if edited, has := edits.lookup(ctx.entry.Project, def.Path); has {
		if def.Secret && edited == "" {
			// 掩码字段留空 = 沿用既有凭据（规格 §One settings form）。
		} else {
			out.Effective, out.HasEffective = edited, true
			out.Source = models.SourceOperatorEdit
			out.Origin = "操作员显式编辑"
			out.OriginCode = "settings_origin_operator_edit"
			out.Changed = !ok || inherited != edited
		}
	}

	// 展示值：密字段只给掩码，old_value 一律不给。
	if def.Secret {
		if out.HasEffective {
			out.Value = SecretMask
		}
		out.OldValue = ""
	} else {
		out.Value = out.Effective
		out.OldValue = out.Inherited
	}
	return out
}

// resolveInherited 解析"忽略操作员编辑"时的生效值：② → ③ → ④。
func resolveInherited(ctx *serviceContext, def fieldDef) (string, models.FieldSource, string, bool) {
	if value, ok := manifestOverride(ctx, def); ok {
		return value, models.SourceManifestOverride, ctx.overrideOrigin(), true
	}
	if value, ok := configLookup(ctx, def); ok {
		return value, models.SourceServiceConfig, ctx.config.path, true
	}
	if value, ok := declaredDefault(ctx, def); ok {
		return value, models.SourceDeclaredDefault, ctx.entry.ManifestPath, true
	}
	return "", models.SourceUnresolved, "", false
}

// overrideOrigin 是根实例清单覆盖项的来源位置。
func (ctx *serviceContext) overrideOrigin() string {
	if ctx.rootEntry == nil {
		return ""
	}
	return fmt.Sprintf("%s[%s]", ctx.entry.rootManifestPath, ctx.rootEntry.Path)
}

// manifestOverride 读取根实例清单里的显式部署覆盖（②）。
func manifestOverride(ctx *serviceContext, def fieldDef) (string, bool) {
	root := ctx.rootEntry
	if root == nil {
		return "", false
	}
	switch {
	case def.Path == "install_dir":
		if value := strings.TrimSpace(root.InstallDir); value != "" {
			return value, true
		}
	case def.Path == "public_url":
		if value := strings.TrimSpace(root.PublicURL); value != "" {
			return value, true
		}
	case def.Path == "hosting":
		if value := strings.TrimSpace(root.Hosting); value != "" {
			return value, true
		}
	case strings.HasPrefix(def.Path, "ports."):
		name := strings.TrimPrefix(def.Path, "ports.")
		if value, ok := root.Ports[name]; ok && value > 0 {
			return strconv.Itoa(value), true
		}
	case def.Kind == fieldConfigLeaf:
		leaf := strings.TrimPrefix(def.Path, "config.")
		for _, key := range []string{leaf, def.Path} {
			if raw, ok := root.Credentials[key]; ok {
				text := configValueToString(raw)
				if text != "" {
					return text, true
				}
			}
		}
	}
	return "", false
}

// configLookup 读取服务配置文件里的值（③）。
func configLookup(ctx *serviceContext, def fieldDef) (string, bool) {
	for _, candidate := range def.LookupPaths {
		value, ok := ctx.config.lookup(candidate)
		if !ok {
			continue
		}
		ctx.consumed[candidate] = true
		text := configValueToString(value)
		if text == "" {
			continue
		}
		return text, true
	}
	return "", false
}

// declaredDefault 读取部署清单里声明的默认值（④）。
func declaredDefault(ctx *serviceContext, def fieldDef) (string, bool) {
	if strings.HasPrefix(def.Path, "ports.") {
		name := strings.TrimPrefix(def.Path, "ports.")
		if ctx.entry.Manifest != nil {
			for _, port := range ctx.entry.Manifest.Ports {
				if strings.TrimSpace(port.Name) == name && port.Port > 0 {
					return strconv.Itoa(port.Port), true
				}
			}
		}
	}
	if def.Path == "document_root" && ctx.entry.isStatic() {
		root := strings.TrimSpace(ctx.entry.Manifest.StaticAssets)
		if root != "" {
			if filepath.IsAbs(root) {
				return filepath.Clean(root), true
			}
			return filepath.Join(ctx.entry.SourceDir, filepath.FromSlash(root)), true
		}
	}
	// 部署清单可选扩展 facts.defaults（声明的默认值）。
	for _, key := range []string{def.Path, strings.TrimPrefix(def.Path, "config.")} {
		if raw, ok := ctx.entry.Defaults[key]; ok {
			text := configValueToString(raw)
			if text != "" {
				return text, true
			}
		}
	}
	return "", false
}

// qualifiedPath 生成计划里唯一的字段路径：<项目>.<字段路径>。
// 同一字段路径可出现在多个服务上，路径必须能定位到具体服务。
func qualifiedPath(project, fieldPath string) string {
	return project + "." + fieldPath
}

// fileDigest 是被读取的源配置文件的摘要。
type fileDigest struct {
	path   string
	digest string
}

// computeRevision 计算预览修订号：输入 + 每个被读取的源配置文件摘要。
// 规格 §One settings form：源配置变化必须让预览失效。
func computeRevision(mode, rootManifestPath, sourceRoot string, selected []string, edits json.RawMessage, files []fileDigest) string {
	parts := []string{
		"mode=" + strings.ToLower(strings.TrimSpace(mode)),
		"root=" + normalizePath(rootManifestPath),
		"source=" + normalizePath(sourceRoot),
		"selected=" + strings.Join(sortedUnique(selected), ","),
		"edits=" + canonicalEdits(edits),
	}
	digests := make([]string, 0, len(files))
	for _, file := range files {
		digests = append(digests, "file="+normalizePath(file.path)+"#"+file.digest)
	}
	sort.Strings(digests)
	parts = append(parts, digests...)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

// canonicalEdits 把编辑规范化成稳定字符串。
func canonicalEdits(raw json.RawMessage) string {
	set, err := parseEdits(raw)
	if err != nil {
		return ""
	}
	lines := []string{}
	for _, project := range sortedStringKeys(set.perProject) {
		fields := set.perProject[project]
		for _, field := range sortedStringKeys(fields) {
			lines = append(lines, "p:"+project+"/"+field+"="+fields[field])
		}
	}
	for _, key := range sortedStringKeys(set.bare) {
		lines = append(lines, "b:"+key+"="+set.bare[key])
	}
	sort.Strings(lines)
	return strings.Join(lines, ";")
}

// normalizePath 把路径归一化成绝对干净路径（空路径保持空）。
func normalizePath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return filepath.Clean(trimmed)
	}
	return filepath.Clean(abs)
}

func sortedUnique(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out
}

// isWithinRoot 判断路径是否位于根目录之下（含根目录自身）。
func isWithinRoot(path, root string) bool {
	if root == "" {
		return false
	}
	cleanPath := filepath.Clean(path)
	cleanRoot := filepath.Clean(root)
	if cleanPath == cleanRoot {
		return true
	}
	rel, err := filepath.Rel(cleanRoot, cleanPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
