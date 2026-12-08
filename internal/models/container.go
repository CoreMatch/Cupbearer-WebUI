package models

// 容器编排开荒（规格 knowledge/0009-armorial-first-run.md
// §Container setup screens — proposed first version）。
// 单主机 Docker Compose 初版：五屏（容器环境 / 服务与镜像 / 网络与存储 /
// 确认容器编排 / 运行与交付）的数据契约。面板只做检视与计划，
// 不拉镜像、不起容器（预览无副作用）。

// ContainerEnvironment 是「容器环境」屏的探针结果。
type ContainerEnvironment struct {
	// Host 是目标 CB 主机标识。
	Host string `json:"host"`
	// DockerOK 标记 Docker 守护进程连通性。
	DockerOK bool `json:"docker_ok"`
	// DockerDetail 是失败时的具体前置条件说明（结构化文案；命令原始输出为回退文本）。
	DockerDetail *Message `json:"docker_detail,omitempty"`
	// ComposeOK 标记 docker compose 可用性。
	ComposeOK bool `json:"compose_ok"`
	// ComposeDetail 是失败说明（结构化文案）。
	ComposeDetail *Message `json:"compose_detail,omitempty"`
	// ProjectName 是 Compose 项目名。
	ProjectName string `json:"project_name"`
	// ProjectNameValid 标记项目名符合 compose 命名约束。
	ProjectNameValid bool `json:"project_name_valid"`
	// ExistingContainers / ExistingVolumes 是同名项目已占用的资源。
	ExistingContainers []string `json:"existing_containers,omitempty"`
	ExistingVolumes    []string `json:"existing_volumes,omitempty"`
	// Collides 标记项目名已存在：换一个名字，或走导入流程。
	Collides bool `json:"collides"`
}

// ContainerService 是「服务与镜像」屏的一行。
type ContainerService struct {
	Project string `json:"project"`
	Version string `json:"version,omitempty"`
	// Reason 是入选原因（被勾选 / 必需依赖 / SDK 事实），结构化文案。
	Reason Message `json:"reason"`
	// Architecture 是解析出的目标架构（上游未给出时为空）。
	Architecture string `json:"architecture,omitempty"`
	// Image 是父级发布元数据解析出的镜像引用；缺失即阻断该行。
	Image string `json:"image,omitempty"`
	// Digest 是可展开查看的镜像摘要。
	Digest string `json:"digest,omitempty"`
	// BaseWebUI 标记基础静态 WebUI：SDK Handler 缺席也有产物与托管去处。
	BaseWebUI bool `json:"base_webui,omitempty"`
	// HostingDestination 是静态产物的托管去处（外部托管根）。
	HostingDestination string `json:"hosting_destination,omitempty"`
	// Blocked 标记该行被阻断（缺兼容镜像或 Compose 服务映射）。
	Blocked bool `json:"blocked,omitempty"`
	// BlockReason 指向回版本 / 父级选择的修复路径（结构化文案）。
	BlockReason *Message `json:"block_reason,omitempty"`
}

// ContainerListener 是「网络与存储」屏的一个监听器：
// 容器监听端口与主机绑定地址、发布端口分开呈现。
type ContainerListener struct {
	Project         string `json:"project"`
	Name            string `json:"name"`
	ContainerPort   string `json:"container_port"`
	HostBind        string `json:"host_bind"`
	PublishedPort   string `json:"published_port"`
	InternalAddress string `json:"internal_address"`
}

// ContainerMount 是一个持久挂载。
type ContainerMount struct {
	Project       string `json:"project"`
	ContainerPath string `json:"container_path"`
	// HostPath 与 NamedVolume 二选一。
	HostPath    string `json:"host_path,omitempty"`
	NamedVolume string `json:"named_volume,omitempty"`
	// Existing 标记复用既有卷/目录（失败重试不得丢弃）。
	Existing bool `json:"existing"`
}

// ContainerExternalConnection 是外部 MySQL/Redis 连接说明。
type ContainerExternalConnection struct {
	Project     string `json:"project"`
	Requirement string `json:"requirement,omitempty"`
}

// ContainerPlan 是「确认容器编排」屏的完整计划（预览无拉取、无启动）。
type ContainerPlan struct {
	// Revision 绑定探针结果与选择集合：任何输入变化都会使其失效。
	Revision string `json:"revision"`
	// Environment 是容器环境探针快照。
	Environment ContainerEnvironment          `json:"environment"`
	Services    []ContainerService            `json:"services"`
	Listeners   []ContainerListener           `json:"listeners"`
	Mounts      []ContainerMount              `json:"mounts"`
	External    []ContainerExternalConnection `json:"external"`
	// Blockers 是应用编排前必须解决的事项（结构化文案）。
	Blockers []Message `json:"blockers"`
	// ApplyEnabled 标记选择性向导的容器执行支持已可启用「应用编排」。
	ApplyEnabled bool `json:"apply_enabled"`
	// ApplyNote 说明为何尚未启用（待 Cupbearer 侧按审阅集合执行）。
	ApplyNote Message `json:"apply_note"`
	// RunStepsNote 指向「运行与交付」使用的执行账本。
	RunStepsNote Message `json:"run_steps_note"`
}
