package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"Cupbearer-WebUI/internal/models"
	"github.com/gin-gonic/gin"
)

func (h *Handler) setupMarkerPath() string {
	return h.cfg.State.ProjectsPath + ".setup-complete"
}

const codeSetupStateFailed = "setup_state_failed"

func (h *Handler) markSetupComplete() error {
	path := h.setupMarkerPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return file.Close()
}

func successfulSetupRun(run models.RunSummary) bool {
	if run.State != "done" || run.Outcomes["failed"] > 0 || run.Outcomes["dry-run"] > 0 {
		return false
	}
	switch run.Type {
	case "deploy":
		return run.Outcomes["deployed"] > 0 || run.Outcomes["up-to-date"] > 0
	case "container-trigger":
		return run.Outcomes["triggered"] > 0
	default:
		return false
	}
}

func (h *Handler) GetSetupStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	reply := func(complete bool) {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"complete": complete}})
	}
	replyWithOperation := func(complete bool, active *models.Operation) {
		payload := gin.H{"complete": complete}
		if active != nil {
			payload["operation"] = gin.H{
				"id":     active.ID,
				"kind":   active.Kind,
				"mode":   active.Mode,
				"status": active.Status,
			}
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": payload})
	}
	fail := func(err error) {
		log.Printf("read setup status: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "code": codeSetupStateFailed, "message": "无法读取或保存开荒状态"})
	}
	finish := func() {
		if err := h.markSetupComplete(); err != nil {
			fail(err)
			return
		}
		reply(true)
	}

	// 新语义优先（规格 knowledge/0009 §Completion and acceptance）：
	// 实例上只要有开荒操作记录，"完成"就只认"状态为 completed 且带分支回执"
	// 的操作。dry-run、预览、历史上无关的部署成功、恢复中单个文件登记成功
	// 都不构成完成。
	operations, err := h.operationsStore().Load()
	if err != nil {
		fail(err)
		return
	}
	if len(operations) > 0 {
		complete := false
		for _, operation := range operations {
			if operationCompleted(operation) {
				complete = true
				break
			}
		}
		replyWithOperation(complete, latestOperation(operations))
		return
	}

	// 旧实例兼容：本实例还没有任何开荒操作记录（从未走过新流程），沿用旧
	// 判定——marker 文件、历史成功部署、已导入项目都算完成，避免存量实例
	// 回退到开荒向导。
	if _, err := os.Stat(h.setupMarkerPath()); err == nil {
		reply(true)
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		fail(err)
		return
	}

	ctx := c.Request.Context()
	raw, upstreamErr := h.client.DeployRunsRaw(ctx)
	if upstreamErr != nil {
		writeUpstreamError(c, upstreamErr)
		return
	}
	var runs models.RunsList
	if err := json.Unmarshal(raw, &runs); err != nil {
		fail(err)
		return
	}
	for _, run := range runs.Runs {
		if successfulSetupRun(run) {
			finish()
			return
		}
	}

	manifests, upstreamErr := h.client.DeployManifests(ctx)
	if upstreamErr != nil {
		writeUpstreamError(c, upstreamErr)
		return
	}
	for _, project := range manifests.Projects {
		if project.Imported {
			finish()
			return
		}
	}
	reply(false)
}

// latestOperation 返回最近更新的操作（刷新后按它续跑）。
func latestOperation(operations []models.Operation) *models.Operation {
	if len(operations) == 0 {
		return nil
	}
	latest := operations[0]
	for _, operation := range operations[1:] {
		if operation.UpdatedAt.After(latest.UpdatedAt) {
			latest = operation
		}
	}
	return &latest
}

func (h *Handler) recordSetupImport(raw json.RawMessage) {
	var result struct {
		Imported []json.RawMessage `json:"imported"`
	}
	if json.Unmarshal(raw, &result) == nil && len(result.Imported) > 0 {
		if err := h.markSetupComplete(); err != nil {
			log.Printf("persist setup status after import: %v", err)
		}
	}
}
