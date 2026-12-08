package models

// 开荒后设置（规格 knowledge/0009-armorial-first-run.md §Post-setup
// settings — proposed first version）。总览是纯读聚合：打开页面只发生
// 读取；编辑走实例范围草稿复用开荒编辑器，应用仍走同一个预览/应用引擎。

// PostSetupInstance 标识总览锚定的实例（清单上下文）。
type PostSetupInstance struct {
	Mode             string `json:"mode"`
	RootManifestPath string `json:"root_manifest_path,omitempty"`
	SourceRoot       string `json:"source_root,omitempty"`
}

// PostSetupPendingItem 是「待处理事项」的一行：指向精确的补救入口。
type PostSetupPendingItem struct {
	// Kind 是事项种类（missing_component / homepage_pending /
	// external_credential_consumer / interrupted_run）。
	Kind string `json:"kind"`
	// Title 是给人看的一句话（结构化文案）。
	Title Message `json:"title"`
	// Detail 补充上下文（结构化文案；引用上游原文时为纯回退文本）。
	Detail *Message `json:"detail,omitempty"`
	// OperationID 把事项挂回原运行（可续跑）。
	OperationID string `json:"operation_id,omitempty"`
	// Remedy 是补救入口（complete_draft / verify_homepage /
	// ledger_retry / edit_settings）。
	Remedy string `json:"remedy"`
}

// PostSetupService 是「服务与依赖」的一行。
type PostSetupService struct {
	Project       string        `json:"project"`
	Version       string        `json:"version,omitempty"`
	Manager       string        `json:"manager,omitempty"`
	Health        string        `json:"health,omitempty"`
	SDK           string        `json:"sdk,omitempty"`
	SDKCapability SDKCapability `json:"sdk_capability"`
	// MissingDependencies 是声明了但不在集合内的依赖。
	MissingDependencies []string `json:"missing_dependencies,omitempty"`
	Locked              bool     `json:"locked,omitempty"`
}

// PostSetupSite 是「访问与托管」的一行。
type PostSetupSite struct {
	Project          string       `json:"project"`
	PublicURL        string       `json:"public_url,omitempty"`
	Hosting          HostingOwner `json:"hosting"`
	StaticRoot       string       `json:"static_root,omitempty"`
	Revision         string       `json:"revision,omitempty"`
	HomepageVerified bool         `json:"homepage_verified"`
	LastCheckedAt    string       `json:"last_checked_at,omitempty"`
	VerifiedAt       string       `json:"verified_at,omitempty"`
	OperationID      string       `json:"operation_id,omitempty"`
}

// PostSetupCredential 是「凭据与授权」的一行（只给字段名，不给明文）。
type PostSetupCredential struct {
	Service          string   `json:"service"`
	Field            string   `json:"field"`
	Kind             string   `json:"kind"`
	AssignedServices []string `json:"assigned_services,omitempty"`
	LastVerified     string   `json:"last_verified,omitempty"`
}

// PostSetupRun 是「运行与恢复」的一行近期运行。
type PostSetupRun struct {
	OperationID    string          `json:"operation_id"`
	Kind           OperationKind   `json:"kind"`
	Mode           OperationMode   `json:"mode"`
	Status         OperationStatus `json:"status"`
	UpdatedAt      string          `json:"updated_at,omitempty"`
	FailedSteps    []string        `json:"failed_steps,omitempty"`
	RollbackPoints []RollbackPoint `json:"rollback_points,omitempty"`
	Interrupted    bool            `json:"interrupted,omitempty"`
}

// PostSetupOverview 是开荒后设置页的服务端总览。
type PostSetupOverview struct {
	Instance     PostSetupInstance      `json:"instance"`
	PendingItems []PostSetupPendingItem `json:"pending_items"`
	Services     []PostSetupService     `json:"services"`
	Sites        []PostSetupSite        `json:"sites"`
	Credentials  []PostSetupCredential  `json:"credentials"`
	Runs         []PostSetupRun         `json:"runs"`
	// Note 说明读取边界与尚未接线的上游（结构化文案）。
	Note Message `json:"note"`
}
