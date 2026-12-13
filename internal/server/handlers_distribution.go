package server

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

var distributionPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// addMessageCompanion 把上游错误信封的 i18n 伴生字段（message_code /
// message_params）并入本层自造的错误体，让前端仍能按码本地化。
func addMessageCompanion(body gin.H, upErr *cupbearer.UpstreamError) {
	if upErr == nil || upErr.MessageCode == "" {
		return
	}
	body["message_code"] = upErr.MessageCode
	if upErr.MessageParams != nil {
		body["message_params"] = upErr.MessageParams
	}
}

func (h *Handler) GetDistributionArtifacts(c *gin.Context) {
	query := url.Values{}
	for _, key := range []string{"project", "channel", "cursor"} {
		if value := c.Query(key); value != "" {
			query.Set(key, value)
		}
	}
	raw, upErr := h.client.DistributionArtifacts(c.Request.Context(), query)
	writeRawPassthrough(c, "distribution artifacts fetched", raw, upErr)
}

// ChangeDistributionArtifact 代理原站发布维护动作（yank/unyank/deprecate）。
//
// 契约 cupbearer-webui 1.2.0 起，原站分发管理凭据由面板服务端保管：
// 浏览器不再上送 Authorization，由本进程按配置注入；未配置时 fail-closed
// 返回 503 distribution_credential_missing（引导走服务端配置，而不是把
// 凭据经浏览器绕一圈）。
func (h *Handler) ChangeDistributionArtifact(c *gin.Context) {
	parts := []string{c.Param("project"), c.Param("channel"), c.Param("version"), c.Param("action")}
	for _, value := range parts {
		if !distributionPart.MatchString(value) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid artifact version reference or action"})
			return
		}
	}
	authorization := h.client.OriginAdminAuthorization()
	if authorization == "" {
		h.recordCredentialUse("distribution_credential_missing")
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"code":    "distribution_credential_missing",
			"message": "本面板未配置原站分发管理凭据：请在服务端 config.yaml 的 cupbearer.distribution_admin_token 中配置（凭据不经过浏览器）。",
		})
		return
	}
	// grace_seconds / reason 等动作参数透传给上游（上游自行解析校验）。
	var actionBody map[string]any
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&actionBody); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "动作请求体不是合法的 JSON 对象"})
			return
		}
	}
	// 上游解析字段：reason 是我们台账用的，转发前剔除并留档。
	actionReason, _ := actionBody["reason"].(string)
	if actionBody != nil {
		delete(actionBody, "reason")
	}
	raw, upErr := h.client.ChangeDistributionArtifactBody(c.Request.Context(), strings.Join(parts, "/"), authorization, actionBody)
	outcome := "success"
	if upErr != nil {
		if upErr.Transport {
			outcome = "unreachable"
		} else {
			outcome = upErr.Code
			if outcome == "" {
				outcome = "rejected"
			}
		}
	}
	h.recordCredentialUse(outcome)
	op := state.MirrorOperation{
		Kind:     "artifact_action",
		Action:   parts[3],
		Target:   map[string]any{"project": parts[0], "channel": parts[1], "version": parts[2]},
		Operator: h.operatorLabel(c),
		Status:   "ok",
	}
	if actionReason != "" {
		op.Target["reason"] = actionReason
	}
	if upErr != nil {
		op.Status = "rejected"
		if upErr.Transport {
			op.Status = "unreachable"
		}
		op.HTTP = upErr.Status
		op.Code = upErr.Code
	} else {
		var echo struct {
			Reason string `json:"reason"`
			State  string `json:"state"`
		}
		_ = json.Unmarshal(raw, &echo)
		if echo.State != "" || echo.Reason != "" {
			op.Result = map[string]any{}
			if echo.State != "" {
				op.Result["state"] = echo.State
			}
			if echo.Reason != "" {
				op.Result["reason"] = echo.Reason
			}
		}
	}
	h.mirrorOps.Append(op)
	if upErr != nil && upErr.Code == "invalid_credentials" {
		body := gin.H{"success": false, "code": upErr.Code, "message": "服务端保管的原站分发管理凭据无效（更新面板配置后重试）"}
		addMessageCompanion(body, upErr)
		c.JSON(http.StatusUnauthorized, body)
		return
	}
	if upErr != nil && upErr.Code == "distribution_origin_required" {
		body := gin.H{"success": false, "code": upErr.Code, "message": "请在顶级原站维护版本状态"}
		addMessageCompanion(body, upErr)
		c.JSON(http.StatusForbidden, body)
		return
	}
	writeRawPassthrough(c, "artifact state updated", raw, upErr)
}

// GetDistributionCredential 报告原站管理凭据的保管状态。
//
// 只暴露“是否配置 / 来源 / 短指纹 / 最近使用”，绝不回显凭据内容——
// 契约 1.2.0 把它从浏览器侧收编为服务端配置持有，这里就是它在前端唯一
// 可见的形态（用于原站发布维护页的可用性提示）。
func (h *Handler) GetDistributionCredential(c *gin.Context) {
	configured := h.client.DistributionAdminConfigured()
	source := "server_config"
	if !configured {
		source = "none"
	}
	fingerprint := h.client.DistributionAdminFingerprint()
	h.distCredMu.Lock()
	lastUsed := h.distCredLastUsed
	lastOutcome := h.distCredLastOutcome
	h.distCredMu.Unlock()
	data := gin.H{
		"configurable": true,
		"configured":   configured,
		"source":       source,
		"scope":        "distribution_origin",
	}
	if fingerprint != "" {
		data["fingerprint"] = fingerprint
	}
	if !lastUsed.IsZero() {
		data["last_used_at"] = lastUsed.Format(time.RFC3339)
	}
	if lastOutcome != "" {
		data["last_outcome"] = lastOutcome
	}
	if !configured {
		data["guidance"] = "在面板服务端 config.yaml 设置 cupbearer.distribution_admin_token（原站分发管理令牌）。凭据不再经过浏览器，也不会回显。"
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "ok", "data": data})
}

// operatorLabel 给操作台账一个可对照的操作者标识：有效会话取会话 ID 的
// 短散列（台账不存凭据原文），回环免登录形态记 loopback。
func (h *Handler) operatorLabel(c *gin.Context) string {
	if h.sessions != nil {
		if id, err := c.Cookie(sessionCookieName); err == nil && h.sessions.Valid(id) {
			sum := sha1.Sum([]byte(id))
			return "session:" + hex.EncodeToString(sum[:])[:8]
		}
	}
	if h.loopbackTrusted(c) {
		return "loopback"
	}
	return "anonymous"
}
