package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"Cupbearer-WebUI/internal/models"
	"Cupbearer-WebUI/internal/settings"
	"github.com/gin-gonic/gin"
)

// 本文件实现规格 knowledge/0009-armorial-first-run.md
// §Adoption gaps and external handoffs 的两块面板侧能力：
//
//	POST /api/operations/:id/complete-draft  补齐部署：开一份预选缺失组件与其
//	                                         必需依赖的独立草稿操作
//	POST /api/operations/:id/verify-homepage 重新验证首页：只读探测公开地址，
//	                                         分别记录 静态文件已发布 /
//	                                         首页待验证 / 首页已验证 的时间戳
//
// 验证只发起 GET 读取，不安装、不发布、不改动任何服务；面板自身的地址
// 永远验证不过（规格：面板欢迎页返回 HTTP 200 也只能保持待验证）。

const (
	codeInvalidVerificationRequest = "invalid_verification_request"
	codeHomepageFetchFailed        = "homepage_fetch_failed"
	codeCompleteDraftConflict      = "complete_draft_conflict"
)

// homepageProbeTimeout 是首页探测的单次超时。
const homepageProbeTimeout = 8 * time.Second

// homepageProbeMaxBytes 是首页探测读取的上限（只用于内容匹配，不落盘）。
const homepageProbeMaxBytes = 2 << 20

// PostOperationCompleteDraft 从一次已完成（或已应用）的采纳操作派生
// 补齐部署草稿。新操作 kind=import、mode=adopt，draft 记录来源操作与
// 缺失组件；selected_projects 预选为原集合 + 缺失组件 + 必需依赖闭包。
func (h *Handler) PostOperationCompleteDraft(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "缺少操作 ID", "")
		return
	}
	var input struct {
		MissingProjects []string `json:"missing_projects"`
	}
	// 请求体可省略：省略时用服务端登记的缺口。
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&input); err != nil {
			writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "补齐部署请求体无效", err.Error())
			return
		}
	}

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	store := h.operationsStore()
	source, err := store.Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}
	if source == nil {
		writeOperationError(c, http.StatusNotFound, codeOperationNotFound, "开荒操作不存在", "")
		return
	}
	if source.Kind != models.OperationKindImport || source.Mode != models.ModeAdopt {
		writeOperationError(c, http.StatusConflict, codeCompleteDraftConflict, "只有采纳分支的操作可以派生补齐部署草稿", "")
		return
	}

	missing := input.MissingProjects
	if len(missing) == 0 {
		for _, gap := range source.AdoptionGaps {
			missing = append(missing, gap.Project)
		}
	}
	if len(missing) == 0 && source.Receipt != nil {
		for _, gap := range source.Receipt.MissingComponents {
			missing = append(missing, gap.Project)
		}
	}
	if len(missing) == 0 {
		writeOperationError(c, http.StatusConflict, codeCompleteDraftConflict, "该操作没有登记任何待补齐的组件", "")
		return
	}

	ctx := source.Settings
	if ctx == nil {
		ctx = settingsContextFromDraft(source.Draft)
	}
	req := settings.Request{Mode: string(models.ModeAdopt)}
	if ctx != nil {
		req.Mode = ctx.Mode
		req.RootManifestPath = ctx.RootManifestPath
		req.SourceRoot = ctx.SourceRoot
		req.SelectedProjects = ctx.SelectedProjects
	}
	if req.Mode == "" {
		req.Mode = string(models.ModeAdopt)
	}
	draft, err := settings.CompleteDraft(req, missing)
	if err != nil {
		writeSettingsError(c, err)
		return
	}

	now := time.Now().UTC()
	operationID := newOperationID()
	draftReasons := map[string]models.Message{}
	for _, gap := range source.AdoptionGaps {
		draftReasons[gap.Project] = gap.Reason
	}
	if source.Receipt != nil {
		for _, gap := range source.Receipt.MissingComponents {
			if _, ok := draftReasons[gap.Project]; !ok {
				draftReasons[gap.Project] = gap.Reason
			}
		}
	}
	created := models.Operation{
		ID:     operationID,
		Kind:   models.OperationKindImport,
		Mode:   models.ModeAdopt,
		Status: models.OperationStatusDraft,
		Draft: map[string]any{
			"purpose":            "complete_deployment",
			"source_operation":   source.ID,
			"missing_projects":   missing,
			"missing_reasons":    draftReasons,
			"still_missing":      draft.StillMissing,
			"root_manifest_path": req.RootManifestPath,
			"source_root":        req.SourceRoot,
		},
		Settings: &models.SettingsContext{
			Mode:             string(models.ModeAdopt),
			RootManifestPath: req.RootManifestPath,
			SourceRoot:       req.SourceRoot,
			SelectedProjects: draft.Projects,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.Put(created); err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存补齐部署草稿失败", err.Error())
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "补齐部署草稿已创建",
		"data": gin.H{
			"operation":     created,
			"projects":      draft.Projects,
			"added":         draft.Added,
			"still_missing": draft.StillMissing,
			"selections":    draft.Selections,
			"blockers":      draft.Blockers,
		},
	})
}

// PostOperationVerifyHomepage 重新验证首页（只读）。
//
// 请求体可选：{"homepage","expected_revision","asset_path"}。缺省取回执里的
// homepage / published_revision。规则（规格 §Adoption gaps）：
//   - 面板自身登录入口 → 永远待验证（HTTP 200 也不算已验证）；
//   - 命中 expected_revision 标记或可取回 asset_path → 首页已验证；
//   - 否则 → 首页待验证，记录失败原因与时间。
func (h *Handler) PostOperationVerifyHomepage(c *gin.Context) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidOperationRequest, "缺少操作 ID", "")
		return
	}
	var input struct {
		Homepage         string `json:"homepage"`
		ExpectedRevision string `json:"expected_revision"`
		AssetPath        string `json:"asset_path"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&input); err != nil {
			writeOperationError(c, http.StatusBadRequest, codeInvalidVerificationRequest, "验证请求体无效", err.Error())
			return
		}
	}

	h.operationsMu.Lock()
	defer h.operationsMu.Unlock()

	store := h.operationsStore()
	op, err := store.Get(id)
	if err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "读取开荒操作失败", err.Error())
		return
	}
	if op == nil {
		writeOperationError(c, http.StatusNotFound, codeOperationNotFound, "开荒操作不存在", "")
		return
	}
	if op.Receipt == nil {
		writeOperationError(c, http.StatusNotFound, codeReceiptNotFound, "该操作还没有完成回执", "")
		return
	}

	homepage := strings.TrimSpace(input.Homepage)
	if homepage == "" {
		homepage = strings.TrimSpace(op.Receipt.Homepage)
	}
	if homepage == "" {
		writeOperationError(c, http.StatusBadRequest, codeInvalidVerificationRequest, "回执没有配置公开首页地址，且请求未给出 homepage", "")
		return
	}
	if err := validateHomepage(homepage); err != nil {
		writeOperationError(c, http.StatusBadRequest, codeInvalidVerificationRequest, "homepage 不合法", err.Error())
		return
	}

	now := time.Now().UTC()
	verified := false
	note := ""
	switch {
	case h.isPanelLoginAddress(homepage):
		note = "首页地址就是面板自身的登录入口：面板欢迎页返回 200 也不算已验证"
	default:
		expected := strings.TrimSpace(input.ExpectedRevision)
		if expected == "" {
			expected = strings.TrimSpace(op.Receipt.PublishedRevision)
		}
		assetPath := strings.TrimPrefix(strings.TrimSpace(input.AssetPath), "/")
		body, fetchErr := fetchPublicURL(homepage)
		switch {
		case fetchErr != nil:
			note = fmt.Sprintf("首页不可达：%v", fetchErr)
		case expected != "" && strings.Contains(body, expected):
			verified = true
			note = fmt.Sprintf("首页内容命中预期修订号 %s", expected)
		case assetPath != "":
			if _, assetErr := fetchPublicURL(assetPathOf(homepage, assetPath)); assetErr != nil {
				note = fmt.Sprintf("首页可达但资源 %s 取不回：%v", assetPath, assetErr)
			} else {
				verified = true
				note = fmt.Sprintf("首页可达且资源 %s 验证通过", assetPath)
			}
		case op.Receipt.PublishedRoot != "" && staticRootHasIndex(op.Receipt.PublishedRoot):
			verified = true
			note = fmt.Sprintf("未提供修订号或资源路径：已按发布根 %s 的 index.html 存在判定（弱证据）", op.Receipt.PublishedRoot)
		default:
			note = "首页返回可达，但未命中预期修订号，也没有可验证的发布根证据：保持待验证"
		}
	}

	op.Receipt.Homepage = homepage
	op.Receipt.HomepageCheckedAt = now
	op.Receipt.HomepageVerified = verified
	op.Receipt.HomepageVerifyNote = note
	if verified {
		op.Receipt.HomepageVerifiedAt = now
	} else {
		op.Receipt.HomepageVerifiedAt = time.Time{}
	}
	op.UpdatedAt = now
	if err := store.Put(*op); err != nil {
		writeOperationError(c, http.StatusInternalServerError, codeOperationStoreFailed, "保存验证结果失败", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "首页验证结果已记录",
		"data": gin.H{
			"homepage_verified":       verified,
			"homepage_checked_at":     op.Receipt.HomepageCheckedAt,
			"homepage_verified_at":    op.Receipt.HomepageVerifiedAt,
			"homepage_verify_note":    note,
			"files_ready_for_handoff": op.Receipt.FilesReadyForHandoff,
			"files_published_at":      op.Receipt.FilesPublishedAt,
			"published_root":          op.Receipt.PublishedRoot,
			"published_revision":      op.Receipt.PublishedRevision,
		},
	})
}

// fetchPublicURL 只读 GET 一个公开地址，返回正文（限量读取）。
func fetchPublicURL(rawURL string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("只支持 http/https")
	}
	client := &http.Client{Timeout: homepageProbeTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Get(rawURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, homepageProbeMaxBytes))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return string(body), fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return string(body), nil
}

// assetPathOf 把资源相对路径拼到首页地址所在目录。
func assetPathOf(homepage, assetPath string) string {
	base := strings.TrimSuffix(homepage, "/") + "/"
	joined, err := url.JoinPath(base, assetPath)
	if err != nil {
		return base + assetPath
	}
	return joined
}

// staticRootHasIndex 检查发布根是否存在 index.html。
func staticRootHasIndex(root string) bool {
	info, err := os.Stat(filepath.Join(root, "index.html"))
	return err == nil && info.Mode().IsRegular()
}

// settingsContextFromDraft 从草稿的常见键里恢复清单上下文（旧操作没有
// settings 字段时的兜底；草稿本身已脱敏，这些键不是敏感值）。
func settingsContextFromDraft(draft map[string]any) *models.SettingsContext {
	if draft == nil {
		return nil
	}
	ctx := &models.SettingsContext{}
	if v, ok := draft["mode"].(string); ok {
		ctx.Mode = v
	}
	if v, ok := draft["root_manifest_path"].(string); ok {
		ctx.RootManifestPath = v
	}
	if v, ok := draft["source_root"].(string); ok {
		ctx.SourceRoot = v
	}
	if raw, ok := draft["selected_projects"]; ok {
		if encoded, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(encoded, &ctx.SelectedProjects)
		}
	}
	if ctx.RootManifestPath == "" && ctx.SourceRoot == "" && len(ctx.SelectedProjects) == 0 {
		return nil
	}
	return ctx
}
