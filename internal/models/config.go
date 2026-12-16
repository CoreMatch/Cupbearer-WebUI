package models

type Config struct {
	Version   string          `yaml:"version" json:"version"`
	Server    ServerConfig    `yaml:"server" json:"server"`
	Cupbearer CupbearerConfig `yaml:"cupbearer" json:"cupbearer"`
	State     StateConfig     `yaml:"state" json:"state"`
}

type ServerConfig struct {
	Listen        string `yaml:"listen" json:"listen"`
	PublicBaseURL string `yaml:"public_base_url" json:"public_base_url"`
	FrontendDist  string `yaml:"frontend_dist" json:"frontend_dist"`
	// LoopbackSession 为 true 时：来自回环地址的请求免登录（会话门放行）。
	// 仅用于 Cupbearer 自动拉起的受管形态——面板被钉在 127.0.0.1，回环信任
	// 与既有"SSH 隧道即本人访问"的运维约定同级；部署凭据仍由服务端持有并
	// 转发，浏览器永远接触不到。独立部署形态默认 false（零回归）。
	// 回环判定依赖 Context.ClientIP()，其安全性由下方 TrustedProxies 保证。
	LoopbackSession bool `yaml:"loopback_session" json:"loopback_session"`
	// TrustedProxies 显式列出可信反向代理的来源（IP 或 CIDR）。默认空 =
	// 不信任任何代理：ClientIP() 一律取直连远端地址，伪造
	// X-Forwarded-For: 127.0.0.1 无法冒充回环绕过登录门。仅当面板真的置于
	// 反代之后时才配置；此时反代必须用真实客户端 IP 覆写 X-Forwarded-For，
	// 且防火墙只放行代理来源，否则等价于把伪造权交给任何能直连的人。
	TrustedProxies []string `yaml:"trusted_proxies" json:"trusted_proxies"`
	// CookieSecure 控制会话 Cookie 的 Secure 位。默认 false 兼容本机 HTTP；
	// 面板经 HTTPS 对外暴露时必须置 true（否则 Cookie 可能经明文链路泄露）。
	CookieSecure bool `yaml:"cookie_secure" json:"cookie_secure"`
	// ImportRoots 是允许检视的服务器端导入根。规格要求：服务器端清单/归档的
	// 绝对源路径必须落在配置的导入根内；留空 = 禁止服务器端来源（仅允许上传）。
	ImportRoots []string `yaml:"import_roots" json:"import_roots"`
	// ImportMaxBytes 是单次导入检视允许展开的最大字节数（防止超限展开）。
	// 0 = 使用默认值 512MiB。
	ImportMaxBytes int64 `yaml:"import_max_bytes" json:"import_max_bytes"`
}

// CupbearerConfig 描述上游 HA-Cupbearer 的连接方式。
// Token 是 Cupbearer 变更端点（部署/回滚）的部署凭据，即既有的运维身份：
//   - 服务端代理变更请求时注入 X-Deploy-Token 请求头转发，绝不下发到浏览器；
//   - 面板登录会话复用它做验证（作者决策：不为面板另起账号体系）；
//   - json 标签为 "-"，保证任何 JSON 序列化（含 /api/config）都不回显。
//
// 留空时保持历史行为：免登录、变更代理 fail-closed（503）。
// 历史配置段名 deployer 由 config.Load 兼容映射到本段（见 internal/config）。
type CupbearerConfig struct {
	BaseURL string `yaml:"base_url" json:"base_url"`
	Token   string `yaml:"token" json:"-"`
	// DistributionURL 是分发节点监听器（/v1/admin/nodes 注册表所在）的可达
	// 地址，如 http://127.0.0.1:2881。留空 = 由面板按 /api/v1/deploy/status
	// 的 distribution.listen 字段派生（同主机换端口）。
	DistributionURL string `yaml:"distribution_url" json:"distribution_url"`
	// DistributionAdminToken 是原站分发管理凭据（Bearer）。契约 1.2.0 起
	// 该凭据由面板服务端保管：发布维护（yank/unyank/deprecate）与下游节点
	// 注册表调用时由后端注入 Authorization 头，浏览器不再上送、任何接口
	// 不回显（json:"-"）。
	DistributionAdminToken string `yaml:"distribution_admin_token" json:"-"`
	// SetupGuideURL 是下游节点登记回执里给操作者的配置指引地址（可选）。
	// 留空时面板不编造链接，回执里就不出现 setup_guide_url。
	SetupGuideURL string `yaml:"setup_guide_url" json:"setup_guide_url,omitempty"`
	// OperatorToken 是站点采纳/退役批准的操作员凭据（契约 cupbearer-webui
	// 1.4.0，上游 ha-cupbearer operatorToken 方案）。与部署凭据相互独立：
	// 普通登录/部署权限不能替代它。服务端保管、出站注入 X-Operator-Token，
	// 绝不下发浏览器（json:"-"）；未配置时相关动作 fail-closed（503
	// operator_token_missing），UI 控件按同一判定禁用。
	OperatorToken string `yaml:"operator_token" json:"-"`
}

type StateConfig struct {
	ProjectsPath string `yaml:"projects_path" json:"projects_path"`
	// SessionsPath 是登录会话的落盘路径。会话服务端永不过期，落盘保证
	// 服务重启后已登录的浏览器无需重新登录。留空 = 纯内存（重启丢会话）。
	SessionsPath string `yaml:"sessions_path" json:"sessions_path"`
	// OperationsPath 是开荒操作（草稿/预览/回执）的落盘路径。
	// 规格要求刷新按服务端草稿或 run ID 续跑，故操作状态必须落盘。
	OperationsPath string `yaml:"operations_path" json:"operations_path"`
	// MirrorOpsPath 是镜像专区/交付快照变更台账的落盘路径（契约 1.2.0：
	// 触发同步、应用策略、注册/撤销节点、发布维护、批准/应用、删快照都要
	// 在服务端留操作记录）。留空时用默认 ./data/mirror-ops.json。
	MirrorOpsPath string `yaml:"mirror_ops_path" json:"mirror_ops_path"`
	// ImportStagingDir 是上传导入内容的私有暂存区。预览期只读检视，
	// 不写库、不启动服务、不生成凭据。
	ImportStagingDir string `yaml:"import_staging_dir" json:"import_staging_dir"`
}

func DefaultConfig() *Config {
	return &Config{
		Version: "1",
		Server: ServerConfig{
			// 2771 = MV 裸金属生产端口（与 config.example.yaml、deploy-manifest
			// 一致）；历史容器模板/代码默认曾误写 18081，已统一到 2771。
			Listen:        ":2771",
			PublicBaseURL: "http://127.0.0.1:2771",
			FrontendDist:  "./frontend/dist",
			// 安全默认：不信任任何代理（ClientIP 取直连远端），Cookie 不带
			// Secure（兼容本机 HTTP）。二者均为可配置项，见 ServerConfig。
			TrustedProxies: nil,
			CookieSecure:   false,
			// 服务器端导入来源默认禁用（仅允许上传来源），需显式配置导入根。
			ImportRoots:    nil,
			ImportMaxBytes: 0,
		},
		Cupbearer: CupbearerConfig{
			BaseURL: "http://127.0.0.1:2700",
		},
		State: StateConfig{
			ProjectsPath:     "./data/projects.json",
			SessionsPath:     "./data/sessions.json",
			OperationsPath:   "./data/operations.json",
			MirrorOpsPath:    "./data/mirror-ops.json",
			ImportStagingDir: "./data/import-staging",
		},
	}
}
