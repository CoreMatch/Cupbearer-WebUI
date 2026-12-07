package server

import (
	"errors"
	"io"
	"net/http"

	importer "Cupbearer-WebUI/internal/import"
	"Cupbearer-WebUI/internal/models"
	"github.com/gin-gonic/gin"
)

// 本文件实现开荒导入的 HTTP 面：四来源检视 + 上传暂存。
//
// 规格依据 knowledge/0009-armorial-first-run.md §Import, adoption and restore：
//   - "Support four explicit inputs: server-side manifest path, uploaded manifest,
//     server-side archive path, uploaded archive. … Both transports feed one
//     inspector and return the same inventory for identical content."
//   - "Treat preview inputs as data. … No hooks, service starts, database writes,
//     or credential generation during preview."
//
// 路由由主线程接进 router.go：POST /api/import/inspect、POST /api/import/upload。
//
// 导入面的稳定错误码（登记在 MC-Contract 的 docs/api/error-codes.md）：
//
//	invalid_import_request      请求体无法解析
//	import_source_rejected      输入被拒绝（非法/越权/不安全）
//	import_root_not_configured  服务器端来源未配置导入根
//	import_upload_too_large     上传超过导入大小上限
//	import_upload_empty         上传内容为空
//	import_upload_failed        上传暂存失败
const (
	codeInvalidImportRequest    = "invalid_import_request"
	codeImportSourceRejected    = "import_source_rejected"
	codeImportRootNotConfigured = "import_root_not_configured"
	codeImportUploadTooLarge    = "import_upload_too_large"
	codeImportUploadEmpty       = "import_upload_empty"
	codeImportUploadFailed      = "import_upload_failed"
)

// importInspector 构造导入检视器（只读检视：预览期零副作用）。
func (h *Handler) importInspector() *importer.Inspector {
	return importer.NewInspector(importer.Options{
		ImportRoots: h.cfg.Server.ImportRoots,
		MaxBytes:    h.cfg.Server.ImportMaxBytes,
		StagingDir:  h.cfg.State.ImportStagingDir,
	})
}

// PostImportInspect 检视一个导入来源，返回统一清单。
//
// 请求体：{"source":{"kind":"…","path":"…","upload_id":"…"}}
// 成功 200，data = models.ImportInventory；
// 输入被拒绝（非法/越权/不安全）→ 400（未配置导入根的服务器端来源 → 403），
// 此时 data 里仍然给出 models.ImportInventory.Errors，逐条列明被拒原因。
func (h *Handler) PostImportInspect(c *gin.Context) {
	var req struct {
		Source models.ImportSource `json:"source"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "invalid import inspect request",
			"code":    codeInvalidImportRequest,
			"error":   err.Error(),
		})
		return
	}

	inventory, err := h.importInspector().Inspect(req.Source)
	if err != nil {
		status := http.StatusBadRequest
		var reject *importer.RejectError
		if errors.As(err, &reject) && reject.Status != 0 {
			status = reject.Status
		}
		code := codeImportSourceRejected
		if status == http.StatusForbidden {
			code = codeImportRootNotConfigured
		}
		c.JSON(status, gin.H{
			"success": false,
			"message": "import source rejected",
			"code":    code,
			"error":   err.Error(),
			"data":    inventory,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "import source inspected",
		"data":    inventory,
	})
}

// PostImportUpload 接收上传内容并落到私有暂存区。
//
// multipart/form-data，表单字段名 file。
// 成功 201，data = {"upload_id":"…","digest":"sha256:…","size":N}；
// 超过上限 → 413；空文件 → 400。
//
// 预览期唯一的写盘位置就是这里（规格：除上传暂存外不产生任何文件）。
func (h *Handler) PostImportUpload(c *gin.Context) {
	maxBytes := importer.DefaultMaxBytes
	if h.cfg.Server.ImportMaxBytes > 0 {
		maxBytes = h.cfg.Server.ImportMaxBytes
	}

	// 用流式 multipart 读取：避免把大文件缓存在临时目录里。
	reader, err := c.Request.MultipartReader()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "expected a multipart upload with a file field",
			"code":    codeInvalidImportRequest,
			"error":   err.Error(),
		})
		return
	}

	staging := importer.NewStaging(h.cfg.State.ImportStagingDir)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "failed to read the upload",
				"code":    codeInvalidImportRequest,
				"error":   err.Error(),
			})
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}

		upload, err := staging.Save(part, part.FileName(), maxBytes)
		_ = part.Close()
		if err != nil {
			writeImportUploadError(c, err)
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"success": true,
			"message": "upload staged",
			"data": gin.H{
				"upload_id": upload.ID,
				"digest":    upload.Digest,
				"size":      upload.Size,
			},
		})
		return
	}

	c.JSON(http.StatusBadRequest, gin.H{
		"success": false,
		"message": "file field is required",
		"code":    codeInvalidImportRequest,
	})
}

// writeImportUploadError 把暂存错误翻译成 HTTP 状态。
func writeImportUploadError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, importer.ErrUploadTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{
			"success": false,
			"message": "uploaded file exceeds the import size limit",
			"code":    codeImportUploadTooLarge,
			"error":   err.Error(),
		})
	case errors.Is(err, importer.ErrEmptyUpload):
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "uploaded file is empty",
			"code":    codeImportUploadEmpty,
			"error":   err.Error(),
		})
	default:
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "failed to stage the upload",
			"code":    codeImportUploadFailed,
			"error":   err.Error(),
		})
	}
}
