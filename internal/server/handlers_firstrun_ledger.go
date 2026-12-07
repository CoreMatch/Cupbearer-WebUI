package server

import (
	"net/http"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/models"
	"github.com/gin-gonic/gin"
)

// 本文件实现规格 knowledge/0009-armorial-first-run.md §Import and execution
// screens 的「执行记录」账本面：
//
//	GET  /api/operations/:id/ledger              逐项检查点 + 回滚点（跨浏览器一致）
//	POST /api/operations/:id/ledger/steps        登记/更新一个资源步骤
//	POST /api/operations/:id/ledger/retry        重试失败步骤（续跑同一操作）
//	POST /api/operations/:id/ledger/rollback     登记替换前的回滚点引用
//	GET  /api/operations/:id/rollback-points     查看回滚点（受影响目标与恢复状态）
//
// 账本落服务端：换一个浏览器打开同一次运行必须看到同样的检查点；面板不执行
// 步骤本身（执行归 Cupbearer / 操作员），只登记状态、时间与结果。

const codeInvalidLedgerRequest = "invalid_ledger_request"

// upsertRunStep 按步骤键覆盖更新（幂等：重放不产生第二条记录）。
func upsertRunStep(op *models.Operation, step models.OperationRunStep) {
	for i := range op.RunSteps {
		if op.RunSteps[i].Name == step.Name {
			op.RunSteps[i] = step
			return
		}
	}
	op.RunSteps = append(op.RunSteps, step)
}

// findRunStep 按名称取步骤；不存在返回 (nil, nil)。
func findRunStep(op *models.Operation, name string) *models.OperationRunStep {
	for i := range op.RunSteps {
		if op.RunSteps[i].Name == name {
			return &op.RunSteps[i]
		}
	}
	return nil
}

// ledgerData 是账本的统一响应形状。
func ledgerData(op *models.Operation) gin.H {
	steps := op.RunSteps
	if steps == nil {
		steps = []models.OperationRunStep{}
	}
	points := op.RollbackPoints
	if points == nil {
		points = []models.RollbackPoint{}
	}
	return gin.H{
		"operation_id":     op.ID,
		"operation_status": op.Status,
		"run_steps":        steps,
		"rollback_points":  points,
	}
}

// PostOperationLedgerStep 登记一个资源步骤的检查点。
func (h *Handler) PostOperationLedgerStep(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var input struct {
		Name             string     `json:"name"`
		Resource         string     `json:"resource"`
		Action           string     `json:"action"`
		Status           string     `json:"status"`
		Result           string     `json:"result"`
		StartedAt        *time.Time `json:"started_at"`
		FinishedAt       *time.Time `json:"finished_at"`
		RollbackPointRef string     `json:"rollback_point_ref"`
		StagedCredential bool       `json:"staged_credential"`
	}
	if id == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "缺少操作 ID", "")
		return
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "步骤请求体无效", err.Error())
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || strings.TrimSpace(input.Resource) == "" || strings.TrimSpace(input.Action) == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "步骤必须给出 name / resource / action", "")
		return
	}
	status := models.OperationStepStatus(strings.ToLower(strings.TrimSpace(input.Status)))
	switch status {
	case models.RunStepWaitingOperator, models.RunStepRunning, models.RunStepCompleted, models.RunStepFailed, models.RunStepRecovered:
	default:
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "status 必须是 waiting_operator / running / completed / failed / recovered", "")
		return
	}

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	store := h.operationsStore()
	op, err := store.Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}
	if op == nil {
		writeOperationError(c, http.StatusNotFound, codeOperationNotFound, "开荒操作不存在", "")
		return
	}

	now := time.Now().UTC()
	step := models.OperationRunStep{
		Name: name, Resource: strings.TrimSpace(input.Resource), Action: strings.TrimSpace(input.Action),
		Status: status, Result: input.Result,
		StartedAt: now, FinishedAt: now,
		RollbackPointRef: strings.TrimSpace(input.RollbackPointRef),
		StagedCredential: input.StagedCredential,
	}
	if input.StartedAt != nil {
		step.StartedAt = *input.StartedAt
	}
	if input.FinishedAt != nil {
		step.FinishedAt = *input.FinishedAt
	}
	// 已有记录未显式给时间时保留原 started_at（重放不推翻首见时间）。
	if previous := findRunStep(op, name); previous != nil && input.StartedAt == nil {
		step.StartedAt = previous.StartedAt
	}
	upsertRunStep(op, step)
	if status == models.RunStepFailed {
		op.Status = models.OperationStatusFailed
	}
	op.UpdatedAt = now
	if err := store.Put(*op); err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存执行账本失败", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "检查点已登记", "data": ledgerData(op)})
}

// PostOperationLedgerRetry 重试失败步骤：状态转 running 并回指操作（续跑同一
// 操作 ID，不新建记录）。规格验收例：数据库已恢复 + SDK 构建失败 → 重试只重跑
// 构建，用暂存凭据，导入计数与回滚点保持不变。
func (h *Handler) PostOperationLedgerRetry(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var input struct {
		Step string `json:"step"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "重试请求体无效", err.Error())
		return
	}
	stepName := strings.TrimSpace(input.Step)
	if stepName == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "缺少要重试的步骤 name", "")
		return
	}

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	store := h.operationsStore()
	op, err := store.Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}
	if op == nil {
		writeOperationError(c, http.StatusNotFound, codeOperationNotFound, "开荒操作不存在", "")
		return
	}
	step := findRunStep(op, stepName)
	if step == nil {
		writeOperationError(c, http.StatusNotFound, codeInvalidLedgerRequest, "该操作没有名为 "+stepName+" 的步骤", "")
		return
	}
	if step.Status != models.RunStepFailed {
		writeOperationError(c, http.StatusConflict, codeInvalidLedgerRequest, "只有失败的步骤可以重试", "当前状态: "+string(step.Status))
		return
	}
	now := time.Now().UTC()
	step.Status = models.RunStepRunning
	step.Result = "重试中：沿用同一操作 ID 与既有检查点续跑"
	step.StagedCredential = true
	step.StartedAt = now
	step.FinishedAt = time.Time{}
	op.Status = models.OperationStatusApplied
	op.UpdatedAt = now
	if err := store.Put(*op); err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存执行账本失败", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "步骤已转入重试", "data": ledgerData(op)})
}

// PostOperationRollbackPoint 登记替换前的回滚点引用（备份本体归 Cupbearer 侧，
// 面板登记引用与受影响目标）。
func (h *Handler) PostOperationRollbackPoint(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	var input struct {
		ID             string `json:"id"`
		Target         string `json:"target"`
		Kind           string `json:"kind"`
		BackupIdentity string `json:"backup_identity"`
		RecoveryState  string `json:"recovery_state"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "回滚点请求体无效", err.Error())
		return
	}
	target := strings.TrimSpace(input.Target)
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	if target == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "回滚点必须给出受影响目标 target", "")
		return
	}
	switch kind {
	case "database", "directory", "service":
	default:
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "kind 必须是 database / directory / service", "")
		return
	}

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	store := h.operationsStore()
	op, err := store.Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}
	if op == nil {
		writeOperationError(c, http.StatusNotFound, codeOperationNotFound, "开荒操作不存在", "")
		return
	}
	pointID := strings.TrimSpace(input.ID)
	if pointID == "" {
		pointID = "rp-" + time.Now().UTC().Format("20060102150405.000000000")
	}
	now := time.Now().UTC()
	recovery := strings.ToLower(strings.TrimSpace(input.RecoveryState))
	switch recovery {
	case "", "available", "restored", "discarded":
	default:
		writeOperationError(c, http.StatusBadRequest, codeInvalidLedgerRequest, "recovery_state 必须是 available / restored / discarded", "")
		return
	}
	if recovery == "" {
		recovery = "available"
	}
	point := models.RollbackPoint{
		ID: pointID, Target: target, Kind: kind,
		BackupIdentity: strings.TrimSpace(input.BackupIdentity),
		CreatedAt:      now,
		RecoveryState:  recovery,
	}
	replaced := false
	for i := range op.RollbackPoints {
		if op.RollbackPoints[i].ID == pointID {
			op.RollbackPoints[i] = point
			replaced = true
			break
		}
	}
	if !replaced {
		op.RollbackPoints = append(op.RollbackPoints, point)
	}
	op.UpdatedAt = now
	if err := store.Put(*op); err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存回滚点失败", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "回滚点已登记", "data": ledgerData(op)})
}

// GetOperationLedger 读取执行账本（跨浏览器一致：数据在服务端）。
func (h *Handler) GetOperationLedger(c *gin.Context) {
	h.readLedger(c)
}

// GetOperationRollbackPoints 查看回滚点（受影响目标与恢复状态）。
func (h *Handler) GetOperationRollbackPoints(c *gin.Context) {
	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()
	op, ok := h.ledgerOperation(c)
	if !ok {
		return
	}
	points := op.RollbackPoints
	if points == nil {
		points = []models.RollbackPoint{}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "回滚点已取回", "data": gin.H{"rollback_points": points}})
}

func (h *Handler) readLedger(c *gin.Context) {
	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()
	op, ok := h.ledgerOperation(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "执行账本已取回", "data": ledgerData(op)})
}

// ledgerOperation 取回账本宿主操作；失败时已写好响应。
func (h *Handler) ledgerOperation(c *gin.Context) (*models.Operation, bool) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "缺少操作 ID", "")
		return nil, false
	}
	op, err := h.operationsStore().Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return nil, false
	}
	if op == nil {
		writeOperationError(c, http.StatusNotFound, codeOperationNotFound, "开荒操作不存在", "")
		return nil, false
	}
	return op, true
}
