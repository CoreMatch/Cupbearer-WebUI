package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

// 本文件锁定规格 knowledge/0009-armorial-first-run.md 的开荒操作面：
// 操作持久化、草稿脱敏、分支回执与"完成语义"修正。

// newOperationsConfig 组装测试配置：状态文件都落在临时目录。
func newOperationsConfig(t *testing.T, upstream string, token string) *models.Config {
	t.Helper()
	cfg := models.DefaultConfig()
	cfg.Cupbearer.BaseURL = upstream
	cfg.Cupbearer.Token = token
	cfg.Server.FrontendDist = t.TempDir()
	cfg.State.ProjectsPath = filepath.Join(t.TempDir(), "projects.json")
	cfg.State.OperationsPath = filepath.Join(t.TempDir(), "operations.json")
	return cfg
}

// newOperationsRouter 组装只含开荒操作端点的引擎。
//
// 开荒操作路由由主线程接进 router.go（那里是唯一的路由表）。本文件用独立
// 引擎验证处理器行为，避免在 router.go 上重复注册同一路径（gin 会 panic）。
// 路由形状与主线程接线保持一致：
//
//	POST /api/operations
//	GET  /api/operations/:id
//	GET  /api/operations/:id/receipt
//	POST /api/operations/:id/complete
func newOperationsRouter(t *testing.T, cfg *models.Config) *gin.Engine {
	t.Helper()
	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)
	handler := NewHandler(cfg, client, state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), requestLog)

	engine := gin.New()
	engine.GET("/api/setup", handler.GetSetupStatus)
	engine.POST("/api/operations", handler.CreateOperation)
	engine.GET("/api/operations/:id", handler.GetOperation)
	engine.GET("/api/operations/:id/receipt", handler.GetOperationReceipt)
	engine.POST("/api/operations/:id/complete", handler.CompleteOperation)
	return engine
}

// newRealRouter 按真实路由（router.go）组装，用于模拟重启后的进程与既有端点。
func newRealRouter(t *testing.T, cfg *models.Config) *gin.Engine {
	t.Helper()
	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)
	return NewRouter(cfg, client, state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), requestLog)
}

// newOperationsEnv 组装开荒操作测试环境：状态文件都落在临时目录。
func newOperationsEnv(t *testing.T) *testEnv {
	t.Helper()
	stub := newStubCupbearer(t)
	return newOperationsEnvWithUpstream(t, stub.server.URL, "")
}

// newOperationsEnvWithUpstream 用给定上游组装环境。
func newOperationsEnvWithUpstream(t *testing.T, upstream string, token string) *testEnv {
	t.Helper()
	cfg := newOperationsConfig(t, upstream, token)
	return &testEnv{
		router: newOperationsRouter(t, cfg),
		cfg:    cfg,
	}
}

// newRealEnvWithUpstream 用真实路由组装环境（既有端点）。
func newRealEnvWithUpstream(t *testing.T, upstream string, token string) *testEnv {
	t.Helper()
	cfg := newOperationsConfig(t, upstream, token)
	return &testEnv{
		router: newRealRouter(t, cfg),
		cfg:    cfg,
	}
}

// newSetupStub 造一个只提供"运行历史 + 清单"的上游，用于完成语义用例。
func newSetupStub(t *testing.T, runs []models.RunSummary, imported bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/deploy/runs", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    models.RunsList{Runs: runs},
		})
	})
	mux.HandleFunc("GET /api/v1/deploy/manifests", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": models.DeployManifests{Count: 1, Projects: []models.DeployManifestEntry{
				{Project: "legacy", Manager: "manual", Imported: imported},
			}},
		})
	})
	upstream := httptest.NewServer(mux)
	t.Cleanup(upstream.Close)
	return upstream
}

// createOperation 建一条操作，返回操作 ID。
func createOperation(t *testing.T, env *testEnv, body string) string {
	t.Helper()
	res := doJSON(t, env, http.MethodPost, "/api/operations", body)
	if res.Code != http.StatusCreated && res.Code != http.StatusOK {
		t.Fatalf("create operation status=%d body=%s", res.Code, res.Body.String())
	}
	data := decodeData(t, res)
	id, _ := data["id"].(string)
	if id == "" {
		t.Fatalf("operation id missing: %s", res.Body.String())
	}
	return id
}

func TestOperationCreateReadAndPersist(t *testing.T) {
	env := newOperationsEnv(t)

	res := doJSON(t, env, http.MethodPost, "/api/operations", `{"kind":"baremetal","draft":{"supervisor":"tinyvisor"}}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", res.Code, res.Body.String())
	}
	data := decodeData(t, res)
	id, _ := data["id"].(string)
	if id == "" {
		t.Fatalf("operation id missing: %s", res.Body.String())
	}
	if data["kind"] != string(models.OperationKindBareMetal) {
		t.Fatalf("kind = %v", data["kind"])
	}
	if data["status"] != string(models.OperationStatusDraft) {
		t.Fatalf("status = %v", data["status"])
	}

	// 落盘。
	raw, err := os.ReadFile(env.cfg.State.OperationsPath)
	if err != nil {
		t.Fatalf("operations file missing: %v", err)
	}
	if !strings.Contains(string(raw), id) {
		t.Fatalf("operation not persisted: %s", raw)
	}

	// 按 ID 取回。
	res = doJSON(t, env, http.MethodGet, "/api/operations/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", res.Code, res.Body.String())
	}
	if got := decodeData(t, res)["id"]; got != id {
		t.Fatalf("get id = %v, want %v", got, id)
	}

	// 重启后仍在（同一落盘路径，新的进程/存储实例）。
	restarted := &testEnv{router: newOperationsRouter(t, env.cfg), cfg: env.cfg}
	res = doJSON(t, restarted, http.MethodGet, "/api/operations/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("get after restart status=%d body=%s", res.Code, res.Body.String())
	}
	if got := decodeData(t, res)["id"]; got != id {
		t.Fatalf("get after restart id = %v, want %v", got, id)
	}
}

func TestOperationUnknownIDIs404(t *testing.T) {
	env := newOperationsEnv(t)

	if res := doJSON(t, env, http.MethodGet, "/api/operations/missing", ""); res.Code != http.StatusNotFound {
		t.Fatalf("get status=%d, want 404; body=%s", res.Code, res.Body.String())
	}
	if res := doJSON(t, env, http.MethodGet, "/api/operations/missing/receipt", ""); res.Code != http.StatusNotFound {
		t.Fatalf("receipt status=%d, want 404; body=%s", res.Code, res.Body.String())
	}
	res := doJSON(t, env, http.MethodPost, "/api/operations/missing/complete", `{"homepage":"https://armorial.example.org"}`)
	if res.Code != http.StatusNotFound {
		t.Fatalf("complete status=%d, want 404; body=%s", res.Code, res.Body.String())
	}
}

func TestOperationRejectsInvalidKind(t *testing.T) {
	env := newOperationsEnv(t)
	res := doJSON(t, env, http.MethodPost, "/api/operations", `{"kind":"container","draft":{}}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400; body=%s", res.Code, res.Body.String())
	}
}

func TestOperationDraftNeverKeepsPlaintextSecrets(t *testing.T) {
	env := newOperationsEnv(t)

	body := `{"kind":"import","mode":"adopt","draft":{
		"project":"hrpauth",
		"mysql_password":"db-plaintext",
		"client_secret":"client-plaintext",
		"access_token":"token-plaintext",
		"api_key":"apikey-plaintext",
		"ssh_key":"key-plaintext",
		"services":[{"name":"core","password":"nested-plaintext"}]
	}}`
	res := doJSON(t, env, http.MethodPost, "/api/operations", body)
	if res.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", res.Code, res.Body.String())
	}

	secrets := []string{"db-plaintext", "client-plaintext", "token-plaintext", "apikey-plaintext", "key-plaintext", "nested-plaintext"}
	if strings.Contains(res.Body.String(), "plaintext") {
		t.Fatalf("response leaks a secret: %s", res.Body.String())
	}
	raw, err := os.ReadFile(env.cfg.State.OperationsPath)
	if err != nil {
		t.Fatalf("operations file missing: %v", err)
	}
	for _, secret := range secrets {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("persisted draft leaks %q: %s", secret, raw)
		}
	}

	// 非密字段保留，密字段是掩码占位。
	draft, _ := decodeData(t, res)["draft"].(map[string]any)
	if draft == nil {
		t.Fatalf("draft missing: %s", res.Body.String())
	}
	if draft["project"] != "hrpauth" {
		t.Fatalf("non-secret field lost: %+v", draft)
	}
	if draft["mysql_password"] != draftMaskValue {
		t.Fatalf("password field not masked: %+v", draft)
	}
	services, _ := draft["services"].([]any)
	if len(services) != 1 {
		t.Fatalf("nested list lost: %+v", draft)
	}
	nested, _ := services[0].(map[string]any)
	if nested["password"] != draftMaskValue || nested["name"] != "core" {
		t.Fatalf("nested secret not masked: %+v", nested)
	}
}

func TestOperationSameIDResumesWithoutDuplicate(t *testing.T) {
	env := newOperationsEnv(t)

	first := doJSON(t, env, http.MethodPost, "/api/operations", `{"id":"op-fixed","kind":"baremetal","draft":{"supervisor":"tinyvisor"}}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("first create status=%d body=%s", first.Code, first.Body.String())
	}
	second := doJSON(t, env, http.MethodPost, "/api/operations", `{"id":"op-fixed","kind":"baremetal","draft":{"supervisor":"tinyvisor"}}`)
	if second.Code != http.StatusOK {
		t.Fatalf("resume status=%d body=%s", second.Code, second.Body.String())
	}
	if got := decodeData(t, second)["id"]; got != "op-fixed" {
		t.Fatalf("resume id = %v", got)
	}

	// 双击提交（不显式给 ID）也续跑同一条记录。
	repeat := doJSON(t, env, http.MethodPost, "/api/operations", `{"kind":"baremetal","draft":{"supervisor":"tinyvisor"}}`)
	if repeat.Code != http.StatusOK {
		t.Fatalf("repeat status=%d body=%s", repeat.Code, repeat.Body.String())
	}
	if got := decodeData(t, repeat)["id"]; got != "op-fixed" {
		t.Fatalf("double submit must resume the same operation, got %v", got)
	}

	raw, err := os.ReadFile(env.cfg.State.OperationsPath)
	if err != nil {
		t.Fatalf("operations file missing: %v", err)
	}
	if strings.Count(string(raw), `"op-fixed"`) != 1 {
		t.Fatalf("same operation id must not duplicate: %s", raw)
	}
}

func TestOperationReceiptRequiresCompletion(t *testing.T) {
	env := newOperationsEnv(t)
	id := createOperation(t, env, `{"kind":"import","mode":"restore","draft":{"source":"/srv/apps"}}`)

	res := doJSON(t, env, http.MethodGet, "/api/operations/"+id+"/receipt", "")
	if res.Code != http.StatusNotFound {
		t.Fatalf("receipt before completion status=%d, want 404; body=%s", res.Code, res.Body.String())
	}

	complete := doJSON(t, env, http.MethodPost, "/api/operations/"+id+"/complete", `{
		"versions":{"hrpauth":"1.2.0"},
		"service_ids":["hrpauth"],
		"data_verified":["mysql:hrpa"],
		"public_url":"https://armorial.example.org",
		"hosting_owner":"external",
		"homepage":"https://armorial.example.org",
		"files_ready_for_handoff":true,
		"homepage_verified":false,
		"degraded":["core 未随恢复登记"]
	}`)
	if complete.Code != http.StatusOK {
		t.Fatalf("complete status=%d body=%s", complete.Code, complete.Body.String())
	}
	receipt := decodeData(t, complete)
	if receipt["homepage"] != "https://armorial.example.org" {
		t.Fatalf("homepage = %v", receipt["homepage"])
	}
	if receipt["operation_id"] != id {
		t.Fatalf("operation_id = %v, want %v", receipt["operation_id"], id)
	}
	if receipt["kind"] != string(models.OperationKindImport) || receipt["mode"] != string(models.ModeRestore) {
		t.Fatalf("receipt branch = %v/%v", receipt["kind"], receipt["mode"])
	}
	if receipt["files_ready_for_handoff"] != true {
		t.Fatalf("files_ready_for_handoff lost: %v", receipt["files_ready_for_handoff"])
	}
	degraded, _ := receipt["degraded"].([]any)
	if len(degraded) != 1 {
		t.Fatalf("degraded lost: %v", receipt["degraded"])
	}

	res = doJSON(t, env, http.MethodGet, "/api/operations/"+id+"/receipt", "")
	if res.Code != http.StatusOK {
		t.Fatalf("receipt after completion status=%d body=%s", res.Code, res.Body.String())
	}
	if got := decodeData(t, res)["homepage"]; got != "https://armorial.example.org" {
		t.Fatalf("stored receipt homepage = %v", got)
	}

	// 回执落盘。
	raw, err := os.ReadFile(env.cfg.State.OperationsPath)
	if err != nil {
		t.Fatalf("operations file missing: %v", err)
	}
	if !strings.Contains(string(raw), "https://armorial.example.org") {
		t.Fatalf("receipt not persisted: %s", raw)
	}
}

func TestCompleteOperationValidatesHomepage(t *testing.T) {
	env := newOperationsEnv(t)
	id := createOperation(t, env, `{"kind":"baremetal","draft":{"supervisor":"tinyvisor"}}`)

	// 空主页：拒绝。
	res := doJSON(t, env, http.MethodPost, "/api/operations/"+id+"/complete", `{"homepage":"  "}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("empty homepage status=%d, want 400; body=%s", res.Code, res.Body.String())
	}

	// CB 自身登录地址：拒绝。
	res = doJSON(t, env, http.MethodPost, "/api/operations/"+id+"/complete", `{"homepage":"`+env.cfg.Server.PublicBaseURL+`"}`)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("panel homepage status=%d, want 400; body=%s", res.Code, res.Body.String())
	}

	// 合法主页：登记回执。
	res = doJSON(t, env, http.MethodPost, "/api/operations/"+id+"/complete", `{"homepage":"https://armorial.example.org"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("valid homepage status=%d body=%s", res.Code, res.Body.String())
	}

	// 未完成的操作没有回执可取。
	res = doJSON(t, env, http.MethodGet, "/api/operations/"+id+"/receipt", "")
	if res.Code != http.StatusOK {
		t.Fatalf("receipt status=%d body=%s", res.Code, res.Body.String())
	}
}

// TestSetupCompletionSemantics 锁定完成语义的修正：只有"状态为 completed
// 且带分支回执"的操作才算开荒完成；dry-run、历史上无关的部署成功、单个
// 已导入项目都不算。
func TestSetupCompletionSemantics(t *testing.T) {
	dryRun := []models.RunSummary{{Type: "deploy", State: "done", Outcomes: map[string]int{"dry-run": 1}}}
	historicalDeploy := []models.RunSummary{{Type: "deploy", State: "done", Outcomes: map[string]int{"deployed": 1}}}

	for _, tc := range []struct {
		name     string
		runs     []models.RunSummary
		imported bool
		want     bool
	}{
		{"dry run is not complete", dryRun, false, false},
		{"historical deploy is not complete", historicalDeploy, false, false},
		{"single imported project is not complete", nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := newSetupStub(t, tc.runs, tc.imported)
			env := newOperationsEnvWithUpstream(t, upstream.URL, "")

			// 当前开荒操作还在草稿阶段：未完成。
			createOperation(t, env, `{"kind":"baremetal","draft":{"supervisor":"tinyvisor"}}`)

			res := doJSON(t, env, http.MethodGet, "/api/setup", "")
			if res.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if got := decodeData(t, res)["complete"]; got != tc.want {
				t.Fatalf("complete = %v, want %v; body=%s", got, tc.want, res.Body.String())
			}
		})
	}

	t.Run("completed operation with receipt is complete", func(t *testing.T) {
		upstream := newSetupStub(t, historicalDeploy, true)
		env := newOperationsEnvWithUpstream(t, upstream.URL, "")

		id := createOperation(t, env, `{"kind":"baremetal","draft":{"supervisor":"tinyvisor"}}`)
		complete := doJSON(t, env, http.MethodPost, "/api/operations/"+id+"/complete", `{"homepage":"https://armorial.example.org"}`)
		if complete.Code != http.StatusOK {
			t.Fatalf("complete status=%d body=%s", complete.Code, complete.Body.String())
		}

		res := doJSON(t, env, http.MethodGet, "/api/setup", "")
		if res.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
		}
		if got := decodeData(t, res)["complete"]; got != true {
			t.Fatalf("complete = %v, want true; body=%s", got, res.Body.String())
		}
	})
}

// TestSetupKeepsLegacyBehaviourWithoutOperations 锁定旧实例兼容：本实例还没
// 有任何开荒操作记录时，沿用旧判定（历史成功部署 / 已导入项目 / marker）。
func TestSetupKeepsLegacyBehaviourWithoutOperations(t *testing.T) {
	upstream := newSetupStub(t, []models.RunSummary{{Type: "deploy", State: "done", Outcomes: map[string]int{"deployed": 1}}}, false)
	env := newOperationsEnvWithUpstream(t, upstream.URL, "")

	res := doJSON(t, env, http.MethodGet, "/api/setup", "")
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if got := decodeData(t, res)["complete"]; got != true {
		t.Fatalf("legacy instance must stay complete, got %v; body=%s", got, res.Body.String())
	}
}
