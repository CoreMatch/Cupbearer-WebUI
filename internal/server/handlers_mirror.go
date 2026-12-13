package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/cupbearer"
	"Cupbearer-WebUI/internal/state"
	"github.com/gin-gonic/gin"
)

// 镜像专区代理（契约 cupbearer-webui 1.2.0 `/api/mirror/*` 十条路由）。
//
// 上游分两条通道：同步记录/镜像策略/节点详情走主编排监听器
// （/api/v1/distribution/*，X-Deploy-Token）；下游节点注册表
// （/v1/admin/nodes）只存在于分发监听器，且响应是裸 JSON——凭据由
// 服务端保管注入，浏览器不再上送（0010 §3 的“透传浏览器令牌”路径废除）。
//
// 本区响应不经 redactSecrets 掩码：镜像面负载里的密钥均为公钥，唯一
// 的私密值是注册回执中按契约一次性下发给操作者的节点私钥，掩码会直接
// 破坏交接。台账（mirrorOps）只记元数据，绝不记回执内容。

var mirrorNodeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// writeMirrorPassthrough 与 writeRawPassthrough 同型，但跳过出站掩码。
func (h *Handler) writeMirrorPassthrough(c *gin.Context, status int, message string, raw json.RawMessage, uerr *cupbearer.UpstreamError) {
	if uerr != nil {
		h.writeMirrorError(c, uerr)
		return
	}
	if status == 0 {
		status = http.StatusOK
	}
	c.Data(status, "application/json; charset=utf-8", mustEnvelope(message, raw))
}

// writeMirrorError 透传上游失败，但对分发管理面的 401/403 给出正确指向
// （writeUpstreamError 的 401/403 文案讲的是 X-Deploy-Token，不适用于
// 服务端保管的原站管理凭据）。
func (h *Handler) writeMirrorError(c *gin.Context, uerr *cupbearer.UpstreamError) {
	if !uerr.Transport && (uerr.Status == http.StatusUnauthorized || uerr.Status == http.StatusForbidden) &&
		(uerr.Code == "unauthorized" || uerr.Code == "forbidden" || uerr.Code == "invalid_credentials") {
		h.recordCredentialUse("invalid_credentials")
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"code":    "invalid_credentials",
			"message": "服务端保管的原站分发管理凭据无效（更新面板 config.yaml 的 cupbearer.distribution_admin_token 后重试）",
		})
		return
	}
	if uerr.Transport && strings.Contains(uerr.Code, "distribution_credential_missing") {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"code":    "distribution_credential_missing",
			"message": "本面板未配置原站分发管理凭据：请在服务端 config.yaml 的 cupbearer.distribution_admin_token 中配置（凭据不经过浏览器）。",
		})
		return
	}
	writeUpstreamError(c, uerr)
}

// recordMirrorOp 写面板操作台账（契约要求：变更记入台账；只记元数据）。
func (h *Handler) recordMirrorOp(c *gin.Context, kind, action string, target map[string]any, uerr *cupbearer.UpstreamError, result map[string]any) {
	if h.mirrorOps == nil {
		return
	}
	op := state.MirrorOperation{
		Kind:     kind,
		Action:   action,
		Target:   target,
		Operator: h.operatorLabel(c),
		Status:   "ok",
		Result:   result,
	}
	if uerr != nil {
		op.Status = "rejected"
		if uerr.Transport {
			op.Status = "unreachable"
		}
		op.HTTP = uerr.Status
		op.Code = uerr.Code
	}
	h.mirrorOps.Append(op)
}

// --- 总览 ---

// GetMirrorOverview 聚合专区落地态：节点角色/暴露状态、存储与新鲜度、
// 最近同步、能力判定与待办 issues。上游缺哪块就降级哪块（不整页失败）。
func (h *Handler) GetMirrorOverview(c *gin.Context) {
	ctx := c.Request.Context()

	policyRaw, policyErr := h.client.MirrorPolicyRaw(ctx)
	runsRaw, runsErr := h.client.MirrorSyncRunsRaw(ctx, "?limit=5")
	statusRaw, statusErr := h.client.DeployStatusRaw(ctx)

	origin := gin.H{"node_role": "unknown"}
	storage := gin.H{}
	exposure := gin.H{}
	syncIntervalSeconds := 0
	managedBy := ""
	role := "unknown"
	issues := []gin.H{}

	if policyErr == nil && len(policyRaw) > 0 {
		var policy map[string]any
		if json.Unmarshal(policyRaw, &policy) == nil {
			if v, ok := policy["role"].(string); ok && v != "" {
				role = v
			}
			if v, ok := policy["managed_by"].(string); ok {
				managedBy = v
			}
			origin["node_role"] = role
			if v, ok := policy["managed_by"]; ok {
				origin["managed_by"] = v
			}
			if v, ok := policy["config_source"]; ok {
				origin["config_source"] = v
			}
			if v, ok := policy["upstream_base_url"]; ok {
				origin["upstream_base_url"] = v
			}
			if v, ok := policy["storage"].(map[string]any); ok {
				storage = filterKeys(v, "budget_bytes", "used_bytes", "low_space", "free_bytes", "max_bytes")
			}
			if v, ok := policy["website"].(map[string]any); ok {
				for k := range v {
					exposure[k] = v[k]
				}
			}
			if v, ok := policy["sync"].(map[string]any); ok {
				if f, ok := toFloat(v["interval_seconds"]); ok {
					syncIntervalSeconds = int(f)
				}
			}
		}
	} else if policyErr != nil && policyErr.Status == http.StatusNotFound {
		// 原站形态没有镜像策略：这是预期状态，不是错误。
		role = "origin"
		origin["node_role"] = role
	} else if policyErr != nil && policyErr.Transport {
		issues = append(issues, i18nMsg("cupbearer_unreachable", nil, "无法连接 Cupbearer，镜像区数据不完整。"))
	}

	// 分发监听器暴露态（enabled/listen）来自 deploy status。
	if statusErr == nil && len(statusRaw) > 0 {
		var status struct {
			Distribution struct {
				Enabled bool   `json:"enabled"`
				Listen  string `json:"listen"`
			} `json:"distribution"`
		}
		if json.Unmarshal(statusRaw, &status) == nil {
			exposure["distribution_enabled"] = status.Distribution.Enabled
			if status.Distribution.Listen != "" {
				exposure["distribution_listen"] = status.Distribution.Listen
			}
		}
	}

	syncs := gin.H{}
	freshness := gin.H{"state": "never_synced"}
	if runsErr == nil && len(runsRaw) > 0 {
		var page struct {
			Items []struct {
				RunID       string `json:"run_id"`
				State       string `json:"state"`
				StartedAt   string `json:"started_at"`
				CompletedAt string `json:"completed_at"`
			} `json:"items"`
			ActiveRun *struct {
				RunID     string `json:"run_id"`
				StartedAt string `json:"started_at"`
			} `json:"active_run"`
		}
		if json.Unmarshal(runsRaw, &page) == nil {
			if page.ActiveRun != nil {
				syncs["active_run"] = gin.H{"run_id": page.ActiveRun.RunID, "started_at": page.ActiveRun.StartedAt}
				freshness["state"] = "partial_available"
			}
			for _, item := range page.Items {
				if item.State == "succeeded" || item.State == "partial" {
					syncs["last_success"] = gin.H{"run_id": item.RunID, "state": item.State, "completed_at": item.CompletedAt}
					freshness["last_sync_run_id"] = item.RunID
					freshness["last_sync_completed_at"] = item.CompletedAt
					if item.State == "succeeded" {
						freshness["state"] = "current"
						if syncIntervalSeconds > 0 {
							if ts, err := time.Parse(time.RFC3339, item.CompletedAt); err == nil &&
								time.Since(ts) > 3*time.Duration(syncIntervalSeconds)*time.Second {
								freshness["state"] = "stale"
								issues = append(issues, i18nMsg("mirror_freshness_stale", gin.H{"run_id": item.RunID}, "最近一次成功同步已超过 3 个同步周期，目录可能过期。"))
							}
						}
					}
					break
				}
			}
		}
	}
	storageBudget := map[string]any{}
	_ = json.Unmarshal(mustJSON(storage), &storageBudget)
	if low, ok := storageBudget["low_space"].(bool); ok && low {
		issues = append(issues, i18nMsg("storage_watermark_low", nil, "分发存储水位偏低，同步与发布可能随时被拒。"))
	}

	nodes := gin.H{}
	if h.client.DistributionAdminConfigured() {
		if nodesRaw, nodesErr := h.client.AdminNodesListRaw(ctx); nodesErr == nil {
			var list struct {
				Nodes []struct {
					Revoked bool `json:"revoked"`
				} `json:"nodes"`
			}
			if json.Unmarshal(nodesRaw, &list) == nil {
				active := 0
				for _, n := range list.Nodes {
					if !n.Revoked {
						active++
					}
				}
				nodes["registered_count"] = len(list.Nodes)
				nodes["active_count"] = active
				nodes["revoked_count"] = len(list.Nodes) - active
				nodes["source"] = "origin_distribution"
			}
		}
	}

	credentialHeld := h.client.DistributionAdminConfigured()
	if !credentialHeld {
		if role == "origin" {
			issues = append(issues, i18nMsg("dist_admin_token_required", gin.H{"scope": "origin"},
				"原站发布维护（withdraw/restore/grace）需要面板服务端保管原站分发管理凭据。"))
		} else {
			issues = append(issues, i18nMsg("dist_admin_token_required", gin.H{"scope": "downstream"},
				"下游节点注册表需要面板服务端保管原站分发管理凭据。"))
		}
	}

	data := gin.H{
		"origin":    origin,
		"exposure":  exposure,
		"syncs":     syncs,
		"storage":   storage,
		"freshness": freshness,
		"nodes":     nodes,
		"capabilities": gin.H{
			"sync_trigger":               role == "mirror",
			"policy_edit":                role == "mirror" && managedBy != "external",
			"node_registry":              credentialHeld,
			"origin_release_maintenance": credentialHeld,
			"origin_credential_held":     credentialHeld,
		},
		"issues": issues,
	}
	if managedBy == "external" {
		issues = append(issues, i18nMsg("mirror_managed_externally", nil, "镜像策略由外部系统管理（managed_by=external），面板只读。"))
		data["issues"] = issues
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("mirror overview", mustJSON(data)))
}

func i18nMsg(code string, params gin.H, text string) gin.H {
	msg := gin.H{"code": code, "text": text}
	if params != nil {
		msg["params"] = params
	}
	return msg
}

func filterKeys(src map[string]any, keys ...string) gin.H {
	out := gin.H{}
	for _, k := range keys {
		if v, ok := src[k]; ok {
			out[k] = v
		}
	}
	return out
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`null`)
	}
	return raw
}

// --- 同步历史与触发 ---

func (h *Handler) ListMirrorSyncRuns(c *gin.Context) {
	query := url.Values{}
	for _, key := range []string{"limit", "cursor", "state", "outcome_class", "project", "newer_than"} {
		if value := c.Query(key); value != "" {
			query.Set(key, value)
		}
	}
	suffix := ""
	if len(query) > 0 {
		suffix = "?" + query.Encode()
	}
	raw, uerr := h.client.MirrorSyncRunsRaw(c.Request.Context(), suffix)
	h.writeMirrorPassthrough(c, http.StatusOK, "sync runs fetched", raw, uerr)
}

// TriggerMirrorSync 手动触发/重试同步。面板契约形态
// {projects, channels, reason} 映射为上游 {scope{projects,channels},
// retry_failed, force_full}；reason 只进台账不上送。
func (h *Handler) TriggerMirrorSync(c *gin.Context) {
	var req struct {
		Projects    []string `json:"projects"`
		Channels    []string `json:"channels"`
		Reason      string   `json:"reason"`
		RetryFailed *bool    `json:"retry_failed"`
		ForceFull   *bool    `json:"force_full"`
	}
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "触发请求体不是合法的 JSON 对象"})
			return
		}
	}
	body := gin.H{}
	if len(req.Projects) > 0 || len(req.Channels) > 0 {
		body["scope"] = gin.H{"projects": req.Projects, "channels": req.Channels}
	}
	if req.RetryFailed != nil {
		body["retry_failed"] = *req.RetryFailed
	}
	if req.ForceFull != nil {
		body["force_full"] = *req.ForceFull
	}
	raw, uerr := h.client.TriggerMirrorSyncRaw(c.Request.Context(), body)
	target := map[string]any{}
	if len(req.Projects) > 0 {
		target["projects"] = req.Projects
	}
	if len(req.Channels) > 0 {
		target["channels"] = req.Channels
	}
	if req.Reason != "" {
		target["reason"] = req.Reason
	}
	result := map[string]any{}
	if uerr == nil {
		var echo struct {
			Run struct {
				RunID string `json:"run_id"`
			} `json:"run"`
			AlreadyActive bool `json:"already_active"`
		}
		_ = json.Unmarshal(raw, &echo)
		if echo.Run.RunID != "" {
			result["run_id"] = echo.Run.RunID
		}
		result["already_active"] = echo.AlreadyActive
	}
	h.recordMirrorOp(c, "sync_trigger", "distribution_sync", target, uerr, result)
	if uerr != nil {
		h.writeMirrorError(c, uerr)
		return
	}
	// 契约把「运行在飞」与「新启动」统一收在 200（already_active 字段区分），
	// 上游 202/200 的差异在这里归一。
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("sync run triggered", raw))
}

// --- 镜像策略 ---

func (h *Handler) GetMirrorPolicy(c *gin.Context) {
	raw, uerr := h.client.MirrorPolicyRaw(c.Request.Context())
	h.writeMirrorPassthrough(c, http.StatusOK, "mirror policy fetched", raw, uerr)
}

// PreviewMirrorPolicy 契约 {schedule, subscriptions, managed_by, notes} →
// 上游 patch 形态 {sync, subscriptions, preview_digest, sync_now}。
// managed_by/notes 属部署者配置，上游拒收，面板不再透传（记录在
// knowledge 决策里）。
func mirrorPolicyPatchBody(patch map[string]any, previewDigest string, syncNow bool) gin.H {
	body := gin.H{}
	if v, ok := patch["schedule"]; ok {
		body["sync"] = v
	}
	if v, ok := patch["subscriptions"]; ok {
		body["subscriptions"] = v
	}
	if syncNow {
		body["sync_now"] = true
	}
	if previewDigest != "" {
		body["preview_digest"] = previewDigest
	}
	return body
}

func (h *Handler) PreviewMirrorPolicy(c *gin.Context) {
	var req struct {
		Schedule      any    `json:"schedule"`
		Subscriptions any    `json:"subscriptions"`
		Notes         string `json:"notes"`
		SyncNow       bool   `json:"sync_now"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (req.Schedule == nil && req.Subscriptions == nil) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request",
			"message": "预览请求需要 schedule 或 subscriptions 至少一项（可改子集只有调度与订阅）"})
		return
	}
	patch := map[string]any{}
	if req.Schedule != nil {
		patch["schedule"] = req.Schedule
	}
	if req.Subscriptions != nil {
		patch["subscriptions"] = req.Subscriptions
	}
	raw, uerr := h.client.MirrorPolicyPreviewRaw(c.Request.Context(), mirrorPolicyPatchBody(patch, "", req.SyncNow))
	h.recordMirrorOp(c, "policy_preview", "mirror_policy_preview", nil, uerr, nil)
	h.writeMirrorPassthrough(c, http.StatusOK, "mirror policy preview", raw, uerr)
}

// ApplyMirrorPolicy 两步流的第二步：preview_digest 必须来自上一步，上游
// 绑定失效会 409 mirror_policy_digest_stale/…mismatch，原样透传（前端
// 提示重新预览；失败时上游保留旧策略）。
func (h *Handler) ApplyMirrorPolicy(c *gin.Context) {
	var req struct {
		Patch         map[string]any `json:"patch"`
		PreviewDigest string         `json:"preview_digest"`
		Reason        string         `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.PreviewDigest == "" || len(req.Patch) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request",
			"message": "应用请求需要 patch 与来自预览步骤的 preview_digest"})
		return
	}
	body := mirrorPolicyPatchBody(req.Patch, req.PreviewDigest, false)
	raw, uerr := h.client.MirrorPolicyApplyRaw(c.Request.Context(), body)
	target := map[string]any{"preview_digest": req.PreviewDigest}
	if req.Reason != "" {
		target["reason"] = req.Reason
	}
	result := map[string]any{}
	if uerr == nil {
		var echo struct {
			SyncRun struct {
				RunID string `json:"run_id"`
			} `json:"sync_run"`
		}
		_ = json.Unmarshal(raw, &echo)
		if echo.SyncRun.RunID != "" {
			result["run_id"] = echo.SyncRun.RunID
		}
	}
	h.recordMirrorOp(c, "policy_apply", "mirror_policy_apply", target, uerr, result)
	h.writeMirrorPassthrough(c, http.StatusOK, "mirror policy applied", raw, uerr)
}

// --- 下游节点注册表（分发管理面） ---

func (h *Handler) ListMirrorNodes(c *gin.Context) {
	raw, uerr := h.client.AdminNodesListRaw(c.Request.Context())
	if uerr != nil {
		h.writeMirrorError(c, uerr)
		return
	}
	// 上游裸 JSON {"nodes":[...]}：翻译成契约的列表形态并补派生字段。
	var list struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		h.writeMirrorPassthrough(c, http.StatusOK, "mirror nodes fetched", raw, nil)
		return
	}
	for _, node := range list.Nodes {
		revoked, _ := node["revoked"].(bool)
		switch {
		case revoked:
			node["status"] = "revoked"
		case node["last_pull_at"] == nil || node["last_pull_at"] == "":
			node["status"] = "never_synced"
		default:
			node["status"] = "active"
		}
		node["last_sync_state"] = node["last_pull_outcome"]
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("mirror nodes fetched",
		mustJSON(gin.H{"nodes": list.Nodes, "accepts_downstreams": true, "source": "origin_distribution"})))
}

// RegisterMirrorNode 注册下游节点。上游 RegisterNodeRequest 用 name 字段，
// 契约用 node_id；缺省时面板生成。响应把裸 JSON 转成契约 handoff 形态，
// 一次性私钥仅本次返回（no-store，不落台账、不进请求日志响应体）。
func (h *Handler) RegisterMirrorNode(c *gin.Context) {
	var req struct {
		NodeID   string   `json:"node_id"`
		Channels []string `json:"channels"`
	}
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "注册请求体不是合法的 JSON 对象"})
			return
		}
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = fmt.Sprintf("downstream-%d", time.Now().Unix())
	} else if !mirrorNodeName.MatchString(nodeID) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "node_id 只允许字母数字与 . _ - 字符"})
		return
	}
	body := gin.H{"name": nodeID}
	if len(req.Channels) > 0 {
		body["channels"] = req.Channels
	}
	raw, uerr := h.client.AdminNodesRegisterRaw(c.Request.Context(), body)
	h.recordMirrorOp(c, "node_register", nodeID, map[string]any{"node_id": nodeID, "channels": req.Channels}, uerr, nil)
	if uerr != nil {
		h.writeMirrorError(c, uerr)
		return
	}
	var registered struct {
		NodeID     string   `json:"node_id"`
		PublicKey  string   `json:"public_key"`
		PrivateKey string   `json:"private_key"`
		Channels   []string `json:"channels"`
	}
	if err := json.Unmarshal(raw, &registered); err != nil || registered.NodeID == "" {
		// 形状不认识时原样透传（宁可让前端看到上游事实，也不伪造回执）。
		c.Header("Cache-Control", "no-store")
		h.writeMirrorPassthrough(c, http.StatusCreated, "mirror node registered", raw, nil)
		return
	}
	handoff := gin.H{
		"node_id":          registered.NodeID,
		"node_public_key":  registered.PublicKey,
		"node_private_key": registered.PrivateKey,
		"shown_once":       true,
		"setup_guide_url":  "/setup/downstream",
	}
	if len(registered.Channels) > 0 {
		handoff["channels"] = registered.Channels
	}
	// 原站根公钥（供下游配置），从镜像策略 registration 段尽力取。
	if policyRaw, policyErr := h.client.MirrorPolicyRaw(c.Request.Context()); policyErr == nil {
		var policy struct {
			Registration struct {
				RootPublicKey string `json:"root_public_key"`
			} `json:"registration"`
		}
		if json.Unmarshal(policyRaw, &policy) == nil && policy.Registration.RootPublicKey != "" {
			handoff["origin_root_public_key"] = policy.Registration.RootPublicKey
		}
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusCreated, "application/json; charset=utf-8", mustEnvelope("mirror node registered", mustJSON(gin.H{"handoff": handoff})))
}

func (h *Handler) GetMirrorNodeDetail(c *gin.Context) {
	node := c.Param("node")
	if !mirrorNodeName.MatchString(node) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "节点标识含非法字符"})
		return
	}
	raw, uerr := h.client.MirrorNodeDetailRaw(c.Request.Context(), node)
	h.writeMirrorPassthrough(c, http.StatusOK, "mirror node detail fetched", raw, uerr)
}

func (h *Handler) RevokeMirrorNode(c *gin.Context) {
	node := c.Param("node")
	if !mirrorNodeName.MatchString(node) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "节点标识含非法字符"})
		return
	}
	raw, uerr := h.client.AdminNodesDeleteRaw(c.Request.Context(), node)
	h.recordMirrorOp(c, "node_revoke", node, map[string]any{"node_id": node}, uerr, nil)
	if uerr != nil {
		h.writeMirrorError(c, uerr)
		return
	}
	// 上游裸 JSON {revoked: name}：翻译为契约撤销回执（软撤销，一次性私钥
	// 泄露的兜底动作）。影响面按“仅该节点”保守报告。
	out := gin.H{
		"node_id":        node,
		"revoked":        true,
		"revoked_at":     time.Now().UTC().Format(time.RFC3339),
		"affected_nodes": 1,
		"effect_code":    "mirror_node_revoked",
		"effect":         "该节点的同步/下载认证已清除，需要重新注册并配置才能继续同步。",
	}
	_ = raw
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("mirror node revoked", mustJSON(out)))
}
