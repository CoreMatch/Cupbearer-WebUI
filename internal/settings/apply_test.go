// 本文件覆盖应用流程：过期修订号 409、零变更只写清单、变更只写声明的配置文件。
//
// 这里通过真实的 gin 路由与 httptest 驱动 internal/server 的处理器，
// 验证 HTTP 状态码与响应信封。
//
// 规格依据 knowledge/0009-armorial-first-run.md：
//   - §One settings form：应用前重新校验输入，源配置变化让预览失效；
//   - §Adopt：零变更计划只写清单，不动运行中的进程。
package settings_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"Cupbearer-WebUI/internal/server"
	"Cupbearer-WebUI/internal/settings"
	"github.com/gin-gonic/gin"
	"github.com/goccy/go-yaml"
)

// newSettingsRouter 造一个只挂设置域端点的 gin 路由。
func newSettingsRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	handler := server.NewHandler(nil, nil, nil, nil, nil)
	router.POST("/api/settings/preview", handler.PostSettingsPreview)
	router.POST("/api/settings/apply", handler.PostSettingsApply)
	router.POST("/api/selection/resolve", handler.PostSelectionResolve)
	return router
}

// postJSON 向端点发一次 JSON 请求。
func postJSON(t *testing.T, router *gin.Engine, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// envelope 是响应信封。
type envelope struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Error   string          `json:"error"`
	Data    json.RawMessage `json:"data"`
}

func decodeEnvelope(t *testing.T, recorder *httptest.ResponseRecorder) envelope {
	t.Helper()
	var out envelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatalf("响应不是合法 JSON: %v（body=%s）", err, recorder.Body.String())
	}
	return out
}

// TestApplyWithStaleRevisionReturnsConflict 过期修订号必须 409。
func TestApplyWithStaleRevisionReturnsConflict(t *testing.T) {
	fixture := newFixture(t)
	router := newSettingsRouter()

	preview := postJSON(t, router, "/api/settings/preview", fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	if preview.Code != http.StatusOK {
		t.Fatalf("预览状态码 = %d，期望 200（body=%s）", preview.Code, preview.Body.String())
	}
	previewEnvelope := decodeEnvelope(t, preview)
	var plan struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(previewEnvelope.Data, &plan); err != nil {
		t.Fatalf("解析预览结果失败: %v", err)
	}

	// 源配置变化后，旧预览失效。
	writeFile(t, filepath.Join(fixture.dir, "core", "config.yaml"), serviceConfigs["core"]+"changed: true\n")

	applyRequest := fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil)
	applyRequest.PreviewRevision = plan.Revision
	applyRequest.OperationID = "op-1"

	applied := postJSON(t, router, "/api/settings/apply", applyRequest)
	if applied.Code != http.StatusConflict {
		t.Fatalf("过期修订号的状态码 = %d，期望 409（body=%s）", applied.Code, applied.Body.String())
	}
	envelope := decodeEnvelope(t, applied)
	if envelope.Success {
		t.Errorf("失败响应 success 应为 false")
	}
	if !strings.Contains(envelope.Message, "预览") {
		t.Errorf("失败信息应说明预览失效：%q", envelope.Message)
	}
}

// TestApplyZeroChangeIsInventoryOnly 零变更计划只写清单，不动磁盘。
func TestApplyZeroChangeIsInventoryOnly(t *testing.T) {
	fixture := newFixture(t)
	router := newSettingsRouter()

	preview := postJSON(t, router, "/api/settings/preview", fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil))
	previewEnvelope := decodeEnvelope(t, preview)
	var plan struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(previewEnvelope.Data, &plan); err != nil {
		t.Fatalf("解析预览结果失败: %v", err)
	}

	applyRequest := fixture.request(settings.ModeRestore, []string{"hrpauth"}, nil)
	applyRequest.PreviewRevision = plan.Revision
	applyRequest.OperationID = "op-zero"

	applied := postJSON(t, router, "/api/settings/apply", applyRequest)
	if applied.Code != http.StatusOK {
		t.Fatalf("应用状态码 = %d，期望 200（body=%s）", applied.Code, applied.Body.String())
	}
	envelope := decodeEnvelope(t, applied)
	var result struct {
		OperationID   string   `json:"operation_id"`
		Applied       bool     `json:"applied"`
		InventoryOnly bool     `json:"inventory_only"`
		WrittenFiles  []string `json:"written_files"`
	}
	if err := json.Unmarshal(envelope.Data, &result); err != nil {
		t.Fatalf("解析应用结果失败: %v", err)
	}
	if result.Applied {
		t.Errorf("零变更计划 applied 应为 false")
	}
	if !result.InventoryOnly {
		t.Errorf("零变更计划 inventory_only 应为 true")
	}
	if len(result.WrittenFiles) != 0 {
		t.Errorf("零变更计划不应写文件：%v", result.WrittenFiles)
	}
	if result.OperationID != "op-zero" {
		t.Errorf("应用结果应回带 operation_id，实际 %q", result.OperationID)
	}

	// 磁盘上不应出现任何新文件。
	if _, err := os.Stat(fixture.installRoot); !os.IsNotExist(err) {
		t.Errorf("零变更计划不应创建安装目录（stat 错误：%v）", err)
	}
}

// TestApplyWritesOnlyDeclaredConfig 变更只写服务清单声明的配置文件，且保留无关键。
func TestApplyWritesOnlyDeclaredConfig(t *testing.T) {
	fixture := newFixture(t)
	router := newSettingsRouter()

	// 假装目标安装目录里已有一份配置：应用必须保留未改动的键。
	target := filepath.Join(fixture.installRoot, "core", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeFile(t, target, `server:
  port: 2778
database:
  host: 127.0.0.1
  name: hrpa
  password: legacy-secret-value
`)

	preview := postJSON(t, router, "/api/settings/preview", fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"ports.http": "9778"},
	}))
	previewEnvelope := decodeEnvelope(t, preview)
	var plan struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(previewEnvelope.Data, &plan); err != nil {
		t.Fatalf("解析预览结果失败: %v", err)
	}

	applyRequest := fixture.request(settings.ModeRestore, []string{"hrpauth"}, map[string]map[string]string{
		"hrpauth": {"ports.http": "9778"},
	})
	applyRequest.PreviewRevision = plan.Revision
	applyRequest.OperationID = "op-write"

	applied := postJSON(t, router, "/api/settings/apply", applyRequest)
	if applied.Code != http.StatusOK {
		t.Fatalf("应用状态码 = %d，期望 200（body=%s）", applied.Code, applied.Body.String())
	}
	envelope := decodeEnvelope(t, applied)
	var result struct {
		Applied       bool     `json:"applied"`
		InventoryOnly bool     `json:"inventory_only"`
		WrittenFiles  []string `json:"written_files"`
	}
	if err := json.Unmarshal(envelope.Data, &result); err != nil {
		t.Fatalf("解析应用结果失败: %v", err)
	}
	if !result.Applied {
		t.Errorf("有变更时 applied 应为 true")
	}
	if result.InventoryOnly {
		t.Errorf("有变更时 inventory_only 应为 false")
	}
	if len(result.WrittenFiles) != 1 || result.WrittenFiles[0] != target {
		t.Errorf("写入文件列表 = %v，期望 [%s]", result.WrittenFiles, target)
	}

	// 目标文件：改动的键已更新，未改动的键原样保留。
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读取目标配置失败: %v", err)
	}
	var document map[string]any
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatalf("解析目标配置失败: %v", err)
	}
	server, _ := document["server"].(map[string]any)
	if server == nil || fmt.Sprint(server["port"]) != "9778" {
		t.Errorf("目标端口 = %v，期望 9778", document["server"])
	}
	database, _ := document["database"].(map[string]any)
	if database == nil || database["host"] != "127.0.0.1" || database["name"] != "hrpa" {
		t.Errorf("无关键应被保留：%+v", document["database"])
	}
	if database["password"] != "legacy-secret-value" {
		t.Errorf("未改动的凭据应被保留：%v", database["password"])
	}
}

// TestApplyRejectsPlanWithBlockers 仍有阻断项时不得写入。
func TestApplyRejectsPlanWithBlockers(t *testing.T) {
	fixture := newFixture(t)
	router := newSettingsRouter()

	preview := postJSON(t, router, "/api/settings/preview", fixture.request(settings.ModeRestore, []string{"legacy-service"}, nil))
	previewEnvelope := decodeEnvelope(t, preview)
	var plan struct {
		Revision string `json:"revision"`
	}
	if err := json.Unmarshal(previewEnvelope.Data, &plan); err != nil {
		t.Fatalf("解析预览结果失败: %v", err)
	}

	applyRequest := fixture.request(settings.ModeRestore, []string{"legacy-service"}, nil)
	applyRequest.PreviewRevision = plan.Revision

	applied := postJSON(t, router, "/api/settings/apply", applyRequest)
	if applied.Code != http.StatusConflict {
		t.Fatalf("存在阻断项的状态码 = %d，期望 409（body=%s）", applied.Code, applied.Body.String())
	}
}

// TestSelectionResolveEndpoint 服务选择端点返回集合与阻断项。
func TestSelectionResolveEndpoint(t *testing.T) {
	fixture := newFixture(t)
	router := newSettingsRouter()

	recorder := postJSON(t, router, "/api/selection/resolve", map[string]any{
		"mode":               "baremetal",
		"root_manifest_path": fixture.manifest,
		"source_root":        fixture.dir,
		"selected_projects":  []string{"skin-service"},
	})
	if recorder.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200（body=%s）", recorder.Code, recorder.Body.String())
	}
	envelope := decodeEnvelope(t, recorder)
	var result struct {
		Selections []struct {
			Project    string `json:"project"`
			Locked     bool   `json:"locked"`
			LockReason *struct {
				Code string `json:"code"`
				Text string `json:"text"`
			} `json:"lock_reason"`
		} `json:"selections"`
		Blockers []struct {
			Code string `json:"code"`
			Text string `json:"text"`
		} `json:"blockers"`
	}
	if err := json.Unmarshal(envelope.Data, &result); err != nil {
		t.Fatalf("解析选择结果失败: %v", err)
	}
	if len(result.Selections) == 0 {
		t.Fatalf("选择结果为空")
	}
	locked := 0
	for _, selection := range result.Selections {
		if selection.Locked {
			locked++
			if selection.LockReason == nil {
				t.Errorf("锁定项 %s 必须给出原因", selection.Project)
			}
		}
	}
	if locked == 0 {
		t.Errorf("应有被锁定的服务")
	}
	if len(result.Blockers) == 0 {
		t.Errorf("未显式选择的可选依赖应产生阻断项")
	}
}
