package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

// 本文件实现开荒操作的服务端记录面（规格 knowledge/0009-armorial-first-run.md
// §Entry and navigation / §Completion and acceptance）：
//
//	POST /api/operations              创建或续跑一次开荒操作（草稿落盘）
//	GET  /api/operations/:id          按 ID 取回操作（刷新后按 ID 续跑）
//	GET  /api/operations/:id/receipt  取回分支特定的完成回执
//	POST /api/operations/:id/complete 登记完成回执（完成语义）
//
// 两条硬规则：
//   - 草稿绝不落明文密钥（写盘前脱敏，见 secrets.go）。
//   - 只有"状态为 completed 且带分支回执"的操作才算开荒完成；dry-run、预览、
//     历史上无关的部署成功、恢复中单个文件登记成功都不算。

// defaultOperationsPath 是开荒操作落盘的默认路径（与 config 默认一致）。
const defaultOperationsPath = "./data/operations.json"

// 开荒操作面的稳定错误码（登记在 MC-Contract 的 docs/api/error-codes.md）。
const (
	codeInvalidOperationRequest = "invalid_operation_request"
	codeOperationNotFound       = "operation_not_found"
	codeReceiptNotFound         = "receipt_not_found"
	codeInvalidReceipt          = "invalid_receipt"
	codeOperationStoreFailed    = "operation_store_failed"
)

// operationsStore 返回开荒操作存储。
//
// 优先用注入的 store（主线程接线路由时可显式注入）；否则按配置里的
// state.operations_path 现取现用（配置留空时用默认路径）——每次调用都读
// 当前配置，便于运行时改路径。
func (h *Handler) operationsStore() *state.OperationsStore {
	if h.operations != nil {
		return h.operations
	}
	path := defaultOperationsPath
	if h.cfg != nil && strings.TrimSpace(h.cfg.State.OperationsPath) != "" {
		path = strings.TrimSpace(h.cfg.State.OperationsPath)
	}
	if path == "" {
		path = defaultOperationsPath
	}
	return state.NewOperationsStore(path)
}

// CreateOperation 创建或续跑一次开荒操作。
//
// 请求体：{"id":"...","kind":"baremetal"|"import","mode":"adopt"|"restore",
// "draft":{...}}。id 省略时服务端生成；带上已存在的 id 则续跑同一条记录
// （不产生重复记录）。草稿在落盘前脱敏：命中 password/secret/token/api_key/key
// 的字段换成掩码占位。
func (h *Handler) CreateOperation(c *gin.Context) {
	var input struct {
		ID     string         `json:"id"`
		Kind   string         `json:"kind"`
		Mode   string         `json:"mode"`
		Status string         `json:"status"`
		Draft  map[string]any `json:"draft"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "操作请求体无效", err.Error())
		return
	}

	kind := models.OperationKind(strings.ToLower(strings.TrimSpace(input.Kind)))
	switch kind {
	case models.OperationKindBareMetal, models.OperationKindImport:
	default:
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "kind 必须是 baremetal 或 import", "")
		return
	}

	mode := models.OperationMode(strings.ToLower(strings.TrimSpace(input.Mode)))
	switch mode {
	case "":
		if kind == models.OperationKindImport {
			writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "导入分支必须给出 mode（adopt 或 restore）", "")
			return
		}
	case models.ModeAdopt, models.ModeRestore:
	default:
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "mode 必须是 adopt 或 restore", "")
		return
	}

	draft := redactDraftMap(input.Draft)
	status, ok := requestedStatus(input.Status)
	if !ok {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "status 不是合法的操作状态", "")
		return
	}
	now := time.Now().UTC()

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	store := h.operationsStore()
	existing, err := h.lookupOperation(store, input.ID, kind, mode, draft)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}

	if existing == nil {
		// 客户端给了 ID 就用它（续跑同一条记录）；没给才由服务端生成。
		operationID := strings.TrimSpace(input.ID)
		if operationID == "" {
			operationID = newOperationID()
		}
		created := models.Operation{
			ID:        operationID,
			Kind:      kind,
			Mode:      mode,
			Status:    models.OperationStatusDraft,
			Draft:     draft,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if status != "" {
			created.Status = status
		}
		if err := store.Put(created); err != nil {
			writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存开荒操作失败", err.Error())
			return
		}
		c.JSON(http.StatusCreated, gin.H{
			"success": true,
			"message": "开荒操作已创建",
			"data":    created,
		})
		return
	}

	// 续跑：更新草稿，保留状态、回执与创建时间。
	existing.Draft = draft
	if status != "" {
		existing.Status = status
	}
	existing.UpdatedAt = now
	if err := store.Put(*existing); err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存开荒操作失败", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "开荒操作已续跑",
		"data":    existing,
	})
}

// GetOperation 按 ID 取回开荒操作；不存在返回 404。
func (h *Handler) GetOperation(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "缺少操作 ID", "")
		return
	}

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	op, err := h.operationsStore().Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}
	if op == nil {
		writeOperationError(c, http.StatusNotFound, codeOperationNotFound, "开荒操作不存在", "")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "开荒操作已取回",
		"data":    op,
	})
}

// GetOperationReceipt 取回分支特定的完成回执；操作未完成或不存在返回 404。
func (h *Handler) GetOperationReceipt(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "缺少操作 ID", "")
		return
	}

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	op, err := h.operationsStore().Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}
	if op == nil || !operationCompleted(*op) {
		writeOperationError(c, http.StatusNotFound, codeReceiptNotFound, "该操作还没有完成回执", "")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "完成回执已取回",
		"data":    op.Receipt,
	})
}

// CompleteOperation 登记分支特定的完成回执。
//
// 请求体是 models.Receipt 的字段（versions/service_ids/sdk_build_revision/
// data_verified/public_url/hosting_owner/homepage/files_ready_for_handoff/
// homepage_verified/degraded）。硬校验：homepage 不能为空，也不能是 CB 自身的
// 登录地址（规格 §Completion and acceptance：给操作员的是配置好的 Armorial
// 主页，绝不是 CB 登录页或 SDK Handler 控制端点）。
func (h *Handler) CompleteOperation(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "缺少操作 ID", "")
		return
	}

	var receipt models.Receipt
	if err := c.ShouldBindJSON(&receipt); err != nil {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "回执请求体无效", err.Error())
		return
	}

	homepage := strings.TrimSpace(receipt.Homepage)
	if homepage == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidReceipt, "回执必须给出给操作员的主页（homepage）", "")
		return
	}
	if err := validateHomepage(homepage); err != nil {
		writeOperationError(c, http.StatusBadRequest, codeInvalidReceipt, "回执的 homepage 不合法", err.Error())
		return
	}
	if h.isPanelLoginAddress(homepage) {
		writeOperationError(c, http.StatusBadRequest, codeInvalidReceipt, "回执的 homepage 不能是 CB 自身的登录地址", "homepage 必须是给操作员配置的 Armorial 主页")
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

	// 操作的身份与分支由服务端记录说了算，请求体不能改写。
	receipt.OperationID = op.ID
	receipt.Kind = op.Kind
	receipt.Mode = op.Mode
	receipt.Homepage = homepage

	// 服务端登记的接管缺口并入回执（已接管 · 缺少 <组件>）：
	// 客户端不能伪造或抹掉缺口，只能补充。
	if len(op.AdoptionGaps) > 0 {
		seen := map[string]bool{}
		for _, existing := range receipt.MissingComponents {
			seen[existing.Project] = true
		}
		for _, gap := range op.AdoptionGaps {
			if seen[gap.Project] {
				continue
			}
			seen[gap.Project] = true
			receipt.MissingComponents = append(receipt.MissingComponents, gap)
		}
	}
	// "静态文件已发布"的时间戳在首次确认文件就绪时落定，之后重试验证不改写它。
	if receipt.FilesReadyForHandoff && receipt.FilesPublishedAt.IsZero() {
		receipt.FilesPublishedAt = time.Now().UTC()
	}
	if receipt.CompletedAt.IsZero() {
		receipt.CompletedAt = time.Now().UTC()
	}

	op.Receipt = &receipt
	op.Status = models.OperationStatusCompleted
	op.UpdatedAt = time.Now().UTC()
	if err := store.Put(*op); err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存完成回执失败", err.Error())
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "完成回执已登记",
		"data":    receipt,
	})
}

// lookupOperation 找要续跑的操作：
//   - 给了 ID 就按 ID 取；
//   - 没给 ID 时，按（分支 + 模式 + 脱敏后的草稿）找同一条未终结的操作，
//     双击提交/重跑因此续跑同一条记录，而不是新建一条（规格 §Completion：
//     重启、双击提交、dry run、失败健康检查都续跑同一操作 ID）。
func (h *Handler) lookupOperation(store *state.OperationsStore, id string, kind models.OperationKind, mode models.OperationMode, draft map[string]any) (*models.Operation, error) {
	if strings.TrimSpace(id) != "" {
		return store.Get(strings.TrimSpace(id))
	}
	operations, err := store.Load()
	if err != nil {
		return nil, err
	}
	for i := range operations {
		candidate := operations[i]
		if candidate.Kind != kind || candidate.Mode != mode {
			continue
		}
		if !resumableStatus(candidate.Status) {
			continue
		}
		if !sameDraft(candidate.Draft, draft) {
			continue
		}
		return &candidate, nil
	}
	return nil, nil
}

// resumableStatus 判断操作状态是否还能续跑（已终结的不再复用）。
func resumableStatus(status models.OperationStatus) bool {
	switch status {
	case models.OperationStatusDraft, models.OperationStatusPreviewed, models.OperationStatusApplied:
		return true
	default:
		return false
	}
}

// requestedStatus 解析请求里带来的操作状态。空 = 不改状态。
//
// completed 只能由完成回执登记（POST /api/operations/:id/complete），这里
// 忽略它：光有状态没有回执不算完成。
func requestedStatus(raw string) (models.OperationStatus, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", true
	case string(models.OperationStatusDraft):
		return models.OperationStatusDraft, true
	case string(models.OperationStatusPreviewed):
		return models.OperationStatusPreviewed, true
	case string(models.OperationStatusApplied):
		return models.OperationStatusApplied, true
	case string(models.OperationStatusFailed):
		return models.OperationStatusFailed, true
	case string(models.OperationStatusCancelled):
		return models.OperationStatusCancelled, true
	case string(models.OperationStatusCompleted):
		return "", true
	default:
		return "", false
	}
}

// operationCompleted 判断操作是否"完成且带分支回执"。
func operationCompleted(op models.Operation) bool {
	return op.Status == models.OperationStatusCompleted &&
		op.Receipt != nil &&
		strings.TrimSpace(op.Receipt.Homepage) != ""
}

// sameDraft 比较两份脱敏后的草稿是否一致。
func sameDraft(left, right map[string]any) bool {
	leftJSON, err := json.Marshal(left)
	if err != nil {
		return false
	}
	rightJSON, err := json.Marshal(right)
	if err != nil {
		return false
	}
	return string(leftJSON) == string(rightJSON)
}

// newOperationID 生成操作 ID（随机十六进制，路径安全）。
func newOperationID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		// 随机源不可用时退回时间戳：ID 只需唯一可续跑，不承担安全职责。
		return fmt.Sprintf("op-%d", time.Now().UnixNano())
	}
	return "op-" + hex.EncodeToString(buf)
}

// validateHomepage 校验主页是一个绝对地址。
func validateHomepage(homepage string) error {
	parsed, err := url.Parse(homepage)
	if err != nil {
		return fmt.Errorf("homepage 不是合法地址：%w", err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return fmt.Errorf("homepage 必须是绝对地址（含协议与主机名）")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("homepage 只支持 http/https 协议")
	}
	return nil
}

// isPanelLoginAddress 判断主页是否就是 CB 自身的登录地址。
//
// 判据是配置里的 server.public_base_url（面板对外的登录入口）。端口不同的
// 站点不算同一个地址；协议不同但主机端口相同也算（仍是面板自己的入口）。
func (h *Handler) isPanelLoginAddress(homepage string) bool {
	base := strings.TrimSpace(h.cfg.Server.PublicBaseURL)
	if base == "" {
		return false
	}
	homepageURL, err := url.Parse(homepage)
	if err != nil {
		return false
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return false
	}
	return strings.EqualFold(homepageURL.Host, baseURL.Host)
}

// writeOperationError 统一失败信封：
// {"success":false,"message":...,"code":...,"error":...}。
//
// code 是稳定错误码（登记在 MC-Contract 的 docs/api/error-codes.md），
// error 是给人看的细节，可以为空。
func writeOperationError(c *gin.Context, status int, code string, message string, errText string) {
	payload := gin.H{
		"success": false,
		"message": message,
		"code":    code,
	}
	if errText != "" {
		payload["error"] = errText
	}
	c.JSON(status, payload)
}
