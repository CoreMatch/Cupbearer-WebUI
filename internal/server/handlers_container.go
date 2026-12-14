package server

import (
	"context"
	"net/http"
	"time"

	"Cupbearer-WebUI/internal/container"
	"github.com/gin-gonic/gin"
)

// 本文件实现容器编排开荒的检视端点（规格 knowledge/0009-armorial-first-run.md
// §Container setup screens）：
//   - POST /api/container/environment  容器环境探针（重新检测即重跑）；
//   - POST /api/container/plan         确认容器编排计划（无 pull、无 start、无写盘）。
//
// 运行时缺失时返回 200 与失败的前置条件：草稿保持不变，由操作员修复后
// 重新检测；这不是传输错误。
//
// 计划里的 apply_enabled 由上游容器触发面探测决定（见 PostContainerPlan），
// 实际触发复用 POST /api/orchestration/container-trigger，不新增权限面。

const codeInvalidContainerRequest = "invalid_container_request"

// containerTriggerProbeTimeout 是上游容器触发面探测的预算。探测失败不阻断计划，
// 因此宁可短暂超时也不让向导卡在 30 秒的触发类超时上。
const containerTriggerProbeTimeout = 5 * time.Second

// containerProber 返回注入的探针或真实 exec 探针。
func (h *Handler) containerProberOrDefault() container.Prober {
	if h.containerProber != nil {
		return h.containerProber
	}
	return container.ExecProber{}
}

// PostContainerEnvironment 探测目标主机上的容器运行时与项目名占用。
func (h *Handler) PostContainerEnvironment(c *gin.Context) {
	var input container.Request
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid container environment payload",
			"code":    codeInvalidContainerRequest,
			"error":   err.Error(),
		})
		return
	}
	ctx, cancel := container.ProbeContext()
	defer cancel()
	env := container.Environment(ctx, h.containerProberOrDefault(), input.ProjectName)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "container environment probed",
		"data":    env,
	})
}

// PostContainerPlan 组装容器编排计划（纯读）。
func (h *Handler) PostContainerPlan(c *gin.Context) {
	var input container.Request
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid container plan payload",
			"code":    codeInvalidContainerRequest,
			"error":   err.Error(),
		})
		return
	}
	ctx, cancel := container.ProbeContext()
	defer cancel()
	// 「应用编排」是否可用取决于上游容器触发端点的探测结论：POST
	// /api/orchestration/container-trigger 代理早已在位（同一会话门禁 + 部署凭据，
	// 不扩权限面），这里只是把「上游能不能真跑」如实反映到计划里。探测用一次
	// 不带凭据的 POST——契约要求上游 deployAuth fail-closed，故不会真触发；
	// 任何探测不通都保持 apply_enabled=false，行为与打通前一致。
	apply := container.ApplySupport{}
	if h.client != nil {
		probeCtx, probeCancel := context.WithTimeout(c.Request.Context(), containerTriggerProbeTimeout)
		verdict := h.client.ContainerTriggerProbe(probeCtx)
		probeCancel()
		apply = container.ApplySupport{Available: verdict.Available, Reason: verdict.Reason}
	}
	plan, err := container.Plan(ctx, container.Request(input), h.containerProberOrDefault(), apply)
	if err != nil {
		writeSettingsError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "container plan computed (no pulls, no starts)",
		"data":    plan,
	})
}
