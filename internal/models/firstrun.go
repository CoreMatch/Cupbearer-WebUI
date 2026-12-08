package models

import "time"

// 本文件定义 Armorial 开荒（first-run）流程的跨模块共享契约，
// 对应规格 knowledge/0009-armorial-first-run.md（Product specification · 2026-12-07）。
//
// 命名与字段语义严格对齐规格：
//   - 字段来源四级优先级见 FieldSource（§One settings form）；
//   - 实例清单结构契约见 MC-Contract 的 cupbearer-instance-v1.schema.json；
//   - 预览/回执/清单模型对应 §Completion and acceptance 与 §Import, adoption and restore。

// OperationKind 区分开荒操作的两种入口。
type OperationKind string

const (
	// OperationKindBareMetal：全新裸金属部署。
	OperationKindBareMetal OperationKind = "baremetal"
	// OperationKindImport：导入既有安装（采纳或恢复）。
	OperationKindImport OperationKind = "import"
)

// OperationMode 区分导入分支下的两种动作。
type OperationMode string

const (
	// ModeAdopt：采纳既有安装。
	ModeAdopt OperationMode = "adopt"
	// ModeRestore：恢复既有部署。
	ModeRestore OperationMode = "restore"
)

// OperationStatus 是操作的生命周期状态。规格要求：同一操作 ID 续跑，
// 只有分支特定的检查通过才产生完成回执。
type OperationStatus string

const (
	OperationStatusDraft     OperationStatus = "draft"
	OperationStatusPreviewed OperationStatus = "previewed"
	OperationStatusApplied   OperationStatus = "applied"
	OperationStatusCompleted OperationStatus = "completed"
	OperationStatusFailed    OperationStatus = "failed"
	OperationStatusCancelled OperationStatus = "cancelled"
)

// FieldSource 是字段生效值的来源，对应规格 §One settings form 的四级优先级：
// 1) 操作员本次显式编辑 → 2) 根实例清单的显式部署覆盖 → 3) 服务配置读值 → 4) 声明的默认值。
type FieldSource string

const (
	SourceOperatorEdit     FieldSource = "operator_edit"
	SourceManifestOverride FieldSource = "manifest_override"
	SourceServiceConfig    FieldSource = "service_config"
	SourceDeclaredDefault  FieldSource = "declared_default"
	// SourceUnresolved 表示四级都没解析出可用值，需要操作员关注。
	SourceUnresolved FieldSource = "unresolved"
)

// ResolvedField 是一个已解析字段的生效值与来源。
type ResolvedField struct {
	// Path 是字段路径（如 server.http.port / public_url）。
	Path string `json:"path"`
	// Label 是界面展示名（结构化文案：code + 回退中文）。
	Label Message `json:"label"`
	// Value 是生效值；Secret 为真时只放掩码，不放明文。
	Value string `json:"value,omitempty"`
	// OldValue 是变更前的值，仅非密字段返回。
	OldValue string `json:"old_value,omitempty"`
	// Secret 标记该字段为凭据类字段。
	Secret bool `json:"secret"`
	// Source 是生效值来源。
	Source FieldSource `json:"source"`
	// Origin 指出来源位置（文件路径或清单条目；操作员编辑时为中文回退文本）。
	Origin string `json:"origin,omitempty"`
	// OriginCode 是 Origin 为结构化文案时的机器键（如操作员显式编辑）。
	OriginCode string `json:"origin_code,omitempty"`
	// Overridable 表示操作员是否可编辑该字段。
	Overridable bool `json:"overridable"`
}

// HostingOwner 描述某个站点的托管归属。
type HostingOwner string

const (
	HostingNone     HostingOwner = "none"
	HostingCaddy    HostingOwner = "caddy"
	HostingExternal HostingOwner = "external"
	HostingPanel    HostingOwner = "panel"
)

// Listener 是一个命名监听器，对应规格 §Ports, domains and serving the WebUI。
type Listener struct {
	Name string `json:"name"`
	Port int    `json:"port"`
	// Bind 是绑定地址。
	Bind string `json:"bind,omitempty"`
	// PublicHostname 是可选的公开主机名。
	PublicHostname string `json:"public_hostname,omitempty"`
	// HostingOwner 是托管归属。
	HostingOwner HostingOwner `json:"hosting_owner"`
	// Static 标记静态站点（静态站有公开地址与文档根）。
	Static bool `json:"static,omitempty"`
	// DocumentRoot 是静态站点的文档根。
	DocumentRoot string `json:"document_root,omitempty"`
}

// SDKCapability 描述服务的 WebUI SDK 能力事实。
// 规格要求浏览器端绝不从名称推断，必须由服务生产者的部署清单随版本发布；
// 能力未知时必须在应用前解决。
type SDKCapability string

const (
	// SDKCapabilityUnknown：清单未声明能力信息（可能是 legacy 条目）。
	SDKCapabilityUnknown SDKCapability = "unknown"
	// SDKCapabilityDeclared：清单声明了 SDK 身份。
	SDKCapabilityDeclared SDKCapability = "declared"
	// SDKCapabilityFree：清单明确声明为已验证的 SDK-free 发布。
	SDKCapabilityFree SDKCapability = "sdk_free"
)

// ServiceSelection 是服务选择模型中的一个服务。
type ServiceSelection struct {
	Project string `json:"project"`
	Version string `json:"version"`
	// Required 标记该服务是依赖闭包中的必需项。
	Required bool `json:"required"`
	// Locked 表示该条目被勾选并锁定（Core 与 Armorial WebUI 在新部署与整实例恢复中锁定）。
	Locked bool `json:"locked"`
	// LockReason 说明为何被锁定（结构化文案）。
	LockReason *Message `json:"lock_reason,omitempty"`
	// SDK 是声明的 SDK 身份（若有）。
	SDK string `json:"sdk,omitempty"`
	// SDKCapability 是能力事实。
	SDKCapability SDKCapability `json:"sdk_capability"`
	// Digest 是内容摘要。
	Digest string `json:"digest,omitempty"`
	// DependsOn 是该服务声明的依赖项目 ID。
	DependsOn []string `json:"depends_on,omitempty"`
	// Listeners 是该服务声明的命名监听器。
	Listeners []Listener `json:"listeners,omitempty"`
	// DataDirs 是声明的持久目录。
	DataDirs []string `json:"data_dirs,omitempty"`
	// External 标记外部依赖（MySQL/Redis 等），需要单独说明连接或供应要求。
	External bool `json:"external,omitempty"`
	// ExternalRequirement 描述外部依赖的连接或供应要求。
	ExternalRequirement string `json:"external_requirement,omitempty"`
}

// PlanFileChange 是预览中的一处文件变更。
type PlanFileChange struct {
	// Path 是将被写入的配置文件路径。
	Path string `json:"path"`
	// Field 是字段路径。
	Field string `json:"field"`
	// OldValue / NewValue 仅对非密字段给出；密字段只给 Secret=true。
	OldValue string `json:"old_value,omitempty"`
	NewValue string `json:"new_value,omitempty"`
	Secret   bool   `json:"secret,omitempty"`
	// Rotation 标记该变更属于凭据轮换（规格 §Rotation）。
	Rotation bool `json:"rotation,omitempty"`
	// AffectedClients 列出受影响的消费方身份（轮换场景）。
	AffectedClients []string `json:"affected_clients,omitempty"`
}

// PreviewPlan 是审查并应用前的预览结果，对应规格 §One settings form 与 §Adopt。
type PreviewPlan struct {
	// Revision 是预览修订号；输入或源配置变化后失效，应用请求必须带上它。
	Revision string `json:"revision"`
	// Fields 是逐字段的生效值与来源。
	Fields []ResolvedField `json:"fields"`
	// Changes 是将要写入的文件变更。
	Changes []PlanFileChange `json:"changes"`
	// Consumers 是受影响消费方。
	Consumers []string `json:"consumers"`
	// Reloads 是需要 reload/restart 的组件。
	Reloads []string `json:"reloads"`
	// Blockers 是阻断应用的问题（空切片表示可应用）。
	Blockers []Message `json:"blockers"`
	// AdoptionGaps 是采纳分支下"登记观察到的安装、组件待补齐"的缺口
	// （规格 §Adoption gaps and external handoffs：缺少 SDK Handler 或
	// 缺少的必需依赖不再阻断 apply，而是记为缺口）。
	AdoptionGaps []MissingComponent `json:"adoption_gaps,omitempty"`
	// Selections 是本次生效的服务集合快照。
	Selections []ServiceSelection `json:"selections,omitempty"`
}

// MissingComponent 是一个"已接管但组件缺失"的缺口条目，对应回执上的
// 已接管 · 缺少 <组件>，以及 补齐部署 草稿的预选依据（规格 §Adoption gaps）。
type MissingComponent struct {
	// Project 是缺失组件的项目 ID。
	Project string `json:"project"`
	// Reason 说明缺口来源（哪个服务声明了该依赖/能力），结构化文案。
	Reason Message `json:"reason"`
}

// ApplyResult 是应用预览后的结果。
type ApplyResult struct {
	OperationID string `json:"operation_id"`
	// Applied 表示是否真正写入了变更。
	Applied bool `json:"applied"`
	// WrittenFiles 是被写入的文件列表。
	WrittenFiles []string `json:"written_files,omitempty"`
	// InventoryOnly 表示这是零变更计划：只写清单，不动运行进程。
	InventoryOnly bool `json:"inventory_only"`
	// PendingActions 是需要操作员手动完成的动作（如外部管理器的手工 reload）。
	PendingActions []Message `json:"pending_actions,omitempty"`
	// AdoptionGaps 是本次应用登记的接管缺口（仅采纳分支），回执据此呈现
	// 已接管 · 缺少 <组件>。
	AdoptionGaps []MissingComponent `json:"adoption_gaps,omitempty"`
}

// ImportSourceKind 是导入来源的四种显式输入。
type ImportSourceKind string

const (
	// SourceServerManifest：服务器端清单路径。
	SourceServerManifest ImportSourceKind = "server_manifest_path"
	// SourceServerArchive：服务器端归档路径。
	SourceServerArchive ImportSourceKind = "server_archive_path"
	// SourceUploadedManifest：上传的清单。
	SourceUploadedManifest ImportSourceKind = "uploaded_manifest"
	// SourceUploadedArchive：上传的归档。
	SourceUploadedArchive ImportSourceKind = "uploaded_archive"
)

// ImportSource 描述一次导入检视的输入。
type ImportSource struct {
	Kind ImportSourceKind `json:"kind"`
	// Path 用于服务器端两种来源；必须是配置导入根内的路径。
	Path string `json:"path,omitempty"`
	// UploadID 用于上传两种来源，指向暂存区条目。
	UploadID string `json:"upload_id,omitempty"`
}

// ImportService 是导入检视出的一个服务。
type ImportService struct {
	// Path 是清单中给出的源路径（相对实例清单解析）。
	Path string `json:"path"`
	// Project 是项目 ID，来自开发者清单；目录名不携带身份。
	Project string `json:"project"`
	// Version 是服务版本。
	Version string `json:"version"`
	// DependsOn 是声明的依赖项目 ID。
	DependsOn []string `json:"depends_on,omitempty"`
	// Listeners 是声明的命名监听器。
	Listeners []Listener `json:"listeners,omitempty"`
	// DataDirs 是声明的持久目录。
	DataDirs []string `json:"data_dirs,omitempty"`
	// SDKCapability 是 SDK 能力事实。
	SDKCapability SDKCapability `json:"sdk_capability"`
	// SDK 是声明的 SDK 身份。
	SDK string `json:"sdk,omitempty"`
	// ManifestPath 是开发者清单在源内的实际路径。
	ManifestPath string `json:"manifest_path,omitempty"`
	// ConfigPath 是随附的服务配置文件路径（若存在）。
	ConfigPath string `json:"config_path,omitempty"`
	// Hosting 是实例清单给出的托管选择。
	Hosting HostingOwner `json:"hosting,omitempty"`
	// InstallDir 是部署目标目录。
	InstallDir string `json:"install_dir,omitempty"`
	// PublicURL 是实例清单给出的公开地址。
	PublicURL string `json:"public_url,omitempty"`
}

// ImportBackup 是导入检视出的一个备份项。
type ImportBackup struct {
	// Service 是所属服务项目 ID。
	Service string `json:"service"`
	// Path 是备份文件路径（相对实例清单解析）。
	Path string `json:"path"`
	// Database 是声明的目标数据库名；绝不从文件名推断。
	Database string `json:"database,omitempty"`
}

// ImportInventory 是导入检视的统一清单。规格要求：两种传输（服务器端/上传）
// 喂同一个检视器，相同内容返回相同清单。
type ImportInventory struct {
	// SourceKind 是本次检视的来源类型。
	SourceKind ImportSourceKind `json:"source_kind"`
	// Digest 是输入内容的摘要，相同内容必须得到相同摘要。
	Digest string `json:"digest"`
	// ManifestVersion 是实例清单版本。
	ManifestVersion int `json:"manifest_version"`
	// Kind 是清单种类（instance / service）。
	Kind string `json:"kind"`
	// Supervisor 是清单声明的主管器。
	Supervisor string `json:"supervisor,omitempty"`
	// Services 是检视出的服务。
	Services []ImportService `json:"services"`
	// Backups 是检视出的备份项。
	Backups []ImportBackup `json:"backups"`
	// Missing 是缺失的产物/备份项。
	Missing []string `json:"missing,omitempty"`
	// Unsupported 是不受支持的声明。
	Unsupported []string `json:"unsupported,omitempty"`
	// RequiredCredentials 是所需凭据。
	RequiredCredentials []string `json:"required_credentials,omitempty"`
	// Errors 是检视期拒绝原因（归档穿越、逃链、重复目标、无效清单、超限展开、校验和不符）。
	Errors []string `json:"errors,omitempty"`
}

// Receipt 是分支特定的完成回执，对应规格 §Completion and acceptance。
type Receipt struct {
	// OperationID 是产生该回执的操作。
	OperationID string `json:"operation_id"`
	// Kind / Mode 标明回执属于哪个分支。
	Kind OperationKind `json:"kind"`
	Mode OperationMode `json:"mode"`
	// Versions 记录确切选中的版本。
	Versions map[string]string `json:"versions,omitempty"`
	// ServiceIDs 记录选中的服务 ID。
	ServiceIDs []string `json:"service_ids,omitempty"`
	// SDKBuildRevision 记录 SDK 构建修订号（适用时）。
	SDKBuildRevision map[string]string `json:"sdk_build_revision,omitempty"`
	// DataVerified 记录已校验的数据项。
	DataVerified []string `json:"data_verified,omitempty"`
	// PublicURL 是公开地址。
	PublicURL string `json:"public_url,omitempty"`
	// HostingOwner 是托管归属。
	HostingOwner HostingOwner `json:"hosting_owner,omitempty"`
	// Homepage 是给操作员的主页（绝不能是 CB 登录页或 SDK Handler 控制端点）。
	Homepage string `json:"homepage,omitempty"`
	// FilesReadyForHandoff 表示外部托管下"文件就绪待交接"。
	FilesReadyForHandoff bool `json:"files_ready_for_handoff,omitempty"`
	// PublishedRoot 是静态文件的发布根（外部托管交接用）。
	PublishedRoot string `json:"published_root,omitempty"`
	// PublishedRevision 是已发布的前端修订号（构建修订或资源标识）。
	PublishedRevision string `json:"published_revision,omitempty"`
	// FilesPublishedAt 是"静态文件已发布"结果的独立时间戳。
	FilesPublishedAt time.Time `json:"files_published_at,omitempty"`
	// HomepageCheckedAt 是"首页待验证"最近一次检查时间（失败也记录）。
	HomepageCheckedAt time.Time `json:"homepage_checked_at,omitempty"`
	// HomepageVerifiedAt 是"首页已验证"的时间戳；待验证时为零值。
	HomepageVerifiedAt time.Time `json:"homepage_verified_at,omitempty"`
	// HomepageVerifyNote 是最近一次验证的结论或失败原因。
	HomepageVerifyNote string `json:"homepage_verify_note,omitempty"`
	// HomepageVerified 表示主页已验证。
	HomepageVerified bool `json:"homepage_verified,omitempty"`
	// MissingComponents 登记"已接管但组件缺失"的缺口（规格 §Adoption gaps：
	// 缺少 SDK Handler 时确认接管仍注册观察到的安装）。
	MissingComponents []MissingComponent `json:"missing_components,omitempty"`
	// Degraded 记录降级项（如某个服务缺席或健康降级）。
	Degraded []string `json:"degraded,omitempty"`
	// CompletedAt 是完成时间。
	CompletedAt time.Time `json:"completed_at"`
}

// Operation 是一次开荒操作的持久化记录。
type Operation struct {
	ID string `json:"id"`
	// Kind / Mode 标明分支。
	Kind OperationKind `json:"kind"`
	Mode OperationMode `json:"mode"`
	// Status 是生命周期状态。
	Status OperationStatus `json:"status"`
	// Draft 是操作员输入（草稿）；不得含明文密钥。
	Draft map[string]any `json:"draft,omitempty"`
	// PreviewRevision 是最近一次预览的修订号。
	PreviewRevision string `json:"preview_revision,omitempty"`
	// Inventory 是导入检视结果（导入分支）。
	Inventory *ImportInventory `json:"inventory,omitempty"`
	// Receipt 是完成回执。
	Receipt *Receipt `json:"receipt,omitempty"`
	// Settings 是最近一次预览/应用携带的清单上下文（补齐部署草稿复用）。
	Settings *SettingsContext `json:"settings,omitempty"`
	// AdoptionGaps 是最近一次应用登记的接管缺口（complete 时并入回执）。
	AdoptionGaps []MissingComponent `json:"adoption_gaps,omitempty"`
	// RunSteps 是执行账本的逐项检查点（规格 §Import and execution screens）。
	RunSteps []OperationRunStep `json:"run_steps,omitempty"`
	// RollbackPoints 是替换前的回滚点引用。
	RollbackPoints []RollbackPoint `json:"rollback_points,omitempty"`
	// Blockers 记录阻断项。
	Blockers []string `json:"blockers,omitempty"`
	// CreatedAt / UpdatedAt 是时间戳。
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SettingsContext 是一次操作最近携带的清单上下文（非敏感字段），
// 供 补齐部署 草稿在服务端复用同一目录发现范围（规格 §Adoption gaps）。
type SettingsContext struct {
	Mode             string   `json:"mode"`
	RootManifestPath string   `json:"root_manifest_path,omitempty"`
	SourceRoot       string   `json:"source_root,omitempty"`
	SelectedProjects []string `json:"selected_projects,omitempty"`
}

// OperationStepStatus 是执行记录里单个资源步骤的状态。
// 规格 §Import and execution screens：区分等待操作员、运行中、完成、失败、已恢复。
type OperationStepStatus string

const (
	RunStepWaitingOperator OperationStepStatus = "waiting_operator"
	RunStepRunning         OperationStepStatus = "running"
	RunStepCompleted       OperationStepStatus = "completed"
	RunStepFailed          OperationStepStatus = "failed"
	RunStepRecovered       OperationStepStatus = "recovered"
)

// OperationRunStep 是操作执行账本里的一条逐项检查点：资源、动作、状态、时间与结果。
// 规格要求换一个浏览器打开同一次运行必须看到同样的检查点，因此账本落服务端。
type OperationRunStep struct {
	// Name 是步骤键（同一操作内唯一，重复登记视为覆盖更新）。
	Name string `json:"name"`
	// Resource 是被操作的资源（服务、数据库、目录…）。
	Resource string `json:"resource"`
	// Action 是资源上的动作。
	Action string `json:"action"`
	// Status 是步骤状态。
	Status OperationStepStatus `json:"status"`
	// Result 是给人看的结果或失败原因。
	Result string `json:"result,omitempty"`
	// StartedAt / FinishedAt 是步骤时间。
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	// RollbackPointRef 指向失败/恢复时可用的回滚点 ID。
	RollbackPointRef string `json:"rollback_point_ref,omitempty"`
	// StagedCredential 标记本步骤使用暂存凭据续跑（明文永不入账）。
	StagedCredential bool `json:"staged_credential,omitempty"`
}

// RollbackPoint 是一次替换/恢复前留下的回滚点引用。
// 规格 §Import and execution screens：查看回滚点展示受影响目标与恢复状态。
// 备份本体归 Cupbearer 侧；面板只登记引用与受影响目标。
type RollbackPoint struct {
	// ID 是回滚点键。
	ID string `json:"id"`
	// Target 是被替换的目标（数据库名 / 目录 / 服务）。
	Target string `json:"target"`
	// Kind 是目标种类（database / directory / service）。
	Kind string `json:"kind"`
	// BackupIdentity 是 Cupbearer 侧备份的身份引用。
	BackupIdentity string `json:"backup_identity,omitempty"`
	// CreatedAt 是回滚点登记时间。
	CreatedAt time.Time `json:"created_at"`
	// RecoveryState 是恢复状态（available / restored / discarded）。
	RecoveryState string `json:"recovery_state,omitempty"`
}
