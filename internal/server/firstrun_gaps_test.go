package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

// 本文件锁定规格 knowledge/0009-armorial-first-run.md §Adoption gaps 的
// HTTP 行为：complete 并入服务端登记的接管缺口、补齐部署草稿派生、
// 重新验证首页的双时间戳与"面板欢迎页 200 仍待验证"。

// gapsRouter 组装缺口面端点（路由形状与 router.go 一致）。
func gapsRouter(t *testing.T, cfg *models.Config) *gin.Engine {
	t.Helper()
	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)
	handler := NewHandler(cfg, client, state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), requestLog)
	engine := gin.New()
	engine.POST("/api/operations", handler.CreateOperation)
	engine.GET("/api/operations/:id", handler.GetOperation)
	engine.POST("/api/operations/:id/complete", handler.CompleteOperation)
	engine.POST("/api/operations/:id/complete-draft", handler.PostOperationCompleteDraft)
	engine.POST("/api/operations/:id/verify-homepage", handler.PostOperationVerifyHomepage)
	return engine
}

// gapsFixture 造一份最小可解析的目录：core + skin（SDK 声明），无 Handler。
func gapsFixture(t *testing.T) (sourceRoot string, manifestPath string) {
	t.Helper()
	dir := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	write(filepath.Join(dir, "core", "deploy-manifest.yaml"), `manifest_version: 1
kind: service
project: hrpauth
service_version: "1.0.0"
facts:
  ports:
    - name: http
      port: 2778
  config:
    - path: config.yaml
  webui_sdk: {}
`)
	write(filepath.Join(dir, "core", "config.yaml"), "server:\n  port: 2778\n")
	write(filepath.Join(dir, "skin", "deploy-manifest.yaml"), `manifest_version: 1
kind: service
project: skin-service
service_version: "2.1.0"
facts:
  ports:
    - name: http
      port: 2780
  depends_on:
    - project: hrpauth
      kind: required
  config:
    - path: config.yaml
  webui_sdk:
    identity: ha-webui-skin-sdk
`)
	write(filepath.Join(dir, "skin", "config.yaml"), "server:\n  port: 2780\n")
	manifest := `manifest_version: 1
kind: instance
services:
  - path: core
  - path: skin
`
	manifestPath = filepath.Join(dir, "instance-manifest.yaml")
	write(manifestPath, manifest)
	return dir, manifestPath
}

// TestCompleteMergesServerGapsIntoReceipt 服务端登记的缺口必须并入回执
// （已接管 · 缺少 SDK Handler），客户端不能伪造或漏记。
func TestCompleteMergesServerGapsIntoReceipt(t *testing.T) {
	cfg := newOperationsConfig(t, "http://127.0.0.1:1", "")
	router := gapsRouter(t, cfg)
	env := &testEnv{router: router, cfg: cfg}

	id := createOperation(t, env, `{"kind":"import","mode":"adopt","draft":{"root_manifest_path":"/tmp/x"}}`)
	store := state.NewOperationsStore(cfg.State.OperationsPath)
	op, err := store.Get(id)
	if err != nil || op == nil {
		t.Fatalf("读取操作失败: %v", err)
	}
	op.AdoptionGaps = []models.MissingComponent{{Project: "ha-webui-sdkhandler", Reason: models.Plain("观察到的安装缺少 SDK Handler")}}
	op.Status = models.OperationStatusApplied
	if err := store.Put(*op); err != nil {
		t.Fatalf("seed gaps: %v", err)
	}

	rec := postJSONMsg(t, router, "/api/operations/"+id+"/complete", map[string]any{
		"homepage":                "https://armorial.example.org",
		"files_ready_for_handoff": true,
		"published_root":          "/srv/www/armorial",
		"published_revision":      "rev-42",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("complete 状态码 = %d, body=%s", rec.Code, rec.Body.String())
	}
	var receipt models.Receipt
	data := decodeEnvelopeData(t, rec)
	if err := json.Unmarshal(data, &receipt); err != nil {
		t.Fatalf("解析回执失败: %v", err)
	}
	if len(receipt.MissingComponents) != 1 || receipt.MissingComponents[0].Project != "ha-webui-sdkhandler" {
		t.Fatalf("回执应并入服务端缺口，得到: %+v", receipt.MissingComponents)
	}
	if !receipt.FilesReadyForHandoff || receipt.FilesPublishedAt.IsZero() {
		t.Errorf("文件就绪时 静态文件已发布 时间戳必须落定: %+v", receipt)
	}
	if !receipt.HomepageVerifiedAt.IsZero() {
		t.Errorf("未验证时不应有 首页已验证 时间戳")
	}
}

// TestVerifyHomepageStates 重新验证首页：命中修订号 → 已验证；
// 面板自身地址 → 永远待验证且记录时间。
func TestVerifyHomepageStates(t *testing.T) {
	armorial := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/app.") && strings.HasSuffix(r.URL.Path, ".js") {
			_, _ = w.Write([]byte("console.log('rev-7')"))
			return
		}
		_, _ = w.Write([]byte("<html>Armorial rev-7</html>"))
	}))
	defer armorial.Close()

	cfg := newOperationsConfig(t, "http://127.0.0.1:1", "")
	router := gapsRouter(t, cfg)
	env := &testEnv{router: router, cfg: cfg}

	seed := func(homepage string) string {
		id := createOperation(t, env, `{"kind":"import","mode":"adopt","draft":{}}`)
		store := state.NewOperationsStore(cfg.State.OperationsPath)
		op, _ := store.Get(id)
		op.Status = models.OperationStatusCompleted
		op.Receipt = &models.Receipt{
			Homepage:             homepage,
			PublishedRevision:    "rev-7",
			FilesReadyForHandoff: true,
			FilesPublishedAt:     time.Now().UTC().Add(-time.Hour),
			CompletedAt:          time.Now().UTC(),
		}
		if err := store.Put(*op); err != nil {
			t.Fatalf("seed receipt: %v", err)
		}
		return id
	}

	verifiedID := seed(armorial.URL)
	rec := postJSONMsg(t, router, "/api/operations/"+verifiedID+"/verify-homepage", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("verify 状态码 = %d body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		HomepageVerified   bool      `json:"homepage_verified"`
		HomepageCheckedAt  time.Time `json:"homepage_checked_at"`
		HomepageVerifiedAt time.Time `json:"homepage_verified_at"`
		HomepageVerifyNote string    `json:"homepage_verify_note"`
		FilesPublishedAt   time.Time `json:"files_published_at"`
	}
	data := decodeEnvelopeData(t, rec)
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("解析验证结果失败: %v", err)
	}
	if !result.HomepageVerified || result.HomepageVerifiedAt.IsZero() {
		t.Fatalf("命中修订号应判定已验证: %+v", result)
	}
	if result.FilesPublishedAt.IsZero() {
		t.Errorf("静态文件已发布的时间戳必须独立保留: %+v", result)
	}

	// 面板自身登录入口：即使 200 也保持待验证。
	panelID := seed(cfg.Server.PublicBaseURL)
	rec = postJSONMsg(t, router, "/api/operations/"+panelID+"/verify-homepage", map[string]any{})
	data = decodeEnvelopeData(t, rec)
	result.HomepageVerified = false
	result.HomepageVerifyNote = ""
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if result.HomepageVerified {
		t.Errorf("面板自身地址不能算已验证: %+v", result)
	}

	// 修订号对不上：待验证 + 失败原因 + 检查时间。
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>some panel welcome</html>"))
	}))
	defer other.Close()
	pendingID := seed(other.URL)
	rec = postJSONMsg(t, router, "/api/operations/"+pendingID+"/verify-homepage", map[string]any{"expected_revision": "rev-7"})
	data = decodeEnvelopeData(t, rec)
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if result.HomepageVerified || !strings.Contains(result.HomepageVerifyNote, "未命中预期修订号") {
		t.Errorf("未命中修订号必须保持待验证并记录原因: %+v", result)
	}
}

// TestCompleteDraftDerivesScopedOperation 补齐部署：从登记了缺口的采纳操作
// 派生独立草稿，预选缺失组件与依赖闭包。
func TestCompleteDraftDerivesScopedOperation(t *testing.T) {
	sourceRoot, manifestPath := gapsFixture(t)
	cfg := newOperationsConfig(t, "http://127.0.0.1:1", "")
	router := gapsRouter(t, cfg)
	env := &testEnv{router: router, cfg: cfg}

	id := createOperation(t, env, `{
		"kind":"import","mode":"adopt",
		"draft":{"root_manifest_path":"`+manifestPath+`","source_root":"`+sourceRoot+`","selected_projects":["skin-service"]}
	}`)
	store := state.NewOperationsStore(cfg.State.OperationsPath)
	op, _ := store.Get(id)
	op.AdoptionGaps = []models.MissingComponent{{Project: "ha-webui-sdkhandler", Reason: models.Plain("缺少 Handler")}}
	op.Settings = &models.SettingsContext{
		Mode:             "adopt",
		RootManifestPath: manifestPath,
		SourceRoot:       sourceRoot,
		SelectedProjects: []string{"skin-service"},
	}
	if err := store.Put(*op); err != nil {
		t.Fatalf("seed: %v", err)
	}

	rec := postJSONMsg(t, router, "/api/operations/"+id+"/complete-draft", map[string]any{})
	if rec.Code != http.StatusCreated {
		t.Fatalf("complete-draft 状态码 = %d body=%s", rec.Code, rec.Body.String())
	}
	var result struct {
		Operation    models.Operation `json:"operation"`
		Projects     []string         `json:"projects"`
		Added        []string         `json:"added"`
		StillMissing []string         `json:"still_missing"`
	}
	data := decodeEnvelopeData(t, rec)
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("解析草稿失败: %v", err)
	}
	if result.Operation.ID == "" || result.Operation.ID == id {
		t.Fatalf("必须派生独立的新操作，得到: %+v", result.Operation)
	}
	if result.Operation.Draft["purpose"] != "complete_deployment" || result.Operation.Draft["source_operation"] != id {
		t.Errorf("草稿必须标注用途与来源操作: %+v", result.Operation.Draft)
	}
	if !stringIn(result.Projects, "ha-webui-sdkhandler") || !stringIn(result.Projects, "skin-service") || !stringIn(result.Projects, "hrpauth") {
		t.Errorf("预选应包含缺失组件与依赖闭包: %v", result.Projects)
	}
	if !stringIn(result.StillMissing, "ha-webui-sdkhandler") {
		t.Errorf("目录里没有 Handler 清单时必须如实列出: %v", result.StillMissing)
	}

	// 原操作没有缺口 → 409。
	bareID := createOperation(t, env, `{"kind":"import","mode":"adopt","draft":{}}`)
	rec = postJSONMsg(t, router, "/api/operations/"+bareID+"/complete-draft", map[string]any{})
	if rec.Code != http.StatusConflict {
		t.Errorf("无缺口应 409，得到 %d", rec.Code)
	}
}

func postJSONMsg(t *testing.T, router *gin.Engine, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func decodeEnvelopeData(t *testing.T, rec *httptest.ResponseRecorder) json.RawMessage {
	t.Helper()
	var envelope struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析信封失败: %v body=%s", err, rec.Body.String())
	}
	if !envelope.Success {
		t.Fatalf("信封失败: %s", rec.Body.String())
	}
	return envelope.Data
}

func stringIn(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
