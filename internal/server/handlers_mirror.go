package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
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

// mirrorNodeName 与上游登记面（handleAdminRegisterNode 的 projectNameRe）同规：
// 面板按同一规则本地拒绝，换回一个可读的 400，而不是上游的通用拒绝。
var mirrorNodeName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// mirrorNodePathSafe 只挡路径注入字符。详情与撤销面按此放行标识符：历史登记
// 可能用过别的命名，面板自造更严的规则只会把运维挡在自己的节点外面。
var mirrorNodePathSafe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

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

// GetMirrorOverview 聚合专区落地态（契约 MirrorOverview 是扁平视图）：
// 节点角色/归属、暴露状态、存储、新鲜度、最近一次运行、能力判定与待办
// issues。上游缺哪块就降级哪块（不整页失败），观测不到的键一律省略而不是
// 猜一个值。
func (h *Handler) GetMirrorOverview(c *gin.Context) {
	ctx := c.Request.Context()

	policyRaw, policyErr := h.client.MirrorPolicyRaw(ctx)
	runsRaw, runsErr := h.client.MirrorSyncRunsRaw(ctx, "?limit=5")
	statusRaw, statusErr := h.client.DeployStatusRaw(ctx)

	data := gin.H{"node_role": "unknown"}
	storage := gin.H{}
	exposure := gin.H{}
	syncIntervalSeconds := 0
	managedBy := ""
	role := "unknown"
	acceptsDownstreams := false
	registrationObserved := false
	var policyLastRun map[string]any
	issues := []gin.H{}

	if policyErr == nil && len(policyRaw) > 0 {
		var policy map[string]any
		if json.Unmarshal(policyRaw, &policy) == nil {
			if v, ok := policy["role"].(string); ok && v != "" {
				role = v
			}
			data["node_role"] = role
			if v, ok := policy["managed_by"].(string); ok {
				managedBy = v
				data["managed_by"] = v
			}
			// config_source 只在上游 managed_by=external 时出现，且上游已保证
			// 它是不含宿主路径的归属描述。
			if v, ok := policy["config_source"].(string); ok && v != "" {
				data["config_source"] = v
			}
			if up, ok := policy["upstream"].(map[string]any); ok {
				if v, ok := up["base_url"].(string); ok && v != "" {
					data["upstream_base_url"] = v
				}
			}
			if v, ok := policy["registration"].(map[string]any); ok {
				if b, ok := v["accepts_downstreams"].(bool); ok {
					acceptsDownstreams = b
					registrationObserved = true
				}
			}
			if v, ok := policy["storage"].(map[string]any); ok {
				// 上游键 disk_budget_bytes → 契约 budget_bytes；low_space 上游
				// 不报，改由运行结果 outcome_class=space_low 推导（见下）。
				if used, ok := toFloat(v["used_bytes"]); ok {
					storage["used_bytes"] = int64(used)
				}
				if budget, ok := toFloat(v["disk_budget_bytes"]); ok && budget > 0 {
					storage["budget_bytes"] = int64(budget)
				}
			}
			if v, ok := policy["website"].(map[string]any); ok {
				enabled, _ := v["enabled"].(bool)
				exposure["website_enabled"] = enabled
				mode, _ := v["exposure"].(string)
				if mode == "" {
					mode = "full"
				}
				if !enabled {
					// 站点关闭时对外没有目录可读：契约枚举里的 none 就是这个事实，
					// 不能拿配置值 upstream/limited 冒充生效暴露。
					mode = "none"
				}
				exposure["mode"] = mode
				// anonymous_reads_enabled 来自 node.public（部署配置），镜像面
				// 不披露它：观测不到就省略，前端据此不给出匿名取件结论。
			}
			if v, ok := policy["sync"].(map[string]any); ok {
				if f, ok := toFloat(v["interval_seconds"]); ok {
					syncIntervalSeconds = int(f)
				}
			}
			if lr, ok := policy["last_run"].(map[string]any); ok {
				policyLastRun = lr
			}
		}
	} else if policyErr != nil && policyErr.Status == http.StatusNotFound {
		// 原站形态没有镜像策略：这是预期状态，不是错误。
		role = "origin"
		data["node_role"] = role
	} else if policyErr != nil && policyErr.Transport {
		issues = append(issues, i18nMsg("cupbearer_unreachable", nil, "无法连接 Cupbearer，镜像区数据不完整。"))
	}

	// 分发监听器未启用时，镜像区的读面全部失去意义：这是操作员第一个要
	// 看到的事实，放进 issues 而不是塞进契约的 exposure 对象里。
	if statusErr == nil && len(statusRaw) > 0 {
		var status struct {
			Distribution struct {
				Enabled bool `json:"enabled"`
			} `json:"distribution"`
		}
		if json.Unmarshal(statusRaw, &status) == nil && !status.Distribution.Enabled {
			issues = append(issues, i18nMsg("distribution_disabled", nil,
				"该实例未启用分发，镜像区没有可管理的内容；先在编排区启用分发后再回到这里。"))
		}
	}

	// 同步历史按上游 newest-first 页解析：runs / active_run_id / total。
	// 策略视图里的 last_run 是同一份记录，历史为空时兜底。
	var runs []map[string]any
	activeRunID := ""
	if runsErr == nil && len(runsRaw) > 0 {
		var page struct {
			Runs        []map[string]any `json:"runs"`
			ActiveRunID string           `json:"active_run_id"`
		}
		if json.Unmarshal(runsRaw, &page) == nil {
			runs = page.Runs
			activeRunID = page.ActiveRunID
		}
	} else if runsErr != nil && runsErr.Transport && len(issues) == 0 {
		issues = append(issues, i18nMsg("cupbearer_unreachable", nil, "无法读取同步历史，新鲜度按策略视图兜底。"))
	}
	if len(runs) == 0 && policyLastRun != nil {
		runs = []map[string]any{policyLastRun}
	}
	lastRun := func() map[string]any {
		if len(runs) > 0 {
			return runs[0]
		}
		return policyLastRun
	}()
	if lastRun != nil {
		data["last_run"] = lastRun
	}

	runState := func(run map[string]any) string { state, _ := run["state"].(string); return state }
	runCompleted := func(run map[string]any) (time.Time, bool) {
		value, _ := run["completed_at"].(string)
		ts, err := time.Parse(time.RFC3339, value)
		return ts, err == nil
	}

	freshness := gin.H{"state": "never_synced"}
	spaceLow := false
	for _, run := range runs {
		if class, _ := run["outcome_class"].(string); class == "space_low" {
			spaceLow = true
			break
		}
	}
	terminal := func() map[string]any {
		for _, run := range runs {
			switch runState(run) {
			case "queued", "running":
				continue
			}
			return run
		}
		return nil
	}()
	switch {
	case terminal == nil && activeRunID != "":
		// 只有第一次同步在飞：目录部分可用，还不能断言新鲜度。
		freshness["state"] = "partially_available"
		freshness["detail_code"] = "mirror_sync_in_flight"
		freshness["detail_params"] = gin.H{"run_id": activeRunID}
	case terminal == nil:
		// 没有任何终态运行记录：从未同步（前端据此给出「立即同步」入口）。
	default:
		switch runState(terminal) {
		case "succeeded":
			freshness["state"] = "current"
			if ts, ok := runCompleted(terminal); ok {
				age := int64(time.Since(ts).Seconds())
				if age < 0 {
					age = 0
				}
				freshness["age_seconds"] = age
				freshness["last_success_at"] = ts.UTC().Format(time.RFC3339)
				if syncIntervalSeconds > 0 && age > int64(3*syncIntervalSeconds) {
					freshness["state"] = "stale"
				}
			}
		case "partial":
			// 部分成功：目录可用但不完整。
			freshness["state"] = "partially_available"
			if ts, ok := runCompleted(terminal); ok {
				freshness["last_success_at"] = ts.UTC().Format(time.RFC3339)
				age := int64(time.Since(ts).Seconds())
				if age < 0 {
					age = 0
				}
				freshness["age_seconds"] = age
			}
		default:
			// 失败/取消/等待凭据：最近一次成功留下的目录已不再被维护，判为
			// 过期，并把失败事实（detail_code/params）一起交出。
			freshness["state"] = "never_synced"
			for _, run := range runs {
				if runState(run) != "succeeded" {
					continue
				}
				if ts, ok := runCompleted(run); ok {
					age := int64(time.Since(ts).Seconds())
					if age < 0 {
						age = 0
					}
					freshness["age_seconds"] = age
					freshness["last_success_at"] = ts.UTC().Format(time.RFC3339)
					freshness["state"] = "stale"
				}
				break
			}
		}
		if code, _ := terminal["detail_code"].(string); code != "" {
			freshness["detail_code"] = code
			if params, ok := terminal["detail_params"].(map[string]any); ok && len(params) > 0 {
				freshness["detail_params"] = params
			}
			if detail, _ := terminal["detail"].(string); detail != "" {
				freshness["detail"] = detail
			}
		}
		if runState(terminal) == "failed" || runState(terminal) == "awaiting_credentials" {
			issue := i18nMsg("mirror_last_sync_failed", gin.H{"state": runState(terminal)},
				"最近一次同步没有完成，目录已停止更新。")
			if code, _ := terminal["detail_code"].(string); code != "" {
				issue = i18nMsg(code, detailParamsOf(terminal), "最近一次同步没有完成，目录已停止更新。")
			}
			issues = append(issues, issue)
		}
	}
	if freshness["state"] == "stale" {
		issues = append(issues, i18nMsg("mirror_freshness_stale", detailParamsOf(terminal),
			"最近一次成功同步已超过 3 个同步周期，目录可能过期。"))
	}
	if spaceLow {
		storage["low_space"] = true
		issues = append(issues, i18nMsg("mirror_storage_low_space", nil,
			"分发存储水位不足（同步记录出现 space_low），继续同步与发布会被拒。"))
	} else if len(storage) > 0 {
		storage["low_space"] = false
	}

	credentialHeld := h.client.DistributionAdminConfigured()
	if !credentialHeld {
		if role == "origin" {
			issues = append(issues, i18nMsg("distribution_credential_missing", gin.H{"scope": "origin_release"},
				"原站发布维护（yank/unyank/deprecate）需要面板服务端保管原站分发管理凭据。"))
		} else {
			issues = append(issues, i18nMsg("distribution_credential_missing", gin.H{"scope": "downstream_registry"},
				"下游节点注册表需要面板服务端保管原站分发管理凭据。"))
		}
	}
	if managedBy == "external" {
		issues = append(issues, i18nMsg("mirror_managed_externally", gin.H{"config_source": data["config_source"]},
			"镜像策略由外部系统管理（managed_by=external），面板只读；请到配置归属处修改。"))
	}
	if credentialHeld && role == "origin" && registrationObserved && !acceptsDownstreams && managedBy != "external" {
		// 只有策略视图确知「本节点不接受下游登记」时才提示；观测不到就沉默，
		// 误报比沉默更糟（原站没有镜像策略时，缺键不等于拒绝登记）。
		issues = append(issues, i18nMsg("mirror_registration_unsupported", gin.H{"role": role},
			"本节点未开放下游登记（registration.accepts_downstreams=false），节点注册表只能只读查看。"))
	}

	data["exposure"] = exposure
	if len(storage) > 0 {
		data["storage"] = storage
	}
	data["freshness"] = freshness
	data["capabilities"] = gin.H{
		"sync_trigger":               role == "mirror",
		"policy_edit":                role == "mirror" && managedBy != "external",
		"node_registry":              credentialHeld,
		"origin_release_maintenance": credentialHeld && role == "origin",
		"origin_credential_held":     credentialHeld,
	}
	data["issues"] = issues
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("mirror overview", mustJSON(data)))
}

// detailParamsOf 取一条运行记录的 detail_params（缺失时给空对象，前端无需判空）。
func detailParamsOf(run map[string]any) gin.H {
	out := gin.H{}
	if run == nil {
		return out
	}
	if params, ok := run["detail_params"].(map[string]any); ok {
		for k, v := range params {
			out[k] = v
		}
	}
	return out
}

func i18nMsg(code string, params gin.H, text string) gin.H {
	msg := gin.H{"code": code, "text": text}
	if params != nil {
		msg["params"] = params
	}
	return msg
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

// ListMirrorSyncRuns 透传同步历史页（上游 newest-first，键 runs/next_cursor/
// total/active_run_id）。契约的 limit 合法域是 1..500，上游自己只夹到 200，
// 因此越界值在面板侧先判掉，不把非法参数喂给上游换回一个含义不明的响应。
func (h *Handler) ListMirrorSyncRuns(c *gin.Context) {
	query := url.Values{}
	for _, key := range []string{"limit", "cursor", "state", "outcome_class", "project", "newer_than"} {
		if value := c.Query(key); value != "" {
			query.Set(key, value)
		}
	}
	if raw := c.Query("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 500 {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"code":    "invalid_request",
				"message": "limit 必须是 1 到 500 的整数。",
				"data":    gin.H{"limit": raw, "min": 1, "max": 500},
			})
			return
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
// 上游 POST 体是顶层 {projects, channels, retry_failed, force_full}（没有
// scope 包装），契约形态与之一致，原样转发；reason 只进台账不上送。
// 上游语义：在飞重叠返回 200 {run, already_active:true}，新建返回
// 202 {run, already_active:false}。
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
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_mirror_request",
				"message": "触发请求体不是合法的 JSON 对象", "data": gin.H{"reason": "malformed_json", "field": "body"}})
			return
		}
	}
	body := gin.H{}
	if len(req.Projects) > 0 {
		body["projects"] = req.Projects
	}
	if len(req.Channels) > 0 {
		body["channels"] = req.Channels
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

// mirrorPolicyPatchBody 组装上送给主编排面的补丁体。契约 MirrorPolicyPatch
// 与上游 policyPatchBody 同键（sync/subscriptions/storage/website），因此这里
// 只做白名单透传：managed_by、notes、上游地址与节点身份属部署者配置，
// 不在面板可改子集内，透传也只会换来一个 400/409。
func mirrorPolicyPatchBody(patch map[string]any, previewDigest string, syncNow bool) gin.H {
	body := gin.H{}
	for _, key := range []string{"sync", "subscriptions", "storage", "website"} {
		if v, ok := patch[key]; ok && v != nil {
			body[key] = v
		}
	}
	if syncNow {
		body["sync_now"] = true
	}
	if previewDigest != "" {
		body["preview_digest"] = previewDigest
	}
	return body
}

// PreviewMirrorPolicy 两步流的第一步：返回候选摘要（digest）与影响清单，
// 绝不落盘。请求体即 MirrorPolicyPatch（sync/subscriptions/storage/website
// 至少一项）。
func (h *Handler) PreviewMirrorPolicy(c *gin.Context) {
	var patch map[string]any
	if err := c.ShouldBindJSON(&patch); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_mirror_request",
			"message": "预览请求体必须是策略补丁对象（sync / subscriptions / storage / website）",
			"data":    gin.H{"reason": "malformed_json", "field": "body"}})
		return
	}
	body := mirrorPolicyPatchBody(patch, "", false)
	if len(body) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "mirror_policy_invalid",
			"message": "预览请求需要 sync/subscriptions/storage/website 至少一项",
			"data":    gin.H{"reason": "empty_patch"}})
		return
	}
	raw, uerr := h.client.MirrorPolicyPreviewRaw(c.Request.Context(), body)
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
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_mirror_request",
			"message": "应用请求体不是合法的 JSON 对象", "data": gin.H{"reason": "malformed_json", "field": "body"}})
		return
	}
	if req.PreviewDigest == "" || len(req.Patch) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request",
			"message": "应用请求需要 patch 与来自预览步骤的 preview_digest",
			"data":    gin.H{"field": "preview_digest"}})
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
		raw = normalizePolicyApplyData(raw)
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

// normalizePolicyApplyData 把上游 apply 回执收敛到契约形状：宿主配置路径
// （config_path）不出面板边界；上游键 `run` 更名为契约键 `sync_run`。
func normalizePolicyApplyData(raw json.RawMessage) json.RawMessage {
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil || data == nil {
		return raw
	}
	if _, ok := data["sync_run"]; !ok {
		if run, exists := data["run"]; exists {
			data["sync_run"] = run
		}
	}
	delete(data, "run")
	delete(data, "config_path")
	return mustJSON(data)
}

// --- 下游节点注册表（分发管理面） ---

func (h *Handler) ListMirrorNodes(c *gin.Context) {
	raw, uerr := h.client.AdminNodesListRaw(c.Request.Context())
	if uerr != nil {
		h.writeMirrorError(c, uerr)
		return
	}
	// 上游裸 JSON {"nodes":[...]}（NodeInfo：node_id/public_key/channels/
	// created/revoked/last_pull_*）：投影成契约 MirrorNodeSummary，宿主侧
	// 私钥类字段一律不出现，公钥只以指纹外显。
	var list struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		h.writeMirrorPassthrough(c, http.StatusOK, "mirror nodes fetched", raw, nil)
		return
	}
	nodes := make([]gin.H, 0, len(list.Nodes))
	for _, item := range list.Nodes {
		node := gin.H{}
		for _, key := range []string{"node_id", "channels", "created", "revoked", "last_pull_at", "last_pull_outcome"} {
			if v, ok := item[key]; ok && v != nil && v != "" {
				node[key] = v
			}
		}
		if key, ok := item["public_key"].(string); ok && key != "" {
			node["public_key_fingerprint"] = fingerprintValue(key)
		}
		nodes = append(nodes, node)
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("mirror nodes fetched",
		mustJSON(gin.H{"nodes": nodes, "source": "origin_distribution"})))
}

// fingerprintValue 与生态同构的指纹表示（sha256 前 16 位十六进制）。
func fingerprintValue(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "sha256:" + hex.EncodeToString(sum[:])[:16]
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
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_mirror_request",
				"message": "注册请求体不是合法的 JSON 对象", "data": gin.H{"reason": "malformed_json", "field": "body"}})
			return
		}
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = fmt.Sprintf("downstream-%d", time.Now().Unix())
	} else if !mirrorNodeName.MatchString(nodeID) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "mirror_downstream_name_invalid",
			"message": "节点标识不合法：以小写字母或数字开头，其后只允许小写字母、数字与连字符",
			"data":    gin.H{"field": "node_id", "reason": "invalid_node_name"}})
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
		h.writeMirrorPassthrough(c, http.StatusOK, "mirror node registered", raw, nil)
		return
	}
	handoff := gin.H{
		"node_id":          registered.NodeID,
		"node_public_key":  registered.PublicKey,
		"node_private_key": registered.PrivateKey,
		"shown_once":       true,
	}
	// setup_guide_url 优先取服务端配置的地址；未配置时退回本节点目录站点上
	// 真实存在的下游接入页（见下方策略读取），两者都拿不到就省略该键——
	// 编造一个路径只会把操作者带到 404。
	guideFromConfig := h.cfg != nil && h.cfg.Cupbearer.SetupGuideURL != ""
	if guideFromConfig {
		handoff["setup_guide_url"] = h.cfg.Cupbearer.SetupGuideURL
	}
	if len(registered.Channels) > 0 {
		handoff["channels"] = registered.Channels
	}
	// 根公钥与下游接入页都尽力取自本节点策略视图：上游 registration 段目前只
	// 公布 accepts_downstreams / distribution_base_url / default_channels 等，
	// 不提供根公钥，取不到就省略 origin_root_public_key（下游会从同步到的
	// 密钥环里自己拿到根键）。
	if policyRaw, policyErr := h.client.MirrorPolicyRaw(c.Request.Context()); policyErr == nil {
		var policy struct {
			Registration struct {
				RootPublicKey       string `json:"root_public_key"`
				DistributionBaseURL string `json:"distribution_base_url"`
			} `json:"registration"`
			Website struct {
				Enabled  bool   `json:"enabled"`
				BasePath string `json:"base_path"`
			} `json:"website"`
		}
		if json.Unmarshal(policyRaw, &policy) == nil {
			if policy.Registration.RootPublicKey != "" {
				handoff["origin_root_public_key"] = policy.Registration.RootPublicKey
			}
			if !guideFromConfig && policy.Website.Enabled && policy.Registration.DistributionBaseURL != "" {
				base := strings.TrimSuffix(policy.Registration.DistributionBaseURL, "/")
				path := strings.TrimSuffix(policy.Website.BasePath, "/")
				handoff["setup_guide_url"] = base + path + "/setup/downstream"
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	// 契约 MirrorNodeHandoffEnvelope 的 data 就是 handoff 本身（不再包一层）。
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("mirror node registered", mustJSON(handoff)))
}

func (h *Handler) GetMirrorNodeDetail(c *gin.Context) {
	node := c.Param("node")
	if !mirrorNodePathSafe.MatchString(node) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_mirror_request",
			"message": "节点标识含非法字符", "data": gin.H{"reason": "invalid_node_id", "field": "node"}})
		return
	}
	raw, uerr := h.client.MirrorNodeDetailRaw(c.Request.Context(), node)
	h.writeMirrorPassthrough(c, http.StatusOK, "mirror node detail fetched", raw, uerr)
}

func (h *Handler) RevokeMirrorNode(c *gin.Context) {
	node := c.Param("node")
	if !mirrorNodePathSafe.MatchString(node) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_mirror_request",
			"message": "节点标识含非法字符", "data": gin.H{"reason": "invalid_node_id", "field": "node"}})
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
		"effect_params":  gin.H{"node_id": node},
	}
	// 上游裸 JSON {revoked: name} 只用于确认成功，回执字段按契约重建。
	_ = raw
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("mirror node revoked", mustJSON(out)))
}
