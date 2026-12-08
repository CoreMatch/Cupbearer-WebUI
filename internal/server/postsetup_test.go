package server

import (
	"context"
	"encoding/json"
	"net/http"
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
	if plan.Revision == "" || plan.ApplyEnabled {
		t.Errorf("计划应带修订号且默认不启用应用编排: %+v", plan)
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
