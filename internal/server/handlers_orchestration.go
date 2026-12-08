package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/models"
	"github.com/gin-gonic/gin"
)

// 本文件实现编排操作面的代理层：浏览器只调用本进程，部署凭据由本进程
// 注入出站请求（X-Deploy-Token），绝不下发到前端。风格对齐
// MatchCoreArena-MaintenanceView knowledge 0008（后端持令牌 + 请求日志 +
// 类型化错误翻译）。
//
// 上游端点与 HA-Cupbearer 实际实现对齐（/api/v1/deploy/*，
// 2026-11-08 对账）；形状见 internal/models/orchestration.go。

var runIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// 本层自有错误码（MC-Contract docs/api/error-codes.md 已登记）；
// 上游透传的码保持原码不变。
const (
	codeCupbearerUnreachable    = "cupbearer_unreachable"
	codeDeployTokenMissing      = "deploy_token_missing"
	codeUnsupportedDeployTarget = "unsupported_deploy_target"
)

// writeRawPassthrough 把上游 data 段放进本服务信封透传。
//
// 上游 data 段在发往浏览器前按规格脱敏（knowledge/0009 §Credentials and
// configuration：计划、运行日志与状态响应不得携带密钥明文）。脱敏只作用在
// 出站响应上，服务端出站请求（X-Deploy-Token 注入）不受影响。
func writeRawPassthrough(c *gin.Context, message string, raw json.RawMessage, uerr *cupbearer.UpstreamError) {
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope(message, redactUpstreamPayload(c, raw)))
}

// credentialHintsPathSuffix 是凭据提示端点的路径后缀。
//
// 这是上游唯一允许回显"已验证可追溯"的凭据的出口（前端要拿它做"复用既有
// 密码"预填，knowledge 0008）。它不属于规格点名的计划/运行/状态响应，故
// 不做脱敏；其余代理响应一律脱敏。
const credentialHintsPathSuffix = "/credential-hints"

// redactUpstreamPayload 对发往浏览器的上游负载做凭据脱敏。
func redactUpstreamPayload(c *gin.Context, raw json.RawMessage) json.RawMessage {
	if c != nil && c.Request != nil && c.Request.URL != nil &&
		strings.HasSuffix(c.Request.URL.Path, credentialHintsPathSuffix) {
		return raw
	}
	return redactSecrets(raw)
}

// mustEnvelope 组装 {success, message, data} 信封；raw 已是 JSON 值。
func mustEnvelope(message string, raw json.RawMessage) []byte {
	out, err := json.Marshal(gin.H{
		"success": true,
		"message": message,
		"data":    json.RawMessage(raw),
	})
	if err != nil {
		return []byte(`{"success":false,"message":"internal envelope error"}`)
	}
	return out
}

// writeUpstreamError 把上游失败翻译成可读响应：
// 传输失败 → 502；其余按上游状态码透传，保留错误码与上游 data 段
// （如"校验失败拒绝运行"时的分项错误）。
func writeUpstreamError(c *gin.Context, uerr *cupbearer.UpstreamError) {
	if uerr == nil {
		return
	}

	if uerr.Transport {
		c.JSON(http.StatusBadGateway, gin.H{
			"success": false,
			"code":    codeCupbearerUnreachable,
			"message": "无法连接 Cupbearer：" + uerr.Message,
		})
		return
	}

	payload := gin.H{
		"success":         false,
		"message":         translateCupbearerError(uerr),
		"code":            uerr.Code,
		"upstream_status": uerr.Status,
	}
	if uerr.MessageCode != "" {
		payload["message_code"] = uerr.MessageCode
		if uerr.MessageParams != nil {
			payload["message_params"] = uerr.MessageParams
		}
	}
	// bootstrap 信封的顶层 code 带配套 params（重建信封时原样透传，
	// 前端 failureFromEnvelope 按 code+params 插值本地化）。
	if len(uerr.Params) > 0 {
		payload["params"] = uerr.Params
	}
	if len(uerr.Data) > 0 {
		payload["data"] = json.RawMessage(uerr.Data)
	}
	c.JSON(uerr.Status, payload)
}

// translateCupbearerError 把上游类型化错误翻译成可读消息，保留原码。
// 未列出的回落到信封原文（不吞细节）。
func translateCupbearerError(uerr *cupbearer.UpstreamError) string {
	switch uerr.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("Cupbearer 拒绝了请求：部署凭据缺失或无效（检查 Cupbearer-WebUI 配置 cupbearer.token）(HTTP %d)", uerr.Status)
	case http.StatusNotFound:
		return fmt.Sprintf("Cupbearer 上没有该资源：运行记录不存在，或该 Cupbearer 版本尚未启用编排端点 (HTTP %d)", uerr.Status)
	case http.StatusServiceUnavailable:
		return fmt.Sprintf("Cupbearer 编排不可用：%s (HTTP %d)", uerr.Message, uerr.Status)
	case http.StatusConflict:
		return fmt.Sprintf("Cupbearer 拒绝了本次触发：%s (HTTP %d)", uerr.Message, uerr.Status)
	}
	if uerr.Message == "" {
		return fmt.Sprintf("Cupbearer 请求失败 (HTTP %d)", uerr.Status)
	}
	return fmt.Sprintf("%s (HTTP %d)", uerr.Message, uerr.Status)
}

// GetOrchestrationManifest 透传 Cupbearer 聚合 Manifest 视图。
func (h *Handler) GetOrchestrationManifest(c *gin.Context) {
	raw, uerr := h.client.DeployManifestsRaw(c.Request.Context())
	writeRawPassthrough(c, "deploy manifests fetched", raw, uerr)
}

// GetOrchestrationValidation 透传聚合校验结论（分项错误为字符串列表）。
func (h *Handler) GetOrchestrationValidation(c *gin.Context) {
	raw, uerr := h.client.DeployValidateRaw(c.Request.Context())
	writeRawPassthrough(c, "deploy validation fetched", raw, uerr)
}

// GetOrchestrationPreflight 透传只读前置检查报告（分级 blocker/warning）。
// 查询参数 projects（逗号分隔）与/或 group 限定范围，空 = 全量；参数经
// 白名单重组后转发，杜绝查询串注入。
func (h *Handler) GetOrchestrationPreflight(c *gin.Context) {
	query := url.Values{}
	if projects := strings.TrimSpace(c.Query("projects")); projects != "" {
		query.Set("projects", projects)
	}
	if group := strings.TrimSpace(c.Query("group")); group != "" {
		query.Set("group", group)
	}
	if targets := c.Query("target_versions"); targets != "" {
		query.Set("target_versions", targets)
	}
	scope := ""
	if encoded := query.Encode(); encoded != "" {
		scope = "?" + encoded
	}
	raw, uerr := h.client.DeployPreflightRaw(c.Request.Context(), scope)
	writeRawPassthrough(c, "preflight fetched", raw, uerr)
}

// GetOrchestrationStatus 透传项目状态总览。
func (h *Handler) GetOrchestrationStatus(c *gin.Context) {
	raw, uerr := h.client.DeployStatusRaw(c.Request.Context())
	writeRawPassthrough(c, "deploy status fetched", raw, uerr)
}

// GetOrchestrationRuns 透传运行历史。
func (h *Handler) GetOrchestrationRuns(c *gin.Context) {
	raw, uerr := h.client.DeployRunsRaw(c.Request.Context())
	writeRawPassthrough(c, "deploy runs fetched", raw, uerr)
}

// GetOrchestrationRun 透传单次运行的逐项进度。
func (h *Handler) GetOrchestrationRun(c *gin.Context) {
	id := c.Param("id")
	if !runIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid run id",
		})
		return
	}
	raw, uerr := h.client.DeployRunRaw(c.Request.Context(), id)
	writeRawPassthrough(c, "deploy run fetched", raw, uerr)
}

// GetOrchestrationDiscovery 透传只读目录发现预览。
func (h *Handler) GetOrchestrationDiscovery(c *gin.Context) {
	raw, uerr := h.client.DeployDiscoveryRaw(c.Request.Context())
	writeRawPassthrough(c, "deployment discovery fetched", raw, uerr)
}

// TriggerDiscoveryImport 仅在确认后代为转发导入；部署凭据不离开本进程。
func (h *Handler) TriggerDiscoveryImport(c *gin.Context) {
	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法导入发现项目",
			"code":    codeDeployTokenMissing,
		})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil || len(body) == 0 || !json.Valid(body) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid discovery import payload"})
		return
	}
	raw, uerr := h.client.ImportDiscoveryRaw(c.Request.Context(), json.RawMessage(body))
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	h.recordSetupImport(raw)
	c.Data(http.StatusCreated, "application/json; charset=utf-8", mustEnvelope("discovered projects imported", raw))
}

// TriggerDeploy 按 Cupbearer 提供的能力检查部署请求，再注入部署凭据。
// 上游直接返回运行快照（202）。
func (h *Handler) TriggerDeploy(c *gin.Context) {
	var input models.RunOptions
	if err := c.ShouldBindJSON(&input); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid deploy payload"})
		return
	}

	if rejected := h.gateProjectActions(c, input.Projects, input.TargetVersions, false); rejected {
		return
	}

	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法触发部署",
			"code":    codeDeployTokenMissing,
		})
		return
	}

	raw, uerr := h.client.TriggerDeploy(c.Request.Context(), input)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}

	c.Data(http.StatusAccepted, "application/json; charset=utf-8", mustEnvelope("deploy run started", redactSecrets(raw)))
}

// TriggerRollback 按 Cupbearer 提供的能力检查回滚请求。
func (h *Handler) TriggerRollback(c *gin.Context) {
	var input models.RollbackRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid rollback payload",
		})
		return
	}
	if input.Project == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "project is required",
		})
		return
	}

	if rejected := h.gateProjectActions(c, []string{input.Project}, nil, true); rejected {
		return
	}

	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法触发回滚",
			"code":    codeDeployTokenMissing,
		})
		return
	}

	raw, uerr := h.client.TriggerRollback(c.Request.Context(), input)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}

	c.Data(http.StatusAccepted, "application/json; charset=utf-8", mustEnvelope("rollback run started", redactSecrets(raw)))
}

// GetOrchestrationReleaseChannel 透传全局发布通道常驻值与可选词表（只读）。
func (h *Handler) GetOrchestrationReleaseChannel(c *gin.Context) {
	raw, uerr := h.client.ReleaseChannelRaw(c.Request.Context())
	writeRawPassthrough(c, "release channel fetched", raw, uerr)
}

// SetOrchestrationReleaseChannel 写入全局发布通道：一次改全部项目、
// 下次部署生效、不回写清单。部署凭据由本进程注入，不离开后端。
func (h *Handler) SetOrchestrationReleaseChannel(c *gin.Context) {
	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法修改发布通道",
			"code":    codeDeployTokenMissing,
		})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<16)
	body, err := io.ReadAll(c.Request.Body)
	if err != nil || len(body) == 0 || !json.Valid(body) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid release-channel payload"})
		return
	}
	raw, uerr := h.client.SetReleaseChannelRaw(c.Request.Context(), json.RawMessage(body))
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("release channel updated", raw))
}

// TriggerContainerDeploy 触发容器路径的一键触发（栈级：按清单已发布镜像
// 引用生成 compose override 并 up -d）。Cupbearer 报告栈级结果。
func (h *Handler) TriggerContainerDeploy(c *gin.Context) {
	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法触发容器部署",
			"code":    codeDeployTokenMissing,
		})
		return
	}

	raw, uerr := h.client.TriggerContainerDeploy(c.Request.Context())
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}

	c.Data(http.StatusAccepted, "application/json; charset=utf-8", mustEnvelope("container trigger started", redactSecrets(raw)))
}

// gateProjectActions uses the same Cupbearer capability fields as the browser.
func (h *Handler) gateProjectActions(c *gin.Context, projects []string, targets map[string]string, rollback bool) bool {
	if len(projects) == 0 && len(targets) == 0 {
		return false
	}

	manifests, uerr := h.client.DeployManifests(c.Request.Context())
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return true
	}
	known := make(map[string]models.DeployManifestEntry, len(manifests.Projects))
	for _, entry := range manifests.Projects {
		known[entry.Project] = entry
	}

	type rejection struct {
		Project string         `json:"project"`
		Reason  models.Message `json:"reason"`
	}
	var rejections []rejection
	for _, name := range projects {
		entry, exists := known[name]
		switch {
		case !exists:
			rejections = append(rejections, rejection{name, models.Msg(
				"orchestration_reject_not_in_manifest",
				"项目未在编排 Manifest 中声明",
				map[string]any{"project": name})})
		case (rollback && entry.CanRollback) || (!rollback && entry.CanDeploy):
			continue
		case entry.Kind == "external":
			rejections = append(rejections, rejection{name, models.Msg(
				"orchestration_reject_external_no_action",
				"外部依赖没有部署或回滚动作",
				map[string]any{"project": name})})
		default:
			rejections = append(rejections, rejection{name, models.Msg(
				"orchestration_reject_capability_denied",
				"Cupbearer 未授予此项目该操作能力",
				map[string]any{"project": name})})
		}
	}
	for name, version := range targets {
		entry := known[name]
		if !entry.CanDeploy || !slices.Contains(entry.AvailableVersions, version) {
			rejections = append(rejections, rejection{name, models.Msg(
				"orchestration_reject_version_unavailable",
				fmt.Sprintf("目标版本 %q 当前不可选", version),
				map[string]any{"project": name, "version": version})})
		}
	}

	if len(rejections) == 0 {
		return false
	}
	c.JSON(http.StatusConflict, gin.H{
		"success": false,
		"message": "Cupbearer 当前不支持所选操作或目标版本",
		"code":    codeUnsupportedDeployTarget,
		"data":    gin.H{"rejections": rejections},
	})
	return true
}

// GetRequestLog 返回代理请求日志（最新在前）。
func (h *Handler) GetRequestLog(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "request log fetched",
		"data": gin.H{
			"entries": h.requestLog.Entries(),
		},
	})
}
