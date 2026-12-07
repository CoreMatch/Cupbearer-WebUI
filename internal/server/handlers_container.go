package server

import (
	"net/http"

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

const codeInvalidContainerRequest = "invalid_container_request"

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
	plan, err := container.Plan(ctx, container.Request(input), h.containerProberOrDefault())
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
