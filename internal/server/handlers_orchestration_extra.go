package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"Cupbearer-WebUI/internal/cupbearer"
	"github.com/gin-gonic/gin"
)

// 交付记录与快照面代理（契约 cupbearer-webui 1.2.0
// `/api/orchestration/deliveries*`、`/api/orchestration/snapshots*`）。
//
// 编排连贯流「总览→预览→批准/应用→结果与运行记录」里的批准/应用与快照
// 留存都落在这里。变更面（approve/apply/delete）与既有部署端点一致，由
// 本进程注入 X-Deploy-Token；批准请求体沿用上游契约字段
// plan_digest/comment（契约 1.2.0 直接引用 ha-cupbearer 的
// DeployDeliveryApproveRequest，无别名映射）。

// deliveryIDPattern 与 runIDPattern 同字符集：交付/快照标识都是上游生成的
// 安全字符段，这里只做注入防线，不代表存在性判定。
var deliveryIDPattern = runIDPattern

// writeDeliveryPassthrough 走编排区标准出站（脱敏后的 data 透传）：交付
// 计划与快照记录可能引用凭据字段，必须过 redactSecrets。
func (h *Handler) writeDeliveryPassthrough(c *gin.Context, message string, raw json.RawMessage, uerr *cupbearer.UpstreamError) {
	writeRawPassthrough(c, message, raw, uerr)
}

// GetDeliveries 透传交付记录列表（本地处置视图的入口）。
func (h *Handler) GetDeliveries(c *gin.Context) {
	query := url.Values{}
	for _, key := range []string{"project", "state"} {
		if value := strings.TrimSpace(c.Query(key)); value != "" {
			query.Set(key, value)
		}
	}
	suffix := ""
	if encoded := query.Encode(); encoded != "" {
		suffix = "?" + encoded
	}
	raw, uerr := h.client.DeliveriesRaw(c.Request.Context(), suffix)
	h.writeDeliveryPassthrough(c, "deliveries fetched", raw, uerr)
}

// GetDelivery 透传单条交付的完整本地视图（计划/摘要/批准态/执行记录）。
func (h *Handler) GetDelivery(c *gin.Context) {
	id := c.Param("delivery")
	if !deliveryIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid delivery id"})
		return
	}
	raw, uerr := h.client.DeliveryDetailRaw(c.Request.Context(), id)
	h.writeDeliveryPassthrough(c, "delivery fetched", raw, uerr)
}

// PostDeliveryApprove 批准操作员看到的计划：plan_digest 必填，计划已变
// 时上游 409 携带当前摘要，原样透传（前端据此重渲染再批准）。
func (h *Handler) PostDeliveryApprove(c *gin.Context) {
	id := c.Param("delivery")
	if !deliveryIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid delivery id"})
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
	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法批准交付计划",
			"code":    codeDeployTokenMissing,
		})
		return
	}
	body := gin.H{"plan_digest": req.PlanDigest}
	if comment := strings.TrimSpace(req.Comment); comment != "" {
		body["comment"] = comment
	}
	raw, uerr := h.client.DeliveryApproveRaw(c.Request.Context(), id, body)
	h.recordMirrorOp(c, "delivery_approve", "delivery_approve",
		map[string]any{"delivery": id, "plan_digest": req.PlanDigest}, uerr, nil)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("delivery plan approved", redactSecrets(raw)))
}

// PostDeliveryApply 应用已批准计划：202 返回执行记录，逐项落账；并发
// apply / 编排运行冲突由上游 409 透传。
func (h *Handler) PostDeliveryApply(c *gin.Context) {
	id := c.Param("delivery")
	if !deliveryIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid delivery id"})
		return
	}
	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法应用交付计划",
			"code":    codeDeployTokenMissing,
		})
		return
	}
	raw, uerr := h.client.DeliveryApplyRaw(c.Request.Context(), id, struct{}{})
	// 上游 apply 的 data 就是执行记录本身（ExecutionView）；契约
	// DeliveryApplyEnvelope 要求 data.execution，因此在此包一层。
	result := map[string]any{}
	if uerr == nil {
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
	}
	h.recordMirrorOp(c, "delivery_apply", "delivery_apply", map[string]any{"delivery": id}, uerr, result)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusAccepted, "application/json; charset=utf-8", mustEnvelope("delivery apply started", redactSecrets(raw)))
}

// GetSnapshots 透传快照目录（过滤参数白名单重组后转发）。
func (h *Handler) GetSnapshots(c *gin.Context) {
	query := url.Values{}
	for _, key := range []string{"project", "target", "source_run", "availability", "limit", "cursor"} {
		if value := strings.TrimSpace(c.Query(key)); value != "" {
			query.Set(key, value)
		}
	}
	suffix := ""
	if encoded := query.Encode(); encoded != "" {
		suffix = "?" + encoded
	}
	raw, uerr := h.client.SnapshotsRaw(c.Request.Context(), suffix)
	h.writeDeliveryPassthrough(c, "snapshots fetched", raw, uerr)
}

// snapshotProject 校验并取出快照定位所需的部署单元：上游按
// project+snapshot_id 唯一定位，缺 project 时在面板层给出与上游一致的
// 400 snapshot_project_required，不打一次注定失败的往返。
func snapshotProject(c *gin.Context) (string, bool) {
	project := strings.TrimSpace(c.Query("project"))
	if project == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"code":    "snapshot_project_required",
			"message": "定位快照必须携带 project 查询参数（快照按部署单元寻址）",
		})
		return "", false
	}
	return project, true
}

// GetSnapshot 透传单条快照记录（可用性、钉住原因、基线摘要）。
func (h *Handler) GetSnapshot(c *gin.Context) {
	id := c.Param("snapshot")
	if !deliveryIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid snapshot id"})
		return
	}
	project, ok := snapshotProject(c)
	if !ok {
		return
	}
	raw, uerr := h.client.SnapshotDetailRaw(c.Request.Context(), id, project)
	h.writeDeliveryPassthrough(c, "snapshot fetched", raw, uerr)
}

// DeleteSnapshot 幂等删除快照负载（记录保留）。使用中（待恢复运行、
// 在飞合并任务）由上游 409 snapshot_in_use 透传；面板台账记操作员。
func (h *Handler) DeleteSnapshot(c *gin.Context) {
	id := c.Param("snapshot")
	if !deliveryIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid snapshot id"})
		return
	}
	project, ok := snapshotProject(c)
	if !ok {
		return
	}
	if !h.client.TokenConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"success": false,
			"message": "本实例未配置部署凭据（cupbearer.token），无法删除快照负载",
			"code":    codeDeployTokenMissing,
		})
		return
	}
	raw, uerr := h.client.SnapshotDeleteRaw(c.Request.Context(), id, project)
	h.recordMirrorOp(c, "snapshot_delete", "snapshot_delete", map[string]any{"snapshot": id, "project": project}, uerr, nil)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", mustEnvelope("snapshot payload deleted", redactSecrets(raw)))
}

// DownloadSnapshotArchive 流式转发快照归档：不在面板缓冲负载，不给
// 浏览器后端直连地址；会话检查已在本进程完成。负载不可用时上游以
// JSON 拒绝信封返回（409），这里原样翻译而不是回一个截断的 body。
func (h *Handler) DownloadSnapshotArchive(c *gin.Context) {
	id := c.Param("snapshot")
	if !deliveryIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": "invalid snapshot id"})
		return
	}
	project, ok := snapshotProject(c)
	if !ok {
		return
	}
	archive, uerr := h.client.SnapshotArchiveRaw(c.Request.Context(), id, project)
	if uerr != nil {
		writeUpstreamError(c, uerr)
		return
	}
	defer archive.Body.Close()
	c.Header("Cache-Control", "no-store")
	if archive.ContentType != "" {
		c.Header("Content-Type", archive.ContentType)
	} else {
		c.Header("Content-Type", "application/gzip")
	}
	if archive.ContentDisposition != "" {
		c.Header("Content-Disposition", archive.ContentDisposition)
	}
	if archive.LogicalBytes != "" {
		c.Header("X-Snapshot-Logical-Bytes", archive.LogicalBytes)
	}
	c.Status(archive.Status)
	_, _ = io.Copy(c.Writer, archive.Body)
}
