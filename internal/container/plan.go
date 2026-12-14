// Package container 实现开荒容器编排分支的检视面（规格
// knowledge/0009-armorial-first-run.md §Container setup screens）：
// 容器环境探针、服务与镜像行、网络与存储行、确认计划。
//
// 预览与探针一律只读：不 pull、不 start、不写盘。运行时缺失时给出失败的
// 前置条件，草稿保持不变（由调用方处理，本包不写任何状态）。
package container

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
)

// Request 是容器计划/探针的输入：设置面公共输入 + Compose 项目名。
type Request struct {
	Mode             string   `json:"mode"`
	RootManifestPath string   `json:"root_manifest_path"`
	SourceRoot       string   `json:"source_root"`
	SelectedProjects []string `json:"selected_projects"`
	ProjectName      string   `json:"project_name"`
}

// Prober 执行主机命令（测试注入替身）。
type Prober interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

// ExecProber 是真实主机探针。
type ExecProber struct{}

// Run 执行命令并返回合并输出。
func (ExecProber) Run(ctx context.Context, name string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, name, args...)
	out, err := command.CombinedOutput()
	return string(out), err
}

var projectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// Environment 是「容器环境」屏的探针结果。重新检测就是再调一次。
func Environment(ctx context.Context, prober Prober, project string) models.ContainerEnvironment {
	env := models.ContainerEnvironment{
		Host:               "current-cb-host",
		ProjectName:        strings.TrimSpace(project),
		ProjectNameValid:   projectNamePattern.MatchString(strings.TrimSpace(project)),
		ExistingContainers: []string{},
		ExistingVolumes:    []string{},
	}
	if env.ProjectName == "" {
		env.ProjectName = "armorial"
		env.ProjectNameValid = true
	}
	if prober == nil {
		detail := models.Msg("container_probe_disabled", "面板未启用主机探针", nil)
		env.DockerDetail = detail.Ref()
		env.ComposeDetail = detail.Ref()
		return env
	}
	out, err := prober.Run(ctx, "docker", "info", "--format", "{{.ServerVersion}}")
	if err != nil {
		env.DockerOK = false
		dockerDetail := models.Plain(strings.TrimSpace(firstLine(string(out))))
		if dockerDetail.Text == "" {
			dockerDetail = models.Plain(err.Error())
		}
		env.DockerDetail = dockerDetail.Ref()
		env.ComposeDetail = models.Msg("container_docker_unreachable", "Docker 守护进程不可达，compose 无从谈起", nil).Ref()
		return env
	}
	env.DockerOK = true
	out, err = prober.Run(ctx, "docker", "compose", "version", "--short")
	if err != nil {
		env.ComposeOK = false
		composeDetail := models.Plain(strings.TrimSpace(firstLine(string(out))))
		if composeDetail.Text == "" {
			composeDetail = models.Plain(err.Error())
		}
		env.ComposeDetail = composeDetail.Ref()
	} else {
		env.ComposeOK = true
	}
	if env.ProjectNameValid {
		containers, cErr := prober.Run(ctx, "docker", "ps", "-a",
			"--filter", "label=com.docker.compose.project="+env.ProjectName, "--format", "{{.Names}}")
		volumes, vErr := prober.Run(ctx, "docker", "volume", "ls",
			"--filter", "name="+env.ProjectName, "--format", "{{.Name}}")
		if cErr == nil {
			env.ExistingContainers = splitLines(containers)
		}
		if vErr == nil {
			env.ExistingVolumes = splitLines(volumes)
		}
		env.Collides = len(env.ExistingContainers) > 0 || len(env.ExistingVolumes) > 0
	}
	return env
}

func firstLine(text string) string {
	text = strings.ReplaceAll(text, "\r", "")
	if index := strings.IndexByte(text, '\n'); index >= 0 {
		return text[:index]
	}
	return text
}

func splitLines(text string) []string {
	out := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// ApplySupport 是上游容器执行面（Cupbearer 容器触发端点）的可用性结论。
// 由 server 层探测 Cupbearer 后注入——container 包不依赖 Cupbearer 客户端，
// 保持计划计算是纯本地只读操作。零值表示「没有探测结论」：不启用。
type ApplySupport struct {
	// Available 为真才允许启用「应用编排」按钮。
	Available bool
	// Reason 是稳定码（token_missing / route_missing / orchestration_disabled /
	// upstream_refused / upstream_unreachable / …）；Available 为真时忽略。
	Reason string
}

// Plan 组装「确认容器编排」计划：复用设置面的选择与预览（只读），
// 叠加容器语义行。打开预览不做任何 pull 或 start。
func Plan(ctx context.Context, req Request, prober Prober, apply ApplySupport) (*models.ContainerPlan, error) {
	settingsReq := settings.Request{
		Mode:             req.Mode,
		RootManifestPath: req.RootManifestPath,
		SourceRoot:       req.SourceRoot,
		SelectedProjects: req.SelectedProjects,
	}
	selection, err := settings.ResolveSelection(settingsReq)
	if err != nil {
		return nil, err
	}
	preview, err := settings.Preview(settingsReq)
	if err != nil {
		return nil, err
	}
	env := Environment(ctx, prober, req.ProjectName)

	blockers := []models.Message{}
	if !env.DockerOK {
		blockers = append(blockers, models.Msg(
			"container_prereq_docker_unreachable",
			fmt.Sprintf("前置条件未满足：Docker 守护进程不可达（%s）；草稿保持不变，修复后重新检测", models.MessageText(env.DockerDetail)),
			map[string]any{"detail": models.MessageText(env.DockerDetail)}))
	}
	if env.DockerOK && !env.ComposeOK {
		blockers = append(blockers, models.Msg(
			"container_prereq_compose_unavailable",
			fmt.Sprintf("前置条件未满足：docker compose 不可用（%s）", models.MessageText(env.ComposeDetail)),
			map[string]any{"detail": models.MessageText(env.ComposeDetail)}))
	}
	if !env.ProjectNameValid {
		blockers = append(blockers, models.Msg(
			"container_project_name_invalid",
			fmt.Sprintf("Compose 项目名 %q 不符合命名约束（小写字母数字开头，仅 a-z0-9_-）", env.ProjectName),
			map[string]any{"project_name": env.ProjectName}))
	}
	if env.Collides {
		blockers = append(blockers, models.Msg(
			"container_project_name_taken",
			fmt.Sprintf("项目名 %q 已存在（容器：%s；卷：%s）：换一个名字，或走导入流程",
				env.ProjectName, joinOr(env.ExistingContainers), joinOr(env.ExistingVolumes)),
			map[string]any{
				"project_name": env.ProjectName,
				"containers":   append([]string{}, env.ExistingContainers...),
				"volumes":      append([]string{}, env.ExistingVolumes...),
			}))
	}
	blockers = append(blockers, selection.Blockers...)
	blockers = append(blockers, preview.Blockers...)

	volumeSet := map[string]bool{}
	for _, volume := range env.ExistingVolumes {
		volumeSet[volume] = true
	}

	services := []models.ContainerService{}
	listeners := []models.ContainerListener{}
	mounts := []models.ContainerMount{}
	external := []models.ContainerExternalConnection{}

	for _, sel := range selection.Selections {
		row := models.ContainerService{
			Project: sel.Project,
			Version: sel.Version,
			Reason:  selectionReason(sel),
		}
		if sel.External {
			external = append(external, models.ContainerExternalConnection{
				Project: sel.Project, Requirement: sel.ExternalRequirement,
			})
			continue
		}
		// 镜像引用来自父级发布元数据；本工作区尚无该元数据时如实阻断，
		// 绝不臆造镜像。基础静态 WebUI 例外：SDK Handler 缺席也有
		// 产物与托管去处。
		image, digest, arch := resolveImage(sel)
		if image == "" {
			row.Blocked = true
			row.BlockReason = models.Msg("container_image_mapping_missing",
				"缺少兼容镜像或 Compose 服务映射（父级发布元数据未提供）：回到版本 / 父级选择修复", nil).Ref()
		} else {
			row.Image = image
			row.Digest = digest
			row.Architecture = arch
		}
		if isBaseWebUI(sel) {
			row.BaseWebUI = true
			row.HostingDestination = destinationOf(preview, sel.Project)
		}
		services = append(services, row)
		if row.Blocked && !row.BaseWebUI && row.BlockReason != nil {
			blockers = append(blockers, models.Msg(
				"container_service_blocked",
				fmt.Sprintf("服务 %s：%s", sel.Project, row.BlockReason.Text),
				map[string]any{
					"project":     sel.Project,
					"reason_code": row.BlockReason.Code,
					"reason":      row.BlockReason.Text,
				}))
		}

		for _, listener := range sel.Listeners {
			l := models.ContainerListener{
				Project: sel.Project,
				Name:    listener.Name,
			}
			if listener.Port > 0 {
				l.ContainerPort = fmt.Sprint(listener.Port)
			}
			l.PublishedPort = fieldValue(preview, sel.Project, "ports."+listener.Name)
			l.HostBind = "0.0.0.0"
			l.InternalAddress = fmt.Sprintf("http://%s:%s", composeServiceName(sel.Project), orDefault(l.ContainerPort, l.PublishedPort))
			listeners = append(listeners, l)
		}
		for _, dir := range sel.DataDirs {
			volume := env.ProjectName + "_" + slug(dir)
			mounts = append(mounts, models.ContainerMount{
				Project:       sel.Project,
				ContainerPath: dir,
				NamedVolume:   volume,
				Existing:      volumeSet[volume],
			})
		}
		if destination := destinationOf(preview, sel.Project); destination != "" {
			mounts = append(mounts, models.ContainerMount{
				Project:       sel.Project,
				ContainerPath: "/srv/static",
				HostPath:      destination,
				Existing:      directoryExists(destination),
			})
		}
	}

	// 执行支持归属上游 Cupbearer：它的容器触发端点没有请求体，按清单已发布镜像
	// 引用整栈触发（compose override + compose up -d），不按本审阅集合裁剪。
	// 因此只有在探测到上游端点在位、鉴权按契约强制、且本地持有部署凭据时才启用按钮，
	// 并把整栈口径如实写进说明；探测不通（旧上游 / 不可达 / 未配置凭据）保持不启用，
	// 与打通前的行为一致。
	plan := &models.ContainerPlan{
		Revision:     revision(env, selection.Selections, preview.Revision),
		Environment:  env,
		Services:     services,
		Listeners:    listeners,
		Mounts:       mounts,
		External:     external,
		Blockers:     dedupeSorted(blockers),
		ApplyEnabled: apply.Available,
		ApplyNote:    applyNote(apply, len(selection.Selections)),
		RunStepsNote: models.Msg("container_run_steps_note",
			"运行与交付的 pull / create / start / health / SDK 发布 / 首页交接逐项检查点走执行账本（GET /api/operations/{id}/ledger）；失败的 pull 重试复用已验证镜像并保留既有卷。", nil),
	}
	if plan.Services == nil {
		plan.Services = []models.ContainerService{}
	}
	return plan, nil
}

// applyNote 按上游可用性结论给出「应用编排」按钮旁的说明（稳定码 + 中文回退）。
// 可用时必须如实说明整栈口径，不能让操作员误以为只会应用勾选集合。
func applyNote(apply ApplySupport, services int) models.Message {
	switch {
	case apply.Available:
		return models.Msg("container_apply_scope_note",
			"上游按清单已发布镜像引用整栈触发（compose override + docker compose up -d），"+
				"不按本审阅集合裁剪：勾选集合与 revision 只用于本地预览与台账，"+
				"未纳入勾选的容器服务仍由上游按清单处理。",
			map[string]any{"services": services})
	case apply.Reason == "token_missing":
		return models.Msg("container_apply_token_missing",
			"本实例未配置部署凭据（cupbearer.token），无法代为触发上游容器编排；"+
				"配置后本按钮自动启用。", nil)
	case apply.Reason == "route_missing":
		return models.Msg("container_apply_route_missing",
			"上游 Cupbearer 未提供容器触发端点（该路由返回 404），需先升级上游；"+
				"本审阅集合仅出配置计划与台账。", nil)
	case apply.Reason == "orchestration_disabled":
		return models.Msg("container_apply_orchestration_disabled",
			"上游 Cupbearer 的编排面已关闭（orchestration disabled），容器触发不可用；"+
				"本审阅集合仅出配置计划与台账。", nil)
	default:
		return models.Msg("container_apply_note",
			"未探测到可用的上游容器触发端点（"+orDefault(apply.Reason, "unknown")+
				"），保持不启用；现有容器触发按整栈操作，不等价于本审阅集合。",
			map[string]any{"reason": orDefault(apply.Reason, "unknown")})
	}
}

func selectionReason(sel models.ServiceSelection) models.Message {
	switch {
	case sel.Locked:
		lockText := models.MessageText(sel.LockReason)
		return models.Msg("container_reason_locked",
			"锁定项："+orDefault(lockText, "核心服务"),
			map[string]any{"lock_reason": lockText})
	case sel.Required:
		return models.Msg("container_reason_required_dependency", "必需依赖闭包", nil)
	case sel.SDK != "":
		return models.Msg("container_reason_sdk_declared", "声明 SDK 能力自动纳入", nil)
	default:
		return models.Msg("container_reason_operator_selected", "操作员勾选", nil)
	}
}

// resolveImage 从父级发布元数据取镜像引用。当前工作区没有该元数据：
// 返回空即阻断，字段位保留（契约先行）。
func resolveImage(sel models.ServiceSelection) (image, digest, arch string) {
	return "", "", ""
}

func isBaseWebUI(sel models.ServiceSelection) bool {
	return sel.Project == "armorial-webui"
}

// destinationOf 取静态产物的托管去处：外部发布根（若声明），否则公开地址。
func destinationOf(preview *models.PreviewPlan, project string) string {
	if root := fieldValue(preview, project, "static_root"); root != "" {
		return root
	}
	return fieldValue(preview, project, "public_url")
}

func fieldValue(preview *models.PreviewPlan, project, suffix string) string {
	if preview == nil {
		return ""
	}
	prefix := project + "."
	for _, field := range preview.Fields {
		if strings.HasPrefix(field.Path, prefix) && field.Path[len(prefix):] == suffix {
			return field.Value
		}
	}
	return ""
}

func composeServiceName(project string) string {
	return strings.NewReplacer(".", "-", "_", "-").Replace(strings.ToLower(project))
}

func slug(path string) string {
	return strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(path), "-"), "-")
}

func orDefault(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func joinOr(items []string) string {
	if len(items) == 0 {
		return "无"
	}
	return strings.Join(items, ", ")
}

func directoryExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func dedupeSorted(items []models.Message) []models.Message {
	seen := map[string]bool{}
	out := []models.Message{}
	for _, item := range items {
		key := item.Code + "\x00" + item.Text
		if !seen[key] {
			seen[key] = true
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Code != out[j].Code {
			return out[i].Code < out[j].Code
		}
		return out[i].Text < out[j].Text
	})
	return out
}

// revision 把探针结果、选择集合与设置预览修订号绑成一个摘要。
func revision(env models.ContainerEnvironment, selections []models.ServiceSelection, previewRevision string) string {
	hash := sha256.New()
	fmt.Fprintf(hash, "env|%s|%t|%t|%s|%t|%s|%s\n", env.Host, env.DockerOK, env.ComposeOK, env.ProjectName, env.Collides,
		strings.Join(env.ExistingContainers, ","), strings.Join(env.ExistingVolumes, ","))
	for _, sel := range selections {
		fmt.Fprintf(hash, "sel|%s|%s|%s|%v\n", sel.Project, sel.Version, sel.Digest, sel.Required)
	}
	fmt.Fprintf(hash, "preview|%s\n", previewRevision)
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}

// ProbeContext 是主机探针的软超时。
func ProbeContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 8*time.Second)
}
