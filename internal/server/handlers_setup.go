package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"HA-Services-MaintenanceView/internal/models"
	"github.com/gin-gonic/gin"
)

func (h *Handler) setupMarkerPath() string {
	return h.cfg.State.ProjectsPath + ".setup-complete"
}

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
	fail := func(err error) {
		log.Printf("read setup status: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "无法读取或保存开荒状态"})
	}
	finish := func() {
		if err := h.markSetupComplete(); err != nil {
			fail(err)
			return
		}
		reply(true)
	}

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
