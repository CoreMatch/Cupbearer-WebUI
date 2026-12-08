package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
	"github.com/gin-gonic/gin"
)

// 本文件实现 Armorial 开荒的设置面 HTTP 端点：
//   - POST /api/settings/preview   统一设置表单的预览（生效值 + 来源 + 变更）；
//   - POST /api/settings/apply     带预览修订号应用变更；
//   - POST /api/selection/resolve  解析服务选择（依赖闭包 / 锁定 / SDK 事实）。
//
// 规格依据 knowledge/0009-armorial-first-run.md：
//   - §One settings form：预览呈现生效值及其来源、变更文件、受影响消费方与所需 reload；
//   - §Import, adoption and restore：预览期间不写盘；应用前重算并校验修订号；
//   - §Service selection：依赖闭包、锁定项、SDK 能力事实由后端解析。
//
// 路由由 router.go 接入（主线程负责），本文件不改路由表。

// PostSettingsPreview 解析当前草稿并给出预览计划。
//
// 预览期间不写任何文件、不生成凭据、不触碰运行中的进程。
func (h *Handler) PostSettingsPreview(c *gin.Context) {
	var input settings.Request
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid settings preview payload",
			"code":    codeInvalidSettingsRequest,
			"error":   err.Error(),
		})
		return
	}

	plan, err := settings.Preview(input)
	if err != nil {
		writeSettingsError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "settings preview computed",
		"data":    plan,
	})
}

// PostSettingsApply 应用预览：后端重新计算预览并比对修订号后才写入。
//
// 修订号不一致 → 409（预览已失效）；参数非法 → 400；仍有阻断项 → 409。
func (h *Handler) PostSettingsApply(c *gin.Context) {
	var input settings.Request
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid settings apply payload",
			"code":    codeInvalidSettingsRequest,
			"error":   err.Error(),
		})
		return
	}

	result, err := settings.Apply(input)
	if err != nil {
		writeSettingsError(c, err)
		return
	}

	// 把缺口与清单上下文登记到操作记录：complete 时并入回执，
	// 补齐部署草稿据此派生（规格 §Adoption gaps）。
	if strings.TrimSpace(input.OperationID) != "" {
		h.operationsMu.Lock()
		store := h.operationsStore()
		if op, getErr := store.Get(input.OperationID); getErr == nil && op != nil {
			op.AdoptionGaps = result.AdoptionGaps
			op.Settings = settingsContextFromRequest(input)
			op.UpdatedAt = time.Now().UTC()
			if putErr := store.Put(*op); putErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{
					"success": false,
					"message": "开荒操作已应用但缺口登记失败",
					"code":    codeOperationStoreFailed,
					"error":   putErr.Error(),
					"data":    result,
				})
				return
			}
		}
		h.operationsMu.Unlock()
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "settings applied",
		"data":    result,
	})
}

// PostSelectionResolve 解析服务选择：依赖闭包、外部依赖、锁定项与 SDK 能力事实。
func (h *Handler) PostSelectionResolve(c *gin.Context) {
	var input settings.Request
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid selection resolve payload",
			"code":    codeInvalidSettingsRequest,
			"error":   err.Error(),
		})
		return
	}

	result, err := settings.ResolveSelection(input)
	if err != nil {
		writeSettingsError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "service selection resolved",
		"data": gin.H{
			"selections": result.Selections,
			"blockers":   result.Blockers,
		},
	})
}

// 设置面的稳定错误码（登记在 MC-Contract 的 docs/api/error-codes.md）。
const (
	codeInvalidSettingsRequest = "invalid_settings_request"
	codeStalePreview           = "stale_preview"
	codeSettingsBlocked        = "settings_blocked"
	codeSettingsFailed         = "settings_failed"
)

// writeSettingsError 把设置域错误翻译成仓库既有的响应信封与状态码：
// 参数非法 400、预览失效/存在阻断项 409、其余 500。
func writeSettingsError(c *gin.Context, err error) {
	var invalid *settings.InvalidInputError
	var stale *settings.StalePreviewError
	var blocked *settings.BlockedError

	switch {
	case errors.As(err, &invalid):
		// message 保持中文原文（既有契约），结构化文案放在 data.message，
		// 前端按 code + params 渲染字典，未登记时回退 text。
		body := gin.H{
			"success": false,
			"message": invalid.Message,
			"code":    codeInvalidSettingsRequest,
			"error":   err.Error(),
		}
		if invalid.Code != "" {
			body["data"] = gin.H{"message": invalid.Msg()}
		}
		c.JSON(http.StatusBadRequest, body)
	case errors.As(err, &stale):
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": stale.Message,
			"code":    codeStalePreview,
			"error":   err.Error(),
			"data": gin.H{
				"expected_revision": stale.Expected,
				"current_revision":  stale.Actual,
			},
		})
	case errors.As(err, &blocked):
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": blocked.Message,
			"code":    codeSettingsBlocked,
			"error":   err.Error(),
			"data": gin.H{
				"blockers": blocked.Blockers,
			},
		})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "failed to process armorial settings request",
			"code":    codeSettingsFailed,
			"error":   err.Error(),
		})
	}
}

// settingsContextFromRequest 抽取请求里的非敏感清单上下文，落到操作记录，
// 供 补齐部署 草稿在服务端复用同一发现范围。
func settingsContextFromRequest(req settings.Request) *models.SettingsContext {
	mode := req.Mode
	if normalized, err := req.NormalizedMode(); err == nil {
		mode = normalized
	}
	return &models.SettingsContext{
		Mode:             mode,
		RootManifestPath: strings.TrimSpace(req.RootManifestPath),
		SourceRoot:       strings.TrimSpace(req.SourceRoot),
		SelectedProjects: append([]string{}, req.SelectedProjects...),
	}
}
