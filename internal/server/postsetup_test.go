package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

// containerProberStub 应答健康运行时、无同名占用。
type containerProberStub struct{}

func (containerProberStub) Run(_ context.Context, name string, args ...string) (string, error) {
	key := name + " " + strings.Join(args, " ")
	switch {
	case strings.HasPrefix(key, "docker info"):
		return "27.3.1", nil
	case strings.HasPrefix(key, "docker compose"):
		return "v2.29.0", nil
	case strings.HasPrefix(key, "docker ps"), strings.HasPrefix(key, "docker volume"):
		return "", nil
	}
	return "", nil
}

// 本文件锁定规格 knowledge/0009-armorial-first-run.md 的两块 HTTP 行为：
//   - §Post-setup settings：开荒后设置的只读总览（待处理事项 / 服务与依赖 /
//     访问与托管 / 凭据与授权 / 运行与恢复）；
//   - §Container setup screens：容器环境探针与确认计划端点。

func postSetupRouter(t *testing.T, cfg *models.Config) *gin.Engine {
	t.Helper()
	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)
	handler := NewHandler(cfg, client, state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), requestLog)
	engine := gin.New()
	engine.POST("/api/postsetup/overview", handler.PostSetupOverview)
	engine.POST("/api/container/environment", handler.PostContainerEnvironment)
	engine.POST("/api/container/plan", handler.PostContainerPlan)
	handler.SetContainerProber(containerProberStub{})
	return engine
}

// TestPostSetupOverviewAggregatesInstance 总览按实例上下文聚合：
// 中断运行（failed + 失败步骤 + 回滚点）、缺口与阻断项进入待处理事项。
func TestPostSetupOverviewAggregatesInstance(t *testing.T) {
	sourceRoot, manifestPath := gapsFixture(t)
	cfg := newOperationsConfig(t, "http://127.0.0.1:1", "")
	router := postSetupRouter(t, cfg)
	store := state.NewOperationsStore(cfg.State.OperationsPath)

	op := &models.Operation{
		ID:     "op-postsetup-1",
		Kind:   models.OperationKindImport,
		Mode:   models.ModeAdopt,
		Status: models.OperationStatusFailed,
	}
	op.Settings = &models.SettingsContext{
		Mode:             "adopt",
		RootManifestPath: manifestPath,
		SourceRoot:       sourceRoot,
		SelectedProjects: []string{"skin-service"},
	}
	op.Status = models.OperationStatusFailed
	op.AdoptionGaps = []models.MissingComponent{{Project: "ha-webui-sdkhandler", Reason: models.Plain("缺少 SDK Handler 清单")}}
	op.RunSteps = []models.OperationRunStep{
		{Name: "db-import", Resource: "mysql", Action: "restore", Status: models.RunStepCompleted},
		{Name: "sdk-build", Resource: "ha-webui-sdkhandler", Action: "build", Status: models.RunStepFailed, Result: "上游产物未就绪"},
	}
	op.RollbackPoints = []models.RollbackPoint{{ID: "rp-1", Target: "hrpa", Kind: "database", CreatedAt: time.Now().UTC()}}
	if err := store.Put(*op); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// 别的实例的记录不得混入。
	other := &models.Operation{ID: "op-postsetup-other", Kind: models.OperationKindBareMetal}
	other.Status = models.OperationStatusFailed
	other.Settings = &models.SettingsContext{Mode: "baremetal", SourceRoot: "/elsewhere", RootManifestPath: "/elsewhere/instance-manifest.yaml"}
	if err := store.Put(*other); err != nil {
		t.Fatalf("seed other: %v", err)
	}

	rec := postJSONMsg(t, router, "/api/postsetup/overview", map[string]any{
		"mode":               "adopt",
		"root_manifest_path": manifestPath,
		"source_root":        sourceRoot,
		"selected_projects":  []string{"skin-service"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("overview 状态码 = %d body=%s", rec.Code, rec.Body.String())
	}
	var overview models.PostSetupOverview
	if err := json.Unmarshal(decodeEnvelopeData(t, rec), &overview); err != nil {
		t.Fatalf("解析总览失败: %v", err)
	}
	if len(overview.Runs) != 1 || overview.Runs[0].OperationID != op.ID {
		t.Errorf("运行列表应只含本实例记录: %+v", overview.Runs)
	}
	if len(overview.Runs) == 1 {
		run := overview.Runs[0]
		if !run.Interrupted || len(run.FailedSteps) != 1 || run.FailedSteps[0] != "sdk-build" {
			t.Errorf("中断运行应标注失败步骤: %+v", run)
		}
		if len(run.RollbackPoints) != 1 || run.RollbackPoints[0].ID != "rp-1" {
			t.Errorf("回滚点应随行呈现: %+v", run)
		}
	}
	kinds := map[string]int{}
	for _, item := range overview.PendingItems {
		kinds[item.Kind]++
	}
	if kinds["interrupted_run"] != 1 {
		t.Errorf("中断运行应产生待处理事项: %+v", overview.PendingItems)
	}
	if kinds["missing_component"] < 1 {
		t.Errorf("操作缺口应进入待处理事项: %+v", overview.PendingItems)
	}
	// 服务与依赖：skin 声明 SDK；core 在闭包内。
	byProject := map[string]models.PostSetupService{}
	for _, svc := range overview.Services {
		byProject[svc.Project] = svc
	}
	skin, ok := byProject["skin-service"]
	if !ok {
		t.Fatalf("服务清单缺少 skin-service: %+v", overview.Services)
	}
	if skin.SDKCapability != models.SDKCapabilityDeclared {
		t.Errorf("skin 的 SDK 能力事实 = %q，期望 declared", skin.SDKCapability)
	}

	// 打开页面只读：不得有写盘副作用 —— 重新读取操作，时间戳与状态不变。
	before, _ := store.Get(op.ID)
	_ = before
	rec = postJSONMsg(t, router, "/api/postsetup/overview", map[string]any{
		"mode":               "adopt",
		"root_manifest_path": manifestPath,
		"source_root":        sourceRoot,
		"selected_projects":  []string{"skin-service"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("第二次 overview 应仍为 200: %d", rec.Code)
	}
	after, _ := store.Get(op.ID)
	if after.UpdatedAt != before.UpdatedAt || after.Status != before.Status {
		t.Errorf("overview 不得改动操作记录")
	}
}

// TestContainerEndpoints 端点面：探针与计划均为只读；计划里镜像行被诚实阻断。
func TestContainerEndpoints(t *testing.T) {
	sourceRoot, _ := gapsFixture(t)
	cfg := newOperationsConfig(t, "http://127.0.0.1:1", "")
	router := postSetupRouter(t, cfg)

	rec := postJSONMsg(t, router, "/api/container/environment", map[string]any{"project_name": "armorial"})
	if rec.Code != http.StatusOK {
		t.Fatalf("environment 状态码 = %d", rec.Code)
	}
	var env models.ContainerEnvironment
	if err := json.Unmarshal(decodeEnvelopeData(t, rec), &env); err != nil {
		t.Fatalf("解析探针结果失败: %v", err)
	}
	if !env.DockerOK || !env.ComposeOK || env.Collides {
		t.Errorf("替身探针应报告可用且无占用: %+v", env)
	}

	rec = postJSONMsg(t, router, "/api/container/plan", map[string]any{
		"mode":              "baremetal",
		"source_root":       sourceRoot,
		"selected_projects": []string{"skin-service"},
		"project_name":      "armorial",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("plan 状态码 = %d body=%s", rec.Code, rec.Body.String())
	}
	var plan models.ContainerPlan
	if err := json.Unmarshal(decodeEnvelopeData(t, rec), &plan); err != nil {
		t.Fatalf("解析计划失败: %v", err)
	}
	if plan.Revision == "" {
		t.Errorf("计划应带修订号: %+v", plan)
	}
	// 本例未配置部署凭据（token 为空）：探测根本不必到达上游即判定不可用，
	// 行为与打通前一致——不启用「应用编排」。
	if plan.ApplyEnabled {
		t.Errorf("未配置部署凭据时不得启用应用编排: %+v", plan.ApplyNote)
	}
	if plan.ApplyNote.Code != "container_apply_token_missing" {
		t.Errorf("未配置凭据应给出 container_apply_token_missing，得到 %s", plan.ApplyNote.Code)
	}
	blocked := false
	for _, row := range plan.Services {
		if row.Project == "skin-service" && row.Blocked {
			blocked = true
		}
	}
	if !blocked {
		t.Errorf("缺父级发布元数据时服务行必须阻断: %+v", plan.Services)
	}
}

// TestContainerPlanApplyEnabledFollowsUpstreamProbe 打通「应用编排」的后端置位：
// 只有上游容器触发端点在位且按契约强制鉴权（不带凭据被 401 拒）才启用；路由缺失、
// 编排面关闭、上游不可达都保持不启用，并给出各自的说明码。计划端点是只读的，
// 探测绝不允许携带部署凭据——携带即等于真触发。
func TestContainerPlanApplyEnabledFollowsUpstreamProbe(t *testing.T) {
	sourceRoot, _ := gapsFixture(t)
	cases := []struct {
		name        string
		behavior    string // present / route_missing / orchestration_disabled / absent
		wantEnabled bool
		wantCode    string
	}{
		{"上游端点在位", "present", true, "container_apply_scope_note"},
		{"旧上游没有该端点", "route_missing", false, "container_apply_route_missing"},
		{"上游编排面关闭", "orchestration_disabled", false, "container_apply_orchestration_disabled"},
		{"上游不可达", "absent", false, "container_apply_note"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				lastToken string
				hits      int
			)
			mux := http.NewServeMux()
			mux.HandleFunc("/api/v1/deploy/container/trigger", func(w http.ResponseWriter, r *http.Request) {
				hits++
				lastToken = r.Header.Get("X-Deploy-Token")
				w.Header().Set("Content-Type", "application/json")
				switch tc.behavior {
				case "route_missing":
					w.WriteHeader(http.StatusNotFound)
					_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "404 page not found"})
				case "orchestration_disabled":
					w.WriteHeader(http.StatusServiceUnavailable)
					_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": "orchestration disabled"})
				default:
					// deployAuth fail-closed：缺凭据一律拒绝，绝不进入触发逻辑。
					w.WriteHeader(http.StatusUnauthorized)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": false,
						"message": "invalid or missing X-Deploy-Token",
						"code":    "unauthorized",
					})
				}
			})
			stub := httptest.NewServer(mux)
			defer stub.Close()
			upstream := stub.URL
			if tc.behavior == "absent" {
				upstream = "http://127.0.0.1:1"
			}

			cfg := newOperationsConfig(t, upstream, "deploy-secret")
			router := postSetupRouter(t, cfg)
			rec := postJSONMsg(t, router, "/api/container/plan", map[string]any{
				"mode":              "baremetal",
				"source_root":       sourceRoot,
				"selected_projects": []string{"skin-service"},
				"project_name":      "armorial",
			})
			if rec.Code != http.StatusOK {
				t.Fatalf("plan 状态码 = %d body=%s", rec.Code, rec.Body.String())
			}
			var plan models.ContainerPlan
			if err := json.Unmarshal(decodeEnvelopeData(t, rec), &plan); err != nil {
				t.Fatalf("解析计划失败: %v", err)
			}
			if plan.ApplyEnabled != tc.wantEnabled {
				t.Errorf("ApplyEnabled = %v，期望 %v（说明 %+v）", plan.ApplyEnabled, tc.wantEnabled, plan.ApplyNote)
			}
			if plan.ApplyNote.Code != tc.wantCode {
				t.Errorf("ApplyNote.Code = %s，期望 %s", plan.ApplyNote.Code, tc.wantCode)
			}
			if plan.ApplyNote.Text == "" {
				t.Error("ApplyNote 必须给出中文回退文案")
			}
			if strings.Contains(rec.Body.String(), "deploy-secret") {
				t.Fatal("部署凭据泄漏到浏览器")
			}
			if tc.behavior == "absent" {
				return
			}
			if hits != 1 {
				t.Errorf("探测应命中上游容器触发端点一次，实际 %d 次", hits)
			}
			if lastToken != "" {
				t.Error("探测不得携带部署凭据")
			}
		})
	}
}
