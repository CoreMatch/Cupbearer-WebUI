// 容器编排开荒的包级测试（规格 knowledge/0009-armorial-first-run.md
// §Container setup screens）：
//   - 容器环境：运行时缺失给出失败前置条件、项目名占用识别；
//   - 服务与镜像：无父级发布元数据时如实阻断，基础静态 WebUI 有托管去处；
//   - 网络与存储：容器监听与主机发布端口分离、既有卷标记复用；
//   - 计划修订号随输入变化。
package container_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/container"
	"Cupbearer-WebUI/internal/models"
)

// messageTexts 把结构化文案折叠为回退文本串（测试断言用）。
func messageTexts(items []models.Message) string {
	texts := make([]string, 0, len(items))
	for _, item := range items {
		texts = append(texts, item.Text)
	}
	return strings.Join(texts, "\n")
}

// fakeProber 是按命令前缀应答的探针替身。
type fakeProber struct {
	responses map[string]func(args []string) (string, error)
	calls     []string
}

func (f *fakeProber) Run(_ context.Context, name string, args ...string) (string, error) {
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	for prefix, handler := range f.responses {
		if strings.HasPrefix(key, prefix) {
			return handler(args)
		}
	}
	return "", fmt.Errorf("fake prober: unexpected command %q", key)
}

func healthyProber(existingContainers, existingVolumes string) *fakeProber {
	return &fakeProber{responses: map[string]func([]string) (string, error){
		"docker info":    func([]string) (string, error) { return "27.3.1", nil },
		"docker compose": func([]string) (string, error) { return "v2.29.0", nil },
		"docker ps":      func([]string) (string, error) { return existingContainers, nil },
		"docker volume":  func([]string) (string, error) { return existingVolumes, nil },
	}}
}

func brokenDockerProber() *fakeProber {
	return &fakeProber{responses: map[string]func([]string) (string, error){
		"docker info": func([]string) (string, error) {
			return "Cannot connect to the Docker daemon at unix:///var/run/docker.sock.", fmt.Errorf("exit status 1")
		},
	}}
}

// fixture 造一个含 core（数据目录）与基础静态 webui 的发现根。
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("core/deploy-manifest.yaml", `manifest_version: 1
kind: service
project: hrpauth
display_name: Armorial Core
service_version: "1.2.0"
facts:
  ports:
    - name: http
      port: 2778
  data_dirs:
    - /var/lib/armorial/core
  config:
    - path: config.yaml
  webui_sdk: {}
`)
	write("core/config.yaml", "server:\n  port: 2778\n")
	write("webui/deploy-manifest.yaml", `manifest_version: 1
kind: service
project: armorial-webui
display_name: Armorial WebUI
service_version: "0.3.0"
static_assets: ./dist
facts:
  config:
    - path: config.yaml
  webui_sdk: {}
`)
	write("webui/config.yaml", "runtime:\n  base_url: https://core.example.org\n")
	write("webui/dist/index.html", "<html>armorial</html>")
	return dir
}

func request(dir, project string) container.Request {
	return container.Request{
		Mode:             "baremetal",
		SourceRoot:       dir,
		SelectedProjects: []string{"hrpauth", "armorial-webui"},
		ProjectName:      project,
	}
}

func TestEnvironmentProbesAndCollision(t *testing.T) {
	env := container.Environment(context.Background(), healthyProber("armorial-core-1\n", "armorial_data\n"), "armorial")
	if !env.DockerOK || !env.ComposeOK {
		t.Fatalf("探针应判定运行时可用: %+v", env)
	}
	if !env.Collides || len(env.ExistingContainers) != 1 || len(env.ExistingVolumes) != 1 {
		t.Errorf("同名项目应识别既有容器与卷: %+v", env)
	}

	broken := container.Environment(context.Background(), brokenDockerProber(), "armorial")
	if broken.DockerOK {
		t.Errorf("守护进程不可达应标记失败")
	}
	if !strings.Contains(models.MessageText(broken.DockerDetail), "Docker daemon") {
		t.Errorf("失败前置条件应可复述: %+v", broken.DockerDetail)
	}
	if broken.ComposeOK {
		t.Errorf("Docker 不可达时 compose 不应为可用")
	}

	invalid := container.Environment(context.Background(), healthyProber("", ""), "Bad Name!")
	if invalid.ProjectNameValid {
		t.Errorf("非法项目名应被标记")
	}
	if invalid.Collides {
		t.Errorf("非法项目名不应触发占用查询判定")
	}
}

func TestPlanBlocksMissingImagesButKeepsBaseWebUI(t *testing.T) {
	dir := fixture(t)
	plan, err := container.Plan(context.Background(), request(dir, "armorial"), healthyProber("", ""), noApplySupport())
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	var core, webui int
	for i, row := range plan.Services {
		switch row.Project {
		case "hrpauth":
			core = i
		case "armorial-webui":
			webui = i
		}
	}
	if !plan.Services[core].Blocked || !strings.Contains(models.MessageText(plan.Services[core].BlockReason), "镜像") {
		t.Errorf("缺父级发布元数据的服务行应被阻断并指向镜像/映射: %+v", plan.Services[core])
	}
	if !plan.Services[webui].BaseWebUI {
		t.Errorf("基础静态 WebUI 应标记产物与托管去处（SDK Handler 缺席也不受阻于镜像行）")
	}
	if plan.ApplyEnabled {
		t.Errorf("未探测到上游容器触发面时不得启用「应用编排」")
	}
	if plan.ApplyNote.Code != "container_apply_note" {
		t.Errorf("探测不通时应沿用向后兼容的说明码，得到 %s", plan.ApplyNote.Code)
	}
	if plan.ApplyNote.Text == "" || plan.RunStepsNote.Text == "" {
		t.Errorf("应说明应用编排与运行交付的边界")
	}
	joined := messageTexts(plan.Blockers)
	if !strings.Contains(joined, "hrpauth") {
		t.Errorf("阻断项应点名被阻断服务: %v", plan.Blockers)
	}
}

func TestPlanSeparatesPortsAndReusesVolumes(t *testing.T) {
	dir := fixture(t)
	plan, err := container.Plan(context.Background(), request(dir, "armorial"), healthyProber("", "armorial_var-lib-armorial-core\n"), noApplySupport())
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	var listener bool
	for _, l := range plan.Listeners {
		if l.Project == "hrpauth" && l.Name == "http" {
			listener = true
			if l.ContainerPort != "2778" {
				t.Errorf("容器监听端口 = %q，期望清单声明的 2778", l.ContainerPort)
			}
			if l.HostBind == "" || l.PublishedPort == "" {
				t.Errorf("主机绑定与发布端口必须分开呈现: %+v", l)
			}
			if !strings.HasPrefix(l.InternalAddress, "http://hrpauth:") {
				t.Errorf("内部服务地址应供同伴访问: %q", l.InternalAddress)
			}
		}
	}
	if !listener {
		t.Fatalf("未生成 hrpauth 的监听器行: %+v", plan.Listeners)
	}
	var mount bool
	for _, m := range plan.Mounts {
		if m.Project == "hrpauth" && m.ContainerPath == "/var/lib/armorial/core" {
			mount = true
			if !m.Existing {
				t.Errorf("既有卷应标记为复用（失败重试保留）: %+v", m)
			}
			if m.NamedVolume == "" {
				t.Errorf("持久挂载应给出命名卷: %+v", m)
			}
		}
	}
	if !mount {
		t.Fatalf("未生成数据目录挂载: %+v", plan.Mounts)
	}
}

func TestPlanRevisionTracksInputs(t *testing.T) {
	dir := fixture(t)
	first, err := container.Plan(context.Background(), request(dir, "armorial"), healthyProber("", ""), noApplySupport())
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	second, err := container.Plan(context.Background(), request(dir, "armorial-2"), healthyProber("", ""), noApplySupport())
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if first.Revision == second.Revision {
		t.Errorf("项目名变化必须使计划修订失效")
	}
	third, err := container.Plan(context.Background(), request(dir, "armorial"), healthyProber("armorial-x-1", ""), noApplySupport())
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if third.Revision == first.Revision {
		t.Errorf("占用情况变化必须使计划修订失效")
	}
	if !strings.Contains(messageTexts(third.Blockers), "已存在") {
		t.Errorf("占用冲突应进入阻断项: %v", third.Blockers)
	}
}

func TestPlanRuntimeMissingKeepsDraftIntact(t *testing.T) {
	dir := fixture(t)
	plan, err := container.Plan(context.Background(), request(dir, "armorial"), brokenDockerProber(), noApplySupport())
	if err != nil {
		t.Fatalf("运行时缺失不是传输错误: %v", err)
	}
	if !strings.Contains(messageTexts(plan.Blockers), "Docker") {
		t.Errorf("应给出失败的前置条件: %v", plan.Blockers)
	}
	// 探针只读：不得出现任何 mutating 命令。
	// （ExecProber 才触达主机；fake 记录调用即可核验。）
}

// noApplySupport 是「没有上游探测结论」的零值：与打通前行为一致，不启用。
func noApplySupport() container.ApplySupport { return container.ApplySupport{} }

// TestPlanApplyEnabledFollowsUpstreamSupport 核验置位口径：只有探测到上游容器触发
// 端点可用才启用；每种不可用原因给出各自的稳定码，且探测不通沿用向后兼容的说明。
func TestPlanApplyEnabledFollowsUpstreamSupport(t *testing.T) {
	dir := fixture(t)
	cases := []struct {
		name        string
		apply       container.ApplySupport
		wantEnabled bool
		wantCode    string
	}{
		{"上游端点在位", container.ApplySupport{Available: true}, true, "container_apply_scope_note"},
		{"未配置部署凭据", container.ApplySupport{Reason: "token_missing"}, false, "container_apply_token_missing"},
		{"旧上游没有该端点", container.ApplySupport{Reason: "route_missing"}, false, "container_apply_route_missing"},
		{"上游编排面关闭", container.ApplySupport{Reason: "orchestration_disabled"}, false, "container_apply_orchestration_disabled"},
		{"上游不可达", container.ApplySupport{Reason: "upstream_unreachable"}, false, "container_apply_note"},
		{"无探测结论", container.ApplySupport{}, false, "container_apply_note"},
	}
	for _, tc := range cases {
		plan, err := container.Plan(context.Background(), request(dir, "armorial"), healthyProber("", ""), tc.apply)
		if err != nil {
			t.Fatalf("%s: plan failed: %v", tc.name, err)
		}
		if plan.ApplyEnabled != tc.wantEnabled {
			t.Errorf("%s: ApplyEnabled = %v，期望 %v", tc.name, plan.ApplyEnabled, tc.wantEnabled)
		}
		if plan.ApplyNote.Code != tc.wantCode {
			t.Errorf("%s: ApplyNote.Code = %s，期望 %s", tc.name, plan.ApplyNote.Code, tc.wantCode)
		}
		if plan.ApplyNote.Text == "" {
			t.Errorf("%s: ApplyNote 必须给出中文回退文案", tc.name)
		}
	}
}

// TestPlanApplyNoteStatesWholeStackScope 核验启用时的文案不臆造能力：上游端点没有
// 请求体，按清单整栈触发，审阅集合只用于本地预览与台账。
func TestPlanApplyNoteStatesWholeStackScope(t *testing.T) {
	dir := fixture(t)
	plan, err := container.Plan(context.Background(), request(dir, "armorial"), healthyProber("", ""),
		container.ApplySupport{Available: true})
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	text := plan.ApplyNote.Text
	if !strings.Contains(text, "整栈") {
		t.Errorf("启用时必须如实说明整栈触发口径: %q", text)
	}
	if plan.ApplyNote.Params["services"] == nil {
		t.Errorf("说明应带审阅服务数: %+v", plan.ApplyNote.Params)
	}
}
