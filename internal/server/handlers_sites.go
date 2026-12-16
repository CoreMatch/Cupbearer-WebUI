package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"Cupbearer-WebUI/internal/cupbearer"
	"github.com/gin-gonic/gin"
)

// 静态站点面代理（契约 cupbearer-webui 1.4.0 `/api/orchestration/sites*`）。
//
// 权限边界（提案 cupbearer-static-sites §4/§6/§8）：
//   - adopt/retire/approve 是操作员动作：服务端必须持有独立的操作员凭据
//     cupbearer.operator_token（普通登录/部署权限不够），未配置一律 503
//     operator_token_missing；UI 控件按 GET sites 返回的 operator_configured
//     同一判定禁用。
//   - 批准出站注入 X-Operator-Token；其余变更出站注入 X-Deploy-Token，
//     两把凭据都只存在于服务端，绝不下发浏览器。
//
// 证书上传（§6）：请求体流式转发（≤64 KiB，无盘缓冲、无 body 日志、
// 无缓存、无重试）；错误脱敏——上游 message 可能含子进程输出/私钥片段，
// 只保留稳定 code 与状态码；响应过 redactSecrets；台账只记元数据。

const (
	// codeOperatorTokenMissing：本实例未配置 cupbearer.operator_token 时
	// 操作员动作的 fail-closed 稳定码（契约 1.4.0）。
	codeOperatorTokenMissing = "operator_token_missing"
	// siteCertificateMaxBytes：证书请求体上限（cert_pem+key_pem JSON
	// ≤64 KiB，契约 requestBody.maxLength=65536）。
	siteCertificateMaxBytes = 64 << 10
)

// siteIDPattern 与 runIDPattern 同字符集：service_id 是上游生成的安全
// 字符段，这里只做注入防线，不代表存在性判定。
var siteIDPattern = runIDPattern

// siteID 校验并取出路径里的 service_id。
func siteID(c *gin.Context) (string, bool) {
	id := c.Param("site")
	if !siteIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid site id"})
		return "", false
	}
	return id, true
}

// requireSiteOperator 是 adopt/retire/approve 的服务端权限门：与 UI 控件
// 门控同源（操作员凭据已配置 = 本实例具备操作员批准能力）。
func (h *Handler) requireSiteOperator(c *gin.Context) bool {
	if h.client.OperatorTokenConfigured() {
		return true
	}
	c.JSON(http.StatusServiceUnavailable, gin.H{
		"success": false,
		"message": "本实例未配置操作员凭据（cupbearer.operator_token），无法执行站点采纳/退役批准",
		"code":    codeOperatorTokenMissing,
	})
	return false
}

// requireSiteDeployToken 是站点变更端点的部署凭据门（fail-closed 503）。
func (h *Handler) requireSiteDeployToken(c *gin.Context) bool {
	if h.client.TokenConfigured() {
		return true
	}
	c.JSON(http.StatusServiceUnavailable, gin.H{
		"success": false,
		"message": "本实例未配置部署凭据（cupbearer.token），无法执行站点变更",
		"code":    codeDeployTokenMissing,
	})
	return false
}

// siteIdentityRequest 是 adopt/retire 共用的既有身份声明：panel_id 必填
// （正整数，来自现有面板条目，绝不分配新 ID），expected_root/domains 供
// 上游比对，漂移时 409 带当前事实。
type siteIdentityRequest struct {
	PanelID         int      `json:"panel_id"`
	ExpectedRoot    string   `json:"expected_root"`
	ExpectedDomains []string `json:"expected_domains"`
}

// bindSiteIdentity 绑定并校验身份声明；本地只拦缺 panel_id 的注定失败
// 请求，身份漂移判定完全交给上游（面板不读生产配置文件）。
func bindSiteIdentity(c *gin.Context) (gin.H, bool) {
	var req siteIdentityRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PanelID < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request",
			"message": "请求必须携带既有面板条目的正整数 panel_id（采纳/退役绝不分配新 ID）"})
		return nil, false
	}
	body := gin.H{"panel_id": req.PanelID}
	if root := strings.TrimSpace(req.ExpectedRoot); root != "" {
		body["expected_root"] = root
	}
	if len(req.ExpectedDomains) > 0 {
		body["expected_domains"] = req.ExpectedDomains
	}
	return body, true
}

// GetSites 透传只读站点清单，并附加 operator_configured 能力布尔
// （服务端凭据保管状态，UI 控件门控与后端动作门控同一判定；契约
// SiteListEnvelope 允许附加字段）。
func (h *Handler) GetSites(c *gin.Context) {
	raw, uerr := h.client.SitesRaw(c.Request.Context())
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(raw, &data) == nil && data != nil {
		data["operator_configured"] = mustJSON(h.client.OperatorTokenConfigured())
		raw = mustJSON(data)
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("sites fetched", redactSecrets(raw)))
}

// GetSite 透传单站点详情（diff/审批范围/执行记录/TLS 公共元数据）。
func (h *Handler) GetSite(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	raw, uerr := h.client.SiteDetailRaw(c.Request.Context(), id)
	writeRawPassthrough(c, "site fetched", raw, uerr)
}

// PostSiteAdopt 推导采纳计划（操作员动作）：只读比对生成待批准计划，
// 绝不直接采纳；身份漂移由上游 409 site_ownership_conflict 透传。
func (h *Handler) PostSiteAdopt(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	if !h.requireSiteOperator(c) || !h.requireSiteDeployToken(c) {
		return
	}
	body, ok := bindSiteIdentity(c)
	if !ok {
		return
	}
	raw, uerr := h.client.SiteAdoptRaw(c.Request.Context(), id, body)
	h.recordMirrorOp(c, "site_adopt", "site_adopt",
		map[string]any{"site": id, "panel_id": body["panel_id"]}, uerr, nil)
	writeRawPassthrough(c, "site adoption plan derived", raw, uerr)
}

// PostSiteApprove 操作员批准待执行计划：plan_digest 必填（批准的正是
// 操作员看到的那份计划）；出站带 X-Operator-Token，部署凭据永远不能
// 替代批准边界。计划已变时上游 409 携带当前摘要，原样透传。
func (h *Handler) PostSiteApprove(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	if !h.requireSiteOperator(c) {
		return
	}
	var req struct {
		PlanDigest string `json:"plan_digest"`
		Comment    string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.PlanDigest) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request",
			"message": "批准请求必须携带操作员看到的 plan_digest"})
		return
	}
	body := gin.H{"plan_digest": req.PlanDigest}
	if comment := strings.TrimSpace(req.Comment); comment != "" {
		body["comment"] = comment
	}
	raw, uerr := h.client.SiteApproveRaw(c.Request.Context(), id, body)
	h.recordMirrorOp(c, "site_approve", "site_approve",
		map[string]any{"site": id, "plan_digest": req.PlanDigest}, uerr, nil)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("site plan approved", redactSecrets(raw)))
}

// wrapSiteExecution 把上游 apply/rollback 的 data（执行记录本身）包成
// 契约 SiteApplyEnvelope 的 data.execution，并取出台账元数据。
func wrapSiteExecution(raw json.RawMessage, uerr *cupbearer.UpstreamError) (json.RawMessage, map[string]any) {
	result := map[string]any{}
	if uerr != nil {
		return raw, result
	}
	var execution map[string]any
	if json.Unmarshal(raw, &execution) == nil && execution != nil {
		if execID, _ := execution["id"].(string); execID != "" {
			result["execution_id"] = execID
		}
		if state, _ := execution["state"].(string); state != "" {
			result["state"] = state
		}
		raw = mustJSON(gin.H{"execution": execution})
	}
	return raw, result
}

// PostSiteApply 应用已批准计划：202 返回执行记录；未批准 400
// site_approval_required / 并发冲突 409 site_busy 由上游透传。
func (h *Handler) PostSiteApply(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	if !h.requireSiteDeployToken(c) {
		return
	}
	raw, uerr := h.client.SiteApplyRaw(c.Request.Context(), id, struct{}{})
	raw, result := wrapSiteExecution(raw, uerr)
	h.recordMirrorOp(c, "site_apply", "site_apply", map[string]any{"site": id}, uerr, result)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusAccepted, "application/json; charset=utf-8", mustEnvelope("site apply started", redactSecrets(raw)))
}

// writeSiteCertificateError 是证书路由专用的脱敏错误翻译：上游 message/
// params/data 可能携带子进程输出或私钥片段，一律不透传；只保留稳定 code
// 与 HTTP 状态，给前端可安全展示的固定话术。
func writeSiteCertificateError(c *gin.Context, uerr *cupbearer.UpstreamError) {
	if uerr.Transport {
		c.JSON(http.StatusBadGateway, gin.H{
			"success": false,
			"code":    codeCupbearerUnreachable,
			"message": "无法连接 Cupbearer，证书安装结果未知；请按站点详情里的执行记录确认，不要重复提交私钥",
		})
		return
	}
	payload := gin.H{
		"success":         false,
		"message":         "证书安装被 Cupbearer 拒绝（错误详情已脱敏；请核对证书链与私钥匹配后重新上传）",
		"upstream_status": uerr.Status,
	}
	if uerr.Code != "" {
		payload["code"] = uerr.Code
	}
	c.JSON(uerr.Status, payload)
}

// PostSiteCertificate 流式转发证书安装（cert_pem+key_pem，≤64 KiB）：
// 请求体直接从浏览器流向上游——不 ReadAll、不解析 PEM、不落盘、不进
// 请求日志/台账；出站禁重定向禁重试；响应过脱敏层（私钥不回显）。
func (h *Handler) PostSiteCertificate(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	if !h.requireSiteDeployToken(c) {
		return
	}
	// 已知长度直接拒超限，不打一次注定失败的往返；分块传输（长度未知）
	// 由 MaxBytesReader 在流式读取时强制同一上限。
	if c.Request.ContentLength > siteCertificateMaxBytes {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request",
			"message": "证书请求体超过 64 KiB 上限"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, siteCertificateMaxBytes)
	raw, uerr := h.client.SiteCertificateRaw(c.Request.Context(), id, c.Request.Body, c.Request.ContentLength)
	// 台账只记元数据（站点/结果码），绝不记请求体或 PEM 内容。
	h.recordMirrorOp(c, "site_certificate", "site_certificate", map[string]any{"site": id}, uerr, nil)
	if uerr != nil {
		writeSiteCertificateError(c, uerr)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("site certificate installed", redactSecrets(raw)))
}

// PostSiteRollback 回滚到既有已验证状态（可选 to 指定目标 digest）：
// 202 返回执行记录；无可回滚候选/冲突由上游 4xx 透传。
func (h *Handler) PostSiteRollback(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	if !h.requireSiteDeployToken(c) {
		return
	}
	var req struct {
		To string `json:"to"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid rollback request body"})
		return
	}
	body := any(struct{}{})
	target := map[string]any{"site": id}
	if to := strings.TrimSpace(req.To); to != "" {
		body = gin.H{"to": to}
		target["to"] = to
	}
	raw, uerr := h.client.SiteRollbackRaw(c.Request.Context(), id, body)
	raw, result := wrapSiteExecution(raw, uerr)
	h.recordMirrorOp(c, "site_rollback", "site_rollback", target, uerr, result)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusAccepted, "application/json; charset=utf-8", mustEnvelope("site rollback started", redactSecrets(raw)))
}

// PostSiteRetire 推导退役计划（操作员动作）：身份/依赖校验后给出待批准
// 计划与恢复集；依赖未解除/生产者冲突由上游 4xx 透传。
func (h *Handler) PostSiteRetire(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	if !h.requireSiteOperator(c) || !h.requireSiteDeployToken(c) {
		return
	}
	body, ok := bindSiteIdentity(c)
	if !ok {
		return
	}
	raw, uerr := h.client.SiteRetireRaw(c.Request.Context(), id, body)
	h.recordMirrorOp(c, "site_retire", "site_retire",
		map[string]any{"site": id, "panel_id": body["panel_id"]}, uerr, nil)
	writeRawPassthrough(c, "site retirement plan derived", raw, uerr)
}

// PostSiteVerify 运行声明探针（固定目标地址 + 正确 Host/SNI），
// 200 返回逐项校验结果。
func (h *Handler) PostSiteVerify(c *gin.Context) {
	id, ok := siteID(c)
	if !ok {
		return
	}
	if !h.requireSiteDeployToken(c) {
		return
	}
	raw, uerr := h.client.SiteVerifyRaw(c.Request.Context(), id, struct{}{})
	h.recordMirrorOp(c, "site_verify", "site_verify", map[string]any{"site": id}, uerr, nil)
	writeRawPassthrough(c, "site verified", raw, uerr)
}
