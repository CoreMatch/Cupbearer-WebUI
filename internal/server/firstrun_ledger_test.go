package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

// 本文件锁定规格 knowledge/0009-armorial-first-run.md §Import and execution
// screens 的「执行记录」账本行为：逐项检查点、跨浏览器一致、重试失败步骤、
// 查看回滚点，以及"数据库已恢复 + SDK 构建失败"的验收例。

func ledgerRouter(t *testing.T, cfg *models.Config) *gin.Engine {
	t.Helper()
	requestLog := NewRequestLog()
	client := cupbearer.NewClient(cfg.Cupbearer.BaseURL)
	client.SetToken(cfg.Cupbearer.Token)
	client.SetRecorder(requestLog)
	handler := NewHandler(cfg, client, state.NewStore(cfg.State.ProjectsPath), NewSessionStore(""), requestLog)
	engine := gin.New()
	engine.POST("/api/operations", handler.CreateOperation)
	engine.GET("/api/operations/:id", handler.GetOperation)
	engine.GET("/api/operations/:id/ledger", handler.GetOperationLedger)
	engine.POST("/api/operations/:id/ledger/steps", handler.PostOperationLedgerStep)
	engine.POST("/api/operations/:id/ledger/retry", handler.PostOperationLedgerRetry)
	engine.POST("/api/operations/:id/ledger/rollback", handler.PostOperationRollbackPoint)
	engine.GET("/api/operations/:id/rollback-points", handler.GetOperationRollbackPoints)
	return engine
}

type ledgerPayload struct {
	OperationStatus models.OperationStatus    `json:"operation_status"`
	RunSteps        []models.OperationRunStep `json:"run_steps"`
	RollbackPoints  []models.RollbackPoint    `json:"rollback_points"`
}

func getJSON(t *testing.T, router *gin.Engine, path string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, path, nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

// TestLedgerResumeExample 验收例：数据库导入完成并留下回滚点 → SDK 构建失败
// → 重试沿用同一操作 ID、只重跑构建、回滚点不受影响。
func TestLedgerResumeExample(t *testing.T) {
	cfg := newOperationsConfig(t, "http://127.0.0.1:1", "")
	router := ledgerRouter(t, cfg)
	env := &testEnv{router: router, cfg: cfg}
	id := createOperation(t, env, `{"kind":"import","mode":"restore","draft":{}}`)

	// 步骤一：数据库已恢复。
	rec := postJSONMsg(t, router, "/api/operations/"+id+"/ledger/steps", map[string]any{
		"name": "db-import", "resource": "mysql:hrpa", "action": "restore", "status": "completed",
		"result": "数据库已恢复（备份 rp-mysql-1）",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("登记步骤失败: %s", rec.Body.String())
	}
	// 回滚点（替换前备份的引用）。
	rec = postJSONMsg(t, router, "/api/operations/"+id+"/ledger/rollback", map[string]any{
		"id": "rp-mysql-1", "target": "hrpa", "kind": "database", "backup_identity": "cupbearer-backup-88",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("登记回滚点失败: %s", rec.Body.String())
	}
	// 步骤二：SDK 构建失败。
	rec = postJSONMsg(t, router, "/api/operations/"+id+"/ledger/steps", map[string]any{
		"name": "sdk-build", "resource": "ha-webui-skin-sdk", "action": "build-and-publish",
		"status": "failed", "result": "SDK 构建失败：上游产物缺失", "rollback_point_ref": "rp-mysql-1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("登记失败步骤出错: %s", rec.Body.String())
	}

	// 换一个"浏览器"（新进程读同一落盘文件）应看到同样的检查点。
	reopened := state.NewOperationsStore(cfg.State.OperationsPath)
	op, err := reopened.Get(id)
	if err != nil || op == nil {
		t.Fatalf("重开读取失败: %v", err)
	}
	if len(op.RunSteps) != 2 || len(op.RollbackPoints) != 1 {
		t.Fatalf("落盘账本不完整: %+v", op)
	}
	if op.Status != models.OperationStatusFailed {
		t.Errorf("失败步骤应把操作状态转为 failed，得到 %s", op.Status)
	}

	// 重试失败步骤：沿用同一操作 ID，仅该步骤转 running。
	rec = postJSONMsg(t, router, "/api/operations/"+id+"/ledger/retry", map[string]any{"step": "sdk-build"})
	if rec.Code != http.StatusOK {
		t.Fatalf("重试失败: %s", rec.Body.String())
	}
	var retried ledgerPayload
	if err := json.Unmarshal(decodeEnvelopeData(t, rec), &retried); err != nil {
		t.Fatalf("解析重试结果失败: %v", err)
	}
	if retried.OperationStatus != models.OperationStatusApplied {
		t.Errorf("重试应把操作转回可续跑状态，得到 %s", retried.OperationStatus)
	}
	for _, step := range retried.RunSteps {
		switch step.Name {
		case "sdk-build":
			if step.Status != models.RunStepRunning || !step.StagedCredential {
				t.Errorf("sdk-build 应转入 running 且标记暂存凭据: %+v", step)
			}
		case "db-import":
			if step.Status != models.RunStepCompleted {
				t.Errorf("已完成的数据库步骤不受重试影响: %+v", step)
			}
		}
	}
	if len(retried.RollbackPoints) != 1 || retried.RollbackPoints[0].ID != "rp-mysql-1" {
		t.Errorf("回滚点必须保持不变: %+v", retried.RollbackPoints)
	}

	// 重试成功的步骤 → 账本呈现恢复态。
	rec = postJSONMsg(t, router, "/api/operations/"+id+"/ledger/steps", map[string]any{
		"name": "sdk-build", "resource": "ha-webui-skin-sdk", "action": "build-and-publish",
		"status": "recovered", "result": "构建并验证前端完成",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("登记恢复态失败: %s", rec.Body.String())
	}

	// 查看回滚点。
	rec = getJSON(t, router, "/api/operations/"+id+"/rollback-points")
	data := decodeEnvelopeData(t, rec)
	var points struct {
		RollbackPoints []models.RollbackPoint `json:"rollback_points"`
	}
	if err := json.Unmarshal(data, &points); err != nil {
		t.Fatalf("解析回滚点失败: %v", err)
	}
	if len(points.RollbackPoints) != 1 || points.RollbackPoints[0].RecoveryState != "available" {
		t.Fatalf("回滚点视图不完整: %+v", points.RollbackPoints)
	}

	// 未完成步骤不允许重试。
	rec = postJSONMsg(t, router, "/api/operations/"+id+"/ledger/retry", map[string]any{"step": "db-import"})
	if rec.Code != http.StatusConflict {
		t.Errorf("非失败步骤重试应 409，得到 %d", rec.Code)
	}
}
